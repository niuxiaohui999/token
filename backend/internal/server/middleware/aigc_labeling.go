package middleware

import (
	"context"
	"net/url"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// 交付通道标识（AIGC 标识方案 A②，2026-09-20 定案）。
//
// 设计口径：
//  1. **只在响应头回传，绝不改响应体、更不改生成物文件字节** —— 上游生成物带
//     签名的 C2PA 完整性校验（c2pa.hash.bmff.v3），改字节等于删除既有标识
//     （《人工智能生成合成内容标识办法》第十条禁止）。
//  2. **默认关闭**：未启用或未配置服务提供者编码/名称时，一个头都不发。
//  3. 只对**生成内容的交付端点**生效（见 aigcLabelAppliesToPath）；模型清单、
//     用量、计费等非生成端点即使启用了也不加，避免语义错位。
//  4. 响应头在 `c.Next()` **之前**写入 —— SSE 流式响应在 Next 期间就会刷出
//     响应头，之后补写无效。
//  5. 头名为**本平台自定格式，不是国标字段**。强制性国标 GB 45438-2025 的
//     字段与样式规格取得后需按其校正。
const (
	// AIGCLabelHeader 声明该响应承载 AI 生成合成内容。
	AIGCLabelHeader = "X-AIGC-Label"
	// AIGCProviderCodeHeader 回传本平台的服务提供者编码（percent-encoded）。
	AIGCProviderCodeHeader = "X-AIGC-Provider-Code"
	// AIGCProviderNameHeader 回传本平台的服务提供者名称（percent-encoded）。
	AIGCProviderNameHeader = "X-AIGC-Provider-Name"
	// AIGCLabelValue AIGC 标识标记值（固定 ASCII）。
	AIGCLabelValue = "ai-generated"
)

// AIGCLabelSource 提供当前生效的交付标识。
//
// 由 handler.AIGCLabelingHandler 实现（结构化接口，无需互相 import）。
type AIGCLabelSource interface {
	DeliveryLabel(ctx context.Context) (service.AIGCDeliveryLabel, bool)
}

// AIGCLabelingHeader 在生成内容交付端点回传本平台标识。
//
// source 为 nil（或未启用 / 未配置）时完全透明 —— 请求链路上多一层空操作，零行为变化。
func AIGCLabelingHeader(source AIGCLabelSource) gin.HandlerFunc {
	if source == nil {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		// 先判路径（廉价），非交付端点连配置都不读
		if !aigcLabelAppliesToPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		label, ok := source.DeliveryLabel(c.Request.Context())
		if !ok {
			c.Next()
			return
		}
		header := c.Writer.Header()
		header.Set(AIGCLabelHeader, AIGCLabelValue)
		// 头值必须是 ASCII：提供者名称可能含中文，统一 percent-encode
		if label.ProviderCode != "" {
			header.Set(AIGCProviderCodeHeader, url.QueryEscape(label.ProviderCode))
		}
		if label.ProviderName != "" {
			header.Set(AIGCProviderNameHeader, url.QueryEscape(label.ProviderName))
		}
		c.Next()
	}
}

// aigcLabelAppliesToPath 判断该路径是否为「生成内容交付面」。
//
// 网关组（/v1）里混着非生成端点（/models、/usage、/embeddings、
// /messages/count_tokens、/alpha/search、/stf/billing），
// 这些**不能**打 AIGC 标识 —— 给模型清单标「AI 生成」是语义错误。
//
// 覆盖范围：文本（chat/completions、messages、responses）/ 图片（/images/*）/
// 视频（/videos*、/contents/*，含任务状态与内容下载）/ antigravity 的 messages /
// codex 实时通话。任务状态类端点一并纳入：其响应承载生成结果的引用。
func aigcLabelAppliesToPath(path string) bool {
	p := strings.TrimSpace(path)
	if p == "" {
		return false
	}

	// 明确排除：非生成内容
	switch {
	case strings.HasSuffix(p, "/models"),
		strings.HasSuffix(p, "/usage"),
		strings.HasSuffix(p, "/count_tokens"),
		strings.HasSuffix(p, "/embeddings"),
		strings.HasSuffix(p, "/alpha/search"),
		p == "/v1/stf/billing":
		return false
	}

	switch {
	case p == "/v1/chat/completions",
		p == "/v1/messages",
		p == "/antigravity/v1/messages",
		p == "/backend-api/codex/realtime/calls":
		return true
	case p == "/v1/responses", strings.HasPrefix(p, "/v1/responses/"),
		p == "/responses", strings.HasPrefix(p, "/responses/"):
		return true
	case strings.HasPrefix(p, "/v1/images/"),
		strings.HasPrefix(p, "/v1/videos"),
		strings.HasPrefix(p, "/v1/contents/"):
		return true
	}
	return false
}
