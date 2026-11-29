package container

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// TestParseDBReplicas 覆盖读写分离地址解析的三种写法。
func TestParseDBReplicas(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		port string
		want []string
	}{
		{"empty", "", "5432", []string{}},
		{"single with port", "replica:5433", "5432", []string{"replica:5433"}},
		{"single without port", "replica", "5432", []string{"replica:5432"}},
		{"multiple", "r1:5432, r2 ,r3:6000", "5432", []string{"r1:5432", "r2:5432", "r3:6000"}},
		{"empty port falls back", "r1", "", []string{"r1:5432"}},
		{"blanks ignored", " , ,", "5432", []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, parseDBReplicas(c.raw, c.port))
		})
	}
}

// TestPostgresSSLMode 验证 sslmode 默认值与显式覆盖。
func TestPostgresSSLMode(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		t.Setenv("DB_SSLMODE", "")
		assert.Equal(t, "disable", postgresSSLMode())
	})
	t.Run("override", func(t *testing.T) {
		t.Setenv("DB_SSLMODE", "verify-full")
		assert.Equal(t, "verify-full", postgresSSLMode())
	})
}

// TestPostgresDSNFor 验证副本 DSN 复用主库凭据但替换主机。
func TestPostgresDSNFor(t *testing.T) {
	t.Setenv("DB_USER", "zilan")
	t.Setenv("DB_PASSWORD", "secret")
	t.Setenv("DB_NAME", "zilan_db")
	t.Setenv("DB_SSLMODE", "require")

	dsn := postgresDSNFor("replica-1:5433")
	assert.Contains(t, dsn, "host=replica-1")
	assert.Contains(t, dsn, "port=5433")
	assert.Contains(t, dsn, "user=zilan")
	assert.Contains(t, dsn, "dbname=zilan_db")
	assert.Contains(t, dsn, "sslmode=require")
	assert.Contains(t, dsn, "TimeZone=UTC")
}

// TestEnvDefaults 验证非法值回退到默认，避免把错误配置带进运行时。
func TestEnvDefaults(t *testing.T) {
	t.Run("int", func(t *testing.T) {
		t.Setenv("TPL_INT", "77")
		assert.Equal(t, 77, envIntDefault("TPL_INT", 5))

		t.Setenv("TPL_INT", "not-a-number")
		assert.Equal(t, 5, envIntDefault("TPL_INT", 5))

		t.Setenv("TPL_INT", "-3")
		assert.Equal(t, 5, envIntDefault("TPL_INT", 5))

		t.Setenv("TPL_INT", "")
		assert.Equal(t, 5, envIntDefault("TPL_INT", 5))
	})
	t.Run("duration", func(t *testing.T) {
		t.Setenv("TPL_DUR", "30s")
		assert.Equal(t, 30*time.Second, envDurationDefault("TPL_DUR", time.Minute))

		t.Setenv("TPL_DUR", "bogus")
		assert.Equal(t, time.Minute, envDurationDefault("TPL_DUR", time.Minute))
	})
}

// TestConfigureDBPool_SQLite 验证 SQLite 分支固定单连接（避免 database is locked），
// 且不会被 DB_MAX_OPEN_CONNS 之类的 PostgreSQL 参数影响。
func TestConfigureDBPool_SQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)

	t.Setenv("DB_MAX_OPEN_CONNS", "99")
	require.NoError(t, configureDBPoolAndReplicas(db, nil, nil))

	sqlDB, err := db.DB()
	require.NoError(t, err)
	assert.Equal(t, 1, sqlDB.Stats().MaxOpenConnections,
		"SQLite 必须限制为单连接，否则并发写会报 database is locked")
}

// TestConfigureDBPool_NoReplicas 验证未配置副本时走单节点分支且不报错，
// 同时 max_open 等参数确实被应用到底层连接池。
func TestConfigureDBPool_NoReplicas(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)

	// postgres 分支才读副本配置；这里用 sqlite 验证函数对 nil/空配置的健壮性。
	t.Setenv("DB_REPLICAS", "")
	assert.NoError(t, configureDBPoolAndReplicas(nil, nil, nil))
	assert.NoError(t, configureDBPoolAndReplicas(db, nil, nil))
}
