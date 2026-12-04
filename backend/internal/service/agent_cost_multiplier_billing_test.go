//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// 代理商定价口径（2026-10-10 拆分定稿，用户定调）：
//
//	管理端成本价   = 标准价 × 条目成本倍率
//	平台销售价     = 标准价 × 条目销售倍率（sale_multiplier，管理员在「定价管理」里设）
//	代理商成本价   = 标准价 × 条目成本倍率 × 代理商倍率（agent_cost_multiplier）
//	代理商销售价   = 代理商成本价 × 代理商销售倍率（agent_sale_multiplier，代理商在「定价管理」页设）
//
// 2026-10-10 拆分：平台销售倍率与代理商销售倍率**各一个字段、各走各的链、互不覆盖** ——
// 此前共用 sale_multiplier，代理商一改、管理端「定价管理」的销售价与模型广场跟着变。
//
// 落到计费的两列（代理商分组）：
//
//	usage_logs.total_cost（「原始」）     = 代理商成本价费用
//	usage_logs.actual_cost（「用户计费」）= 代理商销售价费用（优先 agent_sale_multiplier，未配置回落 sale_multiplier）
//
// 🔴 与平台口径的关键差别：平台分组的实付**不受**成本倍率影响（费率换算会把它约掉），
// 而代理商分组必须让它影响 —— 代理商倍率是他进货价的一部分。本文件锁住这些口径，
// 并额外钉住「平台分组逐分不变」这条回归不变量。

// fakeAgentCostMultipliers 最小替身：分组 id → 代理商倍率。
type fakeAgentCostMultipliers map[int64]float64

func (f fakeAgentCostMultipliers) ListAgentGroupCostMultipliers(context.Context) (map[int64]float64, error) {
	return f, nil
}

func TestCalculateCostUnified_AgentCostMultiplier(t *testing.T) {
	const inputTokens = 1000
	standard := 2e-6
	// 标准价费用（未乘任何倍率）
	standardSpend := standard * inputTokens

	t.Run("代理商分组：agent_sale_multiplier 优先（拆分后主链）", func(t *testing.T) {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.7), costMultiplierPtr(1.5))
		// 拆分后代理商在「定价管理」页填的是 agent_sale_multiplier
		pricing[0].AgentSaleMultiplier = costMultiplierPtr(2.0)
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)
		resolver.WithAgentCostMultiplierLister(fakeAgentCostMultipliers{group.ID: 1.2})

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", GroupID: int64Ptr(group.ID), Group: group,
			Tokens: UsageTokens{InputTokens: inputTokens}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)

		// 原始（代理商成本价）= 标准价费用 × 条目成本倍率 0.7 × 代理商倍率 1.2
		require.InDelta(t, standardSpend*0.7*1.2, cost.TotalCost, 1e-15)
		// 用户计费（代理商销售价）= 代理商成本价 × agent_sale_multiplier 2.0 —— **不跟** sale_multiplier 1.5
		require.InDelta(t, standardSpend*0.7*1.2*2.0, cost.ActualCost, 1e-15)
		require.InDelta(t, 2.0, cost.RateMultiplier, 1e-12)
	})

	t.Run("代理商分组：agent_sale_multiplier 未配置按代理商成本价（不混平台链）", func(t *testing.T) {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.7), costMultiplierPtr(1.5))
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)
		resolver.WithAgentCostMultiplierLister(fakeAgentCostMultipliers{group.ID: 1.2})

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", GroupID: int64Ptr(group.ID), Group: group,
			Tokens: UsageTokens{InputTokens: inputTokens}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)

		require.InDelta(t, standardSpend*0.7*1.2, cost.TotalCost, 1e-15)
		// asm 未配置 ⇒ 实付 = 代理商成本价（×1）—— **不回落** sale_multiplier 1.5
		//（0.2.97 曾回落平台链，会把管理员的价混进代理商对客价，已删）。
		require.InDelta(t, standardSpend*0.7*1.2, cost.ActualCost, 1e-15)
	})

	t.Run("平台分组（倍率表为空）：口径逐分不变，agent_sale_multiplier 不生效", func(t *testing.T) {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.7), costMultiplierPtr(1.5))
		// 平台分组条目即使被塞了 agent_sale_multiplier（防御场景），也**绝不**生效
		pricing[0].AgentSaleMultiplier = costMultiplierPtr(9.9)
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)
		resolver.WithAgentCostMultiplierLister(fakeAgentCostMultipliers{})

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", GroupID: int64Ptr(group.ID), Group: group,
			Tokens: UsageTokens{InputTokens: inputTokens}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)

		// 平台口径：原始 = 标准价费用 × 成本倍率；实付 = 标准价费用 × 销售倍率（成本倍率被约掉）
		require.InDelta(t, standardSpend*0.7, cost.TotalCost, 1e-15)
		require.InDelta(t, standardSpend*1.5, cost.ActualCost, 1e-15)
		require.InDelta(t, 1.5/0.7, cost.RateMultiplier, 1e-12)
	})

	t.Run("代理商倍率未配置：退回平台口径", func(t *testing.T) {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.7), costMultiplierPtr(1.5))
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)
		// 分组归属代理商，但管理员还没设倍率 ⇒ 表里没有这个分组
		resolver.WithAgentCostMultiplierLister(fakeAgentCostMultipliers{999: 1.2})

		cost, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", GroupID: int64Ptr(group.ID), Group: group,
			Tokens: UsageTokens{InputTokens: inputTokens}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)
		require.InDelta(t, standardSpend*0.7, cost.TotalCost, 1e-15)
		require.InDelta(t, standardSpend*1.5, cost.ActualCost, 1e-15)
	})

	t.Run("代理商倍率为 1：等价于「代理商成本价 = 管理端成本价」", func(t *testing.T) {
		group, pricing := standardPricedGroup(&standard, costMultiplierPtr(0.7), costMultiplierPtr(1.5))
		bs, resolver := newTokenCostTestEnv(t, PlatformAnthropic, pricing, nil)
		resolver.WithAgentCostMultiplierLister(fakeAgentCostMultipliers{group.ID: 1})

		one, err := bs.CalculateCostUnified(CostInput{
			Ctx: context.Background(), Model: "claude-sonnet-4", GroupID: int64Ptr(group.ID), Group: group,
			Tokens: UsageTokens{InputTokens: inputTokens}, RateMultiplier: 1, Resolver: resolver,
		})
		require.NoError(t, err)

		// 🔴 与平台口径的**刻意区别**：代理商分组的实付包含条目成本倍率
		//（管理端成本价 = 标准价 × 条目成本倍率，本来就是他的进货价），平台分组则不含。
		require.InDelta(t, standardSpend*0.7, one.TotalCost, 1e-15)
		require.InDelta(t, standardSpend*0.7*1.5, one.ActualCost, 1e-15)
	})
}
