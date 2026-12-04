//go:build unit

package handler

import (
	"testing"

	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/stretchr/testify/require"
)

// 代理商分组的模型广场展示价 = 代理商成本价 × 销售倍率
// = 标准价 × 条目成本倍率 × 代理商倍率 × 销售倍率。
//
// 与计费侧同源（见 service/agent_cost_multiplier_billing_test.go）：
// 展示价必须等于用户实际被扣的价，否则会出现「广场写一个价、账单扣另一个价」。
func TestModelPlaza_AgentCostFactorFoldedIntoPrice(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	newGroup := func(agentFactor float64) *service.PlazaGroup {
		return &service.PlazaGroup{
			ID:              5,
			Name:            "agent-group",
			RateMultiplier:  1,
			AgentCostFactor: agentFactor,
			Models: []service.PlazaModel{{
				Name: "m",
				Pricing: &service.ChannelModelPricing{
					Models:         []string{"m"},
					BillingMode:    service.BillingModeToken,
					InputPrice:     f(2e-6),
					OutputPrice:    f(4e-6),
					CostMultiplier: f(0.7),
					SaleMultiplier: f(1.5),
				},
			}},
		}
	}

	t.Run("代理商分组：含条目成本倍率与代理商倍率", func(t *testing.T) {
		p := modelOf(t, plazaJSON(t, newGroup(1.2), nil), 0)["pricing"].(map[string]any)
		require.InDelta(t, 2e-6*0.7*1.2*1.5, p["input_price"].(float64), 1e-18)
		require.InDelta(t, 4e-6*0.7*1.2*1.5, p["output_price"].(float64), 1e-18)
	})

	t.Run("平台分组：展示价逐分不变", func(t *testing.T) {
		p := modelOf(t, plazaJSON(t, newGroup(0), nil), 0)["pricing"].(map[string]any)
		require.InDelta(t, 2e-6*1.5, p["input_price"].(float64), 1e-18)
		require.InDelta(t, 4e-6*1.5, p["output_price"].(float64), 1e-18)
	})

	t.Run("条目成本倍率未配置：按 1 计", func(t *testing.T) {
		g := newGroup(1.2)
		g.Models[0].Pricing.CostMultiplier = nil
		p := modelOf(t, plazaJSON(t, g, nil), 0)["pricing"].(map[string]any)
		require.InDelta(t, 2e-6*1.2*1.5, p["input_price"].(float64), 1e-18)
	})
}
