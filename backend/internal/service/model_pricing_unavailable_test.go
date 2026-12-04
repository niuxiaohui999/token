//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// 「条目命中但一个价都没配」必须 fail-closed，而不是静默按 0 出账。
//
// 背景：运营者在分组/渠道里写了模型名却没填价时，applyTokenOverrides 会把
// resolveBasePricing 返回的 nil 补成空 &ModelPricing{}，于是所有单价恒为 0 且
// pricing 非 nil —— calculateTokenCost 末尾的 nil 判断拦不住，账单会记 0 成本且
// 不留任何痕迹。改为标记 pricingUnavailable 后，计费入口报
// ErrModelPricingUnavailable，上游按既有语义走「零成本 + 告警日志」。
//
// 边界：显式填 0 不算「无价可用」（免费是运营者的明确表态）；内置价卡命中的模型
// 也不受影响（平台模型必须照常出价）。

func TestHasConfiguredTokenPricingRecognizesExplicitValues(t *testing.T) {
	t.Parallel()

	zero := 0.0

	require.False(t, hasConfiguredTokenPricing(nil), "nil 条目必然无价")
	require.False(t, hasConfiguredTokenPricing(&ChannelModelPricing{}), "空条目无价")

	// 只有倍率不算有价：倍率乘在基础价上，基础价缺失时打几折都还是 0。
	require.False(t, hasConfiguredTokenPricing(&ChannelModelPricing{
		FastMultiplier: &zero,
	}))
	require.False(t, hasConfiguredTokenPricing(&ChannelModelPricing{
		Intervals: []PricingInterval{{TierLabel: "1080p", InputMultiplier: &zero}},
	}))

	// 只有一行没填价的档位行，等于没配价 —— 这正是「比不配更糟」的那种配置：
	// 后端按档位取价时 continue 跳过，回落基础价，运营者却以为配好了。
	require.False(t, hasConfiguredTokenPricing(&ChannelModelPricing{
		Intervals: []PricingInterval{{TierLabel: "1080p", MinTokens: 0}},
	}))

	// 显式填 0 算已配置：真要免费就把成本价配成 0，不能被当成「未配」拦下来。
	require.True(t, hasConfiguredTokenPricing(&ChannelModelPricing{InputPrice: &zero}))
	require.True(t, hasConfiguredTokenPricing(&ChannelModelPricing{OutputPrice: &zero}))
	require.True(t, hasConfiguredTokenPricing(&ChannelModelPricing{CacheWrite1hPrice: &zero}))
	require.True(t, hasConfiguredTokenPricing(&ChannelModelPricing{ImageOutputPrice: &zero}))
	require.True(t, hasConfiguredTokenPricing(&ChannelModelPricing{
		Intervals: []PricingInterval{{TierLabel: "1080p", OutputPrice: &zero}},
	}))
}

func TestHasConfiguredRequestPricingRecognizesExplicitValues(t *testing.T) {
	t.Parallel()

	zero := 0.0

	require.False(t, hasConfiguredRequestPricing(nil))
	require.False(t, hasConfiguredRequestPricing(&ChannelModelPricing{}))
	// token 口径的价不算「按次有价」：两种口径各自独立判定。
	require.False(t, hasConfiguredRequestPricing(&ChannelModelPricing{
		InputPrice: &zero, OutputPrice: &zero, CacheReadPrice: &zero,
	}))
	require.False(t, hasConfiguredRequestPricing(&ChannelModelPricing{
		Intervals: []PricingInterval{{TierLabel: "1K", InputPrice: &zero}},
	}))

	require.True(t, hasConfiguredRequestPricing(&ChannelModelPricing{PerRequestPrice: &zero}))
	// 图片输出价计入「有价」，避免把「图片输出价 + 按次」这类混配条目误判为无价。
	require.True(t, hasConfiguredRequestPricing(&ChannelModelPricing{ImageOutputPrice: &zero}))
	require.True(t, hasConfiguredRequestPricing(&ChannelModelPricing{
		Intervals: []PricingInterval{{TierLabel: "1K", PerRequestPrice: &zero}},
	}))
}

// 分组条目只写了模型名、没填任何价，且模型不在内置价卡里 —— 这曾经是静默 0 出账。
func TestUnpricedGroupEntryFailsClosedInsteadOfBillingZero(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	// newTestBillingServiceForResolver 只内置了 claude-sonnet-4 的兜底价，
	// 所以 seedance-2.0-pro 走 resolveBasePricing 必然拿到 nil。
	group := &Group{
		ID: 7,
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"seedance-2.0-pro"}, BillingMode: BillingModeToken},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "seedance-2.0-pro", Group: group})
	require.True(t, resolved.pricingUnavailable, "条目无价 + 无内置价兜底必须被标记")

	_, err := bs.CalculateCostUnified(CostInput{
		Model:          "seedance-2.0-pro",
		Group:          group,
		Tokens:         UsageTokens{InputTokens: 1000, OutputTokens: 500},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
	// 上游用字符串兜底识别「无价可循」，文案必须命中。
	require.True(t, isUsagePricingUnavailableError(err))
}

// 只留了一行没填价的档位行，同样是「无任何价格可用」。
func TestGroupEntryWithOnlyUnpricedTierRowFailsClosed(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 11,
		ModelPricing: []ChannelModelPricing{
			{
				Models:      []string{"seedance-empty-tier"},
				BillingMode: BillingModeToken,
				// 档位行存在但一个价都没填：后端 GetIntervalPricingByTier 会
				// continue 跳过它，取不到价就回落空基础价。
				Intervals: []PricingInterval{{TierLabel: "1080p", MinTokens: 0}},
			},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "seedance-empty-tier", Group: group})
	require.True(t, resolved.pricingUnavailable)

	_, err := bs.CalculateCostUnified(CostInput{
		Model:          "seedance-empty-tier",
		Group:          group,
		SizeTier:       "1080p",
		Tokens:         UsageTokens{InputTokens: 1000},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
}

// 显式填 0 必须放行：免费是运营者的有意配置，不是配置疏漏。
func TestExplicitZeroPriceIsNotTreatedAsMissing(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 8,
		ModelPricing: []ChannelModelPricing{
			{
				Models:      []string{"free-model"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(0),
				OutputPrice: testPtrFloat64(0),
			},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "free-model", Group: group})
	require.False(t, resolved.pricingUnavailable, "显式 0 是已配置，不能按「无价」拦")

	cost, err := bs.CalculateCostUnified(CostInput{
		Model:          "free-model",
		Group:          group,
		Tokens:         UsageTokens{InputTokens: 1000, OutputTokens: 500},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.Zero(t, cost.TotalCost)
}

// 模型在内置价卡里时，条目没填价照样按内置价出账 —— 不能被误判为无价。
func TestGroupEntryWithoutPriceStillUsesBuiltinPricing(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 9,
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", Group: group})
	require.False(t, resolved.pricingUnavailable)
	require.NotNil(t, resolved.BasePricing)

	cost, err := bs.CalculateCostUnified(CostInput{
		Model:          "claude-sonnet-4",
		Group:          group,
		Tokens:         UsageTokens{InputTokens: 1_000_000},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.Greater(t, cost.TotalCost, 0.0, "内置价必须照常生效")
}

// 配了档位价的条目：走档位取价，不得被判为无价。
func TestGroupEntryWithPricedTierRowBillsByTier(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 10,
		ModelPricing: []ChannelModelPricing{
			{
				Models:      []string{"seedance-tier"},
				BillingMode: BillingModeToken,
				Intervals: []PricingInterval{
					{TierLabel: "1080p", InputPrice: testPtrFloat64(5e-5), OutputPrice: testPtrFloat64(5e-5)},
				},
			},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "seedance-tier", Group: group})
	require.False(t, resolved.pricingUnavailable)

	cost, err := bs.CalculateCostUnified(CostInput{
		Model:          "seedance-tier",
		Group:          group,
		SizeTier:       "1080p",
		Tokens:         UsageTokens{InputTokens: 1000},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.Greater(t, cost.TotalCost, 0.0)
}

// 用户拍板（2026-09-15）：条目已启用档位定价时，「档位行存在但没填价」的请求档
// 不再回落基础价出账，直接报「无价可循」走零成本 + 告警落账。
func TestUnpricedTierRowAmongPricedTiersFailsClosed(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 14,
		ModelPricing: []ChannelModelPricing{
			{
				Models:      []string{"seedance-partial"},
				BillingMode: BillingModeToken,
				Intervals: []PricingInterval{
					{TierLabel: "480p", InputPrice: testPtrFloat64(2e-5), OutputPrice: testPtrFloat64(2e-5)},
					// 运营者以为配好了、实际一个价都没填的档位行。
					{TierLabel: "1080p", MinTokens: 0},
				},
			},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "seedance-partial", Group: group})
	require.False(t, resolved.pricingUnavailable, "480p 已配价 ⇒ 条目不算无价")

	_, err := bs.CalculateCostUnified(CostInput{
		Model:          "seedance-partial",
		Group:          group,
		SizeTier:       "1080p",
		Tokens:         UsageTokens{InputTokens: 1000},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable, "请求档没填价必须报错，不得回落基础价")

	// 已配价的档位照常出账，报错不波及命中档。
	cost, err := bs.CalculateCostUnified(CostInput{
		Model:          "seedance-partial",
		Group:          group,
		SizeTier:       "480p",
		Tokens:         UsageTokens{InputTokens: 1000},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.InDelta(t, 1000*2e-5, cost.InputCost, 1e-12)
}

// 按次条目一个价都没配：DefaultPerRequestPrice 保持零值，同样会静默按 0 出账。
func TestUnpricedPerRequestEntryFailsClosed(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 12,
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"tts-x"}, BillingMode: BillingModePerRequest},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "tts-x", Group: group})
	require.Equal(t, BillingModePerRequest, resolved.Mode)
	require.True(t, resolved.pricingUnavailable)

	_, err := bs.CalculateCostUnified(CostInput{
		Model:          "tts-x",
		Group:          group,
		RequestCount:   2,
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
	require.True(t, isUsagePricingUnavailableError(err))
}

// 按次条目配了价则照常出账。
func TestPricedPerRequestEntryBillsNormally(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)
	group := &Group{
		ID: 13,
		ModelPricing: []ChannelModelPricing{
			{
				Models:          []string{"tts-y"},
				BillingMode:     BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.02),
			},
		},
	}

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "tts-y", Group: group})
	require.False(t, resolved.pricingUnavailable)

	cost, err := bs.CalculateCostUnified(CostInput{
		Model:          "tts-y",
		Group:          group,
		RequestCount:   2,
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.04, cost.TotalCost, 1e-12)
}

// 没命中任何配置条目的模型走内置价路径：不标记，原有 nil 判断继续兜底。
func TestUnmatchedModelKeepsExistingUnavailablePath(t *testing.T) {
	t.Parallel()

	bs := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "no-such-model"})
	require.False(t, resolved.pricingUnavailable, "未命中条目不该被标记（走的是内置价路径）")
	require.Nil(t, resolved.BasePricing, "内置价也没有时 BasePricing 仍为 nil")

	_, err := bs.CalculateCostUnified(CostInput{
		Model:          "no-such-model",
		Tokens:         UsageTokens{InputTokens: 100},
		RateMultiplier: 1,
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.ErrorIs(t, err, ErrModelPricingUnavailable)
}
