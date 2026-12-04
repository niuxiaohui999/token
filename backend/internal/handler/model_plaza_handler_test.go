//go:build unit

package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func plazaGroups() []service.PlazaGroup {
	return []service.PlazaGroup{
		{ID: 1, Name: "public-standard", Platform: "anthropic", SubscriptionType: "standard", RateMultiplier: 1},
		{ID: 2, Name: "exclusive-a", Platform: "anthropic", IsExclusive: true, RateMultiplier: 0.5},
		{ID: 3, Name: "public-subscription", Platform: "openai", SubscriptionType: "subscription", RateMultiplier: 1},
		{ID: 4, Name: "exclusive-b", Platform: "openai", IsExclusive: true, RateMultiplier: 0.8},
	}
}

func TestFilterPlazaVisibleGroups_AnonymousSeesOnlyNonExclusive(t *testing.T) {
	// 匿名(allowedExclusive == nil):仅非专属分组;订阅型公开分组照常可见(橱窗语义)。
	visible := filterPlazaVisibleGroups(plazaGroups(), nil, false)
	require.Len(t, visible, 2)
	ids := []int64{visible[0].ID, visible[1].ID}
	require.ElementsMatch(t, []int64{1, 3}, ids)
}

func TestFilterPlazaVisibleGroups_AuthedSeesGrantedExclusive(t *testing.T) {
	// 登录:非专属 + 授权的专属;未授权的专属仍不可见。
	allowed := map[int64]struct{}{2: {}}
	visible := filterPlazaVisibleGroups(plazaGroups(), allowed, false)
	require.Len(t, visible, 3)
	ids := make([]int64, 0, len(visible))
	for _, g := range visible {
		ids = append(ids, g.ID)
	}
	require.ElementsMatch(t, []int64{1, 2, 3}, ids)
}

func TestFilterPlazaVisibleGroups_AuthedEmptySetSeesNoExclusive(t *testing.T) {
	// 登录但无任何专属授权(空集合,非 nil):与匿名同样只见非专属,
	// 但语义区分要保持——空集合不能被当作 nil 匿名分支。
	visible := filterPlazaVisibleGroups(plazaGroups(), map[int64]struct{}{}, false)
	require.Len(t, visible, 2)
}

func TestFilterPlazaVisibleGroups_RestrictedUserSeesOnlyGrantedPublic(t *testing.T) {
	// 开启公开分组限制后，公开分组也必须落在授权集合内，否则用户会在广场
	// 看到自己实际绑定不了的分组。
	allowed := map[int64]struct{}{1: {}, 2: {}}
	visible := filterPlazaVisibleGroups(plazaGroups(), allowed, true)
	ids := make([]int64, 0, len(visible))
	for _, g := range visible {
		ids = append(ids, g.ID)
	}
	// 3 是未授权的公开分组，受限后不可见；4 是未授权的专属分组，一贯不可见。
	require.ElementsMatch(t, []int64{1, 2}, ids)
}

func TestFilterPlazaVisibleGroups_RestrictionDoesNotAffectAnonymous(t *testing.T) {
	// 匿名没有用户记录，限制标志无从谈起，可见性必须与未受限时一致。
	visible := filterPlazaVisibleGroups(plazaGroups(), nil, true)
	ids := make([]int64, 0, len(visible))
	for _, g := range visible {
		ids = append(ids, g.ID)
	}
	require.ElementsMatch(t, []int64{1, 3}, ids)
}

func TestFilterPlazaVisibleGroups_SubscribedExclusiveGroup(t *testing.T) {
	groups := []service.PlazaGroup{
		{ID: 42, IsExclusive: true, SubscriptionType: "subscription"},
		{ID: 43, IsExclusive: true, SubscriptionType: "subscription"},
		{ID: 44, IsExclusive: true, SubscriptionType: "standard"},
	}
	require.Empty(t, filterPlazaVisibleGroups(groups, nil, false))
	for _, restricted := range []bool{false, true} {
		visible := filterPlazaVisibleGroups(groups, map[int64]struct{}{42: {}}, restricted)
		require.Len(t, visible, 1)
		require.Equal(t, int64(42), visible[0].ID)
	}
}

func TestModelPlazaHandler_NilSettingServiceFailsClosed404(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &ModelPlazaHandler{} // settingService == nil → fail-closed
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-plaza", nil)

	h.Get(c)

	require.Equal(t, http.StatusNotFound, w.Code)
}

// ---------------------------------------------------------------------------
// 价格折算与「不外发倍率」安全契约
//
// 2026-09-15 起模型广场只下发折算后的最终实付价：分组/用户/条目/生图/分时各层
// 倍率都必须在服务端折算进绝对价，响应报文里不得出现任何倍率字段。
// ---------------------------------------------------------------------------

func plazaJSON(t *testing.T, g *service.PlazaGroup, userRates map[int64]float64) map[string]any {
	t.Helper()
	raw, err := json.Marshal(toModelPlazaGroupDTO(g, userRates))
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	return decoded
}

func modelOf(t *testing.T, decoded map[string]any, idx int) map[string]any {
	t.Helper()
	models := decoded["models"].([]any)
	require.Truef(t, len(models) > idx, "模型条目不足：需要 index %d，实有 %d", idx, len(models))
	return models[idx].(map[string]any)
}

func pricingOf(t *testing.T, model map[string]any) map[string]any {
	t.Helper()
	pricing, ok := model["pricing"].(map[string]any)
	require.True(t, ok, "model.pricing 必须是对象")
	return pricing
}

// requireNoMultiplierKey 递归扫描 JSON 键名：出现任何含 "multiplier" 的键即失败。
// 这是「接口不外发倍率」这条商业契约的守护测试——它比逐字段断言更难被绕过。
func requireNoMultiplierKey(t *testing.T, raw []byte) {
	t.Helper()
	var node any
	require.NoError(t, json.Unmarshal(raw, &node))

	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch typed := v.(type) {
		case map[string]any:
			for k, child := range typed {
				require.NotContainsf(t, strings.ToLower(k), "multiplier",
					"模型广场响应不得下发任何倍率字段，发现 %s.%s", path, k)
				walk(path+"."+k, child)
			}
		case []any:
			for i, child := range typed {
				walk(fmt.Sprintf("%s[%d]", path, i), child)
			}
		}
	}
	walk("$", node)
}

func TestToModelPlazaGroupDTO_FoldsGroupRateIntoPrices(t *testing.T) {
	g := service.PlazaGroup{
		ID: 1, Name: "std", Platform: "anthropic", SubscriptionType: "standard",
		RateMultiplier: 1.5,
		Models: []service.PlazaModel{{
			Name:     "claude-sonnet",
			Platform: "anthropic",
			Pricing: &service.ChannelModelPricing{
				BillingMode: service.BillingModeToken,
				InputPrice:  testPtr(3e-6),
				OutputPrice: testPtr(15e-6),
			},
		}},
	}

	pricing := pricingOf(t, modelOf(t, plazaJSON(t, &g, nil), 0))
	require.InDelta(t, 4.5e-6, pricing["input_price"].(float64), 1e-15)
	require.InDelta(t, 22.5e-6, pricing["output_price"].(float64), 1e-15)
}

func TestToModelPlazaGroupDTO_UserRateWinsOverGroupRate(t *testing.T) {
	g := service.PlazaGroup{
		ID: 2, Name: "vip", Platform: "anthropic", SubscriptionType: "standard",
		RateMultiplier: 1.5,
		Models: []service.PlazaModel{{
			Name:     "claude-sonnet",
			Platform: "anthropic",
			Pricing: &service.ChannelModelPricing{
				BillingMode: service.BillingModeToken,
				InputPrice:  testPtr(3e-6),
			},
		}},
	}

	// 该用户专属倍率 0.5，覆盖分组默认 1.5。
	pricing := pricingOf(t, modelOf(t, plazaJSON(t, &g, map[int64]float64{2: 0.5}), 0))
	require.InDelta(t, 1.5e-6, pricing["input_price"].(float64), 1e-15)
}

func TestToModelPlazaGroupDTO_EntrySaleMultiplierBeatsUserRate(t *testing.T) {
	g := service.PlazaGroup{
		ID: 3, Name: "flash-sale", Platform: "deepseek", SubscriptionType: "standard",
		RateMultiplier: 1.5,
		Models: []service.PlazaModel{{
			Name:     "deepseek-v4-flash",
			Platform: "deepseek",
			Pricing: &service.ChannelModelPricing{
				BillingMode:    service.BillingModeToken,
				InputPrice:     testPtr(1e-6),
				SaleMultiplier: testPtr(2),
			},
		}},
	}

	// 条目级销售倍率 2 优先于分组 1.5 与用户专属 0.5（与后端扣费口径一致）。
	pricing := pricingOf(t, modelOf(t, plazaJSON(t, &g, map[int64]float64{3: 0.5}), 0))
	require.InDelta(t, 2e-6, pricing["input_price"].(float64), 1e-15)
}

func TestToModelPlazaGroupDTO_ImageIndependentRateAppliesToRequestPrice(t *testing.T) {
	g := service.PlazaGroup{
		ID: 9, Name: "img", Platform: "openai", SubscriptionType: "standard",
		RateMultiplier: 1.5, ImageRateIndependent: true, ImageRateMultiplier: 3,
		Models: []service.PlazaModel{{
			Name:     "gpt-image",
			Platform: "openai",
			Pricing: &service.ChannelModelPricing{
				BillingMode:     service.BillingModeImage,
				PerRequestPrice: testPtr(0.02),
				InputPrice:      testPtr(1e-6),
			},
		}},
	}

	pricing := pricingOf(t, modelOf(t, plazaJSON(t, &g, nil), 0))
	// 按图价取生图独立倍率 3；token 价仍走分组倍率 1.5。
	require.InDelta(t, 0.06, pricing["per_request_price"].(float64), 1e-15)
	require.InDelta(t, 1.5e-6, pricing["input_price"].(float64), 1e-15)
}

func TestToModelPlazaGroupDTO_ResolvesTierMultipliersBeforeScaling(t *testing.T) {
	maxTokens := 272000
	g := service.PlazaGroup{
		ID: 5, Name: "ladder", Platform: "deepseek", SubscriptionType: "standard",
		RateMultiplier: 1.5,
		Models: []service.PlazaModel{{
			Name:     "deepseek-v4-pro",
			Platform: "deepseek",
			Pricing: &service.ChannelModelPricing{
				BillingMode: service.BillingModeToken,
				InputPrice:  testPtr(2e-6),
				Intervals: []service.PricingInterval{
					{MinTokens: 0, MaxTokens: &maxTokens, TierLabel: "≤272K"},
					// 无绝对价、只给 3 倍相对倍率 → 解析成 2e-6 × 3 = 6e-6，再乘分组 1.5 = 9e-6。
					{MinTokens: 272000, TierLabel: ">272K", InputMultiplier: testPtr(3)},
				},
			},
			LongContextBasis: service.ContextPricingBasisWholeRequest,
		}},
	}

	decoded := plazaJSON(t, &g, nil)
	model := modelOf(t, decoded, 0)
	require.Equal(t, "whole_request", model["long_context_basis"])

	tiers := pricingOf(t, model)["intervals"].([]any)
	require.Len(t, tiers, 2)
	// 第一档未配绝对价也无倍率 → 回落基础价，再乘分组倍率。
	require.InDelta(t, 3e-6, tiers[0].(map[string]any)["input_price"].(float64), 1e-15)
	require.InDelta(t, 9e-6, tiers[1].(map[string]any)["input_price"].(float64), 1e-15)
	require.NotContains(t, tiers[1].(map[string]any), "input_multiplier",
		"区间相对倍率必须解析成绝对值，不得外发")
}

func TestToModelPlazaGroupDTO_TimePricingCarriesFoldedPrices(t *testing.T) {
	g := service.PlazaGroup{
		ID: 4, Name: "cn", Platform: "deepseek", SubscriptionType: "standard",
		RateMultiplier: 2,
		Models: []service.PlazaModel{{
			Name:     "deepseek-chat",
			Platform: "deepseek",
			Pricing:  &service.ChannelModelPricing{BillingMode: service.BillingModeToken, InputPrice: testPtr(1e-6)},
			TimePricing: &service.TimePricingSchedule{Timezone: "Asia/Shanghai", Periods: []service.TimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
		}, {
			Name:     "deepseek-reasoner",
			Platform: "deepseek",
			Pricing:  &service.ChannelModelPricing{BillingMode: service.BillingModeToken, InputPrice: testPtr(0.56e-6)},
			TimePricing: &service.TimePricingSchedule{Timezone: "Asia/Shanghai", WeekdaysOnly: true, Periods: []service.TimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
		}},
	}

	decoded := plazaJSON(t, &g, nil)
	tp := modelOf(t, decoded, 0)["time_pricing"].(map[string]any)
	require.Equal(t, "Asia/Shanghai", tp["timezone"])
	_, hasWeekdaysOnly := tp["weekdays_only"]
	require.False(t, hasWeekdaysOnly, "未开启仅工作日时字段省略")

	periods := tp["periods"].([]any)
	require.Len(t, periods, 1)
	first := periods[0].(map[string]any)
	require.Equal(t, "00:30", first["start_time"])
	require.Equal(t, "08:30", first["end_time"])
	// 基础 1e-6 × 分组 2 = 2e-6，再 × 时段 0.5 = 1e-6。
	require.InDelta(t, 1e-6, first["input_price"].(float64), 1e-18)

	weekdaysTP := modelOf(t, decoded, 1)["time_pricing"].(map[string]any)
	require.Equal(t, true, weekdaysTP["weekdays_only"])
}

func TestToModelPlazaGroupDTO_OfficialLadderFlagWithoutOfficialPrices(t *testing.T) {
	maxTokens := 272000
	g := service.PlazaGroup{
		ID: 6, Name: "lc", Platform: "openai", SubscriptionType: "standard",
		RateMultiplier: 1,
		Models: []service.PlazaModel{{
			Name:     "gpt-5.4",
			Platform: "openai",
			Pricing: &service.ChannelModelPricing{
				BillingMode: service.BillingModeToken,
				InputPrice:  testPtr(2.5e-6),
			},
			OfficialPricing: &service.PlazaOfficialPricing{
				InputPrice: testPtr(2.5e-6),
				Intervals: []service.PricingInterval{
					{MinTokens: 0, MaxTokens: &maxTokens, TierLabel: "≤272K", InputPrice: testPtr(2.5e-6)},
					{MinTokens: 272000, TierLabel: ">272K", InputPrice: testPtr(5e-6)},
				},
			},
		}, {
			Name:            "gpt-5.4-mini",
			Platform:        "openai",
			Pricing:         &service.ChannelModelPricing{BillingMode: service.BillingModeToken, InputPrice: testPtr(1e-6)},
			OfficialPricing: &service.PlazaOfficialPricing{InputPrice: testPtr(1e-6)},
		}},
	}

	decoded := plazaJSON(t, &g, nil)

	// 官方两档 → 标记为 true，供「分组关闭阶梯计费」的提示使用。
	ladder := modelOf(t, decoded, 0)
	require.Equal(t, true, ladder["has_official_ladder"])
	require.NotContains(t, ladder, "official_pricing", "官方参考价不得再下发")

	// 官方单档 → 标记省略。
	require.NotContains(t, modelOf(t, decoded, 1), "has_official_ladder")
}

// TestToModelPlazaGroupDTO_TimePricingScalesTiersPerPeriod 守护视频分档模型的时段价：
// 平价字段装的是「兜底基础价 × 时段倍率」，对该模型不是任何一档的真实单价；
// 档位价必须逐档随本时段倍率折算后下发，前端才能逐档渲染真数。
func TestToModelPlazaGroupDTO_TimePricingScalesTiersPerPeriod(t *testing.T) {
	g := service.PlazaGroup{
		ID: 7, Name: "seedance", Platform: service.PlatformCtyunVideo, RateMultiplier: 2,
		Models: []service.PlazaModel{{
			Name:     "cdance2.0-0807",
			Platform: service.PlatformCtyunVideo,
			Pricing: &service.ChannelModelPricing{
				BillingMode: service.BillingModeToken,
				// 兜底基础价：多档时前端不展示它，仅为时段平价字段兜底。
				InputPrice: testPtr(1e-7),
				Intervals: []service.PricingInterval{
					{TierLabel: "480p", InputPrice: testPtr(3.68e-5), OutputPrice: testPtr(3.68e-5)},
					{TierLabel: "480p+video", InputPrice: testPtr(2.24e-5), OutputPrice: testPtr(2.24e-5)},
				},
			},
			TimePricing: &service.TimePricingSchedule{Timezone: "Asia/Shanghai", Periods: []service.TimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
			VideoTierPricing: true,
		}},
	}

	decoded := plazaJSON(t, &g, nil)
	periods := modelOf(t, decoded, 0)["time_pricing"].(map[string]any)["periods"].([]any)
	require.Len(t, periods, 1)
	first := periods[0].(map[string]any)

	// 平价字段：兜底 1e-7 × 分组 2 × 时段 0.5 = 1e-7。
	require.InDelta(t, 1e-7, first["input_price"].(float64), 1e-18)

	// 档位价逐档折算：3.68e-5 × 2 × 0.5 = 3.68e-5；2.24e-5 × 2 × 0.5 = 2.24e-5。
	tiers := first["intervals"].([]any)
	require.Len(t, tiers, 2)
	require.Equal(t, "480p", tiers[0].(map[string]any)["tier_label"])
	require.InDelta(t, 3.68e-5, tiers[0].(map[string]any)["input_price"].(float64), 1e-18)
	require.Equal(t, "480p+video", tiers[1].(map[string]any)["tier_label"])
	require.InDelta(t, 2.24e-5, tiers[1].(map[string]any)["input_price"].(float64), 1e-18)
}

func TestToModelPlazaGroupDTO_VideoTierPricingFlag(t *testing.T) {
	// 视频档位价与 token 上下文阶梯量纲不同（档位价与 token 数无关、输入输出同价），
	// 展示侧要换成单列「档位 → 单价」：标记必须透到 DTO，
	// 未启用分档的模型不得带这个字段（omitempty）。
	video := service.PlazaModel{
		Name: "cdance2.0-0807", Platform: service.PlatformCtyunVideo,
		Pricing: &service.ChannelModelPricing{
			BillingMode: service.BillingModeToken,
			Intervals: []service.PricingInterval{
				{TierLabel: "480p", InputPrice: testPtr(3.68e-5), OutputPrice: testPtr(3.68e-5)},
				{TierLabel: "480p+video", InputPrice: testPtr(2.24e-5), OutputPrice: testPtr(2.24e-5)},
			},
		},
		VideoTierPricing: true,
	}
	plain := service.PlazaModel{
		Name: "claude-sonnet", Platform: service.PlatformAnthropic,
		Pricing: &service.ChannelModelPricing{BillingMode: service.BillingModeToken},
	}
	g := service.PlazaGroup{
		ID: 6, Name: "seedance", Platform: service.PlatformCtyunVideo, RateMultiplier: 1,
		Models: []service.PlazaModel{video, plain},
	}

	decoded := plazaJSON(t, &g, nil)
	require.Equal(t, true, modelOf(t, decoded, 0)["video_tier_pricing"])
	require.NotContains(t, modelOf(t, decoded, 1), "video_tier_pricing",
		"未启用视频分档的模型不带该字段")

	// 档位标签原样透出（前端据此直接渲染 `480p` / `480p+video`）。
	tiers := pricingOf(t, modelOf(t, decoded, 0))["intervals"].([]any)
	require.Len(t, tiers, 2)
	require.Equal(t, "480p+video", tiers[1].(map[string]any)["tier_label"])
}

// TestModelPlazaDTO_NeverExposesMultiplierFields 是本组测试的核心守护：
// 构造一个「各层倍率都配满」的分组，断言响应 JSON 的**任意层级键名**都不含 multiplier。
func TestModelPlazaDTO_NeverExposesMultiplierFields(t *testing.T) {
	maxTokens := 272000
	g := service.PlazaGroup{
		ID: 77, Name: "leak-guard", Platform: "deepseek", SubscriptionType: "standard",
		RateMultiplier:       1.8,
		PeakRateEnabled:      true,
		PeakStart:            "18:00",
		PeakEnd:              "22:00",
		PeakRateMultiplier:   2,
		ImageRateIndependent: true,
		ImageRateMultiplier:  3,
		Models: []service.PlazaModel{{
			Name: "deepseek-v4-pro",
			// 故意与分组平台不同：守护「供货平台不下发」——DTO 必须把它泛化成分组平台，
			// 否则前端平台徽章会把内部上游（如 ctyun_video）暴露给用户。
			Platform: "ctyun_video",
			Pricing: &service.ChannelModelPricing{
				BillingMode:                  service.BillingModeToken,
				InputPrice:                   testPtr(1e-6),
				OutputPrice:                  testPtr(2e-6),
				SaleMultiplier:               testPtr(2.5),
				MaxReasoningEffortMultiplier: testPtr(3),
				Intervals: []service.PricingInterval{
					{MinTokens: 0, MaxTokens: &maxTokens, TierLabel: "≤272K", InputPrice: testPtr(1e-6)},
					{MinTokens: 272000, TierLabel: ">272K", InputMultiplier: testPtr(2)},
				},
			},
			OfficialPricing: &service.PlazaOfficialPricing{InputPrice: testPtr(1e-6)},
			TimePricing: &service.TimePricingSchedule{
				Timezone: "Asia/Shanghai",
				Periods:  []service.TimePricingPeriod{{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5}},
			},
		}},
	}

	raw, err := json.Marshal(toModelPlazaGroupDTO(&g, map[int64]float64{77: 1.2}))
	require.NoError(t, err)
	requireNoMultiplierKey(t, raw)

	// 供货平台守护：模型真实平台（ctyun_video）不得外泄，必须回填为分组平台。
	var dto modelPlazaGroup
	require.NoError(t, json.Unmarshal(raw, &dto))
	require.NotEmpty(t, dto.Models)
	for _, m := range dto.Models {
		require.Equal(t, g.Platform, m.Platform, "model platform must be folded into the group platform")
	}
}

func testPtr(v float64) *float64 { return &v }
