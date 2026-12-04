//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/smarttoken-foundry/stf/internal/config"
	"github.com/stretchr/testify/require"
)

// 本文件锁定「分组级销售倍率」的完整口径：
//
//	生效销售倍率 = 条目 sale_multiplier ?? 分组 sale_multiplier ?? 旧 rate_multiplier（兜底） ?? 1.0
//
// 覆盖三个最容易回归的点：
//  1. 旧 rate_multiplier 必须仍是兜底 —— 上线时存量分组的计费结果不能有任何变化；
//  2. 条目级是**覆盖**而非叠乘（既有语义），不能被分组倍率改坏；
//  3. 无分组 Key 必须同样受分组销售倍率约束 —— 它的定价只拿得到
//     MergeActiveGroupModelPricing 产出的扁平列表，分组归属只有靠「烘倍率」才能带过去，
//     否则这笔流量会静默按系统默认倍率（通常 1.0）出账，等于分组加价完全失效。

func TestGroup_EffectiveSaleMultiplier_Precedence(t *testing.T) {
	configured := 1.5
	zero := 0.0
	negative := -2.0

	cases := []struct {
		name  string
		group *Group
		want  float64
	}{
		{"未配置销售倍率时回落旧 rate_multiplier（保证上线前后计费一致）", &Group{RateMultiplier: 2.5}, 2.5},
		{"配置了销售倍率则以它为准", &Group{RateMultiplier: 2.5, SaleMultiplier: &configured}, 1.5},
		{"销售倍率为 0 视为未配置", &Group{RateMultiplier: 2.5, SaleMultiplier: &zero}, 2.5},
		{"销售倍率为负视为未配置", &Group{RateMultiplier: 2.5, SaleMultiplier: &negative}, 2.5},
		{"nil 分组安全返回 1.0", nil, 1.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.InDelta(t, tc.want, tc.group.EffectiveSaleMultiplier(), 1e-12)
		})
	}
}

func TestMergeActiveGroupModelPricing_BakesGroupSaleMultiplier(t *testing.T) {
	groupSale := 1.5
	entrySale := 3.0
	group := Group{
		ID:             6,
		RateMultiplier: 1.0,
		SaleMultiplier: &groupSale,
		ModelPricing: []ChannelModelPricing{
			{Models: []string{"inherits"}, InputPrice: floatPtr(1e-6)},
			{Models: []string{"overrides"}, InputPrice: floatPtr(1e-6), SaleMultiplier: &entrySale},
		},
	}

	merged := MergeActiveGroupModelPricing([]*Group{&group})
	require.Len(t, merged, 2)

	require.NotNil(t, merged[0].SaleMultiplier)
	require.InDelta(t, 1.5, *merged[0].SaleMultiplier, 1e-12,
		"条目未配倍率时必须烘入分组销售倍率，否则无分组 Key 会绕过分组加价")

	require.NotNil(t, merged[1].SaleMultiplier)
	require.InDelta(t, 3.0, *merged[1].SaleMultiplier, 1e-12,
		"条目已配倍率时必须原样保留；分组倍率是覆盖关系的低优先层，不得叠乘或反超")

	require.Nil(t, group.ModelPricing[0].SaleMultiplier,
		"烘倍率只能作用于合并结果的副本，不得污染原分组配置")
}

// 旧 rate_multiplier 退为兜底：只配了旧字段的分组，其倍率仍要带到无分组 Key 上。
func TestMergeActiveGroupModelPricing_FallsBackToLegacyRateMultiplier(t *testing.T) {
	group := Group{
		ID:             7,
		RateMultiplier: 2.5,
		ModelPricing:   []ChannelModelPricing{{Models: []string{"m"}, InputPrice: floatPtr(1e-6)}},
	}

	merged := MergeActiveGroupModelPricing([]*Group{&group})
	require.Len(t, merged, 1)
	require.NotNil(t, merged[0].SaleMultiplier)
	require.InDelta(t, 2.5, *merged[0].SaleMultiplier, 1e-12)
}

// 端到端：无分组 Key 的 token 扣费必须带上所属分组的销售倍率。
//
// 这是本功能的核心验收点。缺陷形态：无分组 Key 走 apiKey.Group == nil 的分支，
// 倍率直接取系统默认（1.0），分组上设的 2 倍加价对这批 Key 完全无效。
// 断言用「手工单价 × 2」而不是「有没有倍率」这种结构性判断，倍率丢失时金额会差一倍。
func TestGatewayCalculateTokenCost_UngroupedKeyAppliesGroupSaleMultiplier(t *testing.T) {
	sale := 2.0
	group := llmGroupWithManualPrices() // deepseek-v4-flash 手工价 0.2e-6 / 0.8e-6
	group.SaleMultiplier = &sale

	bs := NewBillingService(&config.Config{}, builtinCatalogForPricingRegression())
	resolver := newResolverWithGroupsAndBilling(&stubPricingGroupLister{groups: []Group{group}}, bs)
	gateway := &GatewayService{billingService: bs, resolver: resolver}

	// 无分组 Key：Group 与 GroupID 均为空。传入倍率 1 表示「系统默认」，
	// 分组销售倍率若能生效就应当把它覆盖成 2。
	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 35, OutputTokens: 16}},
		&APIKey{ID: 27}, "deepseek-v4-flash", 1, time.Time{},
	)

	// CostBreakdown 的语义：分项（InputCost/OutputCost）是**成本价**，不含任何倍率；
	// 倍率只体现在 ActualCost = TotalCost × rateMultiplier。因此必须断言 ActualCost ——
	// 断言分项会无视倍率恒等通过，测不出功能是否生效（假测试）。
	require.InDelta(t, 35*0.2e-6, cost.InputCost, 1e-12, "分项为成本价，不应含倍率")
	require.InDelta(t, (35*0.2e-6+16*0.8e-6)*2, cost.ActualCost, 1e-12,
		"无分组 Key 必须按分组销售倍率 ×2 出账，而不是系统默认的 ×1")
}

// 对照组：分组未配销售倍率（旧 rate_multiplier = 1.0 兜底）时，无分组 Key 的金额
// 与引入本功能前逐位一致 —— 这是「旧倍率退为兜底、不产生行为突变」的断言。
func TestGatewayCalculateTokenCost_UngroupedKeyWithoutSaleMultiplierKeepsLegacyAmount(t *testing.T) {
	group := llmGroupWithManualPrices() // RateMultiplier 1.0，无 SaleMultiplier
	require.Nil(t, group.SaleMultiplier)

	bs := NewBillingService(&config.Config{}, builtinCatalogForPricingRegression())
	resolver := newResolverWithGroupsAndBilling(&stubPricingGroupLister{groups: []Group{group}}, bs)
	gateway := &GatewayService{billingService: bs, resolver: resolver}

	cost := gateway.calculateTokenCost(
		context.Background(),
		&ForwardResult{Usage: ClaudeUsage{InputTokens: 35, OutputTokens: 16}},
		&APIKey{ID: 27}, "deepseek-v4-flash", 1, time.Time{},
	)

	require.InDelta(t, 35*0.2e-6+16*0.8e-6, cost.ActualCost, 1e-12,
		"分组未配销售倍率时金额必须与引入本功能前逐位一致；\n"+
			"末尾的 require.Nil 只保证前置条件成立，真正的兜底断言是这里的金额")
}
