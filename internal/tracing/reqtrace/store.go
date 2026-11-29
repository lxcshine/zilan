package reqtrace

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store 负责链路记录的落地与查询：
//   - JSONL 文件：每行一条完整链路，可直接喂给 jq / DuckDB 做离线分析；
//   - 内存环形缓冲：保留最近 N 条，供调试 API 即时查看；
//   - 聚合统计：按接口、按 SQL 指纹累计耗时，回答"哪个接口/哪条 SQL 最慢"。
type Store struct {
	cfg *Config

	mu     sync.Mutex
	recent []*Trace
	// endpoints 按 "METHOD route" 聚合。
	endpoints map[string]*EndpointStat
	// sqlStats 按 SQL 指纹聚合。
	sqlStats map[string]*SQLStat
	// dbTables 按表聚合。
	dbTables map[string]*OpStat

	fileMu   sync.Mutex
	file     *os.File
	fileDay  string
	filePath string

	closed bool
}

// EndpointStat 是一个接口的耗时画像。
type EndpointStat struct {
	Method      string  `json:"method"`
	Route       string  `json:"route"`
	Count       int     `json:"count"`
	ErrorCount  int     `json:"error_count"`
	TotalMS     float64 `json:"total_ms"`
	AvgMS       float64 `json:"avg_ms"`
	MaxMS       float64 `json:"max_ms"`
	P50MS       float64 `json:"p50_ms"`
	P95MS       float64 `json:"p95_ms"`
	P99MS       float64 `json:"p99_ms"`
	DBTotalMS   float64 `json:"db_total_ms"`
	DBCount     int     `json:"db_count"`
	LastTraceID string  `json:"last_trace_id"`

	samples []float64
}

// SQLStat 是一条 SQL 指纹的耗时画像。指纹是去掉字面量后的 SQL 文本，
// 因此同一语句的不同参数会归并到一行。
type SQLStat struct {
	Fingerprint string  `json:"fingerprint"`
	Op          string  `json:"op"`
	Table       string  `json:"table"`
	Count       int     `json:"count"`
	ErrorCount  int     `json:"error_count"`
	TotalMS     float64 `json:"total_ms"`
	AvgMS       float64 `json:"avg_ms"`
	MaxMS       float64 `json:"max_ms"`
	TotalRows   int64   `json:"total_rows"`
	LastTraceID string  `json:"last_trace_id"`
	SampleSQL   string  `json:"sample_sql,omitempty"`
}

// NewStore 构造 Store 并按需打开输出文件。
func NewStore(cfg *Config) *Store {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	s := &Store{
		cfg:       cfg,
		recent:    make([]*Trace, 0, cfg.MemoryTraces+1),
		endpoints: map[string]*EndpointStat{},
		sqlStats:  map[string]*SQLStat{},
		dbTables:  map[string]*OpStat{},
	}
	if cfg.SinkPath != "" {
		if err := os.MkdirAll(cfg.SinkPath, 0o755); err != nil {
			// 落盘失败不阻断业务：内存缓冲与聚合仍然可用。
			fmt.Fprintf(os.Stderr, "[reqtrace] cannot create sink dir %s: %v\n", cfg.SinkPath, err)
		}
	}
	return s
}

// emit 输出一条已完成的链路。由 Trace.Finish 调用。
func (s *Store) emit(t *Trace) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.cfg.MemoryTraces > 0 {
		s.recent = append(s.recent, t)
		if len(s.recent) > s.cfg.MemoryTraces {
			s.recent = s.recent[len(s.recent)-s.cfg.MemoryTraces:]
		}
	}
	s.aggregate(t)
	s.mu.Unlock()

	s.writeFile(t)
}

func (s *Store) aggregate(t *Trace) {
	if t.Kind == KindHTTP && t.Route != "" {
		key := t.Method + " " + t.Route
		st := s.endpoints[key]
		if st == nil {
			st = &EndpointStat{Method: t.Method, Route: t.Route}
			s.endpoints[key] = st
		}
		st.Count++
		st.TotalMS += t.DurationMS
		if t.DurationMS > st.MaxMS {
			st.MaxMS = t.DurationMS
		}
		if t.Status >= 400 || t.Error != "" {
			st.ErrorCount++
		}
		st.LastTraceID = t.TraceID
		st.samples = append(st.samples, t.DurationMS)
		// 样本上限：分位数用最近 2000 个样本估计，避免长跑内存膨胀。
		if len(st.samples) > 2000 {
			st.samples = st.samples[len(st.samples)-2000:]
		}
		st.AvgMS = st.TotalMS / float64(st.Count)
		st.P50MS, st.P95MS, st.P99MS = percentiles(st.samples)
		if t.Summary != nil {
			st.DBTotalMS += t.Summary.DBTotalMS
			st.DBCount += t.Summary.DBCount
		}
	}

	for _, sp := range t.Spans {
		if sp.Kind == KindDB {
			fp, _ := sp.Attrs["fingerprint"].(string)
			if fp == "" {
				fp = sp.Name
			}
			st := s.sqlStats[fp]
			if st == nil {
				st = &SQLStat{Fingerprint: fp}
				s.sqlStats[fp] = st
			}
			st.Count++
			st.TotalMS += sp.DurationMS
			st.TotalRows += sp.Rows
			if sp.DurationMS > st.MaxMS {
				st.MaxMS = sp.DurationMS
			}
			if sp.Error != "" {
				st.ErrorCount++
			}
			st.AvgMS = st.TotalMS / float64(st.Count)
			st.LastTraceID = t.TraceID
			if op, ok := sp.Attrs["op"].(string); ok {
				st.Op = op
			}
			if tb, ok := sp.Attrs["table"].(string); ok {
				st.Table = tb
				tbl := s.dbTables[tb]
				if tbl == nil {
					tbl = &OpStat{}
					s.dbTables[tb] = tbl
				}
				tbl.add(sp.DurationMS, sp.Error != "")
			}
			if sqlText, ok := sp.Attrs["sql"].(string); ok && st.SampleSQL == "" {
				st.SampleSQL = sqlText
			}
		}
	}
}

func percentiles(samples []float64) (p50, p95, p99 float64) {
	if len(samples) == 0 {
		return 0, 0, 0
	}
	cp := make([]float64, len(samples))
	copy(cp, samples)
	sort.Float64s(cp)
	pick := func(q float64) float64 {
		idx := int(q * float64(len(cp)-1))
		return cp[idx]
	}
	return pick(0.50), pick(0.95), pick(0.99)
}

func (s *Store) writeFile(t *Trace) {
	if s.cfg.SinkPath == "" {
		return
	}
	data, err := json.Marshal(t)
	if err != nil {
		return
	}
	day := time.Now().Format("20060102")
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if s.closed {
		return
	}
	if s.file == nil || s.fileDay != day {
		if s.file != nil {
			_ = s.file.Close()
		}
		path := sinkFile(s.cfg.SinkPath, time.Now())
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[reqtrace] open sink %s: %v\n", path, err)
			s.file = nil
			return
		}
		s.file, s.fileDay, s.filePath = f, day, path
	}
	w := bufio.NewWriterSize(s.file, 32*1024)
	_, _ = w.Write(data)
	_ = w.WriteByte('\n')
	_ = w.Flush()
}

// FilePath 返回当前正在写入的 JSONL 文件路径。
func (s *Store) FilePath() string {
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	return s.filePath
}

// Close 关闭输出文件。
func (s *Store) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.fileMu.Lock()
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	s.fileMu.Unlock()
}

// ---- 查询接口（供调试 API 使用）----

// TraceFilter 是链路查询条件。
type TraceFilter struct {
	Limit      int
	MinMS      float64
	OnlyErrors bool
	PathPrefix string
	Method     string
	RequestID  string
	TraceID    string
}

// Recent 返回最近的链路（倒序，最新在前）。返回的是快照摘要，不含 span 明细。
func (s *Store) Recent(f TraceFilter) []*Trace {
	s.mu.Lock()
	defer s.mu.Unlock()
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	out := make([]*Trace, 0, limit)
	for i := len(s.recent) - 1; i >= 0 && len(out) < limit; i-- {
		t := s.recent[i]
		if f.MinMS > 0 && t.DurationMS < f.MinMS {
			continue
		}
		if f.OnlyErrors && t.Status < 400 && t.Error == "" {
			continue
		}
		if f.PathPrefix != "" && !strings.HasPrefix(t.Path, f.PathPrefix) {
			continue
		}
		if f.Method != "" && !strings.EqualFold(t.Method, f.Method) {
			continue
		}
		if f.RequestID != "" && t.RequestID != f.RequestID {
			continue
		}
		if f.TraceID != "" && t.TraceID != f.TraceID {
			continue
		}
		out = append(out, t.shallow())
	}
	return out
}

// Get 按 trace_id 取完整链路（含全部 span）。
func (s *Store) Get(traceID string) *Trace {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.recent) - 1; i >= 0; i-- {
		if s.recent[i].TraceID == traceID {
			return s.recent[i]
		}
	}
	return nil
}

// shallow 复制一份不含 span 明细的链路，避免查询接口把大对象序列化出去。
// 逐字段构造而不是整体解引用——Trace 内含 sync.Mutex，直接拷贝会触发 vet
// 的 copylocks 告警，也会把锁状态带到副本里。
func (t *Trace) shallow() *Trace {
	return &Trace{
		TraceID:       t.TraceID,
		RequestID:     t.RequestID,
		ParentTraceID: t.ParentTraceID,
		Kind:          t.Kind,
		Name:          t.Name,
		Method:        t.Method,
		Path:          t.Path,
		Route:         t.Route,
		ClientIP:      t.ClientIP,
		TenantID:      t.TenantID,
		UserID:        t.UserID,
		StartTime:     t.StartTime,
		DurationMS:    t.DurationMS,
		Status:        t.Status,
		TTFBMS:        t.TTFBMS,
		ResponseBytes: t.ResponseBytes,
		Error:         t.Error,
		Summary:       t.Summary,
		DroppedSpan:   t.DroppedSpan,
		Async:         t.Async,
	}
}

// Endpoints 返回接口耗时排行（按总耗时降序）。
func (s *Store) Endpoints(limit int) []*EndpointStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*EndpointStat, 0, len(s.endpoints))
	for _, v := range s.endpoints {
		cp := *v
		cp.samples = nil
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TotalMS > out[j].TotalMS })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// SQLStats 返回 SQL 耗时排行。sort 可选 total / max / avg / count / errors。
func (s *Store) SQLStats(limit int, sortBy string) []*SQLStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*SQLStat, 0, len(s.sqlStats))
	for _, v := range s.sqlStats {
		cp := *v
		out = append(out, &cp)
	}
	less := func(a, b *SQLStat) bool { return a.TotalMS > b.TotalMS }
	switch sortBy {
	case "max":
		less = func(a, b *SQLStat) bool { return a.MaxMS > b.MaxMS }
	case "avg":
		less = func(a, b *SQLStat) bool { return a.AvgMS > b.AvgMS }
	case "count":
		less = func(a, b *SQLStat) bool { return a.Count > b.Count }
	case "errors":
		less = func(a, b *SQLStat) bool { return a.ErrorCount > b.ErrorCount }
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Tables 返回按表聚合的数据库耗时排行。
func (s *Store) Tables(limit int) []TableStat {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TableStat, 0, len(s.dbTables))
	for name, v := range s.dbTables {
		out = append(out, TableStat{Table: name, OpStat: *v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TotalMS > out[j].TotalMS })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// TableStat 是一张表的数据库耗时汇总。
type TableStat struct {
	Table string `json:"table"`
	OpStat
}

// Reset 清空内存缓冲与聚合（不影响已落盘文件）。
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recent = s.recent[:0]
	s.endpoints = map[string]*EndpointStat{}
	s.sqlStats = map[string]*SQLStat{}
	s.dbTables = map[string]*OpStat{}
}

// SinkDir 返回配置的落盘目录。
func (s *Store) SinkDir() string { return s.cfg.SinkPath }

// AbsSinkDir 返回落盘目录的绝对路径，便于在报告里给出可点击位置。
func (s *Store) AbsSinkDir() string {
	if s.cfg.SinkPath == "" {
		return ""
	}
	abs, err := filepath.Abs(s.cfg.SinkPath)
	if err != nil {
		return s.cfg.SinkPath
	}
	return abs
}
