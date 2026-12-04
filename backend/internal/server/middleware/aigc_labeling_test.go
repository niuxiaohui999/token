package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// aigcLabelSourceStub 实现 AIGCLabelSource（与 handler.AIGCLabelingHandler 结构对应）。
type aigcLabelSourceStub struct {
	label service.AIGCDeliveryLabel
	ok    bool
}

func (s aigcLabelSourceStub) DeliveryLabel(context.Context) (service.AIGCDeliveryLabel, bool) {
	return s.label, s.ok
}

// runAIGCLabelMiddleware 构造 gin 测试上下文并执行中间件，返回响应头。
func runAIGCLabelMiddleware(t *testing.T, source AIGCLabelSource, method, path string) http.Header {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, nil)
	AIGCLabelingHeader(source)(c)
	return w.Header()
}

func TestAIGCLabelAppliesToPath(t *testing.T) {
	delivery := []string{
		"/v1/chat/completions",
		"/v1/messages",
		"/v1/responses",
		"/v1/responses/xyz",
		"/responses",
		"/v1/images/generations",
		"/v1/images/generations/async",
		"/v1/images/batches/abc/download",
		"/v1/videos",
		"/v1/videos/generations/task_1/content",
		"/v1/contents/generations/tasks",
		"/v1/contents/generations/tasks/task_1",
		"/antigravity/v1/messages",
		"/backend-api/codex/realtime/calls",
	}
	for _, p := range delivery {
		require.True(t, aigcLabelAppliesToPath(p), "应视为生成内容交付端点: %s", p)
	}

	// 非生成端点绝不能打 AIGC 标识（给模型清单标「AI 生成」是语义错误）
	nonDelivery := []string{
		"",
		"/v1/models",
		"/v1/usage",
		"/v1/stf/billing",
		"/v1/embeddings",
		"/v1/messages/count_tokens",
		"/antigravity/v1/messages/count_tokens",
		"/antigravity/v1/models",
		"/v1/alpha/search",
		"/responses/../models",
	}
	for _, p := range nonDelivery {
		require.False(t, aigcLabelAppliesToPath(p), "不应视为生成内容交付端点: %s", p)
	}
}

// 默认关闭：source 返回 ok=false（未启用 / 未配置）时一个头都不发。
func TestAIGCLabelingHeaderNoopWhenNotActive(t *testing.T) {
	h := runAIGCLabelMiddleware(t,
		aigcLabelSourceStub{ok: false},
		http.MethodPost, "/v1/chat/completions",
	)
	require.Empty(t, h.Get(AIGCLabelHeader))
	require.Empty(t, h.Get(AIGCProviderCodeHeader))
	require.Empty(t, h.Get(AIGCProviderNameHeader))
}

// 启用 + 已配置：三个头齐全，且非 ASCII 的提供者名称必须 percent-encode。
func TestAIGCLabelingHeaderSetsProviderHeaders(t *testing.T) {
	name := "某某科技"
	h := runAIGCLabelMiddleware(t,
		aigcLabelSourceStub{
			ok:    true,
			label: service.AIGCDeliveryLabel{ProviderCode: "CODE-001", ProviderName: name},
		},
		http.MethodPost, "/v1/chat/completions",
	)
	require.Equal(t, AIGCLabelValue, h.Get(AIGCLabelHeader))
	require.Equal(t, "CODE-001", h.Get(AIGCProviderCodeHeader))
	require.Equal(t, url.QueryEscape(name), h.Get(AIGCProviderNameHeader))
	// 头值必须 ASCII 安全（中文名不得原样进头）
	require.NotContains(t, h.Get(AIGCProviderNameHeader), name)
}

// 只填其一时，只发对应那个头。
func TestAIGCLabelingHeaderSkipsEmptyFields(t *testing.T) {
	h := runAIGCLabelMiddleware(t,
		aigcLabelSourceStub{ok: true, label: service.AIGCDeliveryLabel{ProviderName: "OnlyName"}},
		http.MethodPost, "/v1/videos",
	)
	require.Equal(t, AIGCLabelValue, h.Get(AIGCLabelHeader))
	require.Empty(t, h.Get(AIGCProviderCodeHeader))
	require.Equal(t, "OnlyName", h.Get(AIGCProviderNameHeader))
}

// 即便已启用，非交付端点也不加头。
func TestAIGCLabelingHeaderSkipsNonDeliveryPath(t *testing.T) {
	h := runAIGCLabelMiddleware(t,
		aigcLabelSourceStub{ok: true, label: service.AIGCDeliveryLabel{ProviderCode: "CODE-001"}},
		http.MethodGet, "/v1/models",
	)
	require.Empty(t, h.Get(AIGCLabelHeader))
	require.Empty(t, h.Get(AIGCProviderCodeHeader))
}

// nil source（未接线）必须退化为空操作而非 panic。
func TestAIGCLabelingHeaderNilSourceNoPanic(t *testing.T) {
	require.NotPanics(t, func() {
		h := runAIGCLabelMiddleware(t, nil, http.MethodPost, "/v1/chat/completions")
		require.Empty(t, h.Get(AIGCLabelHeader))
	})
}
