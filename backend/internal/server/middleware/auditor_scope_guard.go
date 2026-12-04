package middleware

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// auditorAllowedPathPrefixes 审计员可访问的路径前缀（只读三域 + 合规确认）。
// 合规确认域由 AdminComplianceGuard 自身放行，这里必须同样放行，
// 否则审计员首次登录无法完成 ADMIN_COMPLIANCE_ACK_REQUIRED 流程。
var auditorAllowedPathPrefixes = []string{
	"/api/v1/admin/dashboard/",
	"/api/v1/admin/ops/",
	"/api/v1/admin/usage/",
	"/api/v1/admin/compliance/",
}

// auditorAllowedUserDetailRe 使用记录页的用户详情抽屉需要按 ID 查用户
// （GET /admin/users/:id，只读）。精确匹配数字 ID，不放开 /admin/users 列表。
var auditorAllowedUserDetailRe = regexp.MustCompile(`^/api/v1/admin/users/\d+$`)

// AuditorScopeGuard 限制审计员（auditor）角色只能在只读白名单域内活动。
// 必须挂在 adminAuth 之后：依赖 ContextKeyUserRole。
// admin 角色直接放行；auditor 仅放行 GET（含 WebSocket 升级，方法同为 GET）
// 且路径命中白名单前缀；其余一律 403。
// 注意：dashboard 下的 users-usage / api-keys-usage 为 POST 批量查询，
// 语义为只读，额外按路径放行。
func AuditorScopeGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, ok := GetUserRoleFromContext(c)
		if !ok || role != service.RoleAuditor {
			c.Next()
			return
		}

		path := c.Request.URL.Path
		allowed := false
		for _, prefix := range auditorAllowedPathPrefixes {
			if strings.HasPrefix(path, prefix) {
				allowed = true
				break
			}
		}
		// GET /admin/usage（使用记录列表主接口）与 GET /admin/compliance（合规确认状态）
		// 均无尾斜杠，前缀表覆盖不到
		if path == "/api/v1/admin/usage" || path == "/api/v1/admin/compliance" {
			allowed = true
		}

		readOnly := c.Request.Method == http.MethodGet || isWebSocketUpgradeRequest(c)
		batchRead := c.Request.Method == http.MethodPost &&
			(path == "/api/v1/admin/dashboard/users-usage" || path == "/api/v1/admin/dashboard/api-keys-usage")

		// 合规确认是审计员解锁三域的前置动作（POST，语义为"确认已读"），必须放行
		ackCompliance := c.Request.Method == http.MethodPost && path == "/api/v1/admin/compliance/accept"

		if readOnly && auditorAllowedUserDetailRe.MatchString(path) {
			allowed = true
		}

		if !allowed || (!readOnly && !batchRead && !ackCompliance) {
			AbortWithError(c, http.StatusForbidden, "AUDITOR_FORBIDDEN", "Auditor role is limited to read-only dashboard/ops/usage")
			return
		}

		c.Next()
	}
}
