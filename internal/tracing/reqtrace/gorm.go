package reqtrace

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"gorm.io/gorm"
)

// GormPlugin 把每一次数据库操作记成请求链路里的一段 span。
//
// 覆盖范围：GORM 的六个执行回调（query / create / update / delete / row /
// raw），也就是仓储层的全部读写。每段记录 SQL 文本、耗时、影响行数、错误。
//
// 安全边界：**只取 Statement.SQL，绝不取 Statement.Vars**。GORM 构建出的
// SQL 已经是占位符形式（postgres 为 $1，sqlite 为 ?），绑定值单独放在 Vars
// 里——chunk 正文、向量数组、api_key/token 全在 Vars 里，一旦记录就等于把
// 凭据与业务内容写进日志。这与应用侧 gorm_logger 的 ParameterizedQueries
// 保持同一条红线。
type GormPlugin struct {
	cfg   *Config
	store *Store
}

// NewGormPlugin 构造插件。cfg/store 为 nil 时使用全局实例。
func NewGormPlugin(cfg *Config, store *Store) *GormPlugin {
	if cfg == nil {
		cfg = GlobalConfig()
	}
	if store == nil {
		store = GlobalStore()
	}
	return &GormPlugin{cfg: cfg, store: store}
}

// Name 实现 gorm.Plugin。
func (p *GormPlugin) Name() string { return "reqtrace" }

// Initialize 注册回调。关闭追踪时不注册任何回调，零开销。
func (p *GormPlugin) Initialize(db *gorm.DB) error {
	if p.cfg == nil || !p.cfg.Enabled {
		return nil
	}
	cb := db.Callback()
	// 每个执行回调的前后各挂一个钩子：前面存起始时刻，后面结算耗时。
	// 注意只包住 gorm:create / gorm:update / gorm:delete 本身，不包住
	// begin_transaction / commit_or_rollback_transaction —— 事务信封由
	// 连接池包装单独计时，避免同一段时间被计两次。
	//
	// 这里逐条显式注册而不是循环：db.Callback() 返回的 processor 是 GORM
	// 的未导出类型，无法声明成变量或接口，只能就地链式调用。
	registrations := []struct {
		op     string
		before func(string, func(*gorm.DB)) error
		after  func(string, func(*gorm.DB)) error
	}{
		{
			"query",
			func(n string, f func(*gorm.DB)) error { return cb.Query().Before("gorm:query").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Query().After("gorm:query").Register(n, f) },
		},
		{
			"create",
			func(n string, f func(*gorm.DB)) error { return cb.Create().Before("gorm:create").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Create().After("gorm:create").Register(n, f) },
		},
		{
			"update",
			func(n string, f func(*gorm.DB)) error { return cb.Update().Before("gorm:update").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Update().After("gorm:update").Register(n, f) },
		},
		{
			"delete",
			func(n string, f func(*gorm.DB)) error { return cb.Delete().Before("gorm:delete").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Delete().After("gorm:delete").Register(n, f) },
		},
		{
			"row",
			func(n string, f func(*gorm.DB)) error { return cb.Row().Before("gorm:row").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Row().After("gorm:row").Register(n, f) },
		},
		{
			"raw",
			func(n string, f func(*gorm.DB)) error { return cb.Raw().Before("gorm:raw").Register(n, f) },
			func(n string, f func(*gorm.DB)) error { return cb.Raw().After("gorm:raw").Register(n, f) },
		},
	}
	for _, r := range registrations {
		if err := r.before("reqtrace:"+r.op+":before", p.before(r.op)); err != nil {
			return err
		}
		if err := r.after("reqtrace:"+r.op+":after", p.after(r.op)); err != nil {
			return err
		}
	}
	return nil
}

const gormStartKey = "reqtrace:start"

func (p *GormPlugin) before(op string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		db.InstanceSet(gormStartKey, time.Now())
	}
}

func (p *GormPlugin) after(op string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		v, ok := db.InstanceGet(gormStartKey)
		if !ok {
			return
		}
		start, ok := v.(time.Time)
		if !ok {
			return
		}
		end := time.Now()
		durMS := msSince(start, end)

		sqlText := ""
		if p.cfg.RecordSQLText {
			sqlText = truncate(strings.TrimSpace(db.Statement.SQL.String()), p.cfg.MaxSQLLen)
		}
		// GORM 的 Statement.Table 在有别名时只给出别名（例如 sessions AS s
		// 会变成 "s"），直接用它做表级统计会把同一张表拆成好几行。因此以
		// SQL 文本解析出的真实表名为准，Statement.Table 作为兜底。
		table := resolveTable(sqlText, db.Statement.Table)
		rows := db.Statement.RowsAffected
		errMsg := ""
		if db.Error != nil {
			errMsg = db.Error.Error()
		}

		attrs := map[string]any{
			"op":    op,
			"table": table,
		}
		if sqlText != "" {
			attrs["sql"] = sqlText
			attrs["fingerprint"] = SQLFingerprint(sqlText)
		}
		if db.Statement.Schema != nil {
			attrs["model"] = db.Statement.Schema.Name
		}
		if db.Statement.ReflectValue.IsValid() && db.Statement.ReflectValue.Kind() == reflect.Slice {
			attrs["batch"] = db.Statement.ReflectValue.Len()
		}

		ctx := db.Statement.Context
		name := op + " " + table
		if table == "" {
			name = op
		}

		if t := FromContext(ctx); t != nil {
			t.recordSpan(KindDB, name, t.currentSpan(ctx), start, end, rows, errMsg, attrs)
		} else if p.store != nil {
			// 请求之外的数据库操作（启动补数据、后台巡检、迁移后的初始化）
			// 同样计入 SQL 聚合，这样"哪条 SQL 最慢"的排行不会漏掉它们。
			sp := &Span{
				Kind:       KindDB,
				Name:       name,
				DurationMS: durMS,
				Rows:       rows,
				Error:      errMsg,
				Attrs:      attrs,
			}
			p.store.recordOrphanDB(sp)
		}

		if p.cfg.SlowSQLMS > 0 && durMS >= p.cfg.SlowSQLMS {
			p.logSlowSQL(ctx, op, table, sqlText, durMS, rows, errMsg)
		}
	}
}

func (p *GormPlugin) logSlowSQL(
	ctx context.Context, op, table, sqlText string, durMS float64, rows int64, errMsg string,
) {
	if ctx == nil {
		ctx = context.Background()
	}
	fields := map[string]any{
		"op":          op,
		"table":       table,
		"duration_ms": round2(durMS),
		"rows":        rows,
	}
	if sqlText != "" {
		fields["sql"] = sqlText
	}
	if errMsg != "" {
		fields["error"] = errMsg
	}
	entry := logger.GetLogger(ctx).WithFields(fields)
	if errMsg != "" {
		entry.Warn("[reqtrace] sql error")
	} else {
		entry.Warn("[reqtrace] slow sql")
	}
}

// recordOrphanDB 把无请求归属的 SQL 计入聚合统计。
func (s *Store) recordOrphanDB(sp *Span) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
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
	if op, ok := sp.Attrs["op"].(string); ok {
		st.Op = op
	}
	if tb, ok := sp.Attrs["table"].(string); ok && tb != "" {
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

var (
	// 从 SQL 里取真实表名。按写操作优先、再读操作的顺序尝试，因为
	// UPDATE ... FROM / INSERT ... SELECT 同时出现多个表时，被修改的
	// 那张表才是调用方最关心的。
	sqlUpdateRe = regexp.MustCompile(`(?i)\bUPDATE\s+"?([a-zA-Z_][a-zA-Z0-9_]*)"?`)
	sqlIntoRe   = regexp.MustCompile(`(?i)\bINSERT\s+INTO\s+"?([a-zA-Z_][a-zA-Z0-9_]*)"?`)
	sqlFromRe   = regexp.MustCompile(`(?i)\bFROM\s+"?([a-zA-Z_][a-zA-Z0-9_]*)"?`)
	sqlJoinRe   = regexp.MustCompile(`(?i)\bJOIN\s+"?([a-zA-Z_][a-zA-Z0-9_]*)"?`)

	sqlWhitespaceRe = regexp.MustCompile(`\s+`)
	sqlInListRe     = regexp.MustCompile(`\(\s*\?(?:\s*,\s*\?)+\s*\)`)
	sqlPgInListRe   = regexp.MustCompile(`\(\s*\$\d+(?:\s*,\s*\$\d+)+\s*\)`)
	sqlNumberRe     = regexp.MustCompile(`\b\d+(?:\.\d+)?\b`)
	sqlStringRe     = regexp.MustCompile(`'(?:[^']|'')*'`)
)

// resolveTable 从 SQL 文本中解析被操作的真实表名，失败时回退到 GORM 给的
// Statement.Table（可能是别名）。
func resolveTable(sqlText, fallback string) string {
	if sqlText == "" {
		return fallback
	}
	for _, re := range []*regexp.Regexp{sqlUpdateRe, sqlIntoRe, sqlFromRe, sqlJoinRe} {
		if m := re.FindStringSubmatch(sqlText); len(m) > 1 {
			return m[1]
		}
	}
	return fallback
}

// SQLFingerprint 把 SQL 规整成可聚合的指纹：压缩空白、把 IN 列表折叠成单个
// 占位符、把裸字面量替换掉。这样同一语句的不同参数会归并到一行统计里。
func SQLFingerprint(sql string) string {
	s := sqlWhitespaceRe.ReplaceAllString(strings.TrimSpace(sql), " ")
	s = sqlInListRe.ReplaceAllString(s, "(?)")
	s = sqlPgInListRe.ReplaceAllString(s, "($n)")
	s = sqlStringRe.ReplaceAllString(s, "'?'")
	s = sqlNumberRe.ReplaceAllString(s, "?")
	return s
}
