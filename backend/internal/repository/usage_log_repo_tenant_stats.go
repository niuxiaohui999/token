package repository

import (
	"context"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// GetScopedDashboardStats 租户版仪表盘统计（A15-2）。
//
// 为什么单独一个方法：管理员用的 GetDashboardStats 读的是**平台级预聚合缓存**，
// 该表没有用户维度、无法按租户切分 —— 直接给代理商就等于把平台全量（以及平台自己的
// 上游账号成本）暴露出去。
//
// 口径（与管理员页同名字段对齐，但只统计租户可见用户集合）：
//   - 用户/密钥：租户自己的用户数与密钥数；
//   - 上游账号类字段（TotalAccounts / Normal/Error/RateLimit/Overload）：**恒 0** ——
//     上游账号是平台资源，代理商不拥有也不该看到；
//   - TotalAccountCost / TodayAccountCost：**恒 0** —— 那是平台的上游成本，
//     代理商的"成本"是他自己在定价管理里设的 total_cost（见 A15-3 说明）；
//   - 用量类字段：按租户用户集合从 usage_logs 实算。
func (r *usageLogRepository) GetScopedDashboardStats(ctx context.Context) (*usagestats.DashboardStats, error) {
	ids, scoped := usagestats.ScopedUserIDsFromContext(ctx)
	stats := &usagestats.DashboardStats{}
	if !scoped {
		return stats, nil
	}
	if len(ids) == 0 {
		return stats, nil
	}

	tzName := resolveUsageStatsTimezone()
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	hourStart := now.Truncate(time.Hour)
	weekAgo := now.AddDate(0, 0, -7)

	query := `
		WITH scope AS (SELECT unnest($1::bigint[]) AS id),
		cum AS (
			SELECT
				COUNT(*) AS requests,
				COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
				COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
				COALESCE(SUM(l.cache_creation_tokens), 0) AS cache_creation_tokens,
				COALESCE(SUM(l.cache_read_tokens), 0) AS cache_read_tokens,
				COALESCE(SUM(l.total_cost), 0) AS cost,
				COALESCE(SUM(l.actual_cost), 0) AS actual_cost,
				COALESCE(AVG(l.duration_ms), 0)::float8 AS avg_duration_ms
			FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id
		),
		today AS (
			SELECT
				COUNT(*) AS requests,
				COALESCE(SUM(l.input_tokens), 0) AS input_tokens,
				COALESCE(SUM(l.output_tokens), 0) AS output_tokens,
				COALESCE(SUM(l.cache_creation_tokens), 0) AS cache_creation_tokens,
				COALESCE(SUM(l.cache_read_tokens), 0) AS cache_read_tokens,
				COALESCE(SUM(l.total_cost), 0) AS cost,
				COALESCE(SUM(l.actual_cost), 0) AS actual_cost
			FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id
			WHERE l.created_at >= $2
		),
		recent AS (
			SELECT COALESCE(COUNT(*), 0) AS requests, COALESCE(SUM(l.input_tokens + l.output_tokens + l.cache_creation_tokens + l.cache_read_tokens), 0) AS tokens
			FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id
			WHERE l.created_at >= NOW() - INTERVAL '5 minutes'
		)
		SELECT
			(SELECT COUNT(*) FROM users u JOIN scope s ON s.id = u.id WHERE u.deleted_at IS NULL) AS total_users,
			(SELECT COUNT(*) FROM users u JOIN scope s ON s.id = u.id WHERE u.deleted_at IS NULL AND u.created_at >= $2) AS today_new_users,
			(SELECT COUNT(DISTINCT l.user_id) FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id WHERE l.created_at >= $2) AS active_users,
			(SELECT COUNT(DISTINCT l.user_id) FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id WHERE l.created_at >= $3) AS hourly_active_users,
			(SELECT COUNT(*) FROM api_keys k JOIN scope s ON s.id = k.user_id WHERE k.deleted_at IS NULL) AS total_api_keys,
			(SELECT COUNT(*) FROM api_keys k JOIN scope s ON s.id = k.user_id WHERE k.deleted_at IS NULL AND k.status = 'active') AS active_api_keys,
			(SELECT COUNT(*) FROM api_keys k JOIN scope s ON s.id = k.user_id WHERE k.deleted_at IS NULL AND k.last_used_at >= $4) AS active_api_keys_7d,
			cum.requests, cum.input_tokens, cum.output_tokens, cum.cache_creation_tokens, cum.cache_read_tokens,
			cum.cost, cum.actual_cost, cum.avg_duration_ms,
			today.requests, today.input_tokens, today.output_tokens, today.cache_creation_tokens, today.cache_read_tokens,
			today.cost, today.actual_cost,
			recent.requests, recent.tokens
		FROM cum, today, recent`

	if err := scanSingleRow(ctx, r.sql, query, []any{usagestats.BigintArrayLiteral(ids), dayStart, hourStart, weekAgo},
		&stats.TotalUsers,
		&stats.TodayNewUsers,
		&stats.ActiveUsers,
		&stats.HourlyActiveUsers,
		&stats.TotalAPIKeys,
		&stats.ActiveAPIKeys,
		&stats.ActiveAPIKeys7d,
		&stats.TotalRequests,
		&stats.TotalInputTokens,
		&stats.TotalOutputTokens,
		&stats.TotalCacheCreationTokens,
		&stats.TotalCacheReadTokens,
		&stats.TotalCost,
		&stats.TotalActualCost,
		&stats.AverageDurationMs,
		&stats.TodayRequests,
		&stats.TodayInputTokens,
		&stats.TodayOutputTokens,
		&stats.TodayCacheCreationTokens,
		&stats.TodayCacheReadTokens,
		&stats.TodayCost,
		&stats.TodayActualCost,
		&stats.Rpm,
		&stats.Tpm,
	); err != nil {
		return nil, err
	}

	stats.TotalTokens = stats.TotalInputTokens + stats.TotalOutputTokens + stats.TotalCacheCreationTokens + stats.TotalCacheReadTokens
	stats.TodayTokens = stats.TodayInputTokens + stats.TodayOutputTokens + stats.TodayCacheCreationTokens + stats.TodayCacheReadTokens
	// 上游账号 = 平台资源；上游成本 = 平台商业数据 ⇒ 租户侧恒 0（见方法注释）。
	stats.TotalAccountCost = 0
	stats.TodayAccountCost = 0
	// 近 5 分钟速率换算成每分钟（与管理员侧同一口径）。
	stats.Rpm = stats.Rpm / 5
	stats.Tpm = stats.Tpm / 5
	return stats, nil
}
