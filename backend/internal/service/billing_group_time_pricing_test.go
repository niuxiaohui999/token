//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 分组定价条目的分时（空闲）倍率。
//
// 回归背景：该能力曾整条断链 —— 分组条目走 PricingSourceGroup，而 resolvedTimeMultiplier
// 当时只认 PricingSourceChannel，于是「运营者能配、能存、广场能渲染，计费却按原价扣」。
// 同时 admin 侧还主动拒绝分组的分时配置（GROUP_MODEL_TIME_PRICING_UNSUPPORTED）来掩盖
// 这个空洞。两侧补齐后由本文件锁住行为。
//
// 语义：乘算位置在销售倍率**之后**，即 已折算单价 × 空闲倍率。

// groupSonnetWithIdle 构造「分组自带分时配置」的分组。
func groupSonnetWithIdle(tp *ChannelTimePricing) *Group {
	group := enabledGroup(PlatformAnthropic)
	group.ModelPricing = []ChannelModelPricing{{
		Platform:    PlatformAnthropic,
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(1.44e-05),
		TimePricing: tp,
	}}
	return group
}

func TestGroupTimePricing_AppliesIdleMultiplier(t *testing.T) {
	idle := &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
	}}
	// 渠道侧**故意不配**分时：若分组条目未被当作定价来源，倍率会落回 1，下面断言即失败。
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, sonnetChannelWithTimePricing(nil), nil)
	group := groupSonnetWithIdle(idle)
	gid := group.ID

	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	resolved := resolver.Resolve(context.Background(), PricingInput{
		Model: "claude-sonnet-4", GroupID: &gid, Group: group,
	})
	require.Equal(t, PricingSourceGroup, resolved.Source, "对照组本身必须走分组源")

	for _, tc := range []struct {
		name string
		at   time.Time
		want float64
	}{
		{"空闲时段内按空闲倍率", time.Date(2026, 8, 23, 3, 0, 0, 0, loc), 0.5},
		{"空闲时段外按标准价", time.Date(2026, 8, 23, 12, 30, 0, 0, loc), 1},
		{"时段右端点为开区间不计入", time.Date(2026, 8, 23, 8, 30, 0, 0, loc), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cost, err := bs.CalculateTokenCostForRequest(TokenCostRequest{
				Ctx:            context.Background(),
				Model:          "claude-sonnet-4",
				Group:          group,
				Tokens:         UsageTokens{InputTokens: 1000},
				RateMultiplier: 1,
				PricingAt:      tc.at,
				Resolver:       resolver,
				Resolved:       resolved,
			})
			require.NoError(t, err)
			assertCostClose(t, 1000*1.44e-05*tc.want, cost.ActualCost, "at %s", tc.at)
		})
	}
}

// 空闲倍率乘在销售倍率之后：售价 = 单价 × 销售倍率 × 空闲倍率。
func TestGroupTimePricing_IdleMultiplierStacksAfterSaleMultiplier(t *testing.T) {
	idle := &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
	}}
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, sonnetChannelWithTimePricing(nil), nil)
	group := groupSonnetWithIdle(idle)
	sale := 2.0
	group.ModelPricing[0].SaleMultiplier = &sale
	gid := group.ID

	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	resolved := resolver.Resolve(context.Background(), PricingInput{
		Model: "claude-sonnet-4", GroupID: &gid, Group: group,
	})

	cost, err := bs.CalculateTokenCostForRequest(TokenCostRequest{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		Group:          group,
		Tokens:         UsageTokens{InputTokens: 1000},
		RateMultiplier: 1,
		PricingAt:      time.Date(2026, 8, 23, 3, 0, 0, 0, loc),
		Resolver:       resolver,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	// 1000 × 1.44e-05 × 2.0（销售）× 0.5（空闲）
	assertCostClose(t, 1000*1.44e-05*2.0*0.5, cost.ActualCost, "idle window with sale multiplier")
}

// 广场卡片与计费同源（ResolveContextPricingSchedule）。分组分时必须在阶梯表里露出来，
// 否则广场会漏掉空闲定价 —— 文件开头那条断链的展示侧表现。
func TestResolveContextPricingSchedule_GroupTimePricingExposed(t *testing.T) {
	idle := &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
		{StartTime: "18:00", EndTime: "22:00:00", Multiplier: 1.2},
	}}
	bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, sonnetChannelWithTimePricing(nil), nil)
	group := groupSonnetWithIdle(idle)

	sched, err := bs.ResolveContextPricingSchedule(context.Background(), resolver, ContextPricingScheduleInput{
		Model: "claude-sonnet-4", Group: group, Platform: PlatformAnthropic,
	})
	require.NoError(t, err)
	require.NotNil(t, sched.TimePricing, "分组分时必须出现在广场用的阶梯表里")
	require.Equal(t, "Asia/Shanghai", sched.TimePricing.Timezone)
	require.Equal(t, []TimePricingPeriod{
		{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
		{StartTime: "18:00", EndTime: "22:00:00", Multiplier: 1.2},
	}, sched.TimePricing.Periods)
	// 阶梯表本身是标准时段价，不含空闲倍率（广场按 base × multiplier 折算时段价）。
	requirePrice(t, testPtrFloat64(1.44e-05), sched.Tiers[0].Input, "input")
}
