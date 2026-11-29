package reqtrace

import (
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// traceResponseWriter 在原始 writer 外面套一层，用于测量首字节时间（TTFB）
// 与响应字节数。TTFB 对 SSE 问答尤其关键：handler 很快返回，但用户真正等到
// 第一个 token 的时间由生成阶段决定，两者必须分开看。
type traceResponseWriter struct {
	gin.ResponseWriter
	trace *Trace
}

func (w *traceResponseWriter) markFirstByte() {
	t := w.trace
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.ttfb.IsZero() {
		t.ttfb = time.Now()
	}
	t.mu.Unlock()
}

func (w *traceResponseWriter) Write(b []byte) (int, error) {
	w.markFirstByte()
	return w.ResponseWriter.Write(b)
}

func (w *traceResponseWriter) WriteString(s string) (int, error) {
	w.markFirstByte()
	return w.ResponseWriter.WriteString(s)
}

func (w *traceResponseWriter) WriteHeader(code int) {
	w.markFirstByte()
	w.ResponseWriter.WriteHeader(code)
}

func (w *traceResponseWriter) Flush() {
	w.markFirstByte()
	w.ResponseWriter.Flush()
}

// Middleware 返回 Gin 中间件，为每个请求建立一条完整链路。
//
// 注册位置：必须紧跟在 RequestID 之后（需要 request_id），且在 Auth 之前
// （这样才能把鉴权耗时也计进来）。
func Middleware() gin.HandlerFunc {
	return middlewareWith(GlobalStore, GlobalConfig)
}

func middlewareWith(storeFn func() *Store, cfgFn func() *Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := cfgFn()
		if cfg == nil || !cfg.Enabled || cfg.ShouldSkip(c.Request.URL.Path) {
			c.Next()
			return
		}
		store := storeFn()
		if store == nil {
			c.Next()
			return
		}

		t := newTrace(cfg, store, KindHTTP)
		t.Method = c.Request.Method
		t.Path = c.Request.URL.Path
		t.ClientIP = c.ClientIP()
		if rid, ok := c.Get(types.RequestIDContextKey.String()); ok {
			if s, ok := rid.(string); ok {
				t.RequestID = s
			}
		}
		if t.RequestID == "" {
			if rid, ok := types.RequestIDFromContext(c.Request.Context()); ok {
				t.RequestID = rid
			}
		}

		ctx := IntoContext(c.Request.Context(), t)
		c.Request = c.Request.WithContext(ctx)
		c.Set(types.RequestTraceContextKey.String(), t)
		c.Writer = &traceResponseWriter{ResponseWriter: c.Writer, trace: t}

		// 采样：命中采样率的请求全量记录；未命中的仍然建链路（这样慢请求与
		// 错误请求可以被"补记"），只是 Finish 时按 shouldEmit 决定是否输出。
		sampled := cfg.SampleRate >= 1 || hashSample(t.TraceID) < cfg.SampleRate

		c.Next()

		t.mu.Lock()
		t.Status = c.Writer.Status()
		t.ResponseBytes = c.Writer.Size()
		if t.ResponseBytes < 0 {
			// Gin 在 handler 未写响应体时返回 -1；记录成 0 更直观。
			t.ResponseBytes = 0
		}
		t.Route = c.FullPath()
		if t.Route == "" {
			t.Route = t.Path
		}
		// 鉴权等下游中间件会把 tenant/user 写进请求 ctx，因此这里读
		// c.Request.Context() 而不是进入时的快照。
		postCtx := c.Request.Context()
		if tid, ok := types.TenantIDFromContext(postCtx); ok {
			t.TenantID = tid
		}
		if uid, ok := types.UserIDFromContext(postCtx); ok {
			t.UserID = uid
		}
		if len(c.Errors) > 0 {
			t.Error = truncate(c.Errors.String(), cfg.MaxErrorLen)
		}
		t.mu.Unlock()

		slow := cfg.SlowRequestMS > 0 && msSince(t.start, time.Now()) >= cfg.SlowRequestMS
		failed := t.Status >= http.StatusBadRequest || t.Error != ""
		if !sampled && !slow && !failed {
			// 未采样且既慢又不报错：直接丢弃，不占用内存与磁盘。
			t.mu.Lock()
			t.emitted = true
			t.spans = nil
			t.mu.Unlock()
			return
		}

		t.Finish()

		if slow || failed {
			logSlowRequest(c, t, slow, failed)
		}
		if cfg.LogToStdout {
			logSummary(c, t)
		}
	}
}

// hashSample 用 trace id 做确定性采样，避免 math/rand 的全局锁。
func hashSample(id string) float64 {
	var h uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		h ^= uint32(id[i])
		h *= 16777619
	}
	return float64(h%10000) / 10000.0
}

func logSlowRequest(c *gin.Context, t *Trace, slow, failed bool) {
	fields := map[string]any{
		"trace_id":    t.TraceID,
		"request_id":  t.RequestID,
		"method":      t.Method,
		"route":       t.Route,
		"status":      t.Status,
		"duration_ms": round2(t.DurationMS),
		"ttfb_ms":     round2(t.TTFBMS),
	}
	if t.Summary != nil {
		fields["db_count"] = t.Summary.DBCount
		fields["db_total_ms"] = round2(t.Summary.DBTotalMS)
		fields["db_max_ms"] = round2(t.Summary.DBMaxMS)
		fields["self_ms"] = round2(t.Summary.SelfMS)
		if len(t.Summary.SlowestDB) > 0 {
			top := t.Summary.SlowestDB[0]
			fields["slowest_sql_ms"] = round2(top.DurationMS)
			fields["slowest_sql"] = top.Name
		}
	}
	if t.Error != "" {
		fields["error"] = t.Error
	}
	entry := logger.GetLogger(c.Request.Context()).WithFields(fields)
	switch {
	case failed:
		entry.Warn("[reqtrace] request failed")
	case slow:
		entry.Warn("[reqtrace] slow request")
	}
}

func logSummary(c *gin.Context, t *Trace) {
	logger.GetLogger(c.Request.Context()).WithFields(map[string]any{
		"trace_id":    t.TraceID,
		"route":       t.Route,
		"status":      t.Status,
		"duration_ms": round2(t.DurationMS),
	}).Info("[reqtrace] request trace")
}

func round2(f float64) float64 {
	return float64(int64(f*100+0.5)) / 100
}

// MarkChainReady 记录"全局中间件链走完"的时刻，用于把中间件开销与业务
// handler 开销分开。注册在全局中间件的最后一条之后、路由分组之前。
//
// 为什么不用"包住 Auth 中间件"的写法：Gin 的 Auth 在多个分支里显式调用
// c.Next()，包在它外面的计时会把下游 handler 一起算进去，得到的"鉴权耗时"
// 是假的。这里改为在链条末端打一个时间点，语义准确且零侵入。
func MarkChainReady() gin.HandlerFunc {
	return func(c *gin.Context) {
		if t := FromContext(c.Request.Context()); t != nil {
			t.mu.Lock()
			start := t.start
			t.mu.Unlock()
			t.recordSpan(KindMiddleware, "middleware_chain", 0, start, time.Now(), 0, "", nil)
		}
		c.Next()
	}
}

// PathIsSSE 判断响应是否为流式，用于报告里区分 TTFB 与总时长的语义。
func PathIsSSE(contentType string) bool {
	return strings.Contains(contentType, "text/event-stream")
}
