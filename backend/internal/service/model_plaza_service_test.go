//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/config"
	"github.com/stretchr/testify/require"
)

// newPlazaService 构造 ListGroups 测试用的 ModelPlazaService（不接计费服务：展示定价原样透传）。
func newPlazaService(channels []Channel, groups []Group, pricing *PricingService) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
	}
	return NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: groups}, nil, pricing, nil, nil)
}

func plazaPricedChannel(id int64, name string, groupIDs []int64, platform string, models ...string) Channel {
	return Channel{
		ID:       id,
		Name:     name,
		Status:   StatusActive,
		GroupIDs: groupIDs,
		ModelPricing: []ChannelModelPricing{{
			Platform:    platform,
			Models:      models,
			BillingMode: BillingModeToken,
			InputPrice:  testPtrFloat64(3e-6),
			OutputPrice: testPtrFloat64(1.5e-5),
		}},
	}
}

func TestListPlazaGroups_GroupCentricAggregation(t *testing.T) {
	// 两个渠道挂同一分组:模型并入同一 PlazaGroup;无模型的分组不返回。
	channels := []Channel{
		plazaPricedChannel(1, "chA", []int64{10}, "anthropic", "claude-sonnet"),
		plazaPricedChannel(2, "chB", []int64{10}, "anthropic", "claude-opus"),
	}
	groups := []Group{
		{ID: 10, Name: "g-main", Description: "desc", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-empty", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1, "无模型的分组不应返回")
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, "desc", out[0].Description)
	require.Len(t, out[0].Models, 2)
	// 组内模型按名称排序
	require.Equal(t, "claude-opus", out[0].Models[0].Name)
	require.Equal(t, "claude-sonnet", out[0].Models[1].Name)
}

func TestWithDefaultMaxReasoningEffortMultiplier_Fable51(t *testing.T) {
	base := &ChannelModelPricing{BillingMode: BillingModeToken}
	got := withDefaultMaxReasoningEffortMultiplier(base, "claude-fable-5-1")
	require.NotSame(t, base, got)
	require.NotNil(t, got.MaxReasoningEffortMultiplier)
	require.Equal(t, 3.0, *got.MaxReasoningEffortMultiplier)
	require.Nil(t, base.MaxReasoningEffortMultiplier)

	configured := 1.25
	custom := &ChannelModelPricing{MaxReasoningEffortMultiplier: &configured}
	require.Same(t, custom, withDefaultMaxReasoningEffortMultiplier(custom, "claude-fable-5-1"))
}

func TestListPlazaGroups_DedupFirstWinsWithPricingUpgrade(t *testing.T) {
	// 同名模型:先见者胜;仅当已存条目无定价而新条目有定价时升级替换。
	unpriced := Channel{
		ID: 1, Name: "alpha", Status: StatusActive, GroupIDs: []int64{10},
		// mapping-only → SupportedModels 产出无定价条目
		ModelMapping: map[string]map[string]string{
			"anthropic": {"claude-sonnet": "claude-sonnet"},
		},
	}
	priced := plazaPricedChannel(2, "beta", []int64{10}, "anthropic", "claude-sonnet")
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}

	// alpha(无价)按名称序先于 beta(有价):先见者无价,应被有价条目升级。
	svc := newPlazaService([]Channel{priced, unpriced}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.NotNil(t, out[0].Models[0].Pricing, "无价条目应被有价条目升级")
	require.NotNil(t, out[0].Models[0].Pricing.InputPrice)
}

func TestListPlazaGroups_PlatformIsolation(t *testing.T) {
	// 渠道同时有 anthropic/openai 定价,anthropic 分组只应看到 anthropic 模型。
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: "anthropic", Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: "openai", Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "g-claude", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-gpt", Platform: "openai", RateMultiplier: 1},
	}
	svc := newPlazaService([]Channel{ch}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string][]PlazaModel{}
	for _, g := range out {
		byName[g.Name] = g.Models
	}
	require.Len(t, byName["g-claude"], 1)
	require.Equal(t, "claude-sonnet", byName["g-claude"][0].Name)
	require.Len(t, byName["g-gpt"], 1)
	require.Equal(t, "gpt-5", byName["g-gpt"][0].Name)
}

func TestListPlazaGroups_CompositeIncludesConfiguredConcretePlatforms(t *testing.T) {
	anthropicPrice := 3e-6
	openAIPrice := 2e-6
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"shared-model"}, InputPrice: &anthropicPrice},
			{Platform: PlatformOpenAI, Models: []string{"shared-model"}, InputPrice: &openAIPrice},
			{Platform: "", Models: []string{"empty-platform"}},
			{Platform: PlatformComposite, Models: []string{"nested-composite"}},
			{Platform: "unknown-platform", Models: []string{"unknown-platform"}},
		},
	}
	groups := []Group{{ID: 10, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1}}

	out, err := newPlazaService([]Channel{ch}, groups, nil).ListGroups(context.Background())

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 2, "only concrete platforms are included and same-named models remain distinct")
	require.Equal(t, PlatformAnthropic, out[0].Models[0].Platform)
	require.Equal(t, PlatformOpenAI, out[0].Models[1].Platform)
	require.InDelta(t, anthropicPrice, *out[0].Models[0].Pricing.InputPrice, 1e-12)
	require.InDelta(t, openAIPrice, *out[0].Models[1].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CompositeAndOrdinaryGroupsDoNotLeakPlatforms(t *testing.T) {
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformOpenAI, Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "anthropic-only", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1},
	}

	out, err := newPlazaService([]Channel{ch}, groups, nil).ListGroups(context.Background())

	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, group := range out {
		byName[group.Name] = group
	}
	require.Len(t, byName["anthropic-only"].Models, 1)
	require.Equal(t, []PlazaModel{{
		Name: "claude-sonnet", Platform: PlatformAnthropic, Pricing: byName["anthropic-only"].Models[0].Pricing,
	}}, byName["anthropic-only"].Models)
	require.Len(t, byName["composite"].Models, 2)
	require.Equal(t, []string{"claude-sonnet", "gpt-5"}, []string{
		byName["composite"].Models[0].Name,
		byName["composite"].Models[1].Name,
	})
	require.Equal(t, []string{PlatformAnthropic, PlatformOpenAI}, []string{
		byName["composite"].Models[0].Platform,
		byName["composite"].Models[1].Platform,
	})
}

func TestListPlazaGroups_InactiveChannelSkipped(t *testing.T) {
	inactive := plazaPricedChannel(1, "off", []int64{10}, "anthropic", "claude-sonnet")
	inactive.Status = "inactive"
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService([]Channel{inactive}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Empty(t, out)
}

func TestListPlazaGroups_SortedByRateMultiplierAsc(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20, 30}, "anthropic", "claude-sonnet"),
	}
	groups := []Group{
		{ID: 10, Name: "b-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "a-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 30, Name: "cheap", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 3)
	require.Equal(t, "cheap", out[0].Name, "倍率低者在前")
	require.Equal(t, "a-standard", out[1].Name, "同倍率按名称")
	require.Equal(t, "b-standard", out[2].Name)
}

func TestListPlazaGroups_OfficialPricingFill(t *testing.T) {
	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"claude-sonnet": {
			Mode:                                "chat",
			InputCostPerToken:                   3e-6,
			OutputCostPerToken:                  1.5e-5,
			CacheCreationInputTokenCost:         3.75e-6,
			CacheCreationInputTokenCostAbove1hr: 6e-6,
			CacheReadInputTokenCost:             3e-7,
		},
		"token-absent": {Mode: "image_generation", TokenPricingAbsent: true, OutputCostPerImage: 0.04},
	})
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10}, "anthropic", "claude-sonnet", "unknown-model", "token-absent"),
	}
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService(channels, groups, pricingSvc)
	// 官方价与计费同源：需要计费服务与解析器（官方参考不查渠道，解析器无需渠道服务）。
	svc.billingService = NewBillingService(&config.Config{}, pricingSvc)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 3)

	byName := map[string]PlazaModel{}
	for _, m := range out[0].Models {
		byName[m.Name] = m
	}
	// 命中:填充完整官方价(含 1h 缓存写入)
	official := byName["claude-sonnet"].OfficialPricing
	require.NotNil(t, official)
	require.InDelta(t, 3e-6, *official.InputPrice, 1e-12)
	require.InDelta(t, 6e-6, *official.CacheWrite1hPrice, 1e-12)
	require.InDelta(t, 3e-7, *official.CacheReadPrice, 1e-12)
	// 未命中:nil(GetModelPricing 的 claude 系列模糊匹配对非 claude 名不生效)
	require.Nil(t, byName["unknown-model"].OfficialPricing)
	// TokenPricingAbsent 条目不作为官方 token 价展示
	require.Nil(t, byName["token-absent"].OfficialPricing)
}

func TestListPlazaGroups_GroupImagePriceOverridesChannelPricing(t *testing.T) {
	// 图片计费模型:档位价按实收口径合成(分组图片价 > 渠道档位价 > 渠道默认按次价),
	// 分组独立倍率字段透传;未配图片价的分组保持渠道定价原样。
	perReq := 0.2
	tier4K := 0.3
	imgPrice := 0.02
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"gpt-image-2"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: &perReq,
			Intervals:       []PricingInterval{{TierLabel: "4K", PerRequestPrice: &tier4K}},
		}},
	}}
	groups := []Group{
		{ID: 10, Name: "g-media", Platform: "openai", RateMultiplier: 1,
			ImagePrice1K: &imgPrice, ImageRateIndependent: true, ImageRateMultiplier: 1},
		{ID: 20, Name: "g-plain", Platform: "openai", RateMultiplier: 0.1},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, g := range out {
		byName[g.Name] = g
	}

	media := byName["g-media"]
	require.True(t, media.ImageRateIndependent)
	require.InDelta(t, 1.0, media.ImageRateMultiplier, 1e-9)
	require.Len(t, media.Models, 1)
	p := media.Models[0].Pricing
	require.NotNil(t, p)
	require.Len(t, p.Intervals, 3)
	tierPrices := map[string]float64{}
	for _, iv := range p.Intervals {
		require.NotNil(t, iv.PerRequestPrice)
		tierPrices[iv.TierLabel] = *iv.PerRequestPrice
	}
	require.InDelta(t, 0.02, tierPrices["1K"], 1e-9, "1K 用分组图片价")
	require.InDelta(t, 0.2, tierPrices["2K"], 1e-9, "2K 分组未配,回落渠道默认按次价")
	require.InDelta(t, 0.3, tierPrices["4K"], 1e-9, "4K 分组未配,回落渠道档位价")

	plain := byName["g-plain"]
	require.False(t, plain.ImageRateIndependent)
	require.Len(t, plain.Models, 1)
	pp := plain.Models[0].Pricing
	require.NotNil(t, pp)
	require.Len(t, pp.Intervals, 1, "未配分组图片价:渠道定价原样")
	require.InDelta(t, 0.2, *pp.PerRequestPrice, 1e-9)

	// 合成为克隆,渠道原始定价不被修改
	require.Len(t, channels[0].ModelPricing[0].Intervals, 1)
}

func TestListPlazaGroups_GroupImagePriceIgnoredForNonImageModes(t *testing.T) {
	// token 模式定价不受分组图片价影响。
	imgPrice := 0.02
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, "openai", "gpt-5")}
	groups := []Group{{ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1, ImagePrice1K: &imgPrice}}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	p := out[0].Models[0].Pricing
	require.NotNil(t, p)
	require.Empty(t, p.Intervals)
	require.NotNil(t, p.InputPrice)
	require.Nil(t, p.PerRequestPrice)
}

func TestListPlazaGroups_RepoErrorsPropagate(t *testing.T) {
	sentinel := errors.New("boom")
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, sentinel },
	}
	svc := NewModelPlazaService(repo, &stubGroupRepoForAvailable{}, nil, nil, nil, nil)
	out, err := svc.ListGroups(context.Background())
	require.Nil(t, out)
	require.ErrorIs(t, err, sentinel)

	svc2 := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, nil }},
		&stubGroupRepoForAvailable{listActiveErr: sentinel},
		nil, nil, nil, nil,
	)
	out2, err2 := svc2.ListGroups(context.Background())
	require.Nil(t, out2)
	require.ErrorIs(t, err2, sentinel)
}

// newPlazaServiceWithBilling 构造接入计费服务与解析器的广场服务：解析器的渠道服务与广场共用同一份渠道数据。
func newPlazaServiceWithBilling(channels []Channel, groups []Group, groupPlatforms map[int64]string, catalog *PricingService) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, _ []int64) (map[int64]string, error) {
			return groupPlatforms, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := NewBillingService(&config.Config{}, catalog)
	return NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: groups}, nil, catalog, bs, NewModelPricingResolver(cs, bs))
}

func plazaModelsByName(models []PlazaModel) map[string]PlazaModel {
	out := make(map[string]PlazaModel, len(models))
	for _, m := range models {
		out[m.Name] = m
	}
	return out
}

func TestListGroups_TokenLadderFollowsGroupToggle(t *testing.T) {
	// 同一渠道挂开启/关闭阶梯的两个分组：实付档位随分组开关，官方阶梯不受影响。
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"gpt-5.4"}, BillingMode: BillingModeToken}},
	}}
	groups := []Group{
		{ID: 10, Name: "on", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true},
		{ID: 20, Name: "off", Platform: PlatformOpenAI, RateMultiplier: 2, LongContextPricingEnabled: false},
	}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI, 20: PlatformOpenAI},
		newStubPricingServiceFromJSON(t, openAILadderCatalogJSON))
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)

	on, off := out[0], out[1]
	require.True(t, on.LongContextPricingEnabled)
	require.False(t, off.LongContextPricingEnabled)

	onModel := on.Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, onModel.LongContextBasis)
	require.Len(t, onModel.Pricing.Intervals, 2)
	require.Equal(t, "≤272K", onModel.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">272K", onModel.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 1.8e-05, *onModel.Pricing.InputPrice, 1e-15)
	require.InDelta(t, 3.6e-05, *onModel.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 1.62e-04, *onModel.Pricing.Intervals[1].OutputPrice, 1e-15)
	require.InDelta(t, 3.6e-05, *onModel.Pricing.Intervals[1].CacheWritePrice, 1e-15)
	require.InDelta(t, 3.6e-06, *onModel.Pricing.Intervals[1].CacheReadPrice, 1e-15)

	offModel := off.Models[0]
	require.Empty(t, offModel.LongContextBasis)
	require.Empty(t, offModel.Pricing.Intervals)
	require.InDelta(t, 1.8e-05, *offModel.Pricing.InputPrice, 1e-15)

	for _, m := range []PlazaModel{onModel, offModel} {
		require.NotNil(t, m.OfficialPricing)
		require.Len(t, m.OfficialPricing.Intervals, 2, "官方阶梯不受分组开关影响")
		require.InDelta(t, 3.6e-05, *m.OfficialPricing.Intervals[1].InputPrice, 1e-15)
		require.InDelta(t, 1.8e-05, *m.OfficialPricing.InputPrice, 1e-15)
	}
}

func TestListGroups_GeminiCatalogLadderShownWholeRequest(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{PlatformGemini: {"gemini-2.5-pro": "gemini-2.5-pro"}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformGemini},
		newStubPricingServiceFromJSON(t, geminiLadderCatalogJSON))
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	m := out[0].Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 2)
	require.Equal(t, "≤200K", m.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">200K", m.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 1.8e-05, *m.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 1.08e-04, *m.Pricing.Intervals[1].OutputPrice, 1e-15)
	// 官方参考价与实付同源：都来自目录数据的阶梯字段
	require.NotNil(t, m.OfficialPricing)
	require.Len(t, m.OfficialPricing.Intervals, 2)
}

func TestListGroups_GroupTokenCardOverridesChannelPricing(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet-4")}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true,
		ModelPricing: []ChannelModelPricing{{Models: []string{"claude-sonnet-*"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(1e-6)}},
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.InDelta(t, 1e-6, *m.Pricing.InputPrice, 1e-15, "分组价卡优先于渠道平价")
	require.InDelta(t, 1.08e-04, *m.Pricing.OutputPrice, 1e-15, "卡未配置的项回落目录价")
	require.Empty(t, m.Pricing.Intervals)
}

func TestListGroups_ImageModelKeepsTierSynthesisWithBilling(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.04),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true,
		ImagePrice1K: testPtrFloat64(0.02),
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.Equal(t, BillingModeImage, m.Pricing.BillingMode)
	require.Empty(t, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 3)
	require.InDelta(t, 0.02, *m.Pricing.Intervals[0].PerRequestPrice, 1e-12)
	require.InDelta(t, 0.04, *m.Pricing.Intervals[1].PerRequestPrice, 1e-12)
}

// 视频分档（token 口径）分组条目：档位单价入 intervals，档位标签即分辨率 [+video]。
func videoTierGroup(id int64, name, platform string, entry ChannelModelPricing) []Group {
	return []Group{{
		ID: id, Name: name, Platform: platform, RateMultiplier: 1, LongContextPricingEnabled: true,
		ModelPricing: []ChannelModelPricing{entry},
	}}
}

func TestListGroups_VideoTierRowsBecomeDisplayTiers(t *testing.T) {
	// 视频分档：广场展示价必须逐档等于分组定价卡里填的档位单价。
	// 上下文阶梯探针按 token 数取价、且剔除档位行，取不到任何分辨率档位价，
	// 修复前这里只会得到单档兜底基础价 —— 展示价与分组定价长期对不上。
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformCtyunVideo, Models: []string{"cdance2.0-0807"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(1.6e-5), OutputPrice: testPtrFloat64(1.6e-5),
		}},
	}}
	groups := videoTierGroup(10, "seedance", PlatformCtyunVideo, ChannelModelPricing{
		Models: []string{"cdance2.0-0807"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(1.6e-5), OutputPrice: testPtrFloat64(1.6e-5),
		SaleMultiplier: testPtrFloat64(1),
		Intervals: []PricingInterval{
			{TierLabel: "480p", InputPrice: testPtrFloat64(3.68e-5), OutputPrice: testPtrFloat64(3.68e-5)},
			{TierLabel: "480p+video", InputPrice: testPtrFloat64(2.24e-5), OutputPrice: testPtrFloat64(2.24e-5)},
			// 未填价的档位：计费侧本就回落基础价，不得展示成已生效的档位。
			{TierLabel: "720p"},
			// 非档位行（上下文区间）：分组卡不承载，不得混进档位列表。
			{MinTokens: 0, MaxTokens: testPtrInt(200000), InputPrice: testPtrFloat64(9e-5)},
			// 只填了一侧：档位单价是一个数，展示时必须补齐，否则前端会把缺的那侧
			// 回落到兜底基础价，显示出一个不属于该档的数字。
			{TierLabel: "1080p", OutputPrice: testPtrFloat64(4.08e-5)},
			{TierLabel: "4k+video", InputPrice: testPtrFloat64(1.28e-5), OutputPrice: testPtrFloat64(1.28e-5)},
		},
	})
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformCtyunVideo}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]

	require.Equal(t, BillingModeToken, m.Pricing.BillingMode)
	require.Len(t, m.Pricing.Intervals, 4, "只保留填了价的视频档位行")
	require.Equal(t, []string{"480p", "480p+video", "1080p", "4k+video"},
		[]string{m.Pricing.Intervals[0].TierLabel, m.Pricing.Intervals[1].TierLabel,
			m.Pricing.Intervals[2].TierLabel, m.Pricing.Intervals[3].TierLabel})
	require.InDelta(t, 3.68e-5, *m.Pricing.Intervals[0].InputPrice, 1e-15)
	require.InDelta(t, 1.28e-5, *m.Pricing.Intervals[3].OutputPrice, 1e-15)
	// 只填输出价的档位补齐输入价：两侧同值，前端读哪一侧都一样。
	require.NotNil(t, m.Pricing.Intervals[2].InputPrice, "只填一侧的档位必须补齐")
	require.InDelta(t, 4.08e-5, *m.Pricing.Intervals[2].InputPrice, 1e-15)
	require.InDelta(t, 4.08e-5, *m.Pricing.Intervals[2].OutputPrice, 1e-15)
	// 多档即整单按所在档计价，与计费取档语义一致。
	require.Equal(t, ContextPricingBasisWholeRequest, m.LongContextBasis)
	// 条目级销售倍率必须带出：漏带会让前端回落分组倍率，展示价与扣费价分叉。
	require.NotNil(t, m.Pricing.SaleMultiplier)
	require.InDelta(t, 1, *m.Pricing.SaleMultiplier, 1e-15)
	// 兜底基础价仍是真实兜底价，不是第一档单价。
	require.InDelta(t, 1.6e-5, *m.Pricing.InputPrice, 1e-15)
	// 视频档位无缓存口径：不得凭空造出缓存价。
	require.Nil(t, m.Pricing.CacheWritePrice)
	require.Nil(t, m.Pricing.CacheReadPrice)
	// 标记透给展示侧：档位行是视频分辨率档，不是 token 上下文阶梯。
	require.True(t, m.VideoTierPricing)
}

func TestListGroups_VideoModelWithoutTierRowsKeepsFlatDisplay(t *testing.T) {
	// 未配档位的视频模型（如无界 tudou）：展示行为必须与修复前完全一致。
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformWujieVideo, Models: []string{"tudou"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(1.5e-5), OutputPrice: testPtrFloat64(1.5e-5),
		}},
	}}
	groups := videoTierGroup(10, "wujie", PlatformWujieVideo, ChannelModelPricing{
		Models: []string{"tudou"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(1.5e-5), OutputPrice: testPtrFloat64(1.5e-5),
		Intervals: []PricingInterval{
			{TierLabel: "720p", InputPrice: testPtrFloat64(2e-5)},
		},
	})
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformWujieVideo}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	// 档位行确实生效（720p 有价），单档时 basis 留空。
	require.Len(t, m.Pricing.Intervals, 1)
	require.Equal(t, "720p", m.Pricing.Intervals[0].TierLabel)
	require.Empty(t, m.LongContextBasis)
	require.True(t, m.VideoTierPricing)

	// 完全没有档位行：走原口径，不带出任何档位。
	groups[0].ModelPricing[0].Intervals = nil
	out, err = svc.ListGroups(context.Background())
	require.NoError(t, err)
	m = out[0].Models[0]
	require.Empty(t, m.Pricing.Intervals)
	require.InDelta(t, 1.5e-5, *m.Pricing.InputPrice, 1e-15)
	require.False(t, m.VideoTierPricing, "未配档位不得标记为视频档位价")
}

func TestListGroups_VideoTierDisplayPriceEqualsBilledPrice(t *testing.T) {
	// 展示价与扣费价必须逐档相等——这是「广场和分组定价对不上」的判据本身。
	// 一侧取模型广场返回的档位单价，另一侧拿同一份配置跑真实计费函数
	// （SizeTier = 档位标签，与网关传参一致），两边数字必须一模一样。
	const gid = 100
	const model = "cdance2.0-0807"
	const perMillion = 1_000_000

	basePrice := 1.6e-5
	entry := ChannelModelPricing{
		Models: []string{model}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(basePrice), OutputPrice: testPtrFloat64(basePrice),
		SaleMultiplier: testPtrFloat64(1),
		Intervals: []PricingInterval{
			{TierLabel: "480p", InputPrice: testPtrFloat64(3.68e-5), OutputPrice: testPtrFloat64(3.68e-5)},
			{TierLabel: "480p+video", InputPrice: testPtrFloat64(2.24e-5), OutputPrice: testPtrFloat64(2.24e-5)},
			// 未填价：条目已启用档位定价 ⇒ 计费直接报「无价可循」（用户拍板 2026-09-15），
			// 广场也不得展示成已生效档位。
			{TierLabel: "720p"},
		},
	}
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{gid},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformCtyunVideo, Models: []string{model}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(basePrice), OutputPrice: testPtrFloat64(basePrice),
		}},
	}}
	groups := videoTierGroup(gid, "seedance", PlatformCtyunVideo, entry)

	// 广场一侧
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{gid: PlatformCtyunVideo}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	displayed := out[0].Models[0]

	// 计费一侧：同一份分组配置、同一份渠道定价
	bs, resolver := newTokenCostTestEnv(t, PlatformCtyunVideo, channels[0].ModelPricing, nil)
	ctx := context.Background()
	gidPtr := int64(gid)
	g := &groups[0]
	resolved := resolver.Resolve(ctx, PricingInput{Model: model, Group: g, GroupID: &gidPtr})
	require.NotNil(t, resolved)

	billedActual := func(sizeTier string) (float64, error) {
		bd, err := bs.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: model, GroupID: &gidPtr, Group: g,
			Tokens: UsageTokens{InputTokens: perMillion}, RequestCount: 1,
			RateMultiplier: 1, Resolver: resolver, Resolved: resolved,
			SizeTier: sizeTier,
		})
		if err != nil {
			return 0, err
		}
		return bd.ActualCost, nil
	}
	billedPerMillion := func(sizeTier string) float64 {
		t.Helper()
		actual, err := billedActual(sizeTier)
		require.NoError(t, err)
		return actual
	}

	require.Len(t, displayed.Pricing.Intervals, 2, "只展示填了价的档位")
	// 前端实付价 = 档位单价 × 生效倍率（条目倍率 1 倍）；这里倍率同为 1，两边应直接相等。
	for _, iv := range displayed.Pricing.Intervals {
		require.NotNil(t, iv.InputPrice)
		want := *iv.InputPrice * perMillion
		require.NotEqual(t, basePrice*perMillion, want, "档位价不得等于兜底基础价：%s", iv.TierLabel)
		assertCostClose(t, want, billedPerMillion(iv.TierLabel), "档位 %s 展示价≠扣费价", iv.TierLabel)
	}
	// 未填价的 720p：条目已启用档位定价 ⇒ 计费直接报「无价可循」，不再回落基础价
	// （用户拍板 2026-09-15），广场也不展示该档 —— 缺价只会响告警，不会哑扣错价。
	_, err = billedActual("720p")
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
}

func TestListGroups_CatalogMissingStillShowsChannelFlatPricing(t *testing.T) {
	// 目录查不到的模型：计费按渠道平价（未配置项 $0），广场单档展示渠道平价，官方价为空。
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "unknown-model-xyz")}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.Pricing)
	require.InDelta(t, 3e-6, *m.Pricing.InputPrice, 1e-15)
	require.Empty(t, m.Pricing.Intervals)
	require.Nil(t, m.Pricing.CacheWritePrice, "目录无价且渠道未配置 → 无价")
	require.Nil(t, m.OfficialPricing)
}

func TestListGroups_TimePricingPassthrough(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformDeepseek, Models: []string{"deepseek-chat"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(0.28e-6), OutputPrice: testPtrFloat64(0.42e-6),
			TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
		}},
	}}
	groups := []Group{{ID: 10, Name: "cn", Platform: PlatformDeepseek, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformDeepseek}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.TimePricing)
	require.Equal(t, "Asia/Shanghai", m.TimePricing.Timezone)
	require.Len(t, m.TimePricing.Periods, 1)
	require.InDelta(t, 0.5, m.TimePricing.Periods[0].Multiplier, 1e-12)
	// 展示单价为标准时段价
	require.InDelta(t, 0.28e-6, *m.Pricing.InputPrice, 1e-15)
}

// G8：fillDisplayPricing 的缺价标记与计费 fail-closed 同源。
// 分组条目命中但一个价都没配 ⇒ PricingUnavailable=true（展示层渲染「-」而非 0.00）。
func TestFillDisplayPricing_PricingUnavailableFlag(t *testing.T) {
	resolver := NewModelPricingResolver(nil, NewBillingService(&config.Config{}, nil))
	svc := &ModelPlazaService{resolver: resolver}

	// 条目命中但无任何价格（运营者只写了模型名）
	empty := &Group{
		ID: 1, Name: "g-empty", Platform: "anthropic", RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Platform: "anthropic", Models: []string{"ghost-model"}, BillingMode: BillingModeToken,
		}},
	}
	mEmpty := &PlazaModel{Name: "ghost-model", Platform: "anthropic"}
	svc.fillDisplayPricing(context.Background(), mEmpty, empty)
	require.True(t, mEmpty.PricingUnavailable, "条目无任何单价应标记 PricingUnavailable")

	// 条目命中且有价 ⇒ 不标记
	priced := &Group{
		ID: 2, Name: "g-priced", Platform: "anthropic", RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Platform: "anthropic", Models: []string{"priced-model"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(1.5e-5),
		}},
	}
	mPriced := &PlazaModel{Name: "priced-model", Platform: "anthropic"}
	svc.fillDisplayPricing(context.Background(), mPriced, priced)
	require.False(t, mPriced.PricingUnavailable, "条目有价不得标记")
}

// 显式填 0 是「有意免费」而非缺价，不得标记（与 hasConfiguredTokenPricing 的 nil 判据一致）。
func TestFillDisplayPricing_ExplicitZeroIsNotUnavailable(t *testing.T) {
	resolver := NewModelPricingResolver(nil, NewBillingService(&config.Config{}, nil))
	svc := &ModelPlazaService{resolver: resolver}
	g := &Group{
		ID: 3, Name: "g-free", Platform: "anthropic", RateMultiplier: 1,
		ModelPricing: []ChannelModelPricing{{
			Platform: "anthropic", Models: []string{"free-model"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(0), OutputPrice: testPtrFloat64(0),
		}},
	}
	m := &PlazaModel{Name: "free-model", Platform: "anthropic"}
	svc.fillDisplayPricing(context.Background(), m, g)
	require.False(t, m.PricingUnavailable, "显式 0 是有意免费，不算缺价")
}

// plazaMaintenanceAccountRepo 广场维护中枚举测试用账号仓储：
// 只覆盖 ListSchedulable / ListActive，其余方法走接口嵌入（nil，误调即 panic）。
type plazaMaintenanceAccountRepo struct {
	AccountRepository
	schedulable []Account
	active      []Account
	activeErr   error
}

func (r *plazaMaintenanceAccountRepo) ListSchedulable(ctx context.Context) ([]Account, error) {
	return r.schedulable, nil
}

func (r *plazaMaintenanceAccountRepo) ListActive(ctx context.Context) ([]Account, error) {
	return r.active, r.activeErr
}

func plazaMappingAccount(id int64, platform string, schedulable bool, models ...string) Account {
	m := make(map[string]any, len(models))
	for _, x := range models {
		m[x] = x + "-upstream"
	}
	return Account{
		ID:          id,
		Platform:    platform,
		Status:      StatusActive,
		Schedulable: schedulable,
		Credentials: map[string]any{"model_mapping": m},
	}
}

// 上游停止调度时，「全部模型」伪分组保留停调度账号独有的模型并标 Maintenance；
// 可调度池内仍有人供的同名模型不受影响。
func TestListGroups_UnifiedGroupMarksMaintenanceModels(t *testing.T) {
	channelsRepo := &mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) {
		return nil, nil
	}}
	accRepo := &plazaMaintenanceAccountRepo{
		schedulable: []Account{plazaMappingAccount(1, "openai", true, "gpt-5.4")},
		active: []Account{
			plazaMappingAccount(1, "openai", true, "gpt-5.4"),
			// 账号 2 活跃但暂停调度：glm-5.3 仅它供 → 维护中；gpt-5.4 仍由账号 1 供 → 不标。
			plazaMappingAccount(2, "zhipu", false, "glm-5.3", "gpt-5.4"),
		},
	}
	svc := NewModelPlazaService(channelsRepo, &stubGroupRepoForAvailable{activeGroups: nil}, accRepo, nil, nil, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1, "无渠道/分组时只剩统一路由伪分组")
	require.Equal(t, int64(0), out[0].ID)

	maintenance := make(map[string]bool, len(out[0].Models))
	for _, m := range out[0].Models {
		maintenance[m.Name] = m.Maintenance
	}
	require.True(t, maintenance["glm-5.3"], "仅停调度账号供的模型应保留并标维护中")
	require.False(t, maintenance["gpt-5.4"], "可调度池内仍有供体的模型不应标维护中")
}

// 全部可调度账号都停了：伪分组不再整个消失，所有模型都是维护中。
func TestListGroups_UnifiedGroupAllAccountsStopped(t *testing.T) {
	channelsRepo := &mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) {
		return nil, nil
	}}
	accRepo := &plazaMaintenanceAccountRepo{
		schedulable: nil,
		active:      []Account{plazaMappingAccount(1, "zhipu", false, "glm-5.3")},
	}
	svc := NewModelPlazaService(channelsRepo, &stubGroupRepoForAvailable{activeGroups: nil}, accRepo, nil, nil, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1, "停调度的模型也要留在广场，不能整组消失")
	require.Len(t, out[0].Models, 1)
	require.True(t, out[0].Models[0].Maintenance)
}

// ListActive 查询失败时降级为旧行为：停调度模型照旧不出现，但不报错阻塞广场。
func TestListGroups_UnifiedGroupListActiveErrorDegrades(t *testing.T) {
	channelsRepo := &mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) {
		return nil, nil
	}}
	accRepo := &plazaMaintenanceAccountRepo{
		schedulable: []Account{plazaMappingAccount(1, "openai", true, "gpt-5.4")},
		active:      nil,
		activeErr:   errors.New("boom"),
	}
	svc := NewModelPlazaService(channelsRepo, &stubGroupRepoForAvailable{activeGroups: nil}, accRepo, nil, nil, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1, "降级 = 旧行为：只有可调度池的模型")
	require.Equal(t, "gpt-5.4", out[0].Models[0].Name)
	require.False(t, out[0].Models[0].Maintenance)
}
