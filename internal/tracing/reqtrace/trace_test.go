package reqtrace

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func testConfig() *Config {
	c := DefaultConfig()
	c.SinkPath = "" // 测试不落盘
	c.MemoryTraces = 20
	c.SlowSQLMS = 0
	c.SlowRequestMS = 0
	return c
}

func newTestTrace(t *testing.T) (*Trace, *Store) {
	t.Helper()
	cfg := testConfig()
	st := NewStore(cfg)
	return newTrace(cfg, st, KindHTTP), st
}

// TestTrace_SpanTiming 验证 span 的起止偏移与 summary 归因。
func TestTrace_SpanTiming(t *testing.T) {
	tr, _ := newTestTrace(t)
	ctx := IntoContext(context.Background(), tr)
	require.NotNil(t, FromContext(ctx))

	ctx, sp := StartSpan(ctx, KindPhase, "embedding")
	require.NotNil(t, sp)
	time.Sleep(12 * time.Millisecond)
	ctx, sp2 := StartSpan(ctx, KindDB, "query chunks")
	require.NotNil(t, sp2)
	time.Sleep(8 * time.Millisecond)
	sp2.End()
	sp.End()

	tr.Finish()
	require.Len(t, tr.Spans, 2)
	assert.GreaterOrEqual(t, tr.Spans[0].DurationMS, 15.0, "外层 span 应覆盖内层")
	assert.GreaterOrEqual(t, tr.Spans[1].DurationMS, 6.0)
	assert.Equal(t, int64(0), tr.Spans[0].ParentID)
	assert.Equal(t, tr.Spans[0].ID, tr.Spans[1].ParentID, "内层 span 的父应为外层")
	assert.Equal(t, 1, tr.Summary.DBCount)
	assert.InDelta(t, tr.Spans[1].DurationMS, tr.Summary.DBTotalMS, 0.001)
	// SelfMS = 总耗时 - 顶层 span 耗时，不能为负
	assert.GreaterOrEqual(t, tr.Summary.SelfMS, 0.0)
}

// TestTrace_DoubleEndIsIdempotent 保证 defer End 与显式 End 混用不会重复计时。
func TestTrace_DoubleEndIsIdempotent(t *testing.T) {
	tr, _ := newTestTrace(t)
	ctx := IntoContext(context.Background(), tr)
	_, sp := StartSpan(ctx, KindPhase, "double")
	time.Sleep(5 * time.Millisecond)
	sp.End()
	first := sp.DurationMS
	time.Sleep(5 * time.Millisecond)
	sp.End()
	assert.Equal(t, first, sp.DurationMS, "重复 End 不应改写耗时")
}

// TestTrace_NilSafety 验证追踪关闭时所有调用点无需判空。
func TestTrace_NilSafety(t *testing.T) {
	ctx, sp := StartSpan(context.Background(), KindPhase, "no-trace")
	assert.Nil(t, sp)
	assert.NotNil(t, ctx)
	sp.End() // nil 安全
	sp.EndWithError(errors.New("x"))
	sp.SetAttr("k", "v")
	var nilTrace *Trace
	nilTrace.Finish() // nil 安全
	assert.Nil(t, FromContext(context.Background()))
}

// TestTrace_UnclosedSpanSettled 验证提前返回/panic 时未闭合 span 仍被结算。
func TestTrace_UnclosedSpanSettled(t *testing.T) {
	tr, _ := newTestTrace(t)
	ctx := IntoContext(context.Background(), tr)
	_, sp := StartSpan(ctx, KindPhase, "leaked")
	require.NotNil(t, sp)
	time.Sleep(4 * time.Millisecond)
	tr.Finish() // 刻意不调用 sp.End
	require.Len(t, tr.Spans, 1)
	assert.Greater(t, tr.Spans[0].DurationMS, 0.0)
	assert.Contains(t, tr.Spans[0].Error, "span not closed")
}

// TestTrace_AfterFinishDropped 验证链路输出后的 span 被丢弃并计数，
// 不会静默改写已输出记录（SSE handler 先返回、生成后继续的场景）。
func TestTrace_AfterFinishDropped(t *testing.T) {
	tr, _ := newTestTrace(t)
	ctx := IntoContext(context.Background(), tr)
	tr.Finish()
	_, sp := StartSpan(ctx, KindPhase, "late")
	assert.Nil(t, sp)
	assert.Equal(t, 1, tr.DroppedSpan)
}

// TestTrace_Fork 验证异步续接链路挂回父链路且独立计时。
func TestTrace_Fork(t *testing.T) {
	parent, st := newTestTrace(t)
	parent.RequestID = "req-1"
	parent.Route = "/api/v1/sessions/:id/continue"
	ctx := IntoContext(context.Background(), parent)

	childCtx, child := Fork(ctx, "sse_generate")
	require.NotNil(t, child)
	assert.Equal(t, parent.TraceID, child.ParentTraceID)
	assert.True(t, child.Async)
	assert.Equal(t, "req-1", child.RequestID)
	assert.Equal(t, parent.Route, child.Route)

	// 子链路里开 span 不应污染父链路
	_, sp := StartSpan(childCtx, KindDB, "insert message")
	require.NotNil(t, sp)
	sp.End()

	parent.Finish()
	child.Finish()
	assert.Empty(t, parent.Spans, "父链路不应收到子链路的 span")
	require.Len(t, child.Spans, 1)
	assert.Equal(t, 2, len(st.Recent(TraceFilter{Limit: 10})))
}

// TestSQLFingerprint 验证不同参数的同一条 SQL 归并到同一指纹。
func TestSQLFingerprint(t *testing.T) {
	a := SQLFingerprint("SELECT * FROM chunks WHERE knowledge_id IN (?, ?, ?) AND deleted_at IS NULL")
	b := SQLFingerprint("SELECT  *  FROM chunks\n WHERE knowledge_id IN (?,?) AND deleted_at IS NULL")
	assert.Equal(t, a, b, "空白与 IN 列表长度不应影响指纹")
	assert.Equal(t,
		"SELECT * FROM chunks WHERE knowledge_id IN (?) AND deleted_at IS NULL", a)

	c := SQLFingerprint("UPDATE knowledges SET parse_status = 'failed' WHERE id = 'abc-123'")
	d := SQLFingerprint("UPDATE knowledges SET parse_status = 'done' WHERE id = 'def-456'")
	assert.Equal(t, c, d, "字面量应被归一化")
}

// TestResolveTable 验证从 SQL 取真实表名，避免别名污染表级统计。
func TestResolveTable(t *testing.T) {
	cases := []struct{ sql, fallback, want string }{
		{`SELECT COUNT(*) FROM sessions AS s LEFT JOIN im_channel_sessions ics ON ics.session_id = s.id`, "s", "sessions"},
		{`UPDATE "knowledges" SET parse_status = $1 WHERE id = $2`, "", "knowledges"},
		{`INSERT INTO "audit_logs" ("id") VALUES ($1)`, "", "audit_logs"},
		{`SELECT * FROM "knowledge_bases" WHERE id = $1`, "kb", "knowledge_bases"},
		{"", "fallback_table", "fallback_table"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, resolveTable(c.sql, c.fallback), "sql=%q", c.sql)
	}
}

// TestGormPlugin_RecordsSQL 用真实 SQLite 验证插件把每条 SQL 记成 span，
// 且只记录占位符 SQL、不泄漏绑定参数。
func TestGormPlugin_RecordsSQL(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_items (id INTEGER PRIMARY KEY, name TEXT)`).Error)

	cfg := testConfig()
	st := NewStore(cfg)
	require.NoError(t, db.Use(NewGormPlugin(cfg, st)))

	tr := newTrace(cfg, st, KindHTTP)
	ctx := IntoContext(context.Background(), tr)

	require.NoError(t, db.WithContext(ctx).Exec(
		`INSERT INTO t_items (id, name) VALUES (?, ?)`, 1, "secret-value").Error)

	var rows []struct {
		ID   int
		Name string
	}
	require.NoError(t, db.WithContext(ctx).Raw(`SELECT id, name FROM t_items WHERE id = ?`, 1).Scan(&rows).Error)
	require.Len(t, rows, 1)

	tr.Finish()
	require.Len(t, tr.Spans, 2)
	assert.Equal(t, KindDB, tr.Spans[0].Kind)
	// 1 条 INSERT + 1 条 SELECT
	assert.Equal(t, 2, tr.Summary.DBCount)
	assert.GreaterOrEqual(t, tr.Summary.DBTotalMS, 0.0)

	for _, sp := range tr.Spans {
		sqlText, _ := sp.Attrs["sql"].(string)
		assert.NotContains(t, sqlText, "secret-value",
			"绑定参数绝不能进链路记录，SQL 必须是占位符形式")
		assert.NotEmpty(t, sp.Attrs["fingerprint"])
	}
}

// TestStore_Aggregates 验证接口与 SQL 排行聚合。
func TestStore_Aggregates(t *testing.T) {
	cfg := testConfig()
	st := NewStore(cfg)

	for i := 0; i < 3; i++ {
		tr := newTrace(cfg, st, KindHTTP)
		tr.Method = "POST"
		tr.Route = "/api/v1/knowledge"
		tr.Status = 200
		tr.start = time.Now().Add(-time.Duration(10*(i+1)) * time.Millisecond)
		tr.recordSpan(KindDB, "query chunks", 0,
			time.Now().Add(-5*time.Millisecond), time.Now(), 3, "",
			map[string]any{"op": "query", "table": "chunks", "fingerprint": "SELECT * FROM chunks"})
		tr.Finish()
	}

	eps := st.Endpoints(10)
	require.Len(t, eps, 1)
	assert.Equal(t, 3, eps[0].Count)
	assert.Equal(t, "POST /api/v1/knowledge", eps[0].Method+" "+eps[0].Route)

	sqls := st.SQLStats(10, "count")
	require.Len(t, sqls, 1)
	assert.Equal(t, 3, sqls[0].Count)
	assert.Equal(t, int64(9), sqls[0].TotalRows)

	tables := st.Tables(10)
	require.Len(t, tables, 1)
	assert.Equal(t, "chunks", tables[0].Table)
	assert.Equal(t, 3, tables[0].Count)
}

// TestStore_RecentFilters 验证查询过滤条件。
func TestStore_RecentFilters(t *testing.T) {
	cfg := testConfig()
	st := NewStore(cfg)

	mk := func(path string, status int, dur time.Duration) {
		tr := newTrace(cfg, st, KindHTTP)
		tr.Method = "GET"
		tr.Path = path
		tr.Route = path
		tr.Status = status
		tr.start = tr.start.Add(-dur)
		tr.Finish()
	}
	mk("/api/v1/fast", 200, 5*time.Millisecond)
	mk("/api/v1/slow", 200, 300*time.Millisecond)
	mk("/api/v1/broken", 500, 10*time.Millisecond)

	assert.Len(t, st.Recent(TraceFilter{Limit: 10}), 3)
	assert.Len(t, st.Recent(TraceFilter{Limit: 10, OnlyErrors: true}), 1)
	assert.Len(t, st.Recent(TraceFilter{Limit: 10, MinMS: 100}), 1)
	assert.Len(t, st.Recent(TraceFilter{Limit: 10, PathPrefix: "/api/v1/s"}), 1)
}

// TestConfig_FromEnv 验证开关与跳过清单可被环境变量覆盖。
func TestConfig_FromEnv(t *testing.T) {
	t.Setenv("ZILAN_TRACE_ENABLED", "false")
	t.Setenv("ZILAN_TRACE_SLOW_SQL_MS", "350")
	t.Setenv("ZILAN_TRACE_SKIP_PATHS", "/health, /assets/")
	t.Setenv("ZILAN_TRACE_MEMORY_TRACES", "7")

	cfg := ConfigFromEnv()
	assert.False(t, cfg.Enabled)
	assert.Equal(t, 350.0, cfg.SlowSQLMS)
	assert.Equal(t, []string{"/health", "/assets/"}, cfg.SkipPaths)
	assert.Equal(t, 7, cfg.MemoryTraces)
	assert.True(t, cfg.ShouldSkip("/assets/app.js"))
	assert.False(t, cfg.ShouldSkip("/api/v1/sessions"))
}

// TestStore_SkipSinkWhenDisabled 验证落盘目录为空时不报错、仅内存可用。
func TestStore_SkipSinkWhenDisabled(t *testing.T) {
	cfg := testConfig()
	st := NewStore(cfg)
	tr := newTrace(cfg, st, KindHTTP)
	tr.Route = "/x"
	tr.Finish()
	assert.Equal(t, "", st.FilePath())
	assert.Empty(t, st.AbsSinkDir())
	assert.Len(t, st.Recent(TraceFilter{Limit: 10}), 1)
}

// TestTxTrace_CapturesExplicitTransaction 是本轮的关键回归：仓储层普遍使用
// 显式的 db.Transaction(...)，它**不经过** GORM 的 gorm:begin_transaction
// 回调。只有把连接池包一层才能采到 BEGIN / COMMIT 耗时。
func TestTxTrace_CapturesExplicitTransaction(t *testing.T) {
	cfg := testConfig()
	st := NewStore(cfg)

	db, err := gorm.Open(WrapDialector(sqlite.Open(":memory:"), cfg, st), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_tx (id INTEGER PRIMARY KEY)`).Error)

	tr := newTrace(cfg, st, KindHTTP)
	ctx := IntoContext(context.Background(), tr)

	require.NoError(t, db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`INSERT INTO t_tx (id) VALUES (1)`).Error
	}))

	tr.Finish()

	var names []string
	for _, sp := range tr.Spans {
		if sp.Kind == KindTx {
			names = append(names, sp.Name)
		}
	}
	assert.Contains(t, names, "TX BEGIN", "显式 Transaction() 的 BEGIN 必须被记录")
	assert.Contains(t, names, "TX COMMIT", "显式 Transaction() 的 COMMIT 必须被记录")
	assert.GreaterOrEqual(t, tr.Summary.TxCount, 2)
}

// TestTxTrace_Rollback 验证回滚同样被记录且带错误标记。
func TestTxTrace_Rollback(t *testing.T) {
	cfg := testConfig()
	st := NewStore(cfg)

	db, err := gorm.Open(WrapDialector(sqlite.Open(":memory:"), cfg, st), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE TABLE t_tx2 (id INTEGER PRIMARY KEY)`).Error)

	tr := newTrace(cfg, st, KindHTTP)
	ctx := IntoContext(context.Background(), tr)

	boom := errors.New("boom")
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec(`INSERT INTO t_tx2 (id) VALUES (1)`).Error; e != nil {
			return e
		}
		return boom
	})
	require.Error(t, err)
	tr.Finish()

	var rollback *Span
	for _, sp := range tr.Spans {
		if sp.Kind == KindTx && sp.Name == "TX ROLLBACK" {
			rollback = sp
		}
	}
	require.NotNil(t, rollback, "回滚必须被记录")
}

// TestWrapDialector_Disabled 验证关闭追踪时原样返回，零开销。
func TestWrapDialector_Disabled(t *testing.T) {
	off := DefaultConfig()
	off.Enabled = false
	dial := sqlite.Open(":memory:")
	assert.Equal(t, dial, WrapDialector(dial, off, NewStore(off)))
	assert.Nil(t, WrapDialector(nil, off, nil))
}

// TestTraceContextSurvivesCloneContext 是本改动最关键的一条回归：
// handler 普遍用 logger.CloneContext 重建 ctx 再传给 service/repository，
// 若该函数不保留 RequestTraceContextKey，请求链路上的 SQL 将全部丢失归属。
func TestTraceContextSurvivesCloneContext(t *testing.T) {
	tr, _ := newTestTrace(t)
	ctx := IntoContext(context.Background(), tr)
	cloned := logger.CloneContext(ctx)
	assert.Equal(t, tr, FromContext(cloned),
		"CloneContext 必须保留请求链路，否则 service 层的 SQL 会脱离请求")
}

// TestAsynqMiddleware_OpensTrace 验证后台任务会开一条独立链路。
func TestAsynqMiddleware_OpensTrace(t *testing.T) {
	cfg := testConfig()
	st := Init(cfg)
	defer Init(DefaultConfig())
	st.Reset()

	var seen *Trace
	h := AsynqMiddleware()(handlerFunc(func(ctx context.Context, _ *asynq.Task) error {
		seen = FromContext(ctx)
		_, sp := StartSpan(ctx, KindDB, "insert chunk")
		require.NotNil(t, sp)
		sp.End()
		return errors.New("boom")
	}))
	task := asynq.NewTask("document:process", []byte(`{"id":"k1"}`))
	err := h.ProcessTask(context.Background(), task)
	require.Error(t, err)
	require.NotNil(t, seen, "后台任务必须能拿到链路")

	got := st.Get(seen.TraceID)
	require.NotNil(t, got)
	assert.Equal(t, KindTask, got.Kind)
	assert.Contains(t, got.Name, "document:process")
	assert.Equal(t, "boom", got.Error)
	assert.Equal(t, 1, got.Summary.DBCount)
}

// handlerFunc 适配 asynq.HandlerFunc，省去 import asynq 的类型别名。
type handlerFunc func(context.Context, *asynq.Task) error

func (f handlerFunc) ProcessTask(ctx context.Context, t *asynq.Task) error {
	return f(ctx, t)
}
