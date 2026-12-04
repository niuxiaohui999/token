package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/gin-gonic/gin"
)

func TestAuditorScopeGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		role       string
		method     string
		path       string
		wantStatus int
	}{
		// 非 auditor 角色一律放行（admin/user 由其它中间件负责）
		{"admin_post_anything", service.RoleAdmin, http.MethodPost, "/api/v1/admin/users", http.StatusOK},
		{"user_get_anything", service.RoleUser, http.MethodGet, "/api/v1/admin/settings", http.StatusOK},

		// auditor 白名单域：GET 放行
		{"auditor_dashboard_stats", service.RoleAuditor, http.MethodGet, "/api/v1/admin/dashboard/stats", http.StatusOK},
		{"auditor_usage_list", service.RoleAuditor, http.MethodGet, "/api/v1/admin/usage", http.StatusOK},
		{"auditor_usage_list_slash", service.RoleAuditor, http.MethodGet, "/api/v1/admin/usage/", http.StatusOK},
		{"auditor_usage_stats", service.RoleAuditor, http.MethodGet, "/api/v1/admin/usage/stats", http.StatusOK},
		{"auditor_ops_errors", service.RoleAuditor, http.MethodGet, "/api/v1/admin/ops/errors", http.StatusOK},
		{"auditor_ops_ws", service.RoleAuditor, http.MethodGet, "/api/v1/admin/ops/ws/qps", http.StatusOK},
		{"auditor_user_detail", service.RoleAuditor, http.MethodGet, "/api/v1/admin/users/42", http.StatusOK},
		{"auditor_compliance_status", service.RoleAuditor, http.MethodGet, "/api/v1/admin/compliance", http.StatusOK},

		// auditor 白名单域内的批量只读 POST
		{"auditor_dashboard_batch_users", service.RoleAuditor, http.MethodPost, "/api/v1/admin/dashboard/users-usage", http.StatusOK},
		{"auditor_dashboard_batch_keys", service.RoleAuditor, http.MethodPost, "/api/v1/admin/dashboard/api-keys-usage", http.StatusOK},

		// 合规确认：审计员解锁三域的前置动作
		{"auditor_compliance_accept", service.RoleAuditor, http.MethodPost, "/api/v1/admin/compliance/accept", http.StatusOK},

		// auditor 白名单域外的读写
		{"auditor_users_list", service.RoleAuditor, http.MethodGet, "/api/v1/admin/users", http.StatusForbidden},
		{"auditor_settings_read", service.RoleAuditor, http.MethodGet, "/api/v1/admin/settings", http.StatusForbidden},
		{"auditor_accounts_read", service.RoleAuditor, http.MethodGet, "/api/v1/admin/accounts", http.StatusForbidden},

		// auditor 白名单域内的写操作
		{"auditor_usage_cleanup_create", service.RoleAuditor, http.MethodPost, "/api/v1/admin/usage/cleanup-tasks", http.StatusForbidden},
		{"auditor_ops_alert_create", service.RoleAuditor, http.MethodPost, "/api/v1/admin/ops/alert-rules", http.StatusForbidden},
		{"auditor_ops_log_cleanup", service.RoleAuditor, http.MethodPost, "/api/v1/admin/ops/system-logs/cleanup", http.StatusForbidden},
		{"auditor_user_update", service.RoleAuditor, http.MethodPut, "/api/v1/admin/users/42", http.StatusForbidden},
		{"auditor_user_delete", service.RoleAuditor, http.MethodDelete, "/api/v1/admin/users/42", http.StatusForbidden},
		{"auditor_dashboard_backfill", service.RoleAuditor, http.MethodPost, "/api/v1/admin/dashboard/aggregation/backfill", http.StatusForbidden},
		{"auditor_user_detail_traversal", service.RoleAuditor, http.MethodGet, "/api/v1/admin/users/42/api-keys", http.StatusForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(tc.method, tc.path, nil)
			c.Set(string(ContextKeyUserRole), tc.role)

			guard := AuditorScopeGuard()
			guard(c)

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusForbidden && !c.IsAborted() {
				t.Fatalf("expected aborted for %s %s", tc.method, tc.path)
			}
		})
	}
}
