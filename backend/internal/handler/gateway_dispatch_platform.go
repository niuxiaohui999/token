package handler

import (
	"strings"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// ResolveDispatchPlatform 解析请求的协议分发平台，供路由层对「无分组 key」
// （统一路由）使用。
//
// 为什么需要它：/v1/chat/completions、/v1/messages、/v1/responses、/v1/embeddings
// 这些入口要在 OpenAI 网关（h.OpenAIGateway）与 Anthropic 网关（h.Gateway）之间二选一，
// 判断依据是「请求最终要打到哪个平台的账号」。有分组 key 直接取分组平台；无分组 key
// 没有分组可比，只能反查账号池。
//
// 关键点：这里复用调度选号用的同一个 ResolveRequestPlatform，因此
//  1. 平台口径与「最终选中哪个账号」完全一致，不会出现「按 A 协议分发、却调度到 B 平台账号」；
//  2. 新导入的模型只要在账号 credentials.model_mapping 里声明过就自动生效，不依赖硬编码的
//     模型名前缀表（DetectModelPlatform 仅作为「无账号声明时」的兜底）。
//
// 返回值 ok=false 表示无法判定，调用方应保持原有分发行为（不做猜测）。
func (h *GatewayHandler) ResolveDispatchPlatform(c *gin.Context, apiKey *service.APIKey, model string) (string, bool) {
	if h == nil || h.gatewayService == nil || apiKey == nil || c == nil || c.Request == nil {
		return "", false
	}
	if strings.TrimSpace(model) == "" {
		return "", false
	}
	platform, _, err := h.gatewayService.ResolveRequestPlatform(c.Request.Context(), apiKey.GroupID, apiKey.Group, model)
	if err != nil || platform == "" {
		return "", false
	}
	return platform, true
}
