package reqtrace

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config 控制追踪的开关、采样与容量上限。全部可用环境变量覆盖，
// 默认值保证"开箱即用且不会拖垮生产"。
type Config struct {
	// Enabled 总开关。默认开启——本能力的目的就是让耗时可见。
	Enabled bool
	// SampleRate 采样率 [0,1]。1 表示全量记录。慢请求与错误请求不受采样
	// 影响，一定被记录（见 ShouldRecord）。
	SampleRate float64
	// SlowRequestMS 超过该耗时的请求强制记录并打 Warn 日志。
	SlowRequestMS float64
	// SlowSQLMS 超过该耗时的单条 SQL 强制记录并打 Warn 日志。
	SlowSQLMS float64
	// LogToStdout 是否把链路摘要同时打到应用日志（默认只写文件，避免刷屏）。
	LogToStdout bool
	// SinkPath JSONL 输出目录。空则只保留内存环形缓冲。
	SinkPath string
	// MaxSpansPerTrace 单条链路的 span 上限，超出丢弃并计数。
	MaxSpansPerTrace int
	// MaxSQLLen SQL 文本截断长度。
	MaxSQLLen int
	// MaxNameLen span 名称截断长度。
	MaxNameLen int
	// MaxErrorLen 错误信息截断长度。
	MaxErrorLen int
	// MemoryTraces 内存中保留的最近链路条数，供调试 API 查询。
	MemoryTraces int
	// SkipPaths 完全跳过追踪的路径前缀（静态资源、健康检查等）。
	SkipPaths []string
	// RecordSQLText 是否记录 SQL 文本。关闭后只留操作类型/表名/耗时。
	RecordSQLText bool
}

// DefaultConfig 返回生产可用的默认配置。
func DefaultConfig() *Config {
	return &Config{
		Enabled:          true,
		SampleRate:       1.0,
		SlowRequestMS:    1000,
		SlowSQLMS:        200,
		LogToStdout:      false,
		SinkPath:         "logs/trace",
		MaxSpansPerTrace: 4000,
		MaxSQLLen:        2000,
		MaxNameLen:       256,
		MaxErrorLen:      1024,
		MemoryTraces:     500,
		SkipPaths:        []string{"/assets/", "/health", "/favicon.ico", "/swagger/"},
		RecordSQLText:    true,
	}
}

// ConfigFromEnv 在默认值基础上读取环境变量覆盖。
//
//	ZILAN_TRACE_ENABLED          true/false
//	ZILAN_TRACE_SAMPLE_RATE      0~1
//	ZILAN_TRACE_SLOW_REQUEST_MS  慢请求阈值
//	ZILAN_TRACE_SLOW_SQL_MS      慢 SQL 阈值
//	ZILAN_TRACE_SINK_PATH        JSONL 输出目录，空字符串表示不落盘
//	ZILAN_TRACE_STDOUT           true 时把摘要打到应用日志
//	ZILAN_TRACE_MAX_SPANS        单链路 span 上限
//	ZILAN_TRACE_MEMORY_TRACES    内存保留链路条数
//	ZILAN_TRACE_SKIP_PATHS       逗号分隔的跳过前缀
//	ZILAN_TRACE_SQL_TEXT         false 时不记录 SQL 文本
func ConfigFromEnv() *Config {
	c := DefaultConfig()
	if v, ok := envBool("ZILAN_TRACE_ENABLED"); ok {
		c.Enabled = v
	}
	if v, ok := envFloat("ZILAN_TRACE_SAMPLE_RATE"); ok && v >= 0 && v <= 1 {
		c.SampleRate = v
	}
	if v, ok := envFloat("ZILAN_TRACE_SLOW_REQUEST_MS"); ok && v >= 0 {
		c.SlowRequestMS = v
	}
	if v, ok := envFloat("ZILAN_TRACE_SLOW_SQL_MS"); ok && v >= 0 {
		c.SlowSQLMS = v
	}
	if v, ok := os.LookupEnv("ZILAN_TRACE_SINK_PATH"); ok {
		c.SinkPath = strings.TrimSpace(v)
	}
	if v, ok := envBool("ZILAN_TRACE_STDOUT"); ok {
		c.LogToStdout = v
	}
	if v, ok := envInt("ZILAN_TRACE_MAX_SPANS"); ok && v > 0 {
		c.MaxSpansPerTrace = v
	}
	if v, ok := envInt("ZILAN_TRACE_MEMORY_TRACES"); ok && v >= 0 {
		c.MemoryTraces = v
	}
	if v, ok := os.LookupEnv("ZILAN_TRACE_SKIP_PATHS"); ok {
		c.SkipPaths = splitNonEmpty(v)
	}
	if v, ok := envBool("ZILAN_TRACE_SQL_TEXT"); ok {
		c.RecordSQLText = v
	}
	return c
}

func envBool(key string) (bool, bool) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return false, false
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return false, false
	}
	return b, true
}

func envFloat(key string) (float64, bool) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func envInt(key string) (int, bool) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, false
	}
	return n, true
}

func splitNonEmpty(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ShouldSkip 判断路径是否在跳过清单里。
func (c *Config) ShouldSkip(path string) bool {
	for _, p := range c.SkipPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

// ---- 全局默认实例 ----

var (
	globalMu      sync.RWMutex
	globalCfg     = DefaultConfig()
	globalStore   *Store
	globalCfgOnce sync.Once
)

// Init 用给定配置初始化全局追踪器。重复调用以最后一次为准，便于测试替换。
func Init(cfg *Config) *Store {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	st := NewStore(cfg)
	globalMu.Lock()
	globalCfg = cfg
	globalStore = st
	globalMu.Unlock()
	return st
}

// InitFromEnv 按环境变量初始化，返回全局 Store。
func InitFromEnv() *Store {
	return Init(ConfigFromEnv())
}

// GlobalConfig 返回当前生效配置。
func GlobalConfig() *Config {
	globalMu.RLock()
	defer globalMu.RUnlock()
	return globalCfg
}

// GlobalStore 返回全局 Store；未初始化时惰性按环境变量初始化一次。
func GlobalStore() *Store {
	globalMu.RLock()
	st := globalStore
	globalMu.RUnlock()
	if st != nil {
		return st
	}
	globalCfgOnce.Do(func() {
		Init(ConfigFromEnv())
	})
	globalMu.RLock()
	defer globalMu.RUnlock()
	return globalStore
}

// Enabled 报告追踪是否开启。
func Enabled() bool {
	return GlobalConfig().Enabled
}

// sinkFile 返回按天切分的 JSONL 文件路径。
func sinkFile(dir string, at time.Time) string {
	return filepath.Join(dir, "trace-"+at.Format("20060102")+".jsonl")
}
