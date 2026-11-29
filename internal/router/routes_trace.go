package router

import (
	"strconv"

	"github.com/Tencent/WeKnora/internal/tracing/reqtrace"
	"github.com/gin-gonic/gin"
)

// registerTraceDiagnostics 注册全链路耗时诊断接口。
//
// 挂在 /system/admin 组下，因此继承 SystemAdmin 守卫——链路里含租户 id、
// 用户 id、SQL 文本与接口耗时分布，属于运维诊断信息，不对普通用户开放。
//
// 接口：
//
//	GET /system/admin/traces                最近链路列表（支持 min_ms / errors / path / method / request_id / limit）
//	GET /system/admin/traces/:trace_id      单条链路完整明细（含每个 span 与 SQL）
//	GET /system/admin/traces/stats/endpoints?limit=  接口耗时排行
//	GET /system/admin/traces/stats/sql?limit=&sort=   SQL 耗时排行
//	GET /system/admin/traces/stats/tables?limit=      按表聚合的数据库耗时
//
// 所有响应直接返回裸对象/数组，与项目既有约定一致（不走 gin.H{"data":...} 包裹）。
func registerTraceDiagnostics(adminRoutes *gin.RouterGroup) {
	g := adminRoutes.Group("/traces")
	{
		g.GET("", listTraces)
		g.GET("/stats/endpoints", endpointStats)
		g.GET("/stats/sql", sqlStats)
		g.GET("/stats/tables", tableStats)
		g.GET("/:trace_id", getTrace)
	}
}

func traceStoreOrAbort(c *gin.Context) (*reqtrace.Store, bool) {
	st := reqtrace.GlobalStore()
	if st == nil || reqtrace.GlobalConfig() == nil || !reqtrace.GlobalConfig().Enabled {
		c.JSON(200, gin.H{
			"enabled": false,
			"message": "请求追踪未开启，可通过 ZILAN_TRACE_ENABLED=true 启用",
		})
		return nil, false
	}
	return st, true
}

func listTraces(c *gin.Context) {
	st, ok := traceStoreOrAbort(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	minMS, _ := strconv.ParseFloat(c.DefaultQuery("min_ms", "0"), 64)
	c.JSON(200, gin.H{
		"enabled": true,
		"sink":    st.AbsSinkDir(),
		"traces": st.Recent(reqtrace.TraceFilter{
			Limit:      limit,
			MinMS:      minMS,
			OnlyErrors: c.Query("errors") == "true",
			PathPrefix: c.Query("path"),
			Method:     c.Query("method"),
			RequestID:  c.Query("request_id"),
		}),
	})
}

func getTrace(c *gin.Context) {
	st, ok := traceStoreOrAbort(c)
	if !ok {
		return
	}
	t := st.Get(c.Param("trace_id"))
	if t == nil {
		c.JSON(404, gin.H{"error": "trace not found in memory buffer; try the JSONL sink"})
		return
	}
	c.JSON(200, t)
}

func endpointStats(c *gin.Context) {
	st, ok := traceStoreOrAbort(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	c.JSON(200, gin.H{"endpoints": st.Endpoints(limit)})
}

func sqlStats(c *gin.Context) {
	st, ok := traceStoreOrAbort(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	c.JSON(200, gin.H{"sql": st.SQLStats(limit, c.DefaultQuery("sort", "total"))})
}

func tableStats(c *gin.Context) {
	st, ok := traceStoreOrAbort(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	c.JSON(200, gin.H{"tables": st.Tables(limit)})
}
