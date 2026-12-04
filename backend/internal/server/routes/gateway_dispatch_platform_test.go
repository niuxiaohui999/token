package routes

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	servermiddleware "github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// newDispatchPlatformProbeRouter 构造一个只挂 apiKeyAuth + compositeTargetPlatformMiddleware
// 的最小路由器，终端 handler 回传 getGroupPlatform 的结果，便于逐入口断言协议分发平台。
//
// groupID == nil 表示无分组 key（统一路由）。
// resolver 为 nil 时模拟「handler 层解析不出平台」。
func newDispatchPlatformProbeRouter(
	t *testing.T,
	groupID *int64,
	group *service.Group,
	resolver dispatchPlatformResolver,
) (*gin.Engine, *string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	router := gin.New()
	seen := new(string)
	router.Use(gin.HandlerFunc(servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
		c.Set(string(servermiddleware.ContextKeyAPIKey), &service.APIKey{
			GroupID: groupID,
			Group:   group,
		})
		c.Next()
	})))
	router.Use(compositeTargetPlatformMiddleware(nil, resolver))
	router.Any("/v1/*any", func(c *gin.Context) {
		*seen = getGroupPlatform(c)
		c.Status(http.StatusNoContent)
	})
	router.Any("/", func(c *gin.Context) {
		*seen = getGroupPlatform(c)
		c.Status(http.StatusNoContent)
	})
	return router, seen
}

// recordingResolver 记录被解析的模型名，并按预设结果返回平台。
func recordingResolver(platform string, ok bool, seenModels *[]string) dispatchPlatformResolver {
	return func(c *gin.Context, apiKey *service.APIKey, model string) (string, bool) {
		if seenModels != nil {
			*seenModels = append(*seenModels, model)
		}
		return platform, ok
	}
}

// TestUngroupedKeyDispatchPlatformFromResolver 覆盖本次线上故障：
// 无分组 key 打 /v1/chat/completions 时必须拿到「OpenAI 兼容」平台，
// 否则会落进 Anthropic 网关用错误协议转发上游（上游 404 Resource not found.）。
//
// 平台来自 handler 层的解析回调（＝调度选号同一口径），因此这里断言的是
// 「解析结果被正确写入并影响分发」，而不是模型名前缀。
func TestUngroupedKeyDispatchPlatformFromResolver(t *testing.T) {
	router, seen := newDispatchPlatformProbeRouter(t, nil, nil, recordingResolver(service.PlatformDeepseek, true, nil))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"glm-5.3-flash"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNoContent, w.Code)
	require.Equal(t, service.PlatformDeepseek, *seen)
	require.True(t, isOpenAIResponsesCompatiblePlatform(*seen),
		"解析出的平台必须走 OpenAI 网关，否则会用错误协议转发上游")
}

// isOpenAIResponsesCompatiblePlatform 与 gateway.go 内联判定保持同一份名单，
// 便于测试直接断言「该平台会走 OpenAI 网关」。
func isOpenAIResponsesCompatiblePlatform(platform string) bool {
	switch platform {
	case service.PlatformOpenAI, service.PlatformGrok,
		service.PlatformKimi, service.PlatformZhipu, service.PlatformDeepseek, service.PlatformMiniMax:
		return true
	default:
		return false
	}
}

// TestUngroupedKeyDispatchPlatformNotWrittenWhenUnresolved 解析不出平台时不写入 context，
// 保持改动前的兜底行为（getGroupPlatform 返回空串 → 上层落 Anthropic 网关）。
func TestUngroupedKeyDispatchPlatformNotWrittenWhenUnresolved(t *testing.T) {
	router, seen := newDispatchPlatformProbeRouter(t, nil, nil, recordingResolver("", false, nil))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"cdance2.0-mini-0807"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNoContent, w.Code)
	require.Empty(t, *seen)
}

// TestUngroupedKeyDispatchPlatformResolverReceivesModelAndKeepsBodyReadable
// 保证解析回调拿到的是请求里的模型名，且解析后请求体被完整回填。
func TestUngroupedKeyDispatchPlatformResolverReceivesModelAndKeepsBodyReadable(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var seenModels []string
	router := gin.New()
	router.Use(gin.HandlerFunc(servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
		c.Set(string(servermiddleware.ContextKeyAPIKey), &service.APIKey{})
		c.Next()
	})))
	router.Use(compositeTargetPlatformMiddleware(nil, recordingResolver(service.PlatformDeepseek, true, &seenModels)))

	var got string
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		got = string(body)
		c.Status(http.StatusNoContent)
	})

	payload := `{"model":"deepseek-v4-flash","stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNoContent, w.Code)
	require.Equal(t, []string{"deepseek-v4-flash"}, seenModels)
	require.JSONEq(t, payload, got)
}

// TestUngroupedKeyDispatchPlatformSkipsNonProtocolPaths 保证媒体/语音等平台专属入口
// 不被解析出的平台影响，避免「创建走通、轮询 404」这类不一致。
func TestUngroupedKeyDispatchPlatformSkipsNonProtocolPaths(t *testing.T) {
	for _, path := range []string{"/v1/videos", "/v1/tts", "/v1/images/generations", "/v1/custom-voices"} {
		t.Run(path, func(t *testing.T) {
			var seenModels []string
			router, seen := newDispatchPlatformProbeRouter(t, nil, nil,
				recordingResolver(service.PlatformGrok, true, &seenModels))

			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"grok-4"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusNoContent, w.Code)
			require.Empty(t, *seen, "非协议分发入口不应被注入解析平台")
			require.Empty(t, seenModels, "非协议分发入口不应触发平台解析")
		})
	}
}

// TestGroupedKeyDispatchPlatformUnchanged 确认有分组 key 行为完全不受影响：
// 既不调用解析回调，也不被模型名覆盖。
func TestGroupedKeyDispatchPlatformUnchanged(t *testing.T) {
	groupID := int64(2)
	var seenModels []string
	router, seen := newDispatchPlatformProbeRouter(t, &groupID,
		&service.Group{ID: groupID, Platform: service.PlatformDeepseek},
		recordingResolver(service.PlatformAnthropic, true, &seenModels))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"claude-sonnet-4-5"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNoContent, w.Code)
	require.Equal(t, service.PlatformDeepseek, *seen, "有分组 key 仍以分组平台为准，不被模型名覆盖")
	require.Empty(t, seenModels, "有分组 key 不应触发无分组解析")
}

func TestIsProtocolDispatchPath(t *testing.T) {
	expected := map[string]bool{
		"/v1/chat/completions":           true,
		"/v1/messages":                   true,
		"/v1/messages/count_tokens":      true,
		"/v1/responses":                  true,
		"/v1/responses/input_tokens":     true,
		"/v1/embeddings":                 true,
		"/v1/videos":                     false,
		"/v1/images/generations":         false,
		"/v1/tts":                        false,
		"/v1beta/models/gemini-2.5-pro":  false,
		"/v1/chat":                       false,
		"/v1/chat/completions-extension": false,
		"/v1/messagessomething":          false,
		"/v1/models":                     false,
		"":                               false,
	}

	for path, want := range expected {
		require.Equal(t, want, isProtocolDispatchPath(path), "path=%s", path)
	}
}
