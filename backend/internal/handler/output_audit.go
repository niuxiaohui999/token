package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/smarttoken-foundry/stf/internal/securityaudit"
	middleware2 "github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/gin-gonic/gin"
)

// 输出（响应）侧内容审核 —— 非流式路径。
//
// 为什么不插在 service 的写回点：非流式响应的写回点分散在十余个 service 函数里
// （Anthropic / OpenAI / Gemini 各一套，见 gateway_upstream_response.go、
// openai_gateway_response_handling.go、gemini_messages_compat_service.go 等），
// 且 service 无法调用 handler 层的审核入口（securityaudit 已 import
// server/middleware，反向依赖会成环）。因此在网关链路最外层统一缓冲响应体、
// 审核后写回，实现"一处插桩、覆盖全部协议"。
//
// 约束（与《输出内容审核方案》一致）：
//   - 仅对**非流式**响应生效。一旦识别为 SSE（text/event-stream）即切直通，
//     既不缓冲也不审核，流式体验与心跳语义完全不变。流式输出审核（滑动窗口或
//     流式审核模型）是独立课题，不在本实现范围内。
//   - 默认关闭：开关与模式由调用方注入；关闭时中间件直接 c.Next()，零开销、
//     零行为变化。
//   - 缓冲意味着"延迟写出"：非流式响应本就一次性写出，此处仅把写出推迟到审核
//     之后；未命中时响应内容与状态码完全不变。

// outputAuditConfig 中间件的运行期依赖。
//
// mode 用回调而不是直接读配置：审核开关需要热加载与进程内缓存，该职责属于
// 配置拥有者（prompt_audit_config 的失效广播机制），中间件只关心"当前这一刻
// 用哪种模式"。ModeOff 同时表达"未启用"，因此不再单独设 enabled 布尔——
// 避免出现"已启用但模式为 off"这种自相矛盾的状态。
type outputAuditConfig struct {
	// mode 返回当前输出审核模式；nil 或返回 ModeOff 时中间件完全透明。
	mode func(ctx context.Context) securityaudit.Mode
	// protocol 该实例覆盖的入站协议（如 anthropic_messages）。留空表示按响应
	// 结构自动识别（推荐），一处注册即可覆盖全部协议。
	protocol string
	// model 返回本次请求的模型名（仅用于事件留痕，可为 nil）。
	model func(c *gin.Context) string
}

// outputAuditWriter 缓冲响应体，使审核能在写回客户端之前完成。
type outputAuditWriter struct {
	gin.ResponseWriter

	status      int
	body        bytes.Buffer
	headerSent  bool
	passthrough bool
	released    bool
}

func (w *outputAuditWriter) WriteHeader(code int) {
	if w.passthrough {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.headerSent {
		return
	}
	w.status = code
	w.headerSent = true
}

// WriteHeaderNow gin 在若干位置会强制落盘响应头；缓冲模式下必须推迟到底层
// 真正写出时，否则状态码将无法被审核结果修正。
func (w *outputAuditWriter) WriteHeaderNow() {
	if w.passthrough {
		w.ResponseWriter.WriteHeaderNow()
		return
	}
	if !w.headerSent {
		w.status = http.StatusOK
		w.headerSent = true
	}
}

func (w *outputAuditWriter) Write(data []byte) (int, error) {
	if w.passthrough {
		return w.ResponseWriter.Write(data)
	}
	if w.shouldPassthrough() {
		w.enterPassthrough()
		return w.ResponseWriter.Write(data)
	}
	if !w.headerSent {
		w.status = http.StatusOK
		w.headerSent = true
	}
	return w.body.Write(data)
}

func (w *outputAuditWriter) WriteString(value string) (int, error) {
	return w.Write([]byte(value))
}

func (w *outputAuditWriter) Status() int {
	if w.passthrough {
		return w.ResponseWriter.Status()
	}
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *outputAuditWriter) Size() int {
	if w.passthrough {
		return w.ResponseWriter.Size()
	}
	return w.body.Len()
}

func (w *outputAuditWriter) Written() bool {
	if w.passthrough {
		return w.ResponseWriter.Written()
	}
	return w.headerSent
}

// Flush 在缓冲模式下是有意为之的空操作：此刻响应尚未定稿，不能把半截内容推给
// 客户端，否则审核结果无法生效。
func (w *outputAuditWriter) Flush() {
	if w.passthrough {
		w.ResponseWriter.Flush()
	}
}

func (w *outputAuditWriter) shouldPassthrough() bool {
	contentType := strings.ToLower(w.Header().Get("Content-Type"))
	return strings.Contains(contentType, "text/event-stream")
}

func (w *outputAuditWriter) enterPassthrough() {
	w.passthrough = true
	if w.headerSent {
		w.ResponseWriter.WriteHeader(w.status)
	}
	if w.body.Len() > 0 {
		// 正常路径不会走到这里（SSE 在首个字节前即可由 Content-Type 判定），
		// 保留该分支以保证内容顺序与不丢失。
		_, _ = w.ResponseWriter.Write(w.body.Bytes())
		w.body.Reset()
	}
}

// release 把最终响应体写回底层 writer。body 为 nil 表示不写响应体。
func (w *outputAuditWriter) release(body []byte, status int) {
	if w.released || w.passthrough {
		return
	}
	w.released = true
	if status <= 0 {
		status = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(status)
	if len(body) > 0 {
		_, _ = w.ResponseWriter.Write(body)
	}
}

// OutputAuditMiddleware 输出内容审核中间件。
//
// 注册在网关路由链最外层（早于业务 handler），以完整覆盖各协议的非流式写回
// 路径；SSE 请求在此自动转为直通。
func OutputAuditMiddleware(coordinator *securityaudit.Coordinator, cfg outputAuditConfig) gin.HandlerFunc {
	return func(c *gin.Context) {
		if coordinator == nil || cfg.mode == nil {
			c.Next()
			return
		}

		mode := cfg.mode(c.Request.Context())
		if mode != securityaudit.ModeAsync && mode != securityaudit.ModeBlocking {
			c.Next()
			return
		}

		writer := &outputAuditWriter{ResponseWriter: c.Writer}
		c.Writer = writer

		defer func() {
			// 兜底：业务 handler panic 或提前 return 时，已缓冲的内容不能丢。
			if !writer.released && !writer.passthrough {
				writer.release(writer.body.Bytes(), writer.Status())
			}
		}()

		c.Next()

		if writer.passthrough {
			// 流式响应：不在本次范围内，内容已直通客户端。
			return
		}

		originalBody := writer.body.Bytes()
		if len(originalBody) == 0 {
			writer.release(nil, writer.Status())
			return
		}

		// 只审"成功的生成响应"：上游 4xx/5xx 是错误信息而非模型产出，送审既无
		// 意义，还可能把真实故障（如上游 429/500 的报文）掩盖成"内容违规"。
		if status := writer.Status(); status < http.StatusOK || status >= http.StatusMultipleChoices {
			writer.release(originalBody, status)
			return
		}

		apiKey, _ := middleware2.GetAPIKeyFromContext(c)
		subject, _ := middleware2.GetAuthSubjectFromContext(c)
		model := ""
		if cfg.model != nil {
			model = cfg.model(c)
		}

		request := buildOutputAuditRequest(c, apiKey, subject, cfg.protocol, model, originalBody)
		// 用输出侧独立模式执行（不读输入侧全局模式），详见 CheckResponse 注释。
		//
		// fail 方向【已定案 2026-09-20：保业务】——审核服务不可用时 decision 为
		// unavailable/invalid，此处**不拦**，仅留痕。若日后口径改为 fail-closed，
		// 在此同时拦截 DecisionUnavailable / DecisionInvalid 即可。
		decision := coordinator.CheckResponse(c.Request.Context(), request, mode)

		if decision.Kind == securityaudit.DecisionBlock {
			writer.release(blockedOutputBody(&decision), securityAuditStatus(&decision))
			return
		}
		writer.release(originalBody, writer.Status())
	}
}

// buildOutputAuditRequest 组装响应侧审核请求。
//
// 直接复用输入侧的构造逻辑（含 request_id / endpoint / 用户与分组信息的提取），
// 只把 stage 换成响应侧，避免两处重复维护同一套上下文提取规则。事件表、指标与
// worker 队列因此天然按 stage=response 与输入侧区分。
func buildOutputAuditRequest(c *gin.Context, apiKey *service.APIKey, subject middleware2.AuthSubject, protocol, model string, body []byte) securityaudit.Request {
	return buildSecurityAuditRequest(c, apiKey, subject, protocol, model, body, securityaudit.StageResponse)
}

// blockedOutputBody 生成拒答体。
//
// 【已定案 2026-09-20】：形态与输入侧保持同构（403 +
// {"error":{"type":"content_policy_violation","code":...,"message":...}}），
// 使客户端用同一套逻辑处理"输入被拦"与"输出被拦"，无需为两者分别适配。
func blockedOutputBody(decision *securityaudit.Decision) []byte {
	payload := gin.H{
		"error": gin.H{
			"type":    "content_policy_violation",
			"code":    securityAuditErrorCode(decision),
			"message": securityAuditMessage(decision),
		},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"error":{"type":"content_policy_violation","code":"content_policy_violation","message":"Response blocked by content policy"}}`)
	}
	return encoded
}

// OutputAuditGatewayMiddleware 构造供网关路由链使用的输出审核中间件。
//
// 模式直接取自 prompt_audit_config —— 与输入侧审计共用同一份配置、同一条热加载
// 链路：管理端一个页面即可同时管两侧，开关变更经既有的 Redis 失效广播即时生效，
// 无需为输出侧再维护一套配置读取与缓存。
//
// protocol 刻意留空：响应结构的识别交给 extractResponseSegments 的自动探测，
// 因此一处注册即可覆盖 OpenAI / Anthropic / Gemini 全部协议的写回路径，
// 无需按协议维护多份中间件实例。
func OutputAuditGatewayMiddleware(h *Handlers) gin.HandlerFunc {
	if h == nil || h.Gateway == nil || h.Admin == nil || h.Admin.PromptAudit == nil {
		return func(c *gin.Context) { c.Next() }
	}
	promptAudit := h.Admin.PromptAudit
	return OutputAuditMiddleware(h.Gateway.securityAuditCoordinator, outputAuditConfig{
		// OutputAuditMode 内部已完成 fail-open：配置不可信或快照缺失即 ModeOff。
		mode: func(context.Context) securityaudit.Mode { return promptAudit.OutputAuditMode() },
		model: func(c *gin.Context) string {
			if model, ok := service.RequestedPublicModelFromContext(c.Request.Context()); ok {
				return model
			}
			return ""
		},
	})
}
