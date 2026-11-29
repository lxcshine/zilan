package reqtrace

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
)

// 事务信封追踪（BEGIN / COMMIT / ROLLBACK 耗时）。
//
// 为什么必须包连接池，而不是挂 GORM 回调：
//   - GORM 只在 create/update/delete 的**默认事务**上触发
//     gorm:begin_transaction 回调；
//   - 仓储层普遍使用显式的 db.Transaction(func(tx *gorm.DB) error {...})
//     （chunk 批量落库、租户创建、任务队列都如此），这条路径直接调用
//     ConnPool.BeginTx，**不经过任何 GORM 回调**。
//
// 因此只能在 Dialector.Initialize 之后、GORM 拿到连接池的那一刻包一层。
// 这样无论默认事务还是显式 Transaction() 都会经过 tracedPool.BeginTx。
//
// 与读写分离的兼容性：包装发生在 Dialector 层，dbresolver 在
// convertToConnPool 里通过 gorm.Open(dialector) 拿到的是**已包装**的池，
// 之后它按语句切换 ConnPool 时切换到的也是包装层，事务计时不会丢。
// 另外 dbresolver 用 `_, ok := connPool.(gorm.TxCommitter)` 判断是否在事务中，
// tracedTx 实现了该接口，因此事务内不会被误切到只读副本。
//
// 代价与约束：tracedPool 只做纯转发 + 计时，并需要转发连接池参数设置方法
// （SetMaxOpenConns 等），否则 dbresolver 的池配置会失效。

// WrapDialector 返回一个包装后的 Dialector：初始化完成后自动给连接池套上
// 事务计时层。追踪关闭时原样返回，零开销。
func WrapDialector(d gorm.Dialector, cfg *Config, store *Store) gorm.Dialector {
	if d == nil {
		return d
	}
	if cfg == nil {
		cfg = GlobalConfig()
	}
	if cfg == nil || !cfg.Enabled {
		return d
	}
	if store == nil {
		store = GlobalStore()
	}
	return &tracingDialector{Dialector: d, cfg: cfg, store: store}
}

type tracingDialector struct {
	gorm.Dialector
	cfg   *Config
	store *Store
}

func (d *tracingDialector) Initialize(db *gorm.DB) error {
	if err := d.Dialector.Initialize(db); err != nil {
		return err
	}
	// 只接管标准 *sql.DB；若已被其它插件包装则保持原样，避免破坏其行为。
	if sqlDB, ok := db.ConnPool.(*sql.DB); ok && sqlDB != nil {
		db.ConnPool = &tracedPool{inner: sqlDB, sqlDB: sqlDB, cfg: d.cfg, store: d.store}
	}
	return nil
}

type tracedPool struct {
	inner *sql.DB
	sqlDB *sql.DB
	cfg   *Config
	store *Store
}

func (p *tracedPool) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return p.inner.PrepareContext(ctx, query)
}

func (p *tracedPool) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return p.inner.ExecContext(ctx, query, args...)
}

func (p *tracedPool) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return p.inner.QueryContext(ctx, query, args...)
}

func (p *tracedPool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return p.inner.QueryRowContext(ctx, query, args...)
}

// GetDBConn 让 gorm 的 db.DB() 穿透包装拿到底层 *sql.DB。
func (p *tracedPool) GetDBConn() (*sql.DB, error) { return p.sqlDB, nil }

// Ping 保留 gorm.Open 的自动探活能力。
func (p *tracedPool) Ping() error { return p.inner.Ping() }

// ---- 转发连接池参数，供 gorm/dbresolver 的 SetMaxOpenConns 等使用 ----
func (p *tracedPool) SetMaxOpenConns(n int)              { p.inner.SetMaxOpenConns(n) }
func (p *tracedPool) SetMaxIdleConns(n int)              { p.inner.SetMaxIdleConns(n) }
func (p *tracedPool) SetConnMaxLifetime(d time.Duration) { p.inner.SetConnMaxLifetime(d) }
func (p *tracedPool) SetConnMaxIdleTime(d time.Duration) { p.inner.SetConnMaxIdleTime(d) }
func (p *tracedPool) Stats() sql.DBStats                 { return p.inner.Stats() }

// BeginTx 计时 BEGIN，并返回继续被包装的事务对象。
func (p *tracedPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	start := time.Now()
	tx, err := p.inner.BeginTx(ctx, opts)
	attrs := map[string]any{"phase": "begin"}
	if opts != nil {
		if opts.Isolation != 0 {
			attrs["isolation"] = opts.Isolation.String()
		}
		if opts.ReadOnly {
			attrs["read_only"] = true
		}
	}
	recordTxSpan(ctx, p.store, "BEGIN", start, time.Now(), err, attrs)
	if err != nil {
		return nil, err
	}
	return &tracedTx{inner: tx, store: p.store, beginCtx: ctx}, nil
}

type tracedTx struct {
	inner    *sql.Tx
	store    *Store
	beginCtx context.Context
}

func (t *tracedTx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return t.inner.PrepareContext(ctx, query)
}

func (t *tracedTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return t.inner.ExecContext(ctx, query, args...)
}

func (t *tracedTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return t.inner.QueryContext(ctx, query, args...)
}

func (t *tracedTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return t.inner.QueryRowContext(ctx, query, args...)
}

// StmtContext 满足 gorm.Tx 接口，供预编译语句在事务内复用。
func (t *tracedTx) StmtContext(ctx context.Context, stmt *sql.Stmt) *sql.Stmt {
	return t.inner.StmtContext(ctx, stmt)
}

func (t *tracedTx) Commit() error {
	start := time.Now()
	err := t.inner.Commit()
	recordTxSpan(t.beginCtx, t.store, "COMMIT", start, time.Now(), err,
		map[string]any{"phase": "commit"})
	return err
}

func (t *tracedTx) Rollback() error {
	start := time.Now()
	err := t.inner.Rollback()
	recordTxSpan(t.beginCtx, t.store, "ROLLBACK", start, time.Now(), err,
		map[string]any{"phase": "rollback"})
	return err
}

func recordTxSpan(
	ctx context.Context, store *Store,
	name string, start, end time.Time, err error, attrs map[string]any,
) {
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	if tr := FromContext(ctx); tr != nil {
		tr.recordSpan(KindTx, "TX "+name, tr.currentSpan(ctx), start, end, 0, errMsg, attrs)
		return
	}
	if store == nil {
		return
	}
	// 请求之外的事务（启动初始化、后台任务）也计入聚合，避免写入耗时排行
	// 出现盲区。这里复用 SQL 聚合通道，指纹用 "TX <phase>"。
	store.recordOrphanDB(&Span{
		Kind:       KindTx,
		Name:       "TX " + name,
		DurationMS: msSince(start, end),
		Error:      errMsg,
		Attrs: map[string]any{
			"op":          "tx",
			"table":       "(transaction)",
			"fingerprint": "TX " + name,
		},
	})
}
