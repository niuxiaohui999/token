//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 定价卡片的三档口径：卡片上填的是**标准价**，成本价与销售价由倍率推出 ——
//
//	成本价 = 标准价 × 成本倍率   → 落到 usage_logs.total_cost（日志「原始」列）
//	销售价 = 标准价 × 销售倍率   → 落到 usage_logs.actual_cost（日志「用户计费」列）
//	空闲时段实付 = 销售价 × 空闲倍率
//
// 实现上只做两件事：整份费用乘一次成本倍率（把「标准价费用」折成成本费用），
// 以及把传给计价函数的费率从「售价÷标准价」换算成「售价÷成本」。这样两个口径同源
// （同一份计价结果缩放），不会出现分头算导致的漂移。
//
// 本文件锁住这组等式，外加一条最要紧的不变量：**成本倍率对用户实付零影响** ——
// 配错成本倍率只该让毛利算错，绝不该多收或少收用户一分钱。

// standardPricedGroup 构造一个「标准价 + 成本倍率 + 销售倍率」的分组条目。
func standardPricedGroup(standard, costRate, saleRate *float64) (*Group, []ChannelModelPricing) {
	pricing := []ChannelModelPricing{{
		Platform:       PlatformAnthropic,
		Models:         []string{"claude-sonnet-4"},
		BillingMode:    BillingModeToken,
		InputPrice:     standard,
		CostMultiplier: costRate,
		SaleMultiplier: saleRate,
	}}
	group := &Group{
		ID:                        100,
		Platform:                  PlatformAnthropic,
		LongContextPricingEnabled: true,
		ModelPricing:              pricing,
	}
	return group, pricing
}

func costMultiplierPtr(v float64) *float64 { return &v }

func TestCalculateCostUnified_StandardPriceWithCostAndSaleMultiplier(t *testing.T) {
	standard := 2e-6
	group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.5), costMultiplierPtr(0.7))
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "claude-sonnet-4", Group: group,
		Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	// 原始（成本口径）：2e-6 × 1000 × 0.5
	require.InDelta(t, 1e-3, cost.TotalCost, 1e-15)
	// 用户计费（销售口径）：2e-6 × 1000 × 0.7
	require.InDelta(t, 1.4e-3, cost.ActualCost, 1e-15)
	// 记账倍率 = 销售倍率 ÷ 成本倍率：账单「用户计费 = 原始 × 倍率」据此自校验
	require.InDelta(t, 1.4, cost.RateMultiplier, 1e-12)
	require.InDelta(t, cost.TotalCost*cost.RateMultiplier, cost.ActualCost, 1e-15)
}

// 成本倍率只动「原始」，不动用户实付：同一销售倍率下，成本倍率换任何值实收都不变。
func TestCalculateCostUnified_CostMultiplierDoesNotChangeCustomerCharge(t *testing.T) {
	standard := 2e-6
	sale := 0.7
	for _, costRate := range []float64{1, 0.5, 0.25, 2} {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(costRate), &sale)
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", Group: group,
			Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)
		require.InDelta(t, 1.4e-3, cost.ActualCost, 1e-15, "costRate=%v 不得影响用户实付", costRate)
		require.InDelta(t, 2e-6*1000*costRate, cost.TotalCost, 1e-15, "costRate=%v 应只影响原始", costRate)
	}
}

// 只配成本倍率、没配销售倍率：生效销售倍率仍是调用方那个（用户专属 > 分组 > 系统默认）。
//
// 口径提醒：销售倍率是**相对标准价**的，所以未配时「不打折」= 售价就是标准价；
// 成本倍率只让日志「原始」列落到 0.5 × 标准价，不参与用户实付。
// （改造前价格字段装的是成本价、未配销售倍率即按成本价卖；换成标准价口径后，
// 等价配置必须同时把销售倍率设成 售价÷标准价 —— 这是口径变更本身的性质，不是缺陷。）
func TestCalculateCostUnified_CostMultiplierWithoutSaleMultiplier(t *testing.T) {
	standard := 2e-6
	group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.5), nil)
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "claude-sonnet-4", Group: group,
		Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	// 原始（成本口径）：2e-6 × 1000 × 0.5
	require.InDelta(t, 1e-3, cost.TotalCost, 1e-15)
	// 用户计费（销售口径）：2e-6 × 1000 × 1（未配销售倍率 → 回落调用方倍率）
	require.InDelta(t, 2e-3, cost.ActualCost, 1e-15)
	require.InDelta(t, 2.0, cost.RateMultiplier, 1e-12)
}

// 成本倍率为 1（含全部存量数据）时与改造前逐位一致。
func TestCalculateCostUnified_NoCostMultiplierKeepsLegacyBehavior(t *testing.T) {
	standard := 2e-6
	sale := 0.7
	for _, costRate := range []*float64{nil, costMultiplierPtr(1), costMultiplierPtr(0), costMultiplierPtr(-3)} {
		group, pricing := standardPricedGroup(&standard, costRate, &sale)
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", Group: group,
			Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)
		require.InDelta(t, 2e-3, cost.TotalCost, 1e-15, "costRate=%v", costRate)
		require.InDelta(t, 1.4e-3, cost.ActualCost, 1e-15, "costRate=%v", costRate)
		require.InDelta(t, 0.7, cost.RateMultiplier, 1e-12, "costRate=%v", costRate)
	}
}

// 空闲倍率叠在销售价之后，且与成本倍率正交：
// 原始 = 标准价 × 成本倍率 × 空闲倍率；用户计费 = 标准价 × 销售倍率 × 空闲倍率。
func TestCalculateCostUnified_CostMultiplierWithIdleMultiplier(t *testing.T) {
	standard := 2e-6
	group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.5), costMultiplierPtr(0.7))
	idle := &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
	}}
	group.ModelPricing[0].TimePricing = idle
	pricing[0].TimePricing = idle
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "claude-sonnet-4", Group: group,
		Tokens: UsageTokens{InputTokens: 1000}, RateMultiplier: 1, Resolver: resolver,
		PricingAt: time.Date(2026, 8, 23, 3, 0, 0, 0, loc),
	})
	require.NoError(t, err)
	require.InDelta(t, 0.5, cost.TimeMultiplier, 1e-12)
	// 2e-6 × 1000 × 0.5（成本）× 0.5（空闲）
	require.InDelta(t, 5e-4, cost.TotalCost, 1e-15)
	// 2e-6 × 1000 × 0.7（销售）× 0.5（空闲）
	require.InDelta(t, 7e-4, cost.ActualCost, 1e-15)
}

// 按次/图片口径同样按成本倍率折成本：TotalCost = 标准价 × 成本倍率 × 单位数。
func TestCalculateCostUnified_CostMultiplierOnPerRequestPricing(t *testing.T) {
	standard := 0.08
	costRate := 0.5
	sale := 1.25
	pricing := []ChannelModelPricing{{
		Platform:        PlatformAnthropic,
		Models:          []string{"grok-voice-think-fast-2.0"},
		BillingMode:     BillingModePerRequest,
		PerRequestPrice: &standard,
		CostMultiplier:  &costRate,
		SaleMultiplier:  &sale,
	}}
	group := &Group{ID: 100, Platform: PlatformAnthropic, ModelPricing: pricing}
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, nil, nil)

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "grok-voice-think-fast-2.0", Group: group,
		UsageUnits: 1, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.04, cost.TotalCost, 1e-15)
	require.InDelta(t, 0.1, cost.ActualCost, 1e-15)
	require.InDelta(t, 2.5, cost.RateMultiplier, 1e-12)
}

// 模型广场的展示价必须等于用户实付（标准价 × 销售倍率），成本倍率不得渗进展示价 ——
// 广场用的是同一条计费链（ResolveContextPricingSchedule 逐段探针 ActualCost）。
func TestResolveContextPricingSchedule_DisplayPriceUsesSaleMultiplierNotCostMultiplier(t *testing.T) {
	standard := 2e-6
	group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.5), costMultiplierPtr(0.7))
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)

	sched, err := bs.ResolveContextPricingSchedule(context.Background(), resolver, ContextPricingScheduleInput{
		Model: "claude-sonnet-4", Group: group, Platform: PlatformAnthropic,
	})
	require.NoError(t, err)
	require.NotEmpty(t, sched.Tiers)
	// 2e-6 × 0.7 = 1.4e-6；成本价 1e-6 绝不能出现在展示价里。
	requirePrice(t, testPtrFloat64(1.4e-6), sched.Tiers[0].Input, "input")
}

// 折扣角标（「官方价 N 折」）取该模型生效的销售倍率，仅 (0,1) 区间给值。
func TestPlazaDiscountZhe(t *testing.T) {
	sale := func(v float64) *float64 { return &v }

	t.Run("条目销售倍率折算成折", func(t *testing.T) {
		group := &Group{ID: 1, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
			{Models: []string{"flash"}, SaleMultiplier: sale(0.7)},
			{Models: []string{"pro"}, SaleMultiplier: sale(0.85)},
		}}
		require.InDelta(t, 7, plazaDiscountZhe(group, "flash"), 1e-12)
		require.InDelta(t, 8.5, plazaDiscountZhe(group, "pro"), 1e-12)
		// 浮点噪声不得漏进展示数：0.7 × 1000 = 699.9999999999999
		require.Equal(t, 7.0, plazaDiscountZhe(group, "flash"))
	})

	t.Run("未配销售倍率时回落分组级销售倍率", func(t *testing.T) {
		groupSale := 0.8
		group := &Group{ID: 1, RateMultiplier: 1, SaleMultiplier: &groupSale,
			ModelPricing: []ChannelModelPricing{{Models: []string{"flash"}}}}
		require.InDelta(t, 8, plazaDiscountZhe(group, "flash"), 1e-12)
	})

	t.Run("加价与未配置都不算折扣", func(t *testing.T) {
		group := &Group{ID: 1, RateMultiplier: 1, ModelPricing: []ChannelModelPricing{
			{Models: []string{"markup"}, SaleMultiplier: sale(1.2)},
			{Models: []string{"flat"}, SaleMultiplier: sale(1)},
			{Models: []string{"zero"}, SaleMultiplier: sale(0)},
			{Models: []string{"none"}},
		}}
		for _, model := range []string{"markup", "flat", "zero", "none", "unknown"} {
			require.Zero(t, plazaDiscountZhe(group, model), "model=%s", model)
		}
		require.Zero(t, plazaDiscountZhe(nil, "flash"))
	})
}
