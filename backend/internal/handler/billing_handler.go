package handler

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// BillingHandler 提供用户端的「我的账单」能力：
// 余额明细账、账期对账单、多维拆分账单，以及各自的 CSV 导出。
//
// 口径约定（与产品确认）：
//   - 账期一律按北京时间（Asia/Shanghai）切分；
//   - 金额只露用户实付（actual_cost 口径），不露平台成本账；
//   - 导出统一走服务端生成 CSV，不再让前端按页循环拉全量拼字符串。
type BillingHandler struct {
	billingService *service.BalanceLedgerService
	// exportJobs 导出记录归档（可为 nil：归档是 best-effort，不阻断下载）
	exportJobs *service.ExportJobService
	// agentOwnership 代理商子用户校验（管理端账单查看的租户边界；可为 nil，则 agent 请求 fail-closed）
	agentOwnership agentSubUserChecker
}

// NewBillingHandler 构造账单 handler。
func NewBillingHandler(billingService *service.BalanceLedgerService, exportJobs *service.ExportJobService, agentOwnership agentSubUserChecker) *BillingHandler {
	return &BillingHandler{billingService: billingService, exportJobs: exportJobs, agentOwnership: agentOwnership}
}

// ListBalanceLedger 余额明细账（账户明细账）。
// GET /api/v1/billing/ledger
func (h *BillingHandler) ListBalanceLedger(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	filter, err := parseBalanceLedgerFilter(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	page, pageSize := response.ParsePagination(c)
	rows, total, err := h.billingService.List(c.Request.Context(), subject.UserID, filter, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, rows, total, page, pageSize)
}

// ExportBalanceLedger 导出余额明细账。
// GET /api/v1/billing/ledger/export
func (h *BillingHandler) ExportBalanceLedger(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	filter, err := parseBalanceLedgerFilter(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	rows, err := h.billingService.ListAll(c.Request.Context(), subject.UserID, filter)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	records := make([][]string, 0, len(rows))
	for _, row := range rows {
		records = append(records, []string{
			row.CreatedAt.In(service.BillingLocation()).Format("2006-01-02 15:04:05"),
			row.KindLabel,
			service.BalanceLedgerCategoryLabel(row.Category),
			formatAmount(row.Amount),
			formatOptionalAmount(row.BalanceAfter),
			row.RefNo,
			row.Note,
		})
	}
	h.serveCSV(c, subject.UserID, service.ExportKindLedger, map[string]string{
		"period":   strings.TrimSpace(c.Query("period")),
		"category": filter.Category,
		"keyword":  filter.Keyword,
	}, "account_ledger.csv",
		[]string{"时间", "类型", "账务大类", "金额(USD)", "变动后余额", "关联单号", "备注"},
		records)
}

// GetStatement 账期对账单。
// GET /api/v1/billing/statement?period=2026-10
func (h *BillingHandler) GetStatement(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.billingService.Statement(c.Request.Context(), subject.UserID, start, end, label)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, statement)
}

// ExportStatement 导出账期对账单（汇总 + 按类型 + 按模型）。
// GET /api/v1/billing/statement/export?period=2026-10
func (h *BillingHandler) ExportStatement(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	statement, err := h.billingService.Statement(c.Request.Context(), subject.UserID, start, end, label)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	records := make([][]string, 0, 16+len(statement.ByKind)+len(statement.ByModel))
	records = append(records,
		[]string{"账期", statement.PeriodLabel},
		[]string{"时区", statement.Timezone},
		[]string{"期初余额", formatAmount(statement.OpeningBalance)},
		[]string{"本期入账", formatAmount(statement.Income)},
		[]string{"本期出账", formatAmount(statement.Expense)},
		[]string{"本期消费", formatAmount(statement.Consume)},
		[]string{"期末余额", formatAmount(statement.ClosingBalance)},
		[]string{"当前余额", formatAmount(statement.CurrentBalance)},
		[]string{"", ""},
		[]string{"—— 按类型 ——", ""},
	)
	for _, item := range statement.ByKind {
		records = append(records, []string{item.KindLabel, formatAmount(item.Amount)})
	}
	records = append(records, []string{"", ""}, []string{"—— 按模型消费 ——", "金额(USD)"})
	for _, item := range statement.ByModel {
		records = append(records, []string{item.Label, formatAmount(item.ActualCost)})
	}
	h.serveCSV(c, subject.UserID, service.ExportKindStatement, map[string]string{
		"period": label,
	}, "statement_"+sanitizeFilenamePart(label)+".csv", []string{"项目", "值"}, records)
}

// GetBreakdown 多维拆分账单。
// GET /api/v1/billing/breakdown?dimension=model&period=2026-10
func (h *BillingHandler) GetBreakdown(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	dimension := strings.TrimSpace(c.Query("dimension"))
	if dimension == "" {
		dimension = service.BillDimensionModel
	}
	start, end, _, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	rows, err := h.billingService.Breakdown(c.Request.Context(), subject.UserID, dimension, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"dimension":  dimension,
		"start_time": start.In(service.BillingLocation()).Format(time.RFC3339),
		"end_time":   end.In(service.BillingLocation()).Format(time.RFC3339),
		"timezone":   service.BillingTimezoneName,
		"items":      rows,
	})
}

// ExportBreakdown 导出多维拆分账单。
// GET /api/v1/billing/breakdown/export?dimension=model&period=2026-10
func (h *BillingHandler) ExportBreakdown(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	dimension := strings.TrimSpace(c.Query("dimension"))
	if dimension == "" {
		dimension = service.BillDimensionModel
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	rows, err := h.billingService.Breakdown(c.Request.Context(), subject.UserID, dimension, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	dimensionLabel := map[string]string{
		service.BillDimensionModel:  "模型",
		service.BillDimensionAPIKey: "API Key",
		service.BillDimensionGroup:  "分组",
	}[dimension]
	if dimensionLabel == "" {
		dimensionLabel = dimension
	}

	records := make([][]string, 0, len(rows))
	for _, row := range rows {
		records = append(records, []string{
			dimensionLabel,
			row.Label,
			strconv.FormatInt(row.Requests, 10),
			strconv.FormatInt(row.InputTokens, 10),
			strconv.FormatInt(row.OutputTokens, 10),
			strconv.FormatInt(row.CacheCreationTokens, 10),
			strconv.FormatInt(row.CacheReadTokens, 10),
			formatAmount(row.ActualCost),
		})
	}
	h.serveCSV(c, subject.UserID, service.ExportKindBreakdown, map[string]string{
		"period":    label,
		"dimension": dimension,
	}, "billing_by_"+dimension+"_"+sanitizeFilenamePart(label)+".csv",
		[]string{"维度", "名称", "请求数", "输入Token", "输出Token", "缓存写Token", "缓存读Token", "实付金额(USD)"},
		records)
}

// GetRunningBills 流水账单：按 (北京时间自然日 × 模型) 出带编号的账单行。
// GET /api/v1/billing/bills?period=2026-10
func (h *BillingHandler) GetRunningBills(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	start, end, _, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	records, err := h.billingService.RunningBills(c.Request.Context(), subject.UserID, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"items": records,
		"count": len(records),
	})
}

// ExportRunningBills 流水账单 CSV 导出。
// GET /api/v1/billing/bills/export?period=2026-10
func (h *BillingHandler) ExportRunningBills(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	start, end, label, err := resolveBillingPeriodFromRequest(c)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	records, err := h.billingService.RunningBills(c.Request.Context(), subject.UserID, start, end)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}

	rows := make([][]string, 0, len(records))
	for _, r := range records {
		rows = append(rows, []string{
			r.BillNo,
			r.Day,
			r.Model,
			strconv.FormatInt(r.Requests, 10),
			strconv.FormatInt(r.InputTokens, 10),
			strconv.FormatInt(r.OutputTokens, 10),
			strconv.FormatInt(r.CacheCreationTokens, 10),
			strconv.FormatInt(r.CacheReadTokens, 10),
			formatAmount(r.ActualCost),
			r.StatusLabel,
		})
	}
	h.serveCSV(c, subject.UserID, service.ExportKindBills, map[string]string{
		"period": label,
	}, "running_bills_"+sanitizeFilenamePart(label)+".csv",
		[]string{"账单编号", "账单日期", "模型", "请求数", "输入Token", "输出Token", "缓存写Token", "缓存读Token", "实付金额(USD)", "状态"},
		rows)
}

// ── 导出记录 ────────────────────────────────────────────────────────────

// ListExportJobs 导出记录列表（分页，时间倒序）。
// GET /api/v1/billing/exports
func (h *BillingHandler) ListExportJobs(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	if h.exportJobs == nil {
		response.Success(c, gin.H{"items": []any{}, "total": 0, "page": 1, "page_size": 20, "pages": 1})
		return
	}
	page, pageSize := response.ParsePagination(c)
	jobs, total, err := h.exportJobs.List(c.Request.Context(), subject.UserID, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, jobs, total, page, pageSize)
}

// DownloadExportJob 下载一条导出记录的文件（校验归属与有效期）。
// GET /api/v1/billing/exports/:id/download
func (h *BillingHandler) DownloadExportJob(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "导出记录 ID 无效")
		return
	}
	if h.exportJobs == nil {
		response.ErrorFrom(c, service.ErrExportExpired)
		return
	}
	job, absPath, err := h.exportJobs.Open(c.Request.Context(), subject.UserID, id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.Header("Content-Disposition", "attachment; filename="+job.FileName)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.File(absPath)
}

// DeleteExportJob 删除一条导出记录及其产物。
// DELETE /api/v1/billing/exports/:id
func (h *BillingHandler) DeleteExportJob(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "导出记录 ID 无效")
		return
	}
	if h.exportJobs == nil {
		response.ErrorFrom(c, service.ErrExportExpired)
		return
	}
	if err := h.exportJobs.Delete(c.Request.Context(), subject.UserID, id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// parseBalanceLedgerFilter 解析明细账过滤条件。
func parseBalanceLedgerFilter(c *gin.Context) (service.BalanceLedgerFilter, error) {
	filter := service.BalanceLedgerFilter{
		Category: strings.TrimSpace(c.Query("category")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
	}
	for _, raw := range strings.Split(c.Query("kind"), ",") {
		if kind := strings.TrimSpace(raw); kind != "" {
			filter.Kinds = append(filter.Kinds, kind)
		}
	}
	if filter.Category != "" {
		switch filter.Category {
		case service.BalanceLedgerCategoryIncome, service.BalanceLedgerCategoryExpense,
			service.BalanceLedgerCategoryConsume, service.BalanceLedgerCategoryFrozen:
		default:
			return filter, fmt.Errorf("category 参数无效：%s", filter.Category)
		}
	}
	// 优先 period；否则 start_time / end_time。
	if period := strings.TrimSpace(c.Query("period")); period != "" {
		start, end, _, err := service.ResolveBillingPeriod(period, "", "", time.Now())
		if err != nil {
			return filter, err
		}
		filter.StartTime = &start
		filter.EndTime = &end
		return filter, nil
	}
	if raw := strings.TrimSpace(c.Query("start_time")); raw != "" {
		parsed, err := service.ParseBillingTime(raw)
		if err != nil {
			return filter, fmt.Errorf("start_time 参数无效：%w", err)
		}
		filter.StartTime = &parsed
	}
	if raw := strings.TrimSpace(c.Query("end_time")); raw != "" {
		parsed, err := service.ParseBillingTime(raw)
		if err != nil {
			return filter, fmt.Errorf("end_time 参数无效：%w", err)
		}
		// 账期统一按左闭右开处理：只给日期时补到当天 23:59:59.999…
		if len(raw) == len("2006-01-02") {
			parsed = parsed.AddDate(0, 0, 1)
		}
		filter.EndTime = &parsed
	}
	return filter, nil
}

func resolveBillingPeriodFromRequest(c *gin.Context) (time.Time, time.Time, string, error) {
	return service.ResolveBillingPeriod(
		c.Query("period"),
		c.Query("start_time"),
		c.Query("end_time"),
		time.Now(),
	)
}

// writeBillingCSV 把行集渲染成 CSV 字节流（带 UTF-8 BOM）。
//
// 前置 BOM：否则 Excel 按本地代码页解析，中文列名与备注会乱码。
func renderBillingCSV(header []string, records [][]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")

	writer := csv.NewWriter(&buf)
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	for _, record := range records {
		if err := writer.Write(record); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// serveCSV 生成 CSV → 归档到「导出记录」→ 下发下载。
//
// 归档是 best-effort：失败只记日志，绝不阻断下载 —— 用户拿到文件优先，
// 记录缺失下次导出会补上。归档成功时「导出记录」页即可看到本次下载。
func (h *BillingHandler) serveCSV(c *gin.Context, userID int64, kind string, params map[string]string, filename string, header []string, records [][]string) {
	content, err := renderBillingCSV(header, records)
	if err != nil {
		response.InternalError(c, "生成导出文件失败："+err.Error())
		return
	}
	if h.exportJobs != nil {
		if _, err := h.exportJobs.Archive(c.Request.Context(), userID, kind, filename, content, int64(len(records)), params); err != nil {
			logger.LegacyPrintf("handler.billing", "[Export] archive failed: user_id=%d kind=%s file=%s err=%v", userID, kind, filename, err)
		}
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", content)
}

// formatAmount 输出固定 8 位小数的金额，便于 Excel 直接参与计算。
func formatAmount(value float64) string {
	return strconv.FormatFloat(value, 'f', 8, 64)
}

func formatOptionalAmount(value *float64) string {
	if value == nil {
		return ""
	}
	return formatAmount(*value)
}

func sanitizeFilenamePart(value string) string {
	replacer := strings.NewReplacer(
		" ", "_", "/", "-", "\\", "-", ":", "", "~", "-",
	)
	return replacer.Replace(strings.TrimSpace(value))
}
