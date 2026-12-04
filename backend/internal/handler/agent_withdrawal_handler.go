package handler

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/repository"

	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// 代理商出款与月度结算（0.6.76，迁移 262）。
//
// 出款状态机：pending（已申请，钱已扣出余额）→ approved → paid；pending → rejected（退回余额）。
// 结算单：按业务月（UTC+8 自然月）汇总钱包流水与子用户消费，支持 CSV 导出对账。

// agentSettlementTZ 业务月切分时区：中国业务，固定 UTC+8。
var agentSettlementTZ = time.FixedZone("CST", 8*3600)

// parseAgentSettlementMonth 解析 ?month=YYYY-MM（缺省当前月），返回该月 [start, end) 的 UTC 时间。
func parseAgentSettlementMonth(c *gin.Context) (month string, start, end time.Time, err error) {
	now := time.Now().In(agentSettlementTZ)
	if v := strings.TrimSpace(c.Query("month")); v != "" {
		t, perr := time.ParseInLocation("2006-01", v, agentSettlementTZ)
		if perr != nil {
			return "", time.Time{}, time.Time{}, errors.New("month must be YYYY-MM")
		}
		month = t.Format("2006-01")
		start = t.UTC()
		end = t.AddDate(0, 1, 0).UTC()
		return month, start, end, nil
	}
	month = now.Format("2006-01")
	start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, agentSettlementTZ).UTC()
	end = start.AddDate(0, 1, 0)
	return month, start, end, nil
}

// agentSettlementKindLabel 结算单明细类型中文标签（CSV 对账用）。
var agentSettlementKindLabel = map[string]string{
	"self_recharge":      "自己充值",
	"user_recharge":      "子用户充值",
	"allocate":           "分配给子用户",
	"reclaim":            "扣回子用户",
	"withdrawal":         "出款",
	"withdrawal_pending": "出款（待审批）",
	"withdrawal_refund":  "出款退回",
}

func agentSettlementKindCN(kind string) string {
	if v, ok := agentSettlementKindLabel[kind]; ok {
		return v
	}
	return kind
}

// buildAgentSettlementCSV 结算单 CSV（BOM 前置，Excel 打开中文不乱码）。
// 结构：前两行为月度汇总，随后是明细（类型/时间/对象/金额/说明）。
func buildAgentSettlementCSV(agentEmail, month string, summary *repository.AgentSettlement, rows []repository.AgentSettlementRow) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM，Excel 中文不乱码
	writeCSVLine := func(cols ...string) {
		for i, col := range cols {
			if i > 0 {
				b.WriteByte(',')
			}
			col = strings.ReplaceAll(strings.ReplaceAll(col, "\n", " "), "\"", "\"\"")
			b.WriteByte('"')
			b.WriteString(col)
			b.WriteByte('"')
		}
		b.WriteByte('\n')
	}
	fmtF := func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
	writeCSVLine("代理商", agentEmail, "月份", month)
	writeCSVLine("自己充值", fmtF(summary.SelfRecharge), "子用户充值", fmtF(summary.SubUserRecharge),
		"分配给子用户", fmtF(summary.Allocated), "扣回", fmtF(summary.Reclaimed))
	writeCSVLine("当月出款(已审批)", fmtF(summary.WithdrawalsPaid),
		"子用户消费(实付)", fmtF(summary.SubUserConsumeActual),
		"子用户消费(成本)", fmtF(summary.SubUserConsumeCost),
		"子用户数", strconv.FormatInt(summary.SubUserCount, 10))
	writeCSVLine("当前余额", fmtF(summary.CurrentBalance),
		"当前可分配", fmtF(summary.CurrentAllocatable),
		"自己充值累计", fmtF(summary.SelfRechargeTotal),
		"子用户充值累计", fmtF(summary.UserRechargeTotal))
	writeCSVLine("")
	writeCSVLine("类型", "时间", "对象", "金额", "说明")
	for _, r := range rows {
		writeCSVLine(agentSettlementKindCN(r.Kind), r.Time.In(agentSettlementTZ).Format("2006-01-02 15:04"),
			r.Party, fmtF(r.Amount), r.Note)
	}
	return b.Bytes()
}

// sendAgentSettlementCSV 输出结算单 CSV 响应（含 sanitize 后的文件名）。
func sendAgentSettlementCSV(c *gin.Context, agentName, month string, data []byte) {
	name := strings.TrimSpace(agentName)
	if name == "" {
		name = "agent"
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r >= 0x4e00 && r <= 0x9fff: // 中文保留
			return r
		default:
			return '_'
		}
	}, name)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=agent_settlement_%s_%s.csv", name, month))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

// ---------------------------------------------------------------------------
// 代理商门户
// ---------------------------------------------------------------------------

// AgentWithdrawalRequest 代理商发起出款申请（申请即扣余额）。
// POST /api/v1/agent/wallet/withdrawals  {"amount":100, "note":"11月货款"}
func (h *AgentHandler) AgentWithdrawalRequest(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	var req struct {
		Amount float64 `json:"amount" binding:"required,gt=0"`
		Note   string  `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if len(req.Note) > 500 {
		response.BadRequest(c, "note too long")
		return
	}
	w, err := h.repo.RequestAgentWithdrawal(c.Request.Context(), agentID, req.Amount, req.Note)
	if errors.Is(err, repository.ErrAgentBalanceInsufficient) {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to request withdrawal: "+err.Error())
		return
	}
	response.Success(c, w)
}

// AgentWithdrawals 自己的出款单分页。
// GET /api/v1/agent/wallet/withdrawals?status=&page=&page_size=
func (h *AgentHandler) AgentWithdrawals(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.repo.ListAgentWithdrawals(c.Request.Context(), agentID, strings.TrimSpace(c.Query("status")), page, pageSize)
	if err != nil {
		response.InternalError(c, "failed to list withdrawals: "+err.Error())
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// AgentSettlement 自己的月度结算（汇总 + 明细）。
// GET /api/v1/agent/settlement?month=YYYY-MM
func (h *AgentHandler) AgentSettlement(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	h.serveSettlement(c, agentID)
}

// AgentSettlementExport 自己的月度结算 CSV。
// GET /api/v1/agent/settlement/export?month=YYYY-MM
func (h *AgentHandler) AgentSettlementExport(c *gin.Context) {
	agentID, ok := h.requireAgent(c)
	if !ok {
		return
	}
	h.serveSettlementCSV(c, agentID)
}

// serveSettlement 结算汇总+明细（门户/管理端共用）。
func (h *AgentHandler) serveSettlement(c *gin.Context, agentID int64) {
	month, start, end, err := parseAgentSettlementMonth(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	summary, err := h.repo.GetAgentSettlement(c.Request.Context(), agentID, start, end)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load settlement: "+err.Error())
		return
	}
	summary.Month = month
	rows, err := h.repo.ListAgentSettlementRows(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load settlement rows: "+err.Error())
		return
	}
	response.Success(c, gin.H{"summary": summary, "rows": rows})
}

func (h *AgentHandler) serveSettlementCSV(c *gin.Context, agentID int64) {
	month, start, end, err := parseAgentSettlementMonth(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	summary, err := h.repo.GetAgentSettlement(c.Request.Context(), agentID, start, end)
	if errors.Is(err, repository.ErrAgentNotFound) {
		response.NotFound(c, "agent not found")
		return
	}
	if err != nil {
		response.InternalError(c, "failed to load settlement: "+err.Error())
		return
	}
	rows, err := h.repo.ListAgentSettlementRows(c.Request.Context(), agentID, start, end)
	if err != nil {
		response.InternalError(c, "failed to load settlement rows: "+err.Error())
		return
	}
	agentEmail := ""
	// GetAgent 需要时间窗参数（这里只要邮箱，窗口给个近 1 小时，tokens/sales 不用）
	if agent, aerr := h.repo.GetAgent(c.Request.Context(), agentID, time.Now().Add(-time.Hour), time.Now()); aerr == nil && agent != nil {
		agentEmail = agent.Email
	}
	sendAgentSettlementCSV(c, agentEmail, month, buildAgentSettlementCSV(agentEmail, month, summary, rows))
}

// ---------------------------------------------------------------------------
// 管理端
// ---------------------------------------------------------------------------

// AdminAgentWithdrawals 全部出款单分页（审批工作台数据源）。
// GET /api/v1/admin/agents/withdrawals?status=&agent_id=&page=&page_size=
// agent_id 可空：传了则只看该代理商的出款单（代理商详情页用）。
func (h *AgentHandler) AdminAgentWithdrawals(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	var agentID int64
	if v := strings.TrimSpace(c.Query("agent_id")); v != "" {
		if id, perr := strconv.ParseInt(v, 10, 64); perr == nil && id > 0 {
			agentID = id
		}
	}
	rows, total, err := h.repo.ListAdminAgentWithdrawals(c.Request.Context(), agentID, strings.TrimSpace(c.Query("status")), page, pageSize)
	if err != nil {
		response.InternalError(c, "failed to list withdrawals: "+err.Error())
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// transitionAdminAgentWithdrawal 审批动作共用的骨架：取操作人 → 调仓储 → 映射错误。
func (h *AgentHandler) transitionAdminAgentWithdrawal(c *gin.Context, target, reason, paidNote string) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Error(c, http.StatusUnauthorized, "unauthorized")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "invalid withdrawal id")
		return
	}
	w, terr := h.repo.TransitionAgentWithdrawal(c.Request.Context(), id, subject.UserID, target, reason, paidNote)
	if errors.Is(terr, repository.ErrWithdrawalNotFound) {
		response.NotFound(c, "withdrawal not found")
		return
	}
	if errors.Is(terr, repository.ErrWithdrawalBadStatus) {
		response.Error(c, http.StatusConflict, "withdrawal is not in a state that allows this operation")
		return
	}
	if terr != nil {
		response.InternalError(c, "failed to transition withdrawal: "+terr.Error())
		return
	}
	response.Success(c, w)
}

// AdminAgentWithdrawalApprove 审批通过（pending → approved，等待线下转账）。
// POST /api/v1/admin/agents/withdrawals/:id/approve
func (h *AgentHandler) AdminAgentWithdrawalApprove(c *gin.Context) {
	h.transitionAdminAgentWithdrawal(c, repository.AgentWithdrawalApproved, "", "")
}

// AdminAgentWithdrawalReject 驳回（pending → rejected，同事务退回余额）。
// POST /api/v1/admin/agents/withdrawals/:id/reject  {"reason":"..."}
func (h *AgentHandler) AdminAgentWithdrawalReject(c *gin.Context) {
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req) // reason 可缺省
	if len(req.Reason) > 500 {
		response.BadRequest(c, "reason too long")
		return
	}
	h.transitionAdminAgentWithdrawal(c, repository.AgentWithdrawalRejected, req.Reason, "")
}

// AdminAgentWithdrawalPay 标记已转账（approved → paid）。
// POST /api/v1/admin/agents/withdrawals/:id/pay  {"paid_note":"招商银行 ...1234"}
func (h *AgentHandler) AdminAgentWithdrawalPay(c *gin.Context) {
	var req struct {
		PaidNote string `json:"paid_note"`
	}
	_ = c.ShouldBindJSON(&req) // paid_note 可缺省
	if len(req.PaidNote) > 500 {
		response.BadRequest(c, "paid_note too long")
		return
	}
	h.transitionAdminAgentWithdrawal(c, repository.AgentWithdrawalPaid, "", req.PaidNote)
}

// AdminAgentSettlement 管理端查看某代理商月度结算。
// GET /api/v1/admin/agents/:id/settlement?month=YYYY-MM
func (h *AgentHandler) AdminAgentSettlement(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "invalid agent id")
		return
	}
	h.serveSettlement(c, id)
}

// AdminAgentSettlementExport 管理端导出某代理商月度结算 CSV。
// GET /api/v1/admin/agents/:id/settlement/export?month=YYYY-MM
func (h *AgentHandler) AdminAgentSettlementExport(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "invalid agent id")
		return
	}
	h.serveSettlementCSV(c, id)
}
