// Package reqtrace 提供请求级全链路耗时与错误追踪。
//
// 设计目标：把一次 HTTP 请求（或一个后台任务）从入口到出口的**每一段耗时**
// 都落到同一条记录里——中间件、鉴权、业务阶段、外部调用，以及该请求触发的
// **每一条 SQL**（含事务 BEGIN/COMMIT）的耗时、影响行数与错误原因。
//
// 与既有 Langfuse 追踪的分工：Langfuse 面向 LLM 语义（prompt/completion/
// token），只覆盖模型调用白名单路径；reqtrace 面向工程性能，覆盖全部请求与
// 全部数据库操作，两者互不替代、可并存。
//
// 关键约束：
//   - 不记录绑定参数值。GORM 的 Statement.SQL 已是占位符形式，绑定值留在
//     Statement.Vars 里，本包只取 SQL 文本，绝不取 Vars——chunk 正文、向量、
//     api_key/token 都在 Vars 里。
//   - 有界。单条链路的 span 数、SQL 文本长度、内存驻留链路数都有上限，
//     超限丢弃并计数，绝不因为观测把进程撑爆。
//   - 并发安全。SSE 生成、并行检索、连接池回调都会并发写同一条链路。
package reqtrace

import (
	"context"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// Kind 标识一段耗时的来源类别，用于按类别汇总与筛选。
type Kind string

const (
	KindHTTP       Kind = "http"       // 请求整体
	KindMiddleware Kind = "middleware" // 中间件（鉴权、审计等）
	KindPhase      Kind = "phase"      // 业务阶段
	KindDB         Kind = "db"         // 单条 SQL
	KindTx         Kind = "tx"         // 事务信封 BEGIN/COMMIT/ROLLBACK
	KindRPC        Kind = "rpc"        // gRPC（docreader 等）
	KindLLM        Kind = "llm"        // 模型调用
	KindRetrieval  Kind = "retrieval"  // 检索
	KindExternal   Kind = "external"   // 其它外部 HTTP
	KindTask       Kind = "task"       // 后台任务
)

// Span 是链路中的一段耗时。StartOffsetMS 相对链路起点，便于直接画出甘特图。
type Span struct {
	ID            int64          `json:"id"`
	ParentID      int64          `json:"parent_id"`
	Kind          Kind           `json:"kind"`
	Name          string         `json:"name"`
	StartOffsetMS float64        `json:"start_offset_ms"`
	DurationMS    float64        `json:"duration_ms"`
	Rows          int64          `json:"rows,omitempty"`
	Error         string         `json:"error,omitempty"`
	Attrs         map[string]any `json:"attrs,omitempty"`

	start time.Time
	ended bool
	trace *Trace
}

// End 结束计时。重复调用是幂等的——defer 与显式调用混用不会把耗时算两次。
func (s *Span) End() {
	if s == nil {
		return
	}
	s.finish(time.Now(), "")
}

// EndWithError 结束计时并记录错误原因。
func (s *Span) EndWithError(err error) {
	if s == nil {
		return
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.finish(time.Now(), msg)
}

// SetAttr 附加一个诊断属性。nil span 安全，便于在关闭追踪时保持调用点不变。
func (s *Span) SetAttr(key string, value any) {
	if s == nil {
		return
	}
	if s.trace == nil {
		return
	}
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	if s.Attrs == nil {
		s.Attrs = make(map[string]any, 4)
	}
	s.Attrs[key] = value
}

func (s *Span) finish(at time.Time, errMsg string) {
	t := s.trace
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if s.ended {
		return
	}
	s.ended = true
	s.DurationMS = msSince(s.start, at)
	if errMsg != "" {
		s.Error = truncate(errMsg, t.cfg.MaxErrorLen)
	}
}

// Trace 是一次请求（或一个后台任务）的完整链路记录。
type Trace struct {
	TraceID   string `json:"trace_id"`
	RequestID string `json:"request_id,omitempty"`
	// ParentTraceID 把异步续接链路（SSE 生成、后台任务）挂回发起它的请求。
	ParentTraceID string `json:"parent_trace_id,omitempty"`
	Kind          Kind   `json:"kind"`
	Name          string `json:"name,omitempty"`

	Method   string `json:"method,omitempty"`
	Path     string `json:"path,omitempty"`
	Route    string `json:"route,omitempty"`
	ClientIP string `json:"client_ip,omitempty"`
	TenantID uint64 `json:"tenant_id,omitempty"`
	UserID   string `json:"user_id,omitempty"`

	StartTime     time.Time `json:"start_time"`
	DurationMS    float64   `json:"duration_ms"`
	Status        int       `json:"status,omitempty"`
	TTFBMS        float64   `json:"ttfb_ms,omitempty"`
	ResponseBytes int       `json:"response_bytes,omitempty"`
	Error         string    `json:"error,omitempty"`

	Spans       []*Span  `json:"spans,omitempty"`
	Summary     *Summary `json:"summary,omitempty"`
	DroppedSpan int      `json:"dropped_spans,omitempty"`
	// Async 标记该链路是某个请求的异步续接段，需与父链路合并阅读。
	Async bool `json:"async,omitempty"`

	mu       sync.Mutex
	cfg      *Config
	store    *Store
	start    time.Time
	nextID   int64
	spans    []*Span
	dropped  int
	emitted  bool
	ttfb     time.Time
	curSpan  int64
	ended    bool
	panicVal atomic.Value
}

// Summary 是链路的耗时归因汇总，回答"时间到底花在哪"。
type Summary struct {
	SpanCount int `json:"span_count"`
	// SelfMS 是总耗时减去所有顶层 span 的耗时，代表未被显式埋点覆盖的部分
	//（业务计算、序列化、GC 等待等）。它偏大说明埋点还不够细。
	SelfMS float64 `json:"self_ms"`

	DBCount      int     `json:"db_count"`
	DBTotalMS    float64 `json:"db_total_ms"`
	DBMaxMS      float64 `json:"db_max_ms"`
	DBErrorCount int     `json:"db_error_count"`
	// DBByOp 按 SQL 操作类型汇总：query / create / update / delete / row / raw。
	DBByOp map[string]*OpStat `json:"db_by_op,omitempty"`
	// DBByTable 按表汇总，直接定位"哪张表拖慢了请求"。
	DBByTable map[string]*OpStat `json:"db_by_table,omitempty"`
	// SlowestDB 是本链路最慢的若干条 SQL。
	SlowestDB []*Span `json:"slowest_db,omitempty"`

	TxCount   int     `json:"tx_count"`
	TxTotalMS float64 `json:"tx_total_ms"`

	// ByKind 按 span 类别汇总耗时占比。
	ByKind map[string]*OpStat `json:"by_kind,omitempty"`
}

// OpStat 是一组同类操作的计数与耗时统计。
type OpStat struct {
	Count   int     `json:"count"`
	TotalMS float64 `json:"total_ms"`
	MaxMS   float64 `json:"max_ms"`
	Errors  int     `json:"errors,omitempty"`
}

func (o *OpStat) add(d float64, failed bool) {
	o.Count++
	o.TotalMS += d
	if d > o.MaxMS {
		o.MaxMS = d
	}
	if failed {
		o.Errors++
	}
}

func msSince(start, at time.Time) float64 {
	return float64(at.Sub(start).Microseconds()) / 1000.0
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "...[truncated]"
}

// ---- 上下文传播 ----

// IntoContext 把链路放进 ctx。键定义在 types 包，使 logger.CloneContext 能在
// 不 import 本包的前提下保留它（避免 logger ↔ reqtrace 循环依赖）。
func IntoContext(ctx context.Context, t *Trace) context.Context {
	if t == nil {
		return ctx
	}
	return context.WithValue(ctx, types.RequestTraceContextKey, t)
}

// FromContext 取出当前链路；未开启追踪时返回 nil，所有调用点都需 nil 安全。
func FromContext(ctx context.Context) *Trace {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(types.RequestTraceContextKey).(*Trace)
	return t
}

// StartSpan 在当前链路下开启一段耗时，返回携带该 span 的新 ctx 与 span 本身。
// 典型用法：
//
//	ctx, sp := reqtrace.StartSpan(ctx, reqtrace.KindPhase, "embedding")
//	defer sp.End()
//
// 追踪关闭或 ctx 无链路时返回 (ctx, nil)，span 的所有方法均 nil 安全。
func StartSpan(ctx context.Context, kind Kind, name string) (context.Context, *Span) {
	t := FromContext(ctx)
	if t == nil {
		return ctx, nil
	}
	sp := t.newSpan(kind, name, t.currentSpan(ctx))
	if sp == nil {
		return ctx, nil
	}
	return context.WithValue(ctx, spanContextKey{}, sp.ID), sp
}

// spanContextKey 记录"当前父 span"，使嵌套埋点形成树而不是平铺。
type spanContextKey struct{}

func (t *Trace) currentSpan(ctx context.Context) int64 {
	if v, ok := ctx.Value(spanContextKey{}).(int64); ok {
		return v
	}
	return 0
}

func (t *Trace) newSpan(kind Kind, name string, parentID int64) *Span {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.emitted {
		// 链路已输出（例如 SSE handler 已返回但生成仍在跑）。此时的 span
		// 归入异步续接链路，见 Fork；这里丢弃并计数，绝不静默改写已输出记录。
		t.dropped++
		t.DroppedSpan = t.dropped
		return nil
	}
	if len(t.spans) >= t.cfg.MaxSpansPerTrace {
		t.dropped++
		t.DroppedSpan = t.dropped
		return nil
	}
	t.nextID++
	now := time.Now()
	sp := &Span{
		ID:            t.nextID,
		ParentID:      parentID,
		Kind:          kind,
		Name:          truncate(name, t.cfg.MaxNameLen),
		StartOffsetMS: msSince(t.start, now),
		start:         now,
		trace:         t,
	}
	t.spans = append(t.spans, sp)
	return sp
}

// recordSpan 以**已知的起止时刻**补记一段耗时。GORM 回调、连接池包装这类
// 场景是先执行再回调，拿不到"开始时"的 ctx 钩子，只能事后补记，因此不能走
// newSpan（它把 start 设为当前时刻，会把耗时算成 0）。
func (t *Trace) recordSpan(
	kind Kind, name string, parentID int64,
	start, end time.Time, rows int64, errMsg string, attrs map[string]any,
) *Span {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.emitted || len(t.spans) >= t.cfg.MaxSpansPerTrace {
		t.dropped++
		t.DroppedSpan = t.dropped
		return nil
	}
	t.nextID++
	sp := &Span{
		ID:            t.nextID,
		ParentID:      parentID,
		Kind:          kind,
		Name:          truncate(name, t.cfg.MaxNameLen),
		StartOffsetMS: msSince(t.start, start),
		DurationMS:    msSince(start, end),
		Rows:          rows,
		Error:         truncate(errMsg, t.cfg.MaxErrorLen),
		Attrs:         attrs,
		start:         start,
		ended:         true,
		trace:         t,
	}
	t.spans = append(t.spans, sp)
	return sp
}

// Fork 派生一条异步续接链路，共享 trace 家族但独立计时与输出。
//
// 为什么需要它：SSE 问答的 handler 在 100ms 轮询后就返回了，真正的生成在
// 分离 goroutine 里继续跑几十秒。若沿用同一条链路，handler 返回时输出的记录
// 会缺掉生成阶段的全部耗时与 SQL。Fork 让生成阶段成为一条独立记录，用
// parent_trace_id 挂回原请求，两段都能完整读。
func Fork(ctx context.Context, name string) (context.Context, *Trace) {
	parent := FromContext(ctx)
	if parent == nil {
		return ctx, nil
	}
	child := newTrace(parent.cfg, parent.store, parent.Kind)
	child.TraceID = parent.TraceID + "-a" + time.Now().UTC().Format("150405.000")
	child.ParentTraceID = parent.TraceID
	child.RequestID = parent.RequestID
	child.Async = true
	child.Name = name
	child.Method = parent.Method
	child.Path = parent.Path
	child.Route = parent.Route
	child.TenantID = parent.TenantID
	child.UserID = parent.UserID
	return IntoContext(ctx, child), child
}

func newTrace(cfg *Config, store *Store, kind Kind) *Trace {
	now := time.Now()
	return &Trace{
		TraceID:   newID(),
		Kind:      kind,
		StartTime: now.UTC(),
		start:     now,
		cfg:       cfg,
		store:     store,
		spans:     make([]*Span, 0, 32),
	}
}

// Finish 结束链路并输出记录。幂等。
func (t *Trace) Finish() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.emitted {
		t.mu.Unlock()
		return
	}
	t.emitted = true
	t.ended = true
	now := time.Now()
	t.DurationMS = msSince(t.start, now)
	if !t.ttfb.IsZero() {
		t.TTFBMS = msSince(t.start, t.ttfb)
	}
	if v := t.panicVal.Load(); v != nil {
		if s, ok := v.(string); ok && s != "" {
			t.Error = s
		}
	}
	// 未闭合的 span 按当前时刻结算，避免 panic / 提前返回导致耗时丢失。
	for _, sp := range t.spans {
		if !sp.ended {
			sp.ended = true
			sp.DurationMS = msSince(sp.start, now)
			if sp.Error == "" {
				sp.Error = "span not closed (request finished early)"
			}
		}
	}
	t.DroppedSpan = t.dropped
	spans := make([]*Span, len(t.spans))
	copy(spans, t.spans)
	t.mu.Unlock()

	sort.SliceStable(spans, func(i, j int) bool {
		return spans[i].StartOffsetMS < spans[j].StartOffsetMS
	})
	t.Spans = spans
	t.Summary = buildSummary(t, spans)

	if t.store != nil {
		t.store.emit(t)
	}
}

func buildSummary(t *Trace, spans []*Span) *Summary {
	s := &Summary{
		SpanCount: len(spans),
		DBByOp:    map[string]*OpStat{},
		DBByTable: map[string]*OpStat{},
		ByKind:    map[string]*OpStat{},
	}
	var topTotal float64
	for _, sp := range spans {
		failed := sp.Error != ""
		kindStat := s.ByKind[string(sp.Kind)]
		if kindStat == nil {
			kindStat = &OpStat{}
			s.ByKind[string(sp.Kind)] = kindStat
		}
		kindStat.add(sp.DurationMS, failed)

		if sp.ParentID == 0 {
			topTotal += sp.DurationMS
		}
		switch sp.Kind {
		case KindDB:
			s.DBCount++
			s.DBTotalMS += sp.DurationMS
			if sp.DurationMS > s.DBMaxMS {
				s.DBMaxMS = sp.DurationMS
			}
			if failed {
				s.DBErrorCount++
			}
			op, _ := sp.Attrs["op"].(string)
			if op == "" {
				op = "unknown"
			}
			if s.DBByOp[op] == nil {
				s.DBByOp[op] = &OpStat{}
			}
			s.DBByOp[op].add(sp.DurationMS, failed)
			table, _ := sp.Attrs["table"].(string)
			if table == "" {
				table = "(unknown)"
			}
			if s.DBByTable[table] == nil {
				s.DBByTable[table] = &OpStat{}
			}
			s.DBByTable[table].add(sp.DurationMS, failed)
		case KindTx:
			s.TxCount++
			s.TxTotalMS += sp.DurationMS
		}
	}
	s.SelfMS = t.DurationMS - topTotal
	if s.SelfMS < 0 {
		s.SelfMS = 0
	}
	s.SlowestDB = topSlowDB(spans, 5)
	return s
}

func topSlowDB(spans []*Span, n int) []*Span {
	db := make([]*Span, 0, 8)
	for _, sp := range spans {
		if sp.Kind == KindDB || sp.Kind == KindTx {
			db = append(db, sp)
		}
	}
	sort.SliceStable(db, func(i, j int) bool { return db[i].DurationMS > db[j].DurationMS })
	if len(db) > n {
		db = db[:n]
	}
	return db
}

// sqlOpFromName 把 GORM 的操作名规整成稳定的小写标签。
func sqlOpFromName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
