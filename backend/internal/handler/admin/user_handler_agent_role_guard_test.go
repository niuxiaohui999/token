package admin

import (
	"net/http"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 代理商角色护栏测试（0.6.72）：
// 管理端用户编辑接口的 role oneof 允许 agent（编辑表单总是携带当前角色原样回传），
// 但 agent ↔ 其他角色的切换必须走代理商专用入口（POST/DELETE /admin/agents），
// 避免用户角色与代理商记录分叉出孤儿态。
func setupAgentRoleGuardRouter(t *testing.T) (*gin.Engine, *stubAdminService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminSvc := newStubAdminService()
	adminSvc.users = append(adminSvc.users,
		service.User{ID: 3, Email: "agent@example.com", Role: service.RoleAgent, Status: service.StatusActive},
		service.User{ID: 4, Email: "plain@example.com", Role: service.RoleUser, Status: service.StatusActive},
	)
	h := NewUserHandler(adminSvc, nil, nil, nil, nil, nil, nil)
	router.PUT("/api/v1/admin/users/:id", h.Update)
	return router, adminSvc
}

// 目标已是代理商：原样回传 role=agent（+改用户名）放行。
func TestUpdateAgentUserPassesRoleThrough(t *testing.T) {
	router, _ := setupAgentRoleGuardRouter(t)
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/3", map[string]any{
		"role":     "agent",
		"username": "renamed-agent",
	})
	require.Equal(t, http.StatusOK, rec.Code)
}

// 目标已是代理商：经通用接口降级为 user → 400（必须走代理商降级入口）。
func TestUpdateAgentUserCannotDemoteViaGenericEndpoint(t *testing.T) {
	router, _ := setupAgentRoleGuardRouter(t)
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/3", map[string]any{
		"role": "user",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

// 目标是普通用户：经通用接口提升为 agent → 400（必须走代理商升级入口）。
func TestUpdateUserCannotPromoteToAgentViaGenericEndpoint(t *testing.T) {
	router, _ := setupAgentRoleGuardRouter(t)
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/4", map[string]any{
		"role": "agent",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

// 普通用户改普通字段（role=user 原样回传）不受护栏影响。
func TestUpdatePlainUserRolePassthroughUnaffected(t *testing.T) {
	router, _ := setupAgentRoleGuardRouter(t)
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/4", map[string]any{
		"role":        "user",
		"rpm_limit":   120,
	})
	require.Equal(t, http.StatusOK, rec.Code)
}
