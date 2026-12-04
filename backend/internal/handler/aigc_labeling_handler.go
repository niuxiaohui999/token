package handler

import (
	"context"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// AIGCLabelingHandler 生成合成内容标识配置（服务提供者编码占位）。
//
// 管理端（读写）与公开只读端点放在同一个 handler 内：管理端端点由 admin 路由
// 单独挂载并受 adminAuth 保护，公开端点由 routes/aigc.go 免认证挂载。
type AIGCLabelingHandler struct {
	service *service.AIGCLabelingService
}

// NewAIGCLabelingHandler 构造 handler。
func NewAIGCLabelingHandler(svc *service.AIGCLabelingService) *AIGCLabelingHandler {
	return &AIGCLabelingHandler{service: svc}
}

// GetLabelInfo 免认证返回服务提供者信息。
// GET /api/v1/aigc-labeling/info
//
// 用途：协议页 / 页脚等位置公示服务提供者编码（属应公示信息）。
// 未配置时返回空值 + configured=false，前端据此决定是否展示。
func (h *AIGCLabelingHandler) GetLabelInfo(c *gin.Context) {
	response.Success(c, h.service.LabelInfo(c.Request.Context()))
}

// DeliveryLabel 交付通道标识取值入口（供网关中间件 AIGCLabelingHeader 使用）。
//
// 与 middleware.AIGCLabelSource 结构化对应 —— 双方无需互相 import。
// **nil 安全**：未接线或服务未初始化时返回 ok=false，中间件退化为空操作。
func (h *AIGCLabelingHandler) DeliveryLabel(ctx context.Context) (service.AIGCDeliveryLabel, bool) {
	if h == nil || h.service == nil {
		return service.AIGCDeliveryLabel{}, false
	}
	return h.service.DeliveryLabel(ctx)
}

// AdminGetConfig 读取标识配置。
// GET /api/v1/admin/aigc-labeling/config
func (h *AIGCLabelingHandler) AdminGetConfig(c *gin.Context) {
	response.Success(c, h.service.GetConfigView(c.Request.Context()))
}

// AdminUpdateAIGCLabelingConfigRequest 管理端写入配置的请求体。
//
// 用指针区分「未提交」与「提交空串」：备案号尚未下发时，清空是合法操作。
type AdminUpdateAIGCLabelingConfigRequest struct {
	ProviderCode *string `json:"provider_code"`
	ProviderName *string `json:"provider_name"`
}

// AdminUpdateConfig 写入标识配置。
// PUT /api/v1/admin/aigc-labeling/config
func (h *AIGCLabelingHandler) AdminUpdateConfig(c *gin.Context) {
	var req AdminUpdateAIGCLabelingConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	ctx := c.Request.Context()
	// 以现有配置为基底做局部更新，未提交的字段保持原值。
	next := h.service.GetConfig(ctx)
	if req.ProviderCode != nil {
		next.ProviderCode = *req.ProviderCode
	}
	if req.ProviderName != nil {
		next.ProviderName = *req.ProviderName
	}
	view, err := h.service.UpdateConfig(ctx, next)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}
