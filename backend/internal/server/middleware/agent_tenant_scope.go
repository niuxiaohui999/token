package middleware

import (
	"context"
	"net/http"
	"regexp"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// AgentSubUserResolver 解析代理商的可见用户集合（由 handler 层提供的方法值注入，
// 避免 middleware 反向依赖 repository/handler 造成包循环）。
type AgentSubUserResolver func(ctx context.Context, agentID int64) ([]int64, error)

// ContextKeyAgentScopeID 上下文键：当前请求的**代理商租户边界**（= 代理商自己的用户 ID）。
// 由 AgentTenantScopeGuard 对 role=agent 的请求注入；handler/service 据此做数据隔离。
const ContextKeyAgentScopeID = "agent_scope_id"

// AgentTenantScopeGuard 代理商（agent）在 /admin 域内的**租户隔离 + fail-closed 白名单**。
//
// 必须挂在 adminAuth 之后：依赖 ContextKeyUserRole / ContextKeyUser。
//   - admin/auditor 等其他角色：直接放行（本守卫不参与，行为零变化）；
//   - agent：只放行白名单端点，且在上下文注入 agentScopeID 供 handler 做数据隔离；
//     白名单外一律 403 —— **漏一条白名单 = 越权读管理端数据，宁可错杀**。
//
// 白名单（A15-1 用户管理切片）：
//   - GET/POST /admin/users               列表（ScopedUserIDs 隔离）/ 创建子用户（强制 role=user 并归属到该代理商）
//   - GET|PUT|DELETE /admin/users/:id      详情与编辑/删除（handler 校验属主；PUT 剥离余额字段）
//   - GET  /admin/users/:id/{api-keys,usage,balance-history,rpm-status,platform-quotas,billing/*}
//     （billing/* = 查看账单：statement/ledger/breakdown/bills，只读；handler 内做属主校验）
//   - GET  /admin/user-attributes          属性定义元数据（平台级只读元数据，不含用户数据）
//
// 刻意**不在**白名单：groups（需单独做分组级隔离，见待办 A15-1 后续）、
// dashboard/users-usage、user-attributes 批量值、balance、batch-* 等一切未实现隔离的端点。
// 前端对 403 已有容错（try/catch），页面以"缺列"方式降级，不影响主列表。
func AgentTenantScopeGuard(resolveAgentSubUsers AgentSubUserResolver) gin.HandlerFunc {
	agentUserIDRe := regexp.MustCompile(`^/api/v1/admin/users/(\d+)$`)
	agentUserSubRe := regexp.MustCompile(`^/api/v1/admin/users/\d+/(api-keys|usage|balance-history|rpm-status|platform-quotas|billing/(?:statement|ledger|breakdown|bills))$`)
	agentUserBalanceRe := regexp.MustCompile(`^/api/v1/admin/users/\d+/balance$`)

	return func(c *gin.Context) {
		role, ok := GetUserRoleFromContext(c)
		if !ok || role != service.RoleAgent {
			c.Next()
			return
		}

		subject, ok := GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			abortAgentScope(c)
			return
		}

		path := c.Request.URL.Path
		method := c.Request.Method

		allowed := false
		if path == "/api/v1/admin/users" && (method == http.MethodGet || method == http.MethodPost) {
			allowed = true
		}
		if !allowed && agentUserIDRe.MatchString(path) &&
			(method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete) {
			allowed = true
		}
		if !allowed && agentUserSubRe.MatchString(path) && method == http.MethodGet {
			allowed = true
		}
		// 余额充值/调整：agent 给自己子用户充值是租户运营的正常动作（handler 内做属主校验）。
		if !allowed && agentUserBalanceRe.MatchString(path) && method == http.MethodPost {
			allowed = true
		}
		if !allowed && path == "/api/v1/admin/user-attributes" && method == http.MethodGet {
			allowed = true
		}
		// 合规确认是 agent 解锁管理域的前置动作（POST，语义为"确认已读"）——
		// 与 AuditorScopeGuard 的先例一致：不放行它们，首次进入的 agent 会卡在 423。
		// GET /admin/compliance 是取确认语原文（无用户数据），POST 是提交确认。
		if !allowed && path == "/api/v1/admin/compliance" && method == http.MethodGet {
			allowed = true
		}
		// A15-2/3/4：仪表盘 / 利润看板 / 使用记录（只读聚合；数据由 context 中的租户集合隔离）。
		// 🔴 一律**精确匹配**：/admin/usage 是 /admin/usage/stats、/admin/usage/cleanup-tasks 的前缀，
		// 用前缀匹配会连带放开清理任务等写端点。
		if !allowed && method == http.MethodGet {
			switch path {
			case "/api/v1/admin/dashboard/snapshot-v2",
				"/api/v1/admin/dashboard/users-ranking",
				"/api/v1/admin/dashboard/models",
				// 今日 token 曲线：repo 层按 context 租户集合实算（管理员=全平台、代理商=名下用户、
				// 空租户=全 0），与 snapshot-v2 同源隔离；此前漏放行 ⇒ 代理商曲线恒空。
				"/api/v1/admin/dashboard/today-tokens-trend",
				"/api/v1/admin/usage",
				"/api/v1/admin/usage/stats",
				"/api/v1/admin/profit/stats":
				allowed = true
			}
		}
		if !allowed && path == "/api/v1/admin/compliance/accept" && method == http.MethodPost {
			allowed = true
		}

		if !allowed {
			abortAgentScope(c)
			return
		}

		c.Set(ContextKeyAgentScopeID, subject.UserID)

		// 解析租户可见用户集合并注入 **request context**：
		// 下游 repository 的聚合查询（用量/趋势/模型/利润/排行）据此加 `user_id = ANY(...)`。
		// 🔴 解析失败必须 fail-closed（403），绝不能"解析不出来就当平台视角全量返回"。
		if resolveAgentSubUsers != nil {
			ids, err := resolveAgentSubUsers(c.Request.Context(), subject.UserID)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"error": gin.H{
						"type":    "forbidden_error",
						"message": "failed to resolve agent tenant scope",
					},
				})
				return
			}
			c.Request = c.Request.WithContext(usagestats.WithScopedUserIDs(c.Request.Context(), ids))
		} else {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": gin.H{
					"type":    "forbidden_error",
					"message": "agent tenant scope resolver is not configured",
				},
			})
			return
		}

		c.Next()
	}
}

// AgentScopeIDFromContext 返回当前请求的代理商租户边界；非 agent 请求返回 0。
func AgentScopeIDFromContext(c *gin.Context) int64 {
	if v, exists := c.Get(ContextKeyAgentScopeID); exists {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

func abortAgentScope(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"error": gin.H{
			"type":    "forbidden_error",
			"message": "This admin endpoint is not available to agent accounts",
		},
	})
}
