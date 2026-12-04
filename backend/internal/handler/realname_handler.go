package handler

import (
	"strconv"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// RealnameHandler 实名认证（骨架实现）。
//
// 用户侧与管理员侧端点放在同一个 handler 内：管理员端点由 admin 路由单独挂载并受
// adminAuth 保护。这样做是为了避开 admin.Handlers 那个超长参数列表，降低接线面。
type RealnameHandler struct {
	service *service.RealnameService
}

// NewRealnameHandler 构造 handler。
func NewRealnameHandler(svc *service.RealnameService) *RealnameHandler {
	return &RealnameHandler{service: svc}
}

// GetStatus 返回当前用户的实名状态。
// GET /api/v1/user/realname
//
// 前端据此决定是否展示认证入口、以及在充值页提示需要先实名。
func (h *RealnameHandler) GetStatus(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	response.Success(c, h.service.Status(c.Request.Context(), subject.UserID))
}

// SubmitRealnameRequest 提交实名信息的请求体。
//
// 备注：姓名与证件号仅在本请求生命周期内存在，不落库、不写日志。
type SubmitRealnameRequest struct {
	RealName string `json:"real_name" binding:"required"`
	IDNumber string `json:"id_number" binding:"required"`
}

// Submit 提交实名认证。
// POST /api/v1/user/realname
func (h *RealnameHandler) Submit(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req SubmitRealnameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	status, err := h.service.Submit(
		c.Request.Context(),
		subject.UserID,
		req.RealName,
		req.IDNumber,
		realnameRequestID(c),
		c.ClientIP(),
		c.GetHeader("User-Agent"),
	)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, status)
}

// ListMyRecords 返回当前用户自己的核验记录（不含 PII）。
// GET /api/v1/user/realname/records
func (h *RealnameHandler) ListMyRecords(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	limit := parseRealnameLimit(c.Query("limit"), 20)
	records, err := h.service.ListUserVerifications(c.Request.Context(), subject.UserID, limit)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": records})
}

// AdminGetConfig 读取实名认证配置（凭据脱敏）。
// GET /api/v1/admin/realname/config
func (h *RealnameHandler) AdminGetConfig(c *gin.Context) {
	response.Success(c, h.service.GetConfigView(c.Request.Context()))
}

// AdminUpdateConfigRequest 管理端写入配置的请求体。
//
// access_key / secret_key 留空表示**保留旧值**（前端回显的是掩码，不能拿掩码覆盖真值）。
type AdminUpdateConfigRequest struct {
	Enabled           *bool   `json:"enabled"`
	EnforceOnRecharge *bool   `json:"enforce_on_recharge"`
	Provider          *string `json:"provider"`
	AccessKey         *string `json:"access_key"`
	SecretKey         *string `json:"secret_key"`
	Region            *string `json:"region"`
	Endpoint          *string `json:"endpoint"`
	TimeoutSeconds    *int    `json:"timeout_seconds"`
}

// AdminUpdateConfig 写入实名认证配置。
// PUT /api/v1/admin/realname/config
func (h *RealnameHandler) AdminUpdateConfig(c *gin.Context) {
	var req AdminUpdateConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	ctx := c.Request.Context()
	// 以现有配置为基底做局部更新，未提交的字段保持原值。
	current := h.service.GetConfig(ctx)
	next := current
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	if req.EnforceOnRecharge != nil {
		next.EnforceOnRecharge = *req.EnforceOnRecharge
	}
	if req.Provider != nil {
		next.Provider = *req.Provider
	}
	if req.AccessKey != nil {
		next.AccessKey = *req.AccessKey
	}
	if req.SecretKey != nil {
		next.SecretKey = *req.SecretKey
	}
	if req.Region != nil {
		next.Region = *req.Region
	}
	if req.Endpoint != nil {
		next.Endpoint = *req.Endpoint
	}
	if req.TimeoutSeconds != nil {
		next.TimeoutSeconds = *req.TimeoutSeconds
	}
	view, err := h.service.UpdateConfig(ctx, next)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}

// AdminListRecords 查询核验记录（不含 PII）。
// GET /api/v1/admin/realname/records
func (h *RealnameHandler) AdminListRecords(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status"))
	userID := parseRealnameInt64(c.Query("user_id"))
	limit := parseRealnameLimit(c.Query("limit"), 50)
	offset := int(parseRealnameInt64(c.Query("offset")))
	records, err := h.service.ListVerifications(c.Request.Context(), status, userID, limit, offset)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": records})
}

// realnameRequestID 取请求标识用于核验记录关联。取不到则为空。
func realnameRequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	for _, header := range []string{"X-Request-Id", "X-Client-Request-Id"} {
		if v := strings.TrimSpace(c.GetHeader(header)); v != "" {
			return v
		}
	}
	return ""
}

// parseRealnameLimit 解析分页大小，带上下限钳制。
func parseRealnameLimit(raw string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v <= 0 {
		return fallback
	}
	if v > 200 {
		return 200
	}
	return v
}

// parseRealnameInt64 解析非负整数，失败返回 0。
func parseRealnameInt64(raw string) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}
