package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newProbeServiceForTest 构造只带桩探测函数的服务，避开真实 HTTP 与数据库。
func newProbeServiceForTest(probe func(ctx context.Context, t probeTarget, prompt string) (int, time.Duration, error)) *ModelProbeService {
	return &ModelProbeService{probe: probe, attemptGap: time.Millisecond}
}

func openAITarget() probeTarget {
	return probeTarget{
		Model:         "glm-5.3-flash",
		Platform:      "openai",
		AccountName:   "示例上游",
		UpstreamModel: "glm-5.3-flash",
		Provider:      "openai",
		Endpoint:      "https://example.com/v1",
		APIKey:        "sk-test",
	}
}

func TestProbeOneAllAttemptsFailMarksOffline(t *testing.T) {
	calls := 0
	svc := newProbeServiceForTest(func(context.Context, probeTarget, string) (int, time.Duration, error) {
		calls++
		return 503, 12 * time.Millisecond, errors.New("upstream HTTP 503")
	})

	cfg := DefaultModelProbeConfig()
	status, attempts := svc.probeOne(context.Background(), openAITarget(), cfg)

	require.Equal(t, 3, calls, "配置 3 次尝试就必须打 3 次")
	require.Len(t, attempts, 3)
	require.False(t, status.Healthy, "3 次全失败才判离线")
	require.True(t, status.Probed)
	require.Equal(t, 3, status.ConsecutiveFailures)
	require.Contains(t, status.LastError, "503")
	require.NotNil(t, status.LastStatusCode)
	require.Equal(t, 503, *status.LastStatusCode)
	require.Nil(t, status.LastSuccessAt)
	for i, attempt := range attempts {
		require.Equal(t, i+1, attempt.Attempt)
		require.False(t, attempt.OK)
	}
}

func TestProbeOneSingleSuccessKeepsHealthy(t *testing.T) {
	calls := 0
	svc := newProbeServiceForTest(func(context.Context, probeTarget, string) (int, time.Duration, error) {
		calls++
		if calls == 2 {
			return 200, 45 * time.Millisecond, nil
		}
		return 502, 20 * time.Millisecond, errors.New("upstream HTTP 502")
	})

	status, attempts := svc.probeOne(context.Background(), openAITarget(), DefaultModelProbeConfig())

	require.Equal(t, 3, calls, "有成功也要把 3 次打完，才能如实记录明细")
	require.Len(t, attempts, 3)
	require.True(t, status.Healthy, "只要有一次成功就不算离线")
	require.Zero(t, status.ConsecutiveFailures)
	require.Empty(t, status.LastError)
	require.NotNil(t, status.LastSuccessAt)
}

func TestProbeOneSkipReasonDoesNotProbe(t *testing.T) {
	called := false
	svc := newProbeServiceForTest(func(context.Context, probeTarget, string) (int, time.Duration, error) {
		called = true
		return 200, time.Millisecond, nil
	})

	target := openAITarget()
	target.SkipReason = "近 7 天无调用记录，无法确定上游落点"
	status, attempts := svc.probeOne(context.Background(), target, DefaultModelProbeConfig())

	require.False(t, called, "不可探测的模型不该发请求")
	require.Empty(t, attempts)
	require.False(t, status.Probed, "跳过必须与「探测了但失败」区分开")
	require.True(t, status.Healthy)
	require.Equal(t, target.SkipReason, status.LastError)
}

func TestProbeOneRespectsContextCancellation(t *testing.T) {
	svc := newProbeServiceForTest(func(ctx context.Context, _ probeTarget, _ string) (int, time.Duration, error) {
		return 0, 0, ctx.Err()
	})
	svc.attemptGap = time.Hour // 保证第二次尝试前就撞上取消

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	status, attempts := svc.probeOne(ctx, openAITarget(), DefaultModelProbeConfig())

	require.False(t, status.Healthy)
	require.LessOrEqual(t, len(attempts), 1, "取消后不该继续补打")
}

func TestDecodeModelProbeConfigNormalizes(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantAtt   int
		wantIntvl int
		wantTmout int
	}{
		{name: "空配置回退默认值", raw: "", wantAtt: 3, wantIntvl: 10, wantTmout: 20},
		{name: "脏 JSON 回退默认值", raw: "{not-json", wantAtt: 3, wantIntvl: 10, wantTmout: 20},
		{name: "越界值夹回区间", raw: `{"interval_minutes":0,"attempts":99,"timeout_seconds":999}`, wantAtt: 10, wantIntvl: 10, wantTmout: 120},
		{name: "合法值原样保留", raw: `{"interval_minutes":5,"attempts":2,"timeout_seconds":30}`, wantAtt: 2, wantIntvl: 5, wantTmout: 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := decodeModelProbeConfig(tc.raw)
			require.Equal(t, tc.wantAtt, cfg.Attempts)
			require.Equal(t, tc.wantIntvl, cfg.IntervalMinutes)
			require.Equal(t, tc.wantTmout, cfg.TimeoutSeconds)
		})
	}
}

func TestProbeProviderForSkipsUnsupportedPlatforms(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformKimi, PlatformZhipu, PlatformDeepseek,
		PlatformMiniMax, PlatformAnthropic, PlatformGemini, PlatformGrok} {
		if _, ok := probeProviderFor(platform); !ok {
			t.Fatalf("平台 %s 应支持探测", platform)
		}
	}
	for _, platform := range []string{PlatformCtyunVideo, PlatformWujieVideo, "unknown-platform"} {
		if _, ok := probeProviderFor(platform); ok {
			t.Fatalf("平台 %s 没有 chat 端点，不该被判为可探测", platform)
		}
	}
}

func TestBuildModelProbeAlertHTMLEscapesUserContent(t *testing.T) {
	status := &ModelProbeStatus{
		Model:               `<script>alert(1)</script>`,
		AccountName:         `a&b`,
		UpstreamModel:       "m",
		Platform:            "openai",
		Healthy:             false,
		ConsecutiveFailures: 3,
		LastError:           `<img src=x onerror=alert(1)>`,
	}
	body := buildModelProbeAlertHTML(status, nil, "站点")
	require.NotContains(t, body, "<script>alert(1)</script>")
	require.NotContains(t, body, "<img src=x")
	require.Contains(t, body, "&lt;script&gt;")
}

func TestProbeUpstreamURLAvoidsDoubleVersionSegment(t *testing.T) {
	cases := []struct {
		name string
		base string
		path string
		want string
	}{
		{
			name: "base 已带 /v2（百度千帆）不能再拼 /v1",
			base: "https://qianfan.baidubce.com/v2",
			path: "/v1/chat/completions",
			want: "https://qianfan.baidubce.com/v2/chat/completions",
		},
		{
			name: "base 已带 /v1 不重复",
			base: "https://api.deepseek.com/v1",
			path: "/v1/chat/completions",
			want: "https://api.deepseek.com/v1/chat/completions",
		},
		{
			name: "base 无版本段补 /v1",
			base: "https://api.openai.com",
			path: "/v1/chat/completions",
			want: "https://api.openai.com/v1/chat/completions",
		},
		{
			name: "智谱 base 已含 /api/paas/v4",
			base: "https://open.bigmodel.cn/api/paas/v4",
			path: "/api/paas/v4/chat/completions",
			want: "https://open.bigmodel.cn/api/paas/v4/chat/completions",
		},
		{
			name: "空 base 返回空串",
			base: "  ",
			path: "/v1/chat/completions",
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, probeUpstreamURL(tc.base, tc.path))
		})
	}
}

func TestSummarizeProbeBodyTruncatesAndFlattens(t *testing.T) {
	require.Empty(t, summarizeProbeBody(nil))
	long := strings.Repeat("x", 400)
	got := summarizeProbeBody([]byte("{\n  \"error\": \"" + long + "\"\n}"))
	require.Less(t, len(got), 200)
	require.NotContains(t, got, "\n")
	require.True(t, strings.HasSuffix(got, "…"))
}

func TestPickRoutePrefersTrafficThenMapping(t *testing.T) {
	traffic := map[string]ModelRouteRef{
		"glm-5.3":     {Model: "glm-5.3", AccountID: 2, UpstreamModel: "glm-5.3"},
		"deepseek-v4": {Model: "deepseek-v4", AccountID: 0, UpstreamModel: "脏落点"},
	}
	mapping := map[string]ModelRouteRef{
		"glm-5.3":     {Model: "glm-5.3", AccountID: 9, UpstreamModel: "别的账号"},
		"kimi-k3":     {Model: "kimi-k3", AccountID: 2, UpstreamModel: "qianfan-vl-v1"},
		"deepseek-v4": {Model: "deepseek-v4", AccountID: 7, UpstreamModel: "deepseek-v4"},
	}

	// 两个来源都有：真实流量优先。
	ref, ok, viaMapping := pickRoute("glm-5.3", traffic, mapping)
	require.True(t, ok)
	require.False(t, viaMapping, "真实流量命中时不应走兜底")
	require.Equal(t, int64(2), ref.AccountID)

	// 真实流量没有：走映射兜底（零流量模型的主场景）。
	ref, ok, viaMapping = pickRoute("kimi-k3", traffic, mapping)
	require.True(t, ok)
	require.True(t, viaMapping)
	require.Equal(t, int64(2), ref.AccountID)
	require.Equal(t, "qianfan-vl-v1", ref.UpstreamModel)

	// 真实流量落点脏（account_id 无效）：不能当命中，继续退到映射。
	ref, ok, viaMapping = pickRoute("deepseek-v4", traffic, mapping)
	require.True(t, ok)
	require.True(t, viaMapping)
	require.Equal(t, int64(7), ref.AccountID)

	// 两路都没有：交给上层写「未探测」原因。
	_, ok, _ = pickRoute("unknown-model", traffic, mapping)
	require.False(t, ok)
}

func TestNextOfflineRounds(t *testing.T) {
	// 健康、未探测都归零：计数器只表达「当前连续坏了多少轮」。
	require.Equal(t, 0, nextOfflineRounds(&ModelProbeStatus{Probed: true, Healthy: true}, nil))
	require.Equal(t, 0, nextOfflineRounds(&ModelProbeStatus{Probed: false}, nil))
	require.Equal(t, 0, nextOfflineRounds(nil, nil))

	// 首次失败只计 1 轮：这是「抖动」与「真离线」的分界点。
	first := &ModelProbeStatus{Probed: true, Healthy: false}
	require.Equal(t, 1, nextOfflineRounds(first, nil))
	require.Equal(t, 1, nextOfflineRounds(first, &ModelProbeStatus{Probed: true, Healthy: true, OfflineRounds: 0}))

	// 连续失败累加，跨轮记住。
	second := &ModelProbeStatus{Probed: true, Healthy: false}
	require.Equal(t, 2, nextOfflineRounds(second, &ModelProbeStatus{Probed: true, Healthy: false, OfflineRounds: 1}))
	require.Equal(t, 3, nextOfflineRounds(second, &ModelProbeStatus{Probed: true, Healthy: false, OfflineRounds: 2}))

	// 中间恢复一轮立刻归零，下次失败重新从 1 开始。
	require.Equal(t, 0, nextOfflineRounds(&ModelProbeStatus{Probed: true, Healthy: true}, &ModelProbeStatus{Probed: true, Healthy: false, OfflineRounds: 5}))
}
