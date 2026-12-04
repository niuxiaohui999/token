package repository

import (
	"context"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// 利润看板聚合查询（/admin/profit/stats）。
//
// 口径（与 dashboard 聚合表 107 迁移一致）：
//   - 上游成本 = SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1))
//   - 销售额   = SUM(actual_cost)
//
// 数据源为 usage_logs 原始表（按 created_at 时间窗过滤），不读预聚合表：
// 预聚合表没有 model / channel 维度，且看板由管理员按需拉取、时间窗有界。
// 账号倍率快照 NULL 按 1 计（见 usage_log schema 注释）。

const profitAccountCostExpr = "COALESCE(SUM(COALESCE(account_stats_cost, total_cost) * COALESCE(account_rate_multiplier, 1)), 0)"

// profitScopedWhere 把租户可见用户集合拼进 WHERE（未隔离时原样返回 base）。
// A15-3：代理商的利润看板只统计自己的子用户。
func profitScopedWhereAlias(ctx context.Context, base string, args []any) (string, []any) {
	cond, next := usagestats.ScopedUserIDsClause(ctx, "u.user_id", args)
	if cond == "" {
		return base, next
	}
	return base + cond, next
}

func profitScopedWhere(ctx context.Context, base string, args []any) (string, []any) {
	cond, next := usagestats.ScopedUserIDsClause(ctx, "user_id", args)
	if cond == "" {
		return base, next
	}
	return base + cond, next
}

func profitMarginScan(profit, actualCost float64) float64 {
	return usagestats.ProfitMarginPercent(profit, actualCost)
}

// GetProfitOverview 总览：时间窗内的成本 / 销售 / 利润。
func (r *usageLogRepository) GetProfitOverview(ctx context.Context, startTime, endTime time.Time) (*usagestats.ProfitOverview, error) {
	whereArgs := []any{startTime, endTime}
	scopedWhere, whereArgs := profitScopedWhere(ctx, "created_at >= $1 AND created_at < $2", whereArgs)
	query := `
		SELECT
			COUNT(*) AS total_requests,
			COALESCE(SUM(total_cost), 0) AS cost_standard,
			` + profitAccountCostExpr + ` AS account_cost,
			COALESCE(SUM(actual_cost), 0) AS actual_cost
		FROM usage_logs_stats
		WHERE ` + scopedWhere + `
	`
	var stats usagestats.ProfitOverview
	if err := scanSingleRow(
		ctx,
		r.sql,
		query,
		whereArgs,
		&stats.TotalRequests,
		&stats.CostStandard,
		&stats.AccountCost,
		&stats.ActualCost,
	); err != nil {
		return nil, err
	}
	stats.Profit = stats.ActualCost - stats.AccountCost
	stats.MarginPercent = profitMarginScan(stats.Profit, stats.ActualCost)
	return &stats, nil
}

// GetProfitDaily 按日聚合（应用时区日边界，见 resolveUsageStatsTimezone）。
func (r *usageLogRepository) GetProfitDaily(ctx context.Context, startTime, endTime time.Time) ([]usagestats.ProfitDailyPoint, error) {
	tzName := resolveUsageStatsTimezone()
	whereArgs := []any{startTime, endTime, tzName}
	scopedWhere, whereArgs := profitScopedWhere(ctx, "created_at >= $1 AND created_at < $2", whereArgs)
	query := `
		SELECT
			TO_CHAR(created_at AT TIME ZONE $3, 'YYYY-MM-DD') AS date,
			COUNT(*) AS total_requests,
			` + profitAccountCostExpr + ` AS account_cost,
			COALESCE(SUM(actual_cost), 0) AS actual_cost
		FROM usage_logs_stats
		WHERE ` + scopedWhere + `
		GROUP BY 1
		ORDER BY 1
	`
	rows, err := r.sql.QueryContext(ctx, query, whereArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]usagestats.ProfitDailyPoint, 0, 32)
	for rows.Next() {
		var p usagestats.ProfitDailyPoint
		if err := rows.Scan(&p.Date, &p.TotalRequests, &p.AccountCost, &p.ActualCost); err != nil {
			return nil, err
		}
		p.Profit = p.ActualCost - p.AccountCost
		p.MarginPercent = profitMarginScan(p.Profit, p.ActualCost)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProfitByModel 按计费模型聚合，按销售额降序，取前 limit 行。
func (r *usageLogRepository) GetProfitByModel(ctx context.Context, startTime, endTime time.Time, limit int) ([]usagestats.ProfitModelRow, error) {
	if limit <= 0 {
		limit = 50
	}
	whereArgs := []any{startTime, endTime, limit}
	scopedWhere, whereArgs := profitScopedWhere(ctx, "created_at >= $1 AND created_at < $2", whereArgs)
	query := `
		SELECT
			model,
			COUNT(*) AS total_requests,
			` + profitAccountCostExpr + ` AS account_cost,
			COALESCE(SUM(actual_cost), 0) AS actual_cost
		FROM usage_logs_stats
		WHERE ` + scopedWhere + `
		GROUP BY model
		ORDER BY actual_cost DESC
		LIMIT $3
	`
	rows, err := r.sql.QueryContext(ctx, query, whereArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]usagestats.ProfitModelRow, 0, limit)
	for rows.Next() {
		var row usagestats.ProfitModelRow
		if err := rows.Scan(&row.Model, &row.TotalRequests, &row.AccountCost, &row.ActualCost); err != nil {
			return nil, err
		}
		row.Profit = row.ActualCost - row.AccountCost
		row.MarginPercent = profitMarginScan(row.Profit, row.ActualCost)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProfitByAccount 按上游账号聚合（2026-09-16 用户口径：上游维度按账号名称分组，
// 如「电信天翼」「百度千帆」）。账号已删除时名称回退「已删除账号 #ID」。
func (r *usageLogRepository) GetProfitByAccount(ctx context.Context, startTime, endTime time.Time, limit int) ([]usagestats.ProfitAccountRow, error) {
	if limit <= 0 {
		limit = 50
	}
	whereArgs := []any{startTime, endTime, limit}
	scopedWhere, whereArgs := profitScopedWhereAlias(ctx, "u.created_at >= $1 AND u.created_at < $2", whereArgs)
	query := `
		SELECT
			u.account_id,
			COALESCE(a.name, '') AS account_name,
			COUNT(*) AS total_requests,
			` + profitAccountCostExprForAlias("u") + ` AS account_cost,
			COALESCE(SUM(u.actual_cost), 0) AS actual_cost
		FROM usage_logs_stats u
		LEFT JOIN accounts a ON a.id = u.account_id
		WHERE ` + scopedWhere + `
		GROUP BY u.account_id, a.name
		ORDER BY actual_cost DESC
		LIMIT $3
	`
	rows, err := r.sql.QueryContext(ctx, query, whereArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]usagestats.ProfitAccountRow, 0, limit)
	for rows.Next() {
		var row usagestats.ProfitAccountRow
		if err := rows.Scan(&row.AccountID, &row.AccountName, &row.TotalRequests, &row.AccountCost, &row.ActualCost); err != nil {
			return nil, err
		}
		if row.AccountName == "" {
			row.AccountName = "已删除账号 #" + itoa64(row.AccountID)
		}
		row.Profit = row.ActualCost - row.AccountCost
		row.MarginPercent = profitMarginScan(row.Profit, row.ActualCost)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// profitAccountCostExprForAlias 带表别名的上游成本表达式（JOIN 查询用）。
func profitAccountCostExprForAlias(alias string) string {
	return "COALESCE(SUM(COALESCE(" + alias + ".account_stats_cost, " + alias + ".total_cost) * COALESCE(" + alias + ".account_rate_multiplier, 1)), 0)"
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	buf := [20]byte{}
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
