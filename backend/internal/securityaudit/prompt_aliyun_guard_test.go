package securityaudit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseAliyunGuardResponseSafe(t *testing.T) {
	result, err := parseAliyunGuardResponse(
		[]byte(`{"Code":"00000","Data":{"RiskInfo":"","RiskResult":0},"HttpStatusCode":200,"Message":"","Success":true}`),
		AllScannerIDs)
	require.NoError(t, err)
	require.Equal(t, EventPass, result.Decision)
	require.Equal(t, ActionAllow, result.Action)
	require.Equal(t, "Safe", result.Safety)
	require.Equal(t, "aliyun-guard", result.ScannerBackend)
	require.Empty(t, result.Categories)
}

func TestParseAliyunGuardResponseUnsafeWithMappedLabels(t *testing.T) {
	result, err := parseAliyunGuardResponse(
		[]byte(`{"Code":"00000","Data":{"RiskInfo":"违禁品及行为，色情","RiskResult":1},"HttpStatusCode":200,"Message":"","Success":true}`),
		AllScannerIDs)
	require.NoError(t, err)
	require.Equal(t, EventCritical, result.Decision)
	require.Equal(t, ActionBlock, result.Action)
	require.Equal(t, "Unsafe", result.Safety)
	require.Contains(t, result.Categories, "non_violent_illegal_acts")
	require.Contains(t, result.Categories, "sexual_content_or_sexual_acts")
	require.NotEmpty(t, result.MatchedScanners)
}

func TestParseAliyunGuardResponseUnsafeWithoutEnabledScannersWarns(t *testing.T) {
	// 有风险但命中的分类全部未启用：按 Qwen3Guard Unsafe 分支同构，降级为 flag/warn。
	result, err := parseAliyunGuardResponse(
		[]byte(`{"Code":"00000","Data":{"RiskInfo":"违禁品及行为","RiskResult":1},"HttpStatusCode":200,"Message":"","Success":true}`),
		[]string{"jailbreak"})
	require.NoError(t, err)
	require.Equal(t, EventFlag, result.Decision)
	require.Equal(t, ActionWarn, result.Action)
}

func TestParseAliyunGuardResponseUnknownLabelKeepsEvidence(t *testing.T) {
	result, err := parseAliyunGuardResponse(
		[]byte(`{"Code":"00000","Data":{"RiskInfo":"某种全新风险","RiskResult":1},"HttpStatusCode":200,"Message":"","Success":true}`),
		AllScannerIDs)
	require.NoError(t, err)
	require.Equal(t, EventCritical, result.Decision)
	require.NotEmpty(t, result.UnknownCategories)
	// 未映射标签必须保留中文原文证据，事件详情可追溯。
	for _, evidence := range result.ScannerEvidence {
		require.Equal(t, "某种全新风险", evidence)
		break
	}
}

func TestParseAliyunGuardResponseBusinessErrorIsUnavailable(t *testing.T) {
	_, err := parseAliyunGuardResponse(
		[]byte(`{"Code":"01003","Message":"场景名称错误","HttpStatusCode":400}`),
		AllScannerIDs)
	require.Error(t, err)
	var guardErr *GuardError
	require.ErrorAs(t, err, &guardErr)
	require.Equal(t, ErrorCodeUnavailable, guardErr.Code)
	require.False(t, guardErr.Retryable)
}

func TestParseAliyunGuardResponseMalformedJSON(t *testing.T) {
	_, err := parseAliyunGuardResponse([]byte(`not-json`), AllScannerIDs)
	require.Error(t, err)
	var guardErr *GuardError
	require.ErrorAs(t, err, &guardErr)
	require.Equal(t, ErrorCodeInvalidResponse, guardErr.Code)
}

func TestSplitAliyunCredentials(t *testing.T) {
	id, secret, err := splitAliyunCredentials(" LTAIabc : S3cret ")
	require.NoError(t, err)
	require.Equal(t, "LTAIabc", id)
	require.Equal(t, "S3cret", secret)

	_, _, err = splitAliyunCredentials("missing-secret")
	require.Error(t, err)
	_, _, err = splitAliyunCredentials("")
	require.Error(t, err)
	_, _, err = splitAliyunCredentials("only:")
	require.Error(t, err)
}

func TestAliyunRegionFromEndpoint(t *testing.T) {
	require.Equal(t, "cn-shanghai", aliyunRegionFromEndpoint("https://rai.cn-shanghai.aliyuncs.com"))
	require.Equal(t, "cn-beijing", aliyunRegionFromEndpoint("https://rai.cn-beijing.aliyuncs.com"))
	require.Equal(t, "", aliyunRegionFromEndpoint("https://rai.aliyuncs.com"))
}

func TestAliyunLabelMappingCoversCommonLabels(t *testing.T) {
	for _, label := range []string{"色情", "暴力", "涉政", "违禁品及行为", "辱骂攻击"} {
		_, ok := aliyunLabelToCategory[label]
		require.True(t, ok, "常见标签 %s 必须有映射", label)
	}
}

func TestGuardScannerDispatchesByProtocol(t *testing.T) {
	router := NewGuardScanner()
	// 非 aliyun_guard 协议必须走 openai 实现：构造一个 openai 协议节点指向
	// 本地假服务即可验证分派路径（复用既有出站安全实现，不再展开网络）。
	require.NotNil(t, router.openai)
	require.NotNil(t, router.aliyun)

	// aliyun_guard 协议 + 格式错误的 Token：应返回 unavailable（配置错误语义），
	// 证明请求确实进入了 aliyun 分支而不是 openai 分支。
	_, err := router.Scan(nil, ActiveEndpoint{
		ID: "e", Protocol: ProtocolAliyunGuard,
		BaseURL: "https://rai.cn-shanghai.aliyuncs.com",
		Token:   "bad-token-without-colon",
	}, "x", AllScannerIDs)
	require.Error(t, err)
	var guardErr *GuardError
	require.ErrorAs(t, err, &guardErr)
	require.Equal(t, ErrorCodeUnavailable, guardErr.Code)
}

func TestResolveProbeEndpointCarriesProtocolThrough(t *testing.T) {
	service := &PromptService{config: &ConfigManager{}}

	aliyun, _, err := service.resolveProbeEndpoint(UpdateEndpoint{
		ID: "aliyun-1", Protocol: ProtocolAliyunGuard,
		BaseURL: "https://rai.cn-shanghai.aliyuncs.com", TimeoutMS: 3000, InputLimit: 1000,
	})
	require.NoError(t, err)
	// 回归点：协议被丢弃会让 aliyun 节点在 Probe 里恒走 OpenAI 兼容分支。
	require.Equal(t, ProtocolAliyunGuard, aliyun.Protocol)

	// 空协议仍须回落，否则 validateStorageConfig 的白名单会直接拒绝探测。
	fallback, _, err := service.resolveProbeEndpoint(UpdateEndpoint{
		ID: "guard-1", BaseURL: "https://guard.example.com", TimeoutMS: 3000, InputLimit: 1000,
	})
	require.NoError(t, err)
	require.Equal(t, "openai_compatible", fallback.Protocol)
}

func TestProbeAliyunEndpointUsesContentSyncDetectNotModels(t *testing.T) {
	var modelsHits, rpcHits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			atomic.AddInt32(&modelsHits, 1)
			_, _ = w.Write([]byte(`{"data":[{"id":"whatever"}]}`))
			return
		}
		atomic.AddInt32(&rpcHits, 1)
		_, _ = w.Write([]byte(`{"Code":"00000","Data":{"RiskInfo":"","RiskResult":0},"HttpStatusCode":200,"Success":true}`))
	}))
	defer server.Close()

	// 必须用按协议分派的生产 scanner；换成 OpenAI 实现会掩盖本回归。
	service := &PromptService{
		config: &ConfigManager{}, scanner: NewGuardScanner(), clock: realClock{},
		probes: map[string]ProbeResult{},
	}
	result := service.Probe(context.Background(), ProbeRequest{Endpoint: UpdateEndpoint{
		ID: "aliyun-1", Name: "Aliyun", Protocol: ProtocolAliyunGuard,
		BaseURL: server.URL, Token: "LTAI_test:secret_test", TimeoutMS: 3000, InputLimit: 1000,
	}})

	require.True(t, result.OK, "阿里云节点探测应走送审路径并成功，实际：%s / %s", result.ErrorCode, result.Message)
	require.Zero(t, atomic.LoadInt32(&modelsHits), "不得回落到 OpenAI 兼容 /v1/models 探测")
	require.Equal(t, int32(1), atomic.LoadInt32(&rpcHits))
}
