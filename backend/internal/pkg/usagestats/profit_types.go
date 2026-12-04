package usagestats

// 利润看板（/admin/profit/stats）数据口径：
//   - 成本（上游成本）AccountCost = SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1))
//     与 dashboard 聚合表 107 迁移的 account_cost 列同公式；
//   - 销售（用户实付）ActualCost = SUM(actual_cost)；
//   - 利润 Profit = ActualCost - AccountCost；利润率 = Profit / ActualCost * 100。
// CostStandard（基准成本，SUM(total_cost)，未乘账号倍率）仅供对照，不参与利润计算。

// ProfitOverview 利润看板总览。
type ProfitOverview struct {
	TotalRequests int64   `json:"total_requests"`
	CostStandard  float64 `json:"cost_standard"`
	AccountCost   float64 `json:"account_cost"`
	ActualCost    float64 `json:"actual_cost"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"margin_percent"`
}

// ProfitDailyPoint 按日（用户时区）利润点。
type ProfitDailyPoint struct {
	Date          string  `json:"date"`
	TotalRequests int64   `json:"total_requests"`
	AccountCost   float64 `json:"account_cost"`
	ActualCost    float64 `json:"actual_cost"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"margin_percent"`
}

// ProfitModelRow 按模型利润行。
type ProfitModelRow struct {
	Model         string  `json:"model"`
	TotalRequests int64   `json:"total_requests"`
	AccountCost   float64 `json:"account_cost"`
	ActualCost    float64 `json:"actual_cost"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"margin_percent"`
}

// ProfitAccountRow 按上游账号利润行（上游维度按账号名称分组，如「电信天翼」「百度千帆」）。
type ProfitAccountRow struct {
	AccountID     int64   `json:"account_id"`
	AccountName   string  `json:"account_name"`
	TotalRequests int64   `json:"total_requests"`
	AccountCost   float64 `json:"account_cost"`
	ActualCost    float64 `json:"actual_cost"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"margin_percent"`
}

// ProfitMarginPercent 计算利润率（%）；销售额非正时返回 0，避免除零。
func ProfitMarginPercent(profit, revenue float64) float64 {
	if revenue <= 0 {
		return 0
	}
	return profit / revenue * 100
}
