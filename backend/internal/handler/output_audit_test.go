package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/securityaudit"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubPromptEngine struct {
	mode      securityaudit.Mode
	decision  *securityaudit.PromptDecision
	enqueued  int
	evaluated int
}

func (s *stubPromptEngine) EffectiveMode() securityaudit.Mode { return s.mode }

func (s *stubPromptEngine) Enqueue(context.Context, securityaudit.Request) error {
	s.enqueued++
	return nil
}

func (s *stubPromptEngine) Evaluate(context.Context, securityaudit.Request) (*securityaudit.PromptDecision, error) {
	s.evaluated++
	return s.decision, nil
}

func allowPromptDecision() *securityaudit.PromptDecision {
	return &securityaudit.PromptDecision{Kind: securityaudit.DecisionAllow, AllowNextStage: true}
}

func blockPromptDecision() *securityaudit.PromptDecision {
	return &securityaudit.PromptDecision{Kind: securityaudit.DecisionBlock, ErrorCode: securityaudit.ErrorCodeBlocked}
}

// 缓冲期间内容不得流向底层 writer；release 之后才一次性写出。
func TestOutputAuditWriterBuffersUntilRelease(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &outputAuditWriter{ResponseWriter: c.Writer}

	_, err := writer.Write([]byte("buffered body"))
	require.NoError(t, err)
	require.Equal(t, 0, recorder.Body.Len(), "缓冲期内容不应写入底层")
	require.Equal(t, len("buffered body"), writer.Size())

	writer.release([]byte("released body"), http.StatusOK)
	require.Equal(t, "released body", recorder.Body.String())
	require.Equal(t, http.StatusOK, recorder.Code)
}

// SSE 一旦识别即直通：不缓冲、不延迟，Flush 透传到底层。
func TestOutputAuditWriterPassthroughOnSSE(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	writer := &outputAuditWriter{ResponseWriter: c.Writer}
	writer.Header().Set("Content-Type", "text/event-stream")

	_, err := writer.Write([]byte("data: hello\n\n"))
	require.NoError(t, err)
	require.True(t, writer.passthrough)
	require.Equal(t, "data: hello\n\n", recorder.Body.String())
}

// 未启用（模式 off）：中间件必须完全透明（连 writer 都不替换）。
func TestOutputAuditMiddlewareDisabledIsTransparent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: blockPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode:     func(context.Context) securityaudit.Mode { return securityaudit.ModeOff },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", []byte(`{"choices":[{"message":{"content":"x"}}]}`))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "choices")
	require.Equal(t, 0, engine.evaluated)
	require.Equal(t, 0, engine.enqueued)
}

// async 模式：只入队、不改响应（用于灰度观察，绝不拦业务）。
func TestOutputAuditMiddlewareAsyncKeepsResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: blockPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)
	responseBody := `{"choices":[{"message":{"content":"模型输出"}}]}`

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeAsync },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", []byte(responseBody))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, responseBody, recorder.Body.String())
	require.Equal(t, 1, engine.enqueued, "async 模式应入队留痕")
	require.Equal(t, 0, engine.evaluated, "async 模式不应同步判定")
}

// blocking 命中：响应被替换为拒答体，状态码取审核决策给出的状态。
func TestOutputAuditMiddlewareBlockingReplacesResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: blockPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeBlocking },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", []byte(`{"choices":[{"message":{"content":"违规输出"}}]}`))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))

	require.Equal(t, 1, engine.evaluated)
	require.NotEqual(t, http.StatusOK, recorder.Code, "命中拦截时状态码不应保持 200")
	require.NotContains(t, recorder.Body.String(), "违规输出", "被拦截内容不得下发")

	var payload map[string]map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &payload))
	require.Equal(t, "content_policy_violation", payload["error"]["type"])
	require.NotEmpty(t, payload["error"]["message"])
}

// blocking 未命中：响应与状态码必须与未启用审核时完全一致。
func TestOutputAuditMiddlewareBlockingAllowsCleanResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: allowPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)
	responseBody := `{"choices":[{"message":{"content":"正常输出"}}]}`

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeBlocking },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusCreated, "application/json", []byte(responseBody))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, 1, engine.evaluated)
	require.Equal(t, http.StatusCreated, recorder.Code, "原状态码必须保留")
	require.JSONEq(t, responseBody, recorder.Body.String())
}

// 空响应体：不触发审核，状态码原样。
func TestOutputAuditMiddlewareLeavesEmptyResponseIntact(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: blockPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeBlocking },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Empty(t, recorder.Body.String())
	require.Equal(t, 0, engine.evaluated, "无响应体时不应触发审核")
}

// 上游错误响应（4xx/5xx）不得送审：否则真实故障会被替换成"内容违规"。
func TestOutputAuditMiddlewareSkipsUpstreamErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: blockPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)
	errorBody := `{"error":{"message":"upstream rate limited"}}`

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeBlocking },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusTooManyRequests, "application/json", []byte(errorBody))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, http.StatusTooManyRequests, recorder.Code)
	require.JSONEq(t, errorBody, recorder.Body.String())
	require.Equal(t, 0, engine.evaluated, "错误响应不应送审")
}

// 成功但非 JSON 的响应：仍按内容送审，未命中时原样下发。
func TestOutputAuditMiddlewareAuditsNonJSONSuccessResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := &stubPromptEngine{mode: securityaudit.ModeBlocking, decision: allowPromptDecision()}
	coordinator := securityaudit.NewCoordinator(nil, engine)

	router := gin.New()
	router.Use(OutputAuditMiddleware(coordinator, outputAuditConfig{
		mode: func(context.Context) securityaudit.Mode { return securityaudit.ModeBlocking },
		protocol: "openai_chat_completions",
	}))
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte("plain output"))
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "plain output", recorder.Body.String())
	require.Equal(t, 1, engine.evaluated)
}
