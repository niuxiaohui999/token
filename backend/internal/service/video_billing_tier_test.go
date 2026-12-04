//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func videoTierFloatPtr(v float64) *float64 { return &v }

// 档位标签必须能用一维标签同时表达「分辨率」与「输入是否含视频」两个维度，
// 否则含视频与不含视频会被算成同一档（上游豆包 Seedance 2.0 正是按这两维分档）。
func TestVideoBillingTierLabelEncodesResolutionAndVideoInput(t *testing.T) {
	t.Parallel()

	cases := []struct {
		resolution    string
		hasVideoInput bool
		want          string
	}{
		{"720p", false, "720p"},
		{"720p", true, "720p+video"},
		{"1080P", false, "1080p"},
		{" 1080p ", true, "1080p+video"},
		{"2160p", true, "4k+video"},
		{"4K", false, "4k"},
		{"hd", false, "720p"},
		{"UHD", true, "4k+video"},
		// 无法识别的分辨率不编造档位：编造标签只会全部落空，还掩盖了上游改了档位名。
		{"1080i", false, ""},
		{"potato", true, ""},
		{"", false, ""},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, VideoBillingTierLabel(tc.resolution, tc.hasVideoInput),
			"resolution=%q hasVideoInput=%v", tc.resolution, tc.hasVideoInput)
	}
}

func TestParseVideoBillingTierRoundTrip(t *testing.T) {
	t.Parallel()

	for _, resolution := range []string{"480p", "720p", "1080p", "4k"} {
		for _, hasVideoInput := range []bool{false, true} {
			label := VideoBillingTierLabel(resolution, hasVideoInput)
			gotResolution, gotVideoInput, ok := ParseVideoBillingTier(label)
			require.True(t, ok, "label=%q", label)
			require.Equal(t, resolution, gotResolution, "label=%q", label)
			require.Equal(t, hasVideoInput, gotVideoInput, "label=%q", label)
		}
	}

	// 大小写与首尾空白不影响解析（配置表里人工输入的标签未必规范）。
	gotResolution, gotVideoInput, ok := ParseVideoBillingTier("  1080P+VIDEO ")
	require.True(t, ok)
	require.Equal(t, VideoBillingResolution1080P, gotResolution)
	require.True(t, gotVideoInput)

	for _, label := range []string{"", "   ", "potato", "1080i", "+video", "video"} {
		_, _, ok := ParseVideoBillingTier(label)
		require.False(t, ok, "label=%q", label)
	}
}

// token 区间定价与视频档位定价共用 groups.model_pricing[].intervals 一个数组
// （ResolvedPricing.Intervals 与 RequestTiers 同源），判定必须能区分两者。
func TestIsVideoBillingTierLabelDistinguishesTokenIntervals(t *testing.T) {
	t.Parallel()

	for _, label := range []string{"480p", "720p+video", "4k", "1080P+VIDEO"} {
		require.True(t, IsVideoBillingTierLabel(label), "label=%q", label)
	}
	for _, label := range []string{"", "0-100000", "default", "1M", "grok-imagine-video-2"} {
		require.False(t, IsVideoBillingTierLabel(label), "label=%q", label)
	}
}

func TestVideoBillingTierLabelForResult(t *testing.T) {
	t.Parallel()

	// 非视频请求必须返回空串，否则会去匹配档位价，改变既有模型的取价路径。
	require.Empty(t, VideoBillingTierLabelForResult(nil))
	require.Empty(t, VideoBillingTierLabelForResult(&OpenAIForwardResult{}))
	require.Empty(t, VideoBillingTierLabelForResult(&OpenAIForwardResult{VideoResolution: "1080p"}))

	require.Equal(t, "1080p", VideoBillingTierLabelForResult(&OpenAIForwardResult{
		VideoCount: 1, VideoResolution: "1080p",
	}))
	require.Equal(t, "1080p+video", VideoBillingTierLabelForResult(&OpenAIForwardResult{
		VideoCount: 1, VideoResolution: "1080p", HasVideoInput: true,
	}))
	// 分辨率缺失时兜底到最低档，与 usage_logs.video_resolution 的记录口径同档：
	// 「记录的分辨率」与「实际扣费的分辨率」必须是同一个档。
	require.Equal(t, "480p", VideoBillingTierLabelForResult(&OpenAIForwardResult{VideoCount: 1}))
}

func TestTokenPricingIntervalsIsolatesVideoTierRows(t *testing.T) {
	t.Parallel()

	intervals := []PricingInterval{
		{TierLabel: "720p", InputPrice: videoTierFloatPtr(1e-6)},
		{TierLabel: "", MinTokens: 0, InputPrice: videoTierFloatPtr(5e-5)},
		{TierLabel: "720p+video", InputPrice: videoTierFloatPtr(2e-6)},
	}
	filtered := TokenPricingIntervals(intervals)
	require.Len(t, filtered, 1)
	require.Equal(t, "", filtered[0].TierLabel)
	require.Equal(t, 5e-5, *filtered[0].InputPrice)

	// 无档位行时原样返回入参切片，避免每个请求都重建切片。
	tokenOnly := []PricingInterval{{TierLabel: "", InputPrice: videoTierFloatPtr(1e-5)}}
	require.Len(t, TokenPricingIntervals(tokenOnly), 1)
	require.Empty(t, TokenPricingIntervals(nil))
}

func TestGetIntervalPricingByTierPicksTierTokenPrice(t *testing.T) {
	t.Parallel()

	resolver := &ModelPricingResolver{}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		BasePricing: &ModelPricing{InputPricePerToken: 1.6e-5, OutputPricePerToken: 1.6e-5},
		Intervals: []PricingInterval{
			{TierLabel: "1080p", InputPrice: videoTierFloatPtr(5.1e-5), OutputPrice: videoTierFloatPtr(5.1e-5)},
			{TierLabel: "1080p+video", InputPrice: videoTierFloatPtr(3.1e-5), OutputPrice: videoTierFloatPtr(3.1e-5)},
		},
	}

	pricing := resolver.GetIntervalPricingByTier(resolved, "1080p+video")
	require.NotNil(t, pricing)
	require.Equal(t, 3.1e-5, pricing.InputPricePerToken)
	require.Equal(t, 3.1e-5, pricing.OutputPricePerToken)

	// 未配置的档位返回 nil，调用方据此回落基础价，而不是拿编造价格出账。
	require.Nil(t, resolver.GetIntervalPricingByTier(resolved, "4k"))
	require.Nil(t, resolver.GetIntervalPricingByTier(resolved, ""))
	require.Nil(t, resolver.GetIntervalPricingByTier(nil, "1080p"))
}

// 只配了按秒价（PerRequestPrice）的档位不能被 token 取价命中，否则按秒档会被
// 当成 token 单价出账（量纲完全不同）。
func TestGetIntervalPricingByTierIgnoresPerSecondOnlyTier(t *testing.T) {
	t.Parallel()

	resolver := &ModelPricingResolver{}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		BasePricing: &ModelPricing{InputPricePerToken: 1.6e-5},
		Intervals: []PricingInterval{
			{TierLabel: "720p", PerRequestPrice: videoTierFloatPtr(0.28)},
		},
	}
	require.Nil(t, resolver.GetIntervalPricingByTier(resolved, "720p"))
}

// 端到端：token 模式下同一模型按档位收不同 token 单价，档位未配置时回落基础价。
func TestCalculateTokenCostPrefersVideoTierOverBasePricing(t *testing.T) {
	t.Parallel()

	svc := &BillingService{}
	resolver := &ModelPricingResolver{}
	base := &ModelPricing{InputPricePerToken: 1.6e-5, OutputPricePerToken: 1.6e-5}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		Source:      PricingSourceGroup,
		BasePricing: base,
		Intervals: []PricingInterval{
			{TierLabel: "1080p", InputPrice: videoTierFloatPtr(5.1e-5), OutputPrice: videoTierFloatPtr(5.1e-5)},
			{TierLabel: "1080p+video", InputPrice: videoTierFloatPtr(3.1e-5), OutputPrice: videoTierFloatPtr(3.1e-5)},
		},
	}
	tokens := UsageTokens{InputTokens: 1000, OutputTokens: 2000}

	cost, err := svc.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "doubao-seedance-2.0-mini",
		Tokens: tokens, RequestCount: 1, RateMultiplier: 1,
		Resolver: resolver, Resolved: resolved, SizeTier: "1080p+video",
	})
	require.NoError(t, err)
	require.InDelta(t, 1000*3.1e-5, cost.InputCost, 1e-12)
	require.InDelta(t, 2000*3.1e-5, cost.OutputCost, 1e-12)

	// 不含视频（无 +video 后缀）拿的是另一档价，证明两个维度确实分开。
	costNoVideo, err := svc.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "doubao-seedance-2.0-mini",
		Tokens: tokens, RequestCount: 1, RateMultiplier: 1,
		Resolver: resolver, Resolved: resolved, SizeTier: "1080p",
	})
	require.NoError(t, err)
	require.InDelta(t, 1000*5.1e-5, costNoVideo.InputCost, 1e-12)

	// 请求档未配置（4k）：条目已启用档位定价 ⇒ 直接报「无价可循」，不再回落基础价。
	_, err = svc.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "doubao-seedance-2.0-mini",
		Tokens: tokens, RequestCount: 1, RateMultiplier: 1,
		Resolver: resolver, Resolved: resolved, SizeTier: "4k",
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable)

	// 非视频请求（空档位）仍回落基础价，行为与历史一致。
	fallback, err := svc.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "doubao-seedance-2.0-mini",
		Tokens: tokens, RequestCount: 1, RateMultiplier: 1,
		Resolver: resolver, Resolved: resolved,
	})
	require.NoError(t, err)
	require.InDelta(t, 1000*1.6e-5, fallback.InputCost, 1e-12)
	require.InDelta(t, 2000*1.6e-5, fallback.OutputCost, 1e-12)
}

// 条目没配任何档位行（仅基础价的存量模型，如 tudou）：视频请求仍按基础价出账，
// 不被「档位缺价报错」波及 —— 用户此前明确裁定这类条目先不动。
func TestCalculateTokenCostWithoutTierRowsStillFallsBackToBasePrice(t *testing.T) {
	t.Parallel()

	svc := &BillingService{}
	resolver := &ModelPricingResolver{}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		Source:      PricingSourceGroup,
		BasePricing: &ModelPricing{InputPricePerToken: 1.5e-5, OutputPricePerToken: 1.5e-5},
	}

	cost, err := svc.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "tudou",
		Tokens: UsageTokens{InputTokens: 1000, OutputTokens: 2000}, RequestCount: 1, RateMultiplier: 1,
		Resolver: resolver, Resolved: resolved, SizeTier: "720p+video",
	})
	require.NoError(t, err, "无档位行的条目不得被档位缺价报错拦下")
	require.InDelta(t, 1000*1.5e-5, cost.InputCost, 1e-12)
	require.InDelta(t, 2000*1.5e-5, cost.OutputCost, 1e-12)
}

// 回归：档位行与 token 区间行同处一个 intervals 数组。档位行通常由前端按
// min_tokens=0 / max_tokens=null 生成，若不隔离，FindMatchingInterval 会把任意
// token 数都命中档位行，让 token 区间定价取到档位价。
func TestTokenIntervalMatchingIsNotHijackedByVideoTierRows(t *testing.T) {
	t.Parallel()

	resolver := &ModelPricingResolver{}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		BasePricing: &ModelPricing{InputPricePerToken: 9e-5},
		Intervals: []PricingInterval{
			{TierLabel: "720p", MinTokens: 0, InputPrice: videoTierFloatPtr(1e-6)},
			{TierLabel: "", MinTokens: 0, InputPrice: videoTierFloatPtr(5e-5)},
		},
	}

	pricing := resolver.GetIntervalPricing(resolved, 1000)
	require.NotNil(t, pricing)
	require.Equal(t, 5e-5, pricing.InputPricePerToken,
		"token 区间定价被视频档位行劫持：取到了档位价")
}

func TestDetectVideoInputInRequestBody(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		body string
		want bool
	}{
		{"顶层 video_url 元素", `{"model":"doubao-seedance-2.0-mini","content":[{"type":"video_url","video_url":{"url":"https://x/a.mp4"},"role":"reference_video"}]}`, true},
		{"仅 url 无 type", `{"content":[{"video_url":{"url":"https://x/a.mp4"}}]}`, true},
		{"图片输入不算视频输入", `{"content":[{"type":"image_url","image_url":{"url":"https://x/a.png"},"role":"first_frame"}]}`, false},
		{"文本提示词不算视频输入", `{"content":[{"type":"text","text":"一只猫 --rs 720p --dur 5"}]}`, false},
		{"图文混合不算视频输入", `{"content":[{"type":"text","text":"x"},{"type":"image_url","image_url":{"url":"https://x/a.png"}}]}`, false},
		{"空 content", `{"content":[]}`, false},
		{"缺 content", `{"model":"m"}`, false},
		{"video_url 为空对象", `{"content":[{"type":"video_url","video_url":{"url":""}}]}`, true},
		{"非法 JSON", `{"content":[`, false},
		{"空请求体", ``, false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, DetectVideoInputInRequestBody([]byte(tc.body)), "case=%s", tc.name)
	}
}

// 快照必须能带上「输入是否含视频」：计费发生在任务查询阶段（GET 请求体为空），
// 该维度只有创建这一刻能判定。
func TestGrokVideoPendingBillingCarriesHasVideoInput(t *testing.T) {
	t.Parallel()

	pending := GrokVideoPendingBilling{
		Model: "doubao-seedance-2.0-mini", BillingModel: "doubao-seedance-2.0-mini",
		HasVideoInput: true, VideoResolution: "1080p", VideoDurationSeconds: 5,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	encoded, err := json.Marshal(pending)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"has_video_input":true`)

	// 快照要经 Redis JSON 往返，反向解析必须把该字段带回来，否则查询阶段回填不到。
	var decoded GrokVideoPendingBilling
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.True(t, decoded.HasVideoInput)
	require.Equal(t, "1080p", decoded.VideoResolution)

	// 不含视频输入的快照不应多写这个键（omitempty），避免历史快照形态漂移。
	encodedNoVideo, err := json.Marshal(GrokVideoPendingBilling{Model: "m"})
	require.NoError(t, err)
	require.NotContains(t, string(encodedNoVideo), "has_video_input")
}

func videoTierIntPtr(v int) *int { return &v }

// token 模式下的视频档位行必须能**多档并存**：管理端「添加视频档位」生成的行
// 一律是 min_tokens=0 / max_tokens=null，若让它们参与「无界区间只能有一个且在
// 最后」的 token 区间校验，运营者配第二个档位就会被 400 拦下 —— 等于后端取价
// 写完了但价在 UI 上配不出来（本轮线上实测踩到的阻断点）。
func TestValidateIntervalsAllowsMultipleVideoTierRowsInTokenMode(t *testing.T) {
	t.Parallel()

	tiers := []string{
		"480p", "720p", "1080p", "4k",
		"480p+video", "720p+video", "1080p+video", "4k+video",
	}
	rows := make([]PricingInterval, 0, len(tiers))
	for i, label := range tiers {
		price := float64(i+1) * 1e-6
		rows = append(rows, PricingInterval{
			MinTokens: 0, MaxTokens: nil, TierLabel: label,
			InputPrice: videoTierFloatPtr(price), OutputPrice: videoTierFloatPtr(price),
			SortOrder: i,
		})
	}
	require.NoError(t, ValidateIntervals(rows, BillingModeToken),
		"8 个档位行并存必须通过校验，否则管理端配不出分层价")

	// 档位行与真实 token 区间混配时，token 区间部分仍正常放行。
	base := 1e-5
	withInterval := append([]PricingInterval{}, rows...)
	withInterval = append(withInterval,
		PricingInterval{MinTokens: 0, MaxTokens: videoTierIntPtr(1000), InputPrice: videoTierFloatPtr(base)},
		PricingInterval{MinTokens: 1000, MaxTokens: videoTierIntPtr(2000), InputPrice: videoTierFloatPtr(base)},
	)
	require.NoError(t, ValidateIntervals(withInterval, BillingModeToken))

	// 但真正的两条无界 token 区间仍必须被拒 —— 档位行不参与计数，不是「豁免一切」。
	twoUnbounded := []PricingInterval{
		{MinTokens: 0, MaxTokens: videoTierIntPtr(1000), InputPrice: videoTierFloatPtr(base)},
		{MinTokens: 1000, MaxTokens: nil, InputPrice: videoTierFloatPtr(base)},
		{MinTokens: 2000, MaxTokens: nil, InputPrice: videoTierFloatPtr(base)},
	}
	require.Error(t, ValidateIntervals(twoUnbounded, BillingModeToken))

	// token 区间重叠也要照旧拦住。
	overlap := []PricingInterval{
		{MinTokens: 0, MaxTokens: videoTierIntPtr(2000), InputPrice: videoTierFloatPtr(base)},
		{MinTokens: 1000, MaxTokens: nil, InputPrice: videoTierFloatPtr(base)},
	}
	require.Error(t, ValidateIntervals(overlap, BillingModeToken))
}
