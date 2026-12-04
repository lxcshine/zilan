package middleware

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// UserFileCapabilityLookup 解析用户的文件操作能力。
// 返回 (canUpload, canDelete, error)。由 router 注入 userService 实现，
// 避免 middleware 直接依赖 service 层。
type UserFileCapabilityLookup func(ctx *gin.Context, userID string) (bool, bool, error)

// RequireFileCapability 限制普通用户的文件上传/删除能力。
//
// 设计要点（保证不影响任何现有功能）：
//   - 系统管理员直接放行：管理员不受此限制，也不会把自己锁死；
//   - API Keyprincipal 直接放行：其权限由 API Key capability 体系单独管控，
//     不属于「普通用户」范畴；
//   - 查询失败（用户不存在 / DB 异常）时放行：本守卫是「附加限制」，
//     不应因为一次查询失败就阻断既有业务；真正的鉴权由前置守卫负责。
//   - 只有管理员显式把某用户的开关置为 false 时才拒绝。
//
// action 取值 "upload" 或 "delete"，仅用于选择校验哪一列与错误文案。
func RequireFileCapability(action string, lookup UserFileCapabilityLookup) gin.HandlerFunc {
	return func(c *gin.Context) {
		if lookup == nil {
			c.Next()
			return
		}
		ctx := c.Request.Context()

		if types.IsSystemAdminFromContext(ctx) {
			c.Next()
			return
		}
		// API Key 主体（含平台 key）不走 per-user 限制
		if _, ok := types.TenantAPIKeyScopeFromContext(ctx); ok {
			c.Next()
			return
		}
		uid, _ := types.UserIDFromContext(ctx)
		if uid == "" {
			// 未认证请求由前置 Auth 守卫处理，这里不重复拦截
			c.Next()
			return
		}

		canUpload, canDelete, err := lookup(c, uid)
		if err != nil {
			logger.Warnf(ctx, "[capability] lookup failed user=%s action=%s: %v", uid, action, err)
			c.Next()
			return
		}

		allowed := canUpload
		message := "Forbidden: file upload has been disabled for this account"
		if action == "delete" {
			allowed = canDelete
			message = "Forbidden: file deletion has been disabled for this account"
		}
		if allowed {
			c.Next()
			return
		}

		logger.Warnf(ctx, "[capability] denied user=%s action=%s path=%s", uid, action, c.Request.URL.Path)
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"error":   message,
			"code":    "capability_disabled",
		})
		c.Abort()
	}
}
