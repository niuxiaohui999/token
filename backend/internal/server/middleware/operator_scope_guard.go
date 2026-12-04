package middleware

import (
	"net/http"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// operatorAllowedModulePrefixes 运营（operator）可访问的管理模块（读写）。
// 与前端菜单一一对应（2026-11-20 用户口径：数据看板 = 利润看板 /admin/profit，
// 不含 /admin/dashboard 仪表盘）：
//   - /admin/profit            数据看板（利润）
//   - /admin/ops               运维监控
//   - /admin/accounts          上游管理（含 OAuth 建号、国产供应商额度）
//   - /admin/groups            定价管理
//   - /admin/usage             使用记录
//   - /admin/users             用户管理
//
// 辅助只读端点（代理池、国产供应商余额、OAuth 建号、看板里的代理商明细）
// 由下方单独判断：这些是上面模块页面运行时的依赖，但不是独立模块。
var operatorAllowedModulePrefixes = []string{
	"/api/v1/admin/profit",
	"/api/v1/admin/ops",
	"/api/v1/admin/accounts",
	"/api/v1/admin/groups",
	"/api/v1/admin/usage",
	"/api/v1/admin/users",
	"/api/v1/admin/user-attributes",
}

// operatorReadOnlyHelperPrefixes 上游管理页面运行所需的辅助端点，仅放行 GET。
// proxies 是全局代理池配置、cn-providers 是供应商余额探测：查看可以，改配置不属于本角色。
var operatorReadOnlyHelperPrefixes = []string{
	"/api/v1/admin/proxies",
	"/api/v1/admin/cn-providers",
	// 数据看板（利润）里的代理商明细行
	"/api/v1/admin/agents/analytics",
}

// operatorBatchStatPaths 用户管理／使用记录页的批量统计（POST 语义只读）。
// 属于模块依赖而非仪表盘：仅这三个精确路径，其余 /admin/dashboard/* 一律 403。
var operatorBatchStatPaths = []string{
	"/api/v1/admin/dashboard/models",
	"/api/v1/admin/dashboard/users-usage",
	"/api/v1/admin/dashboard/api-keys-usage",
}

// operatorOAuthPrefixes 上游管理里的 OAuth 建号/刷新链路（创建 Gemini/OpenAI/Grok/Antigravity 账号时使用）。
// 这些端点只作用于「账号凭据」，不涉及系统设置。
var operatorOAuthPrefixes = []string{
	"/api/v1/admin/gemini",
	"/api/v1/admin/antigravity",
	"/api/v1/admin/grok",
	"/api/v1/admin/openai",
}

// pathInModule 按路径段做前缀匹配：只有 path == prefix 或 prefix + "/" 才算命中，
// 避免 "/admin/usage" 误放行 "/admin/usage-alerts"、"/admin/users" 误放行 "/admin/users-xxx"。
func pathInModule(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func matchesAnyPrefix(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if pathInModule(path, prefix) {
			return true
		}
	}
	return false
}

// OperatorScopeGuard 限制运营（operator）角色只能在指定模块白名单内活动。
//
// 必须挂在 adminAuth 之后：依赖 ContextKeyUserRole。admin/auditor/agent 直接放行（本守卫不参与）。
//
// 与 AuditorScopeGuard 的差异：
//   - operator **可以写**（模块内增删改都是运营的日常动作）；
//   - 但提权相关动作由 handler 层单独拒绝（见 UserHandler 中的 operator 护栏）：
//     不得创建/提升 admin、不得重置密码、不得操作 admin 账号。
func OperatorScopeGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		role, ok := GetUserRoleFromContext(c)
		if !ok || role != service.RoleOperator {
			c.Next()
			return
		}

		path := c.Request.URL.Path
		method := c.Request.Method

		allowed := matchesAnyPrefix(path, operatorAllowedModulePrefixes) ||
			matchesAnyPrefix(path, operatorOAuthPrefixes)

		if !allowed && method == http.MethodGet && matchesAnyPrefix(path, operatorReadOnlyHelperPrefixes) {
			allowed = true
		}

		// 用户管理／使用记录的批量统计（POST，语义只读）
		if !allowed && matchesAnyPrefix(path, operatorBatchStatPaths) &&
			(method == http.MethodGet || method == http.MethodPost) {
			allowed = true
		}

		// 合规确认是首次登录解锁管理域的前置动作（GET 取确认语 / POST 提交确认），
		// 与 AuditorScopeGuard、AgentTenantScopeGuard 的先例一致。
		if pathInModule(path, "/api/v1/admin/compliance") {
			allowed = true
		}

		if !allowed {
			AbortWithError(c, http.StatusForbidden, "OPERATOR_FORBIDDEN",
				"Operator role is limited to its assigned modules")
			return
		}

		c.Next()
	}
}
