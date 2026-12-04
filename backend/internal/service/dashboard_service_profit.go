package service

import (
	"context"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// GetProfitStats 利润看板聚合：一次返回总览 + 三个维度的明细。
// 时间窗为 [startTime, endTime)；模型/账号维度各取按销售额降序的前 limit 行。
// 上游维度按账号名称分组（2026-09-16 用户口径）。
func (s *DashboardService) GetProfitStats(ctx context.Context, startTime, endTime time.Time, limit int) (*usagestats.ProfitOverview, []usagestats.ProfitDailyPoint, []usagestats.ProfitModelRow, []usagestats.ProfitAccountRow, error) {
	overview, err := s.usageRepo.GetProfitOverview(ctx, startTime, endTime)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	daily, err := s.usageRepo.GetProfitDaily(ctx, startTime, endTime)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	byModel, err := s.usageRepo.GetProfitByModel(ctx, startTime, endTime, limit)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	byAccount, err := s.usageRepo.GetProfitByAccount(ctx, startTime, endTime, limit)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	// A15-3 租户口径：上游账号与上游成本是**平台资源与平台商业数据**，
	// 代理商不拥有也不该看到（否则可反推平台毛利）。租户侧一律抹掉，
	// 代理商的"成本"是他自己在定价管理里设的 total_cost（见 AgentProfit 注释）。
	if _, scoped := usagestats.ScopedUserIDsFromContext(ctx); scoped {
		overview.AccountCost = 0
		overview.Profit = overview.ActualCost - overview.AccountCost
		overview.MarginPercent = usagestats.ProfitMarginPercent(overview.Profit, overview.ActualCost)
		for i := range daily {
			daily[i].AccountCost = 0
			daily[i].Profit = daily[i].ActualCost
			daily[i].MarginPercent = usagestats.ProfitMarginPercent(daily[i].Profit, daily[i].ActualCost)
		}
		for i := range byModel {
			byModel[i].AccountCost = 0
			byModel[i].Profit = byModel[i].ActualCost
			byModel[i].MarginPercent = usagestats.ProfitMarginPercent(byModel[i].Profit, byModel[i].ActualCost)
		}
		byAccount = []usagestats.ProfitAccountRow{}
	}
	return overview, daily, byModel, byAccount, nil
}
