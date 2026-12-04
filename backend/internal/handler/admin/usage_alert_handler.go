package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"
)

// UsageAlertHandler 提供用量金额告警的管理接口。
type UsageAlertHandler struct {
	usageAlertService *service.UsageAlertService
}

func NewUsageAlertHandler(usageAlertService *service.UsageAlertService) *UsageAlertHandler {
	return &UsageAlertHandler{usageAlertService: usageAlertService}
}

func (h *UsageAlertHandler) available(c *gin.Context) bool {
	if h == nil || h.usageAlertService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Usage alert service not available")
		return false
	}
	return true
}

func respondUsageAlertError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrUsageAlertRuleNotFound):
		response.Error(c, http.StatusNotFound, "告警规则不存在")
	case errors.Is(err, service.ErrUsageAlertRuleNameExists):
		response.Error(c, http.StatusConflict, "规则名称已存在")
	case errors.Is(err, service.ErrUsageAlertInvalidRule):
		response.BadRequest(c, "规则参数不合法")
	default:
		response.ErrorFrom(c, err)
	}
}

// ListRules GET /api/v1/admin/usage-alerts/rules
func (h *UsageAlertHandler) ListRules(c *gin.Context) {
	if !h.available(c) {
		return
	}
	rules, err := h.usageAlertService.ListRules(c.Request.Context())
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"rules": rules, "presets": service.RecommendedUsageAlertPresets()})
}

// CreateRule POST /api/v1/admin/usage-alerts/rules
func (h *UsageAlertHandler) CreateRule(c *gin.Context) {
	if !h.available(c) {
		return
	}
	var body service.UsageAlertRule
	if err := c.ShouldBindJSON(&body); err != nil {
		response.BadRequest(c, "请求体格式不正确")
		return
	}
	body.ID = 0
	created, err := h.usageAlertService.CreateRule(c.Request.Context(), &body)
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, created)
}

// UpdateRule PUT /api/v1/admin/usage-alerts/rules/:id
func (h *UsageAlertHandler) UpdateRule(c *gin.Context) {
	if !h.available(c) {
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "规则 ID 不合法")
		return
	}
	var body service.UsageAlertRule
	if err := c.ShouldBindJSON(&body); err != nil {
		response.BadRequest(c, "请求体格式不正确")
		return
	}
	body.ID = id
	updated, err := h.usageAlertService.UpdateRule(c.Request.Context(), &body)
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, updated)
}

// DeleteRule DELETE /api/v1/admin/usage-alerts/rules/:id
func (h *UsageAlertHandler) DeleteRule(c *gin.Context) {
	if !h.available(c) {
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "规则 ID 不合法")
		return
	}
	if err := h.usageAlertService.DeleteRule(c.Request.Context(), id); err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// ListEvents GET /api/v1/admin/usage-alerts/events
func (h *UsageAlertHandler) ListEvents(c *gin.Context) {
	if !h.available(c) {
		return
	}
	limit := 50
	offset := 0
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if raw := strings.TrimSpace(c.Query("offset")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	events, total, err := h.usageAlertService.ListEvents(c.Request.Context(), limit, offset)
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"events": events, "total": total, "limit": limit, "offset": offset})
}

// Preview GET /api/v1/admin/usage-alerts/preview
// 按当前数据试算：不落库、不发信，用于确认阈值是否合理。
func (h *UsageAlertHandler) Preview(c *gin.Context) {
	if !h.available(c) {
		return
	}
	items, err := h.usageAlertService.Preview(c.Request.Context())
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// Check POST /api/v1/admin/usage-alerts/check
// 立即执行一轮评估（正常由后台每 60 秒自动执行）。
func (h *UsageAlertHandler) Check(c *gin.Context) {
	if !h.available(c) {
		return
	}
	if err := h.usageAlertService.EvaluateOnce(c.Request.Context()); err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"checked": true})
}

type usageAlertTestEmailRequest struct {
	Recipients []string `json:"recipients"`
}

// SendTestEmail POST /api/v1/admin/usage-alerts/test-email
func (h *UsageAlertHandler) SendTestEmail(c *gin.Context) {
	if !h.available(c) {
		return
	}
	var body usageAlertTestEmailRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		response.BadRequest(c, "请求体格式不正确")
		return
	}
	recipients := body.Recipients
	if len(recipients) == 0 {
		defaults, err := h.usageAlertService.GetDefaultRecipients(c.Request.Context())
		if err == nil {
			recipients = defaults
		}
	}
	if len(recipients) == 0 {
		response.BadRequest(c, "请先填写收件人邮箱")
		return
	}
	if err := h.usageAlertService.SendTestEmail(c.Request.Context(), recipients); err != nil {
		response.Error(c, http.StatusBadGateway, "测试邮件发送失败："+err.Error())
		return
	}
	response.Success(c, gin.H{"sent": true, "recipients": recipients})
}

// GetDefaultRecipients GET /api/v1/admin/usage-alerts/defaults
func (h *UsageAlertHandler) GetDefaultRecipients(c *gin.Context) {
	if !h.available(c) {
		return
	}
	recipients, err := h.usageAlertService.GetDefaultRecipients(c.Request.Context())
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"recipients": recipients})
}

type usageAlertDefaultRecipientsRequest struct {
	Recipients []string `json:"recipients"`
}

// UpdateDefaultRecipients PUT /api/v1/admin/usage-alerts/defaults
func (h *UsageAlertHandler) UpdateDefaultRecipients(c *gin.Context) {
	if !h.available(c) {
		return
	}
	var body usageAlertDefaultRecipientsRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		response.BadRequest(c, "请求体格式不正确")
		return
	}
	if err := h.usageAlertService.SetDefaultRecipients(c.Request.Context(), body.Recipients); err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"recipients": body.Recipients})
}

// ApplyPresets POST /api/v1/admin/usage-alerts/presets
// 一键补齐推荐的 9 条规则（3 窗口 × 3 维度），同名规则跳过。
func (h *UsageAlertHandler) ApplyPresets(c *gin.Context) {
	if !h.available(c) {
		return
	}
	created, err := h.usageAlertService.ApplyRecommendedPresets(c.Request.Context())
	if err != nil {
		respondUsageAlertError(c, err)
		return
	}
	response.Success(c, gin.H{"created": created, "count": len(created)})
}
