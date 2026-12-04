package admin

import (
	"strings"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// ModelContextWindowHandler 管理端「模型上下文窗口」登记（表 model_context_windows，迁移 261）。
//
// 登记后网关 ChatCompletions 热路径即对该模型做预检：输入单独超窗快速 400，
// 输入+max_tokens 超窗钳制 max_tokens 放行。未登记的模型不受影响。
type ModelContextWindowHandler struct {
	svc *service.ModelContextWindowService
}

// NewModelContextWindowHandler 创建 handler（svc 为 nil 时所有写操作 400、读操作返回空）。
func NewModelContextWindowHandler(svc *service.ModelContextWindowService) *ModelContextWindowHandler {
	return &ModelContextWindowHandler{svc: svc}
}

type UpsertModelContextWindowRequest struct {
	Model           string `json:"model" binding:"required"`
	ContextWindow   int    `json:"context_window" binding:"required,gt=0"`
	MaxOutputTokens *int   `json:"max_output_tokens"` // nil = 不限制；>0 = 硬上限
}

// List 登记列表。
// GET /api/v1/admin/model-context-windows
func (h *ModelContextWindowHandler) List(c *gin.Context) {
	if h.svc == nil {
		response.Success(c, gin.H{"items": []service.ModelContextWindow{}})
		return
	}
	items, err := h.svc.List(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// Upsert 登记/更新一个模型的窗口。
// PUT /api/v1/admin/model-context-windows
func (h *ModelContextWindowHandler) Upsert(c *gin.Context) {
	if h.svc == nil {
		response.BadRequest(c, "model context window service unavailable")
		return
	}
	var req UpsertModelContextWindowRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	model := strings.ToLower(strings.TrimSpace(req.Model))
	if model == "" || len(model) > 255 {
		response.BadRequest(c, "model is required (max 255 chars)")
		return
	}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens <= 0 {
		response.BadRequest(c, "max_output_tokens must be positive when provided")
		return
	}
	if req.MaxOutputTokens != nil && *req.MaxOutputTokens > req.ContextWindow {
		response.BadRequest(c, "max_output_tokens cannot exceed context_window")
		return
	}
	if err := h.svc.Upsert(c.Request.Context(), model, req.ContextWindow, req.MaxOutputTokens); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"model": model})
}

// Delete 删除一个模型的登记（该模型从此不做预检）。
// DELETE /api/v1/admin/model-context-windows/:model
func (h *ModelContextWindowHandler) Delete(c *gin.Context) {
	if h.svc == nil {
		response.BadRequest(c, "model context window service unavailable")
		return
	}
	model := strings.ToLower(strings.TrimSpace(c.Param("model")))
	if model == "" {
		response.BadRequest(c, "model is required")
		return
	}
	// 幂等删除：行不存在也按成功处理（重复点删除不报错）。
	if err := h.svc.Delete(c.Request.Context(), model); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"model": model})
}
