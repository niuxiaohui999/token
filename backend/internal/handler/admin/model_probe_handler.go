package admin

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"
)

// ModelProbeHandler 提供模型探测的配置、状态与历史查询。
type ModelProbeHandler struct {
	service *service.ModelProbeService
}

// NewModelProbeHandler 创建 handler。
func NewModelProbeHandler(svc *service.ModelProbeService) *ModelProbeHandler {
	return &ModelProbeHandler{service: svc}
}

// GetOverview 返回探测配置 + 每个模型的当前健康状态。
func (h *ModelProbeHandler) GetOverview(c *gin.Context) {
	overview, err := h.service.GetOverview(c.Request.Context())
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, overview)
}

// UpdateConfig 保存探测配置。
func (h *ModelProbeHandler) UpdateConfig(c *gin.Context) {
	var cfg service.ModelProbeConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		response.BadRequest(c, "invalid request body")
		return
	}
	saved, err := h.service.SaveConfig(c.Request.Context(), cfg)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, saved)
}

// RunNow 立即触发一轮探测。同步等待完成，前端按钮上有 loading。
func (h *ModelProbeHandler) RunNow(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Minute)
	defer cancel()
	if err := h.service.ProbeNow(ctx); err != nil {
		response.InternalError(c, err.Error())
		return
	}
	overview, err := h.service.GetOverview(c.Request.Context())
	if err != nil {
		response.Success(c, gin.H{"ok": true})
		return
	}
	response.Success(c, gin.H{"ok": true, "overview": overview})
}

// GetHistory 返回指定模型（留空则全部）最近的探测明细。
func (h *ModelProbeHandler) GetHistory(c *gin.Context) {
	hours := clampQueryInt(c.Query("hours"), 24, 1, 168)
	attempts, err := h.service.ListAttempts(c.Request.Context(), c.Query("model"), time.Duration(hours)*time.Hour)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, gin.H{"attempts": attempts})
}

// SendTestEmail 发一封样例告警邮件，验证 SMTP 与模板。
func (h *ModelProbeHandler) SendTestEmail(c *gin.Context) {
	var body struct {
		Recipients []string `json:"recipients"`
	}
	_ = c.ShouldBindJSON(&body)
	if err := h.service.SendTestEmail(c.Request.Context(), body.Recipients); err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.Success(c, gin.H{"ok": true})
}
