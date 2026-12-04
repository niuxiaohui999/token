package routes

import (
	"github.com/smarttoken-foundry/stf/internal/handler"
	"github.com/smarttoken-foundry/stf/internal/server/middleware"

	"github.com/gin-gonic/gin"
)

// RegisterAIGCLabelingRoutes 注册生成合成内容标识的公开只读路由。
//
// 免认证：服务提供者编码属于应公示信息，协议页在未登录状态下也要能读到。
// 只读、无副作用，因此仅挂公开 IP 限流。
func RegisterAIGCLabelingRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	panelRateLimiter *middleware.PanelRateLimiter,
) {
	aigc := v1.Group("/aigc-labeling")
	aigc.Use(panelRateLimiter.PublicIP())
	{
		aigc.GET("/info", h.AIGCLabeling.GetLabelInfo)
	}
}
