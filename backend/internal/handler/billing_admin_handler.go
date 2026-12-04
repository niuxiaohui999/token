// 管理端账单查看：用户管理 →「更多」→「查看账单」。
//
// 权限（与 A15-1 租户隔离同源）：
//   - admin：任意用户；
//   - agent（代理商）：仅自己名下子用户（租户守卫注入 scope，本文件做属主校验；含"看自己"）；
//   - auditor：不在 AuditorScopeGuard 只读白名单域内，请求在中间件层即 403。
//
// 数据面直接复用 BalanceLedgerService（其全部方法本就按 userID 参数取数），
// 因此这里不新增任何取数 SQL，只有权限收敛与响应组装。
package handler

import (
	"context"
	"net/http"
	"strconv"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// agentSubUserChecker 校验某用户是否为指定代理商的子用户。
// 由 repository.AgentRepository 实现（与 admin.UserHandler.requireAgentOwnsUser 同源语义）。
type agentSubUserChecker interface {
	IsSubUser(ctx context.Context, agentID, userID int64) (bool, error)
}

// resolveAdminBillingTarget 解析目标用户并做租户边界校验。
// 返回 false 表示已写响应、调用方应直接 return。
func (h *BillingHandler) resolveAdminBillingTarget(c *gin.Context) (int64, bool) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "用户 ID 无效")
		return 0, false
	}

	scope := middleware2.AgentScopeIDFromContext(c)
	if scope <= 0 {
		// 非 agent 请求（admin）：守卫已放行，直接看目标用户
		return userID, true
	}
	if userID == scope {
		// 代理商看自己（与 requireAgentOwnsUser 的"本人例外"一致）
		return userID, true
	}
	if h.agentOwnership == nil {
		response.ErrorFrom(c, infraerrors.New(http.StatusForbidden, "AGENT_SCOPE_UNAVAILABLE", "agent tenant scope is not configured"))
		return 0, false
	}
	owns, err := h.agentOwnership.IsSubUser(c.Request.Context(), scope, userID)
	if err != nil {
		response.InternalError(c, "failed to verify user ownership: "+err.Error())
		return 0, false
	}
	if !owns {
		response.ErrorFrom(c, infraerrors.New(http.StatusForbidden, "AGENT_SCOPE_FORBIDDEN", "user does not belong to this agent"))
		return 0, false
	}
	return userID, true
}

// AdminGetStatement 指定用户的账期对账单。
// GET /api/v1/admin/users/:id/billing/statement?period=2026-10
func (h *BillingHandler) AdminGetStatement(c *gin.Context) {
	userID, ok := h.resolveAdminBillingTarget(c)
	if !ok {
		return
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.billingService.Statement(c.Request.Context(), userID, start, end, label)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, statement)
}

// AdminListLedger 指定用户的账户明细账（分页）。
// GET /api/v1/admin/users/:id/billing/ledger?period=2026-10&page=1&page_size=20
func (h *BillingHandler) AdminListLedger(c *gin.Context) {
	userID, ok := h.resolveAdminBillingTarget(c)
	if !ok {
		return
	}
	filter, err := parseBalanceLedgerFilter(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.billingService.List(c.Request.Context(), userID, filter, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// AdminGetBreakdown 指定用户的消费拆分。
// GET /api/v1/admin/users/:id/billing/breakdown?dimension=model&period=2026-10
func (h *BillingHandler) AdminGetBreakdown(c *gin.Context) {
	userID, ok := h.resolveAdminBillingTarget(c)
	if !ok {
		return
	}
	dimension := c.DefaultQuery("dimension", service.BillDimensionModel)
	start, end, _, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	rows, err := h.billingService.Breakdown(c.Request.Context(), userID, dimension, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"dimension": dimension,
		"items":     rows,
	})
}

// AdminGetRunningBills 指定用户的流水账单（按日 × 模型，带编号）。
// GET /api/v1/admin/users/:id/billing/bills?period=2026-10
func (h *BillingHandler) AdminGetRunningBills(c *gin.Context) {
	userID, ok := h.resolveAdminBillingTarget(c)
	if !ok {
		return
	}
	start, end, _, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	records, err := h.billingService.RunningBills(c.Request.Context(), userID, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"items": records,
		"count": len(records),
	})
}
