package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/repository"
	"github.com/smarttoken-foundry/stf/internal/service"

	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// AgentHandler 代理商（一级多租户）HTTP 入口。
//
// 两组端点共用本 handler：
//   - /api/v1/admin/agents/*  管理端（挂 adminAuth，代理商进不来）
//   - /api/v1/agent/*         代理商自助（挂 jwt，且逐请求校验 role=agent）
//
// 只做「归属 + 白名单 + 只读看板」：不涉及余额与结算（计费方案未定，见待办）。
type AgentHandler struct {
	repo *repository.AgentRepository
	// 下游接入（S2S）依赖：建号走 AdminService、签发 Key 走 APIKeyService。
	// 两者仅用于 S2S 开号与令牌端点；其余既有方法不依赖它们。
	adminService  service.AdminService
	apiKeyService *service.APIKeyService
}

// NewAgentHandler 构造代理商 handler。
func NewAgentHandler(repo *repository.AgentRepository, adminService service.AdminService, apiKeyService *service.APIKeyService) *AgentHandler {
	return &AgentHandler{repo: repo, adminService: adminService, apiKeyService: apiKeyService}
}

// 默认统计窗口：近 30 天（代理商用量稀疏，24 小时窗口几乎为空）。
const agentDefaultWindowDays = 30

// parseAgentWindow 解析 start_time/end_time（RFC3339），缺省为近 30 天。
func parseAgentWindow(c *gin.Context) (time.Time, time.Time, error) {
	end := time.Now()
	start := end.AddDate(0, 0, -agentDefaultWindowDays)

	if v := c.Query("start_time"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		start = t
	}
	if v := c.Query("end_time"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		end = t
	}
	return start, end, nil
}

// agentInviteCode 生成 16 位十六进制邀请码。
func agentInviteCode() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ---------------------------------------------------------------------------
// 管理端
// ---------------------------------------------------------------------------

// AdminListAgents 代理商列表（含子用户数、token、销售额估算）。
// GET /api/v1/admin/agents
func (h *AgentHandler) AdminListAgents(c *gin.Context) {
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	page, pageSize := response.ParsePagination(c)
	filters := repository.AgentListFilters{
		Keyword:  c.Query("keyword"),
		Status:   c.Query("status"),
		Sort:     c.Query("sort"),
		Order:    c.Query("order"),
		Page:     page,
		PageSize: pageSize,
	}
	// multiplier_set：1/true = 仅已设代理商倍率；0/false = 仅未设；缺省 = 不限。
	if raw := strings.TrimSpace(c.Query("multiplier_set")); raw != "" {
		v := raw == "1" || strings.EqualFold(raw, "true")
		filters.MultiplierSet = &v
	}
	items, total, err := h.repo.ListAgents(c.Request.Context(), filters, start, end)
	if err != nil {
		response.InternalError(c, "failed to list agents: "+err.Error())
		return
	}
	response.Paginated(c, items, total, page, pageSize)
}

// AdminBatchAgents 批量操作代理商（与「用户管理」页的批量编辑对齐）。
//
// POST /api/v1/admin/agents/batch
//
//	{"user_ids":[1,2], "action":"cost_multiplier", "cost_multiplier":1.2}
//	{"user_ids":[1,2], "action":"status",          "status":"disabled"}
//	{"user_ids":[1,2], "action":"demote"}
//
// 全部动作带 role='agent' 守卫（仓储层 SQL 里），误传普通用户 id 也改不动。
func (h *AgentHandler) AdminBatchAgents(c *gin.Context) {
	var req struct {
		UserIDs []int64 `json:"user_ids" binding:"required"`
		Action  string  `json:"action" binding:"required"`
		// CostMultiplier 仅 action=cost_multiplier 用；nil / <=0 = 清除（按 1 计）。
		CostMultiplier *float64 `json:"cost_multiplier"`
		// Status 仅 action=status 用（active / disabled）。
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	n, err := h.repo.BatchAgents(c.Request.Context(), req.UserIDs, req.Action, req.CostMultiplier, req.Status)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"affected": n})
}

// AdminGetAgent 代理商详情：概览 + 白名单分组 + 子用户 + 可指派分组。
// GET /api/v1/admin/agents/:id
func (h *AgentHandler) AdminGetAgent(c *gin.Context) {
	id, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	ctx := c.Request.Context()
	agent, err := h.repo.GetAgent(ctx, id, start, end)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load agent: "+err.Error())
		return
	}
	groups, err := h.repo.ListAgentGroups(ctx, id)
	if err != nil {
		response.InternalError(c, "failed to load agent groups: "+err.Error())
		return
	}
	groupCandidates, err := h.repo.ListAssignableGroups(ctx, id)
	if err != nil {
		response.InternalError(c, "failed to load assignable groups: "+err.Error())
		return
	}
	subUsers, err := h.repo.ListSubUsers(ctx, id, start, end)
	if err != nil {
		response.InternalError(c, "failed to load sub users: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"agent":            agent,
		"groups":           groups,
		"group_candidates": groupCandidates,
		"sub_users":        subUsers,
	})
}

// AdminSearchUsers 检索可指派/可提升的用户。
// GET /api/v1/admin/agents/candidates?keyword=&scope=all|unassigned
func (h *AgentHandler) AdminSearchUsers(c *gin.Context) {
	scope := c.DefaultQuery("scope", "all")
	items, err := h.repo.SearchUsers(c.Request.Context(), c.Query("keyword"), scope, 30)
	if err != nil {
		response.InternalError(c, "failed to search users: "+err.Error())
		return
	}
	response.Success(c, items)
}

// AdminPromoteAgent 把既有用户提升为代理商。
// POST /api/v1/admin/agents  {user_id}
func (h *AgentHandler) AdminPromoteAgent(c *gin.Context) {
	var req struct {
		UserID int64 `json:"user_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	code, err := agentInviteCode()
	if err != nil {
		response.InternalError(c, "failed to generate invite code")
		return
	}
	finalCode, err := h.repo.PromoteToAgent(c.Request.Context(), req.UserID, code)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "user not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to promote agent: "+err.Error())
		return
	}
	response.Success(c, gin.H{"user_id": req.UserID, "invite_code": finalCode})
}

// AdminDemoteAgent 取消代理商身份（降回普通用户，并解绑分组与子用户）。
// DELETE /api/v1/admin/agents/:id
func (h *AgentHandler) AdminDemoteAgent(c *gin.Context) {
	id, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	err := h.repo.DemoteAgent(c.Request.Context(), id)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to demote agent: "+err.Error())
		return
	}
	response.Success(c, gin.H{"user_id": id})
}

// AdminSetAgentGroups 设置代理商的可售模型白名单（= 指派分组）+ 可选销售倍率。
// PUT /api/v1/admin/agents/:id/groups  {group_ids:[], sale_multiplier:number|null}
func (h *AgentHandler) AdminSetAgentGroups(c *gin.Context) {
	id, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	var req struct {
		GroupIDs []int64 `json:"group_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	// 🔴 2026-10-10：管理员不再设任何倍率（供货倍率整套废弃）。本接口只做分组归属。
	if err := h.repo.SetAgentGroups(c.Request.Context(), id, req.GroupIDs); err != nil {
		response.InternalError(c, "failed to set agent groups: "+err.Error())
		return
	}
	groups, err := h.repo.ListAgentGroups(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "failed to reload agent groups: "+err.Error())
		return
	}
	response.Success(c, gin.H{"groups": groups})
}

// AdminSetGroupAllowlist 设置代理商某个分组的**模型级白名单**（精确到模型）。
// PUT /api/v1/admin/agents/:id/group-allowlist  {group_id, models:[]}
//
// 白名单落在该分组的 model_allowlist（{enabled, models}），由既有
// middleware/group_model_allowlist.go 在请求时拦截（model_not_allowed），
// /v1/models 列表同步收敛；仓储层 SQL 强制 owner_agent_id = 本代理商，
// 平台分组不可能经此入口被改。
func (h *AgentHandler) AdminSetGroupAllowlist(c *gin.Context) {
	id, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	var req struct {
		GroupID int64    `json:"group_id" binding:"required"`
		Models  []string `json:"models"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if err := h.repo.SetAgentGroupAllowlist(c.Request.Context(), id, req.GroupID, req.Models); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	groups, err := h.repo.ListAgentGroups(c.Request.Context(), id)
	if err != nil {
		response.InternalError(c, "failed to reload agent groups: "+err.Error())
		return
	}
	response.Success(c, gin.H{"groups": groups})
}

// AdminSetAgentCostMultiplier 管理员设置**代理商倍率**（迁移 246，按代理商一个值）。
//
// PUT /api/v1/admin/agents/:id/cost-multiplier  {agent_cost_multiplier: 1.2 | null}
//
// 口径（2026-10-10 用户定调）：代理商成本价 = 管理端成本价（标准价 × 条目成本倍率）× 本倍率；
// 用户实付 / 模型广场价 = 代理商成本价 × 代理商的销售倍率。
// 传 null 或 <= 0 = 清除配置（按 1 计）。
func (h *AgentHandler) AdminSetAgentCostMultiplier(c *gin.Context) {
	id, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	var req struct {
		AgentCostMultiplier *float64 `json:"agent_cost_multiplier"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if req.AgentCostMultiplier != nil && *req.AgentCostMultiplier < 0 {
		response.BadRequest(c, "agent_cost_multiplier must be > 0 when provided")
		return
	}
	if err := h.repo.SetAgentCostMultiplier(c.Request.Context(), id, req.AgentCostMultiplier); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	agent, err := h.repo.GetAgent(c.Request.Context(), id, time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		response.InternalError(c, "failed to reload agent: "+err.Error())
		return
	}
	response.Success(c, gin.H{"agent": agent})
}

// AdminAssignUser 设置某个用户的归属代理商。
// PUT /api/v1/admin/agents/assign  {user_id, agent_id|null}
func (h *AgentHandler) AdminAssignUser(c *gin.Context) {
	var req struct {
		UserID  int64  `json:"user_id" binding:"required"`
		AgentID *int64 `json:"agent_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if err := h.repo.SetUserAgent(c.Request.Context(), req.UserID, req.AgentID); err != nil {
		if errors.Is(err, repository.ErrAgentNotFound) {
			response.NotFound(c, "agent not found")
			return
		}
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"user_id": req.UserID, "agent_id": req.AgentID})
}

// AdminAgentAnalytics 全部代理商的经营汇总 + 逐代理商明细（管理端仪表盘 / 利润看板用）。
//
// GET /api/v1/admin/agents/analytics?start_time=&end_time=
//
// 口径与代理商端利润看板逐字一致（revenue = Σ usage_logs.actual_cost、cost = Σ total_cost），
// 只含代理商子用户的用量，平台直客不计入。
//
// 🔴 这两个端点是**管理端专属**：不在 AgentTenantScopeGuard 白名单里 ⇒ 代理商角色
//    一律 403（fail-closed 白名单自动生效，不需要额外判断），故不会越权看到别的代理商。
func (h *AgentHandler) AdminAgentAnalytics(c *gin.Context) {
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	a, err := h.repo.GetAgentAnalytics(c.Request.Context(), start, end)
	if err != nil {
		response.InternalError(c, "failed to load agent analytics: "+err.Error())
		return
	}
	response.Success(c, a)
}

// AdminAgentAnalyticsDetail 单个代理商的经营指标 + 按天趋势（代理商详情页概览用）。
//
// GET /api/v1/admin/agents/:id/analytics?start_time=&end_time=
//
// 明细直接从全量聚合里取该代理商那一行，**不另写一套 SQL** —— 保证「详情页 / 仪表盘 /
// 利润看板」三处数字永远同源；趋势复用代理商端同一个 GetAgentTrend。
func (h *AgentHandler) AdminAgentAnalyticsDetail(c *gin.Context) {
	agentID, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	all, err := h.repo.GetAgentAnalytics(c.Request.Context(), start, end)
	if err != nil {
		response.InternalError(c, "failed to load agent analytics: "+err.Error())
		return
	}
	var row *repository.AgentAnalyticsRow
	for i := range all.Agents {
		if all.Agents[i].AgentID == agentID {
			row = &all.Agents[i]
			break
		}
	}
	if row == nil {
		// 该 id 不是代理商（或已被撤销）—— 返回 404 而不是空对象，免得前端把 0 当真实数据展示。
		response.NotFound(c, "agent not found")
		return
	}
	trend, err := h.repo.GetAgentTrend(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load agent trend: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"stats": row,
		"trend": trend,
	})
}

// AdminAgentBillingSummary 代理商账单汇总（管理员：代理商管理 → 详情 →「账单汇总」）。
// GET /api/v1/admin/agents/:id/billing/summary?period=2026-10
//
// 聚合「代理商本人 + 名下子用户」：用户行（余额 + 区间消费/请求/tokens）、按模型聚合、
// 区间账务流水（入账/出账/消费）。账期按北京时间自然月解析（与用户端账单同口径）；
// 目标不是代理商（或已软删）→ 404，避免前端把空数据当真实汇总展示。
func (h *AgentHandler) AdminAgentBillingSummary(c *gin.Context) {
	agentID, ok := parseAgentIDParam(c)
	if !ok {
		return
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	summary, err := h.repo.GetTenantBillingSummary(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load tenant billing summary: "+err.Error())
		return
	}
	if summary == nil {
		response.NotFound(c, "agent not found")
		return
	}
	// 目标必须是代理商（本人行存在且 role=agent），否则 404
	isAgent := false
	for _, u := range summary.Users {
		if u.IsAgent && u.Role == service.RoleAgent {
			isAgent = true
			break
		}
	}
	if !isAgent {
		response.NotFound(c, "agent not found")
		return
	}
	response.Success(c, gin.H{
		"period_label": label,
		"timezone":     service.BillingTimezoneName,
		"users":        summary.Users,
		"by_model":     summary.ByModel,
		"user_count":   summary.UserCount,
		"total_balance":  summary.TotalBalance,
		"total_consume":  summary.TotalConsume,
		"total_tokens":   summary.TotalTokens,
		"total_requests": summary.TotalRequests,
		"ledger_income":     summary.LedgerIncome,
		"ledger_expense":    summary.LedgerExpense,
		"ledger_consume":    summary.LedgerConsume,
		"ledger_frozen_net": summary.LedgerFrozenNet,
	})
}

// ---------------------------------------------------------------------------
// 代理商自助
// ---------------------------------------------------------------------------

// requireAgent 校验当前登录者确实是代理商，并返回其用户 ID。
func (h *AgentHandler) requireAgent(c *gin.Context) (int64, bool) {
	role, _ := middleware2.GetUserRoleFromContext(c)
	if role != service.RoleAgent {
		response.Error(c, http.StatusForbidden, "agent role required")
		return 0, false
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Error(c, http.StatusUnauthorized, "unauthorized")
		return 0, false
	}
	return subject.UserID, true
}

// AgentOverview 代理商概览。
// GET /api/v1/agent/overview
func (h *AgentHandler) AgentOverview(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	ov, err := h.repo.GetOverview(c.Request.Context(), agentID, start, end)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load overview: "+err.Error())
		return
	}
	response.Success(c, ov)
}

// AgentSubUsers 我的子用户（含区间用量）。
// GET /api/v1/agent/users
func (h *AgentHandler) AgentSubUsers(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	users, err := h.repo.ListSubUsers(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load sub users: "+err.Error())
		return
	}
	response.Success(c, users)
}

// AgentGroups 我的可售模型（白名单分组）——「定价管理」页数据源。
//
// 下发两个倍率：cost_multiplier（供货，**只读**）与 sale_multiplier（售价，可改）。
// 不下发渠道、平台标准价等成本口径明细。
// GET /api/v1/agent/groups
func (h *AgentHandler) AgentGroups(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	groups, err := h.repo.ListAgentGroups(c.Request.Context(), agentID)
	if err != nil {
		response.InternalError(c, "failed to load groups: "+err.Error())
		return
	}
	response.Success(c, groups)
}

// SubUserIDs 解析代理商的可见用户集合（供 AgentTenantScopeGuard 以方法值注入，
// 避免 middleware 反向依赖 repository）。A15-2/3/4 的租户隔离边界即此集合。
func (h *AgentHandler) SubUserIDs(ctx context.Context, agentID int64) ([]int64, error) {
	if h == nil || h.repo == nil {
		return nil, errors.New("agent repository is not configured")
	}
	return h.repo.ListSubUserIDs(ctx, agentID)
}

// AgentUpdateGroupModelPricing 代理商设置**自己**分组的逐模型定价（成本价 + 销售价）。
// PUT /api/v1/agent/group-pricing  {group_id, model_pricing:[...]}
//
// 这是代理商定价的**唯一入口**：条目 shape 与管理员侧定价管理完全一致
// （service.ChannelModelPricing：models / billing_mode / input_price / output_price /
// cost_multiplier / sale_multiplier ...）。成本价 = 标准价 × cost_multiplier、
// 销售价 = 标准价 × sale_multiplier，计费引擎逐笔记账 ⇒ total_cost/actual_cost 即
// 代理商自己的成本与收入，利润看板直接两列相减。
// 仓储层 SQL 强制 owner_agent_id = 本代理商，平台分组的定价不可能经此入口被改。
func (h *AgentHandler) AgentUpdateGroupModelPricing(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	// 请求体**只接受代理商销售倍率**：标准价、条目成本倍率、代理商倍率全是管理端的进货口径，
	// 一律以库里现值 / 管理员配置为准。前端即使多塞 input_price / cost_multiplier 也会被忽略。
	// 2026-10-10 拆分：写条目级 agent_sale_multiplier（代理商销售倍率），与管理员配的
	// sale_multiplier（平台销售倍率）各走各的链、互不覆盖。
	var req struct {
		GroupID   int64 `json:"group_id" binding:"required"`
		Overrides []struct {
			Models            []string `json:"models"`
			AgentSaleMultiplier *float64 `json:"agent_sale_multiplier"`
			// SaleMultiplier 兼容旧前端（拆分前共用一字段）；两者都给时优先 agent_sale_multiplier。
			SaleMultiplier    *float64 `json:"sale_multiplier"`
		} `json:"overrides"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	for i := range req.Overrides {
		for _, sm := range []*float64{req.Overrides[i].AgentSaleMultiplier, req.Overrides[i].SaleMultiplier} {
			if sm != nil && *sm <= 0 {
				response.BadRequest(c, "agent_sale_multiplier must be > 0 when provided")
				return
			}
		}
	}

	ctx := c.Request.Context()
	current, err := h.repo.GetAgentGroupModelPricing(ctx, agentID, req.GroupID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	var entries []service.ChannelModelPricing
	if err := json.Unmarshal(current, &entries); err != nil {
		response.InternalError(c, "failed to parse group model pricing: "+err.Error())
		return
	}

	// 按 models 集合做键（同一分组内模型集合唯一）；只覆盖 agent_sale_multiplier，
	// 并强制 cost_multiplier 为空 ⇒ 成本价 = 标准价（管理员给代理商的价）。
	// sale_multiplier（平台销售倍率）**绝不触碰** —— 那是管理员在「定价管理」里配的。
	overrideByModels := make(map[string]*float64, len(req.Overrides))
	for i := range req.Overrides {
		key := modelsKey(req.Overrides[i].Models)
		if key == "" {
			continue
		}
		asm := req.Overrides[i].AgentSaleMultiplier
		if asm == nil {
			asm = req.Overrides[i].SaleMultiplier // 兼容旧前端
		}
		overrideByModels[key] = asm
	}
	applied := 0
	for i := range entries {
		// 条目成本倍率与平台销售倍率**保持库里原值**（管理端配置的进货/平台售价口径，
		// 代理商无权改、也不该被本接口抹掉）。
		key := modelsKey(entries[i].Models)
		if asm, hit := overrideByModels[key]; hit {
			entries[i].AgentSaleMultiplier = asm
			applied++
		}
	}
	if len(req.Overrides) > 0 && applied == 0 {
		response.BadRequest(c, "no matching model entry in this group")
		return
	}

	raw, err := json.Marshal(entries)
	if err != nil {
		response.InternalError(c, "failed to encode model pricing: "+err.Error())
		return
	}
	if err := h.repo.UpdateAgentGroupModelPricing(ctx, agentID, req.GroupID, raw); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	groups, err := h.repo.ListAgentGroups(ctx, agentID)
	if err != nil {
		response.InternalError(c, "failed to reload groups: "+err.Error())
		return
	}
	response.Success(c, gin.H{"groups": groups})
}

// modelsKey 把模型集合归一化成稳定键（排序 + 逗号连接），用于把前端提交的
// 销售倍率对回库里的条目。空集合返回空串（跳过）。
func modelsKey(models []string) string {
	clean := make([]string, 0, len(models))
	for _, m := range models {
		if t := strings.TrimSpace(m); t != "" {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return ""
	}
	sort.Strings(clean)
	return strings.Join(clean, ",")
}

// AgentDashboard 仪表盘：概览 + 按天趋势 + 模型分布。
// GET /api/v1/agent/dashboard
func (h *AgentHandler) AgentDashboard(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	ctx := c.Request.Context()
	ov, err := h.repo.GetOverview(ctx, agentID, start, end)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load overview: "+err.Error())
		return
	}
	trend, err := h.repo.GetAgentTrend(ctx, agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load trend: "+err.Error())
		return
	}
	models, err := h.repo.GetAgentModelStats(ctx, agentID, start, end, 20)
	if err != nil {
		response.InternalError(c, "failed to load model stats: "+err.Error())
		return
	}
	response.Success(c, gin.H{"overview": ov, "trend": trend, "models": models})
}

// AgentProfit 利润看板。
// GET /api/v1/agent/profit
func (h *AgentHandler) AgentProfit(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	p, err := h.repo.GetAgentProfit(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load profit: "+err.Error())
		return
	}
	response.Success(c, p)
}

// AgentUsage 使用记录（子用户的请求明细，分页）。
// GET /api/v1/agent/usage
func (h *AgentHandler) AgentUsage(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	start, end, err := parseAgentWindow(c)
	if err != nil {
		response.BadRequest(c, "invalid time range: "+err.Error())
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.repo.ListAgentUsage(c.Request.Context(), agentID, start, end, page, pageSize)
	if err != nil {
		response.InternalError(c, "failed to load usage: "+err.Error())
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// AgentOrders 订单管理（其子用户在平台侧的订单，分页）。
// GET /api/v1/agent/orders
func (h *AgentHandler) AgentOrders(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.repo.ListAgentOrders(c.Request.Context(), agentID, page, pageSize)
	if err != nil {
		response.InternalError(c, "failed to load orders: "+err.Error())
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// AgentWallet 代理商钱包：余额构成（自己充值 / 名下用户充值）+ 可分配余额 + 流水分页。
//
// 只读。可分配余额是给子用户充值的**唯一**限额依据，见 repository.AdjustSubUserFromAgentWallet。
// GET /api/v1/agent/wallet?page=&page_size=
func (h *AgentHandler) AgentWallet(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	wallet, err := h.repo.GetAgentWallet(c.Request.Context(), agentID)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load wallet: "+err.Error())
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.repo.ListAgentWalletLedger(c.Request.Context(), agentID, page, pageSize)
	if err != nil {
		response.InternalError(c, "failed to load wallet ledger: "+err.Error())
		return
	}
	response.Success(c, gin.H{
		"balance":             wallet.Balance,
		"allocatable_balance": wallet.AllocatableBalance,
		"self_recharge_total": wallet.SelfRechargeTotal,
		"user_recharge_total": wallet.UserRechargeTotal,
		"allocated_total":     wallet.AllocatedTotal,
		"ledger_items":        rows,
		"ledger_total":        total,
		"ledger_page":         page,
		"ledger_page_size":    pageSize,
	})
}

// AgentAttach 自助归因：带代理商邀请码的用户把自己归入该代理商。
// POST /api/v1/agent/attach  {code}
//
// 一次性写入（仅当尚无归属时生效）；这是「归因」而非「授权」——
// 归属本身不带来任何权限，故允许客户端发起。注册按钮不可用时前端也会调用它。
func (h *AgentHandler) AgentAttach(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	agentID, err := h.repo.AttachByInviteCode(c.Request.Context(), subject.UserID, req.Code)
	if err != nil {
		response.InternalError(c, "failed to attach: "+err.Error())
		return
	}
	response.Success(c, gin.H{"agent_id": agentID, "attached": agentID > 0})
}

// AgentInvitePreview 邀请码落地页展示（公开端点，无需登录）。
// GET /api/v1/agent/invite/:code
func (h *AgentHandler) AgentInvitePreview(c *gin.Context) {
	p, err := h.repo.GetInvitePreview(c.Request.Context(), c.Param("code"))
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "invite code not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load invite: "+err.Error())
		return
	}
	response.Success(c, p)
}

func parseAgentIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "invalid id")
		return 0, false
	}
	return id, true
}
