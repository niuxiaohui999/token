package repository

import (
	"context"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// tokenExpr token 总量聚合表达式（input + output + cache_creation + cache_read，与 DashboardStats 同口径）。
const tokenExpr = "COALESCE(SUM(l.input_tokens + l.output_tokens + l.cache_creation_tokens + l.cache_read_tokens), 0)"

// GetTodayTokensTrend 今日 0 点（本地时区）至今按小时聚合 token 用量（24 桶）+ 昨日全天 tokens。
//
// scope 规则与 GetScopedDashboardStats 完全一致：
//   - 上下文无 scope 标记（管理员）= 全平台实算；
//   - 有 scope 且 ids 非空（代理商）= 仅名下用户，**绝不能落到平台全量**；
//   - 有 scope 但 ids 为空 = 空租户，直接返回全 0。
//
// token 口径与 DashboardStats 一致：input + output + cache_creation + cache_read。
func (r *usageLogRepository) GetTodayTokensTrend(ctx context.Context) (*usagestats.TodayTokensTrend, error) {
	out := &usagestats.TodayTokensTrend{Hours: make([]float64, 24)}

	tzName := resolveUsageStatsTimezone()
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yStart := dayStart.AddDate(0, 0, -1)
	dayEnd := dayStart.AddDate(0, 0, 1)

	ids, scoped := usagestats.ScopedUserIDsFromContext(ctx)
	if scoped && len(ids) == 0 {
		return out, nil // 空租户：全 0
	}

	var query string
	var args []any
	if scoped {
		// 代理商：$1=ids $2=今日0点 $3=明日0点 $4=昨日0点 $5=时区
		query = `
			WITH scope AS (SELECT unnest($1::bigint[]) AS id)
			SELECT -1::int AS hour, ` + tokenExpr + ` AS tokens
			FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id
			WHERE l.created_at >= $4 AND l.created_at < $2
			UNION ALL
			SELECT (EXTRACT(HOUR FROM (l.created_at AT TIME ZONE $5))::int) AS hour, ` + tokenExpr + ` AS tokens
			FROM usage_logs_stats l JOIN scope s ON s.id = l.user_id
			WHERE l.created_at >= $2 AND l.created_at < $3
			GROUP BY 1`
		args = []any{usagestats.BigintArrayLiteral(ids), dayStart, dayEnd, yStart, tzName}
	} else {
		// 管理员：$1=今日0点 $2=明日0点 $3=昨日0点 $4=时区
		query = `
			SELECT -1::int AS hour, ` + tokenExpr + ` AS tokens
			FROM usage_logs_stats l
			WHERE l.created_at >= $3 AND l.created_at < $1
			UNION ALL
			SELECT (EXTRACT(HOUR FROM (l.created_at AT TIME ZONE $4))::int) AS hour, ` + tokenExpr + ` AS tokens
			FROM usage_logs_stats l
			WHERE l.created_at >= $1 AND l.created_at < $2
			GROUP BY 1`
		args = []any{dayStart, dayEnd, yStart, tzName}
	}

	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hour int
		var tokens float64
		if err := rows.Scan(&hour, &tokens); err != nil {
			return nil, err
		}
		if hour < 0 {
			out.YesterdayTokens = tokens
		} else if hour < 24 {
			out.Hours[hour] = tokens
		}
	}
	return out, rows.Err()
}

// GetTodayTokensTrendForUser 用户端仪表盘：仅统计单个用户的今日按小时 token（24 桶）+ 昨日全天 tokens。
// 用户端接口专供 —— 与管理员/代理商的 scope 版本分开，避免任何上下文歧义。
func (r *usageLogRepository) GetTodayTokensTrendForUser(ctx context.Context, userID int64) (*usagestats.TodayTokensTrend, error) {
	out := &usagestats.TodayTokensTrend{Hours: make([]float64, 24)}

	tzName := resolveUsageStatsTimezone()
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yStart := dayStart.AddDate(0, 0, -1)
	dayEnd := dayStart.AddDate(0, 0, 1)

	// $1=今日0点 $2=明日0点 $3=昨日0点 $4=时区 $5=userID
	query := `
		SELECT -1::int AS hour, ` + tokenExpr + ` AS tokens
		FROM usage_logs_stats l
		WHERE l.user_id = $5 AND l.created_at >= $3 AND l.created_at < $1
		UNION ALL
		SELECT (EXTRACT(HOUR FROM (l.created_at AT TIME ZONE $4))::int) AS hour, ` + tokenExpr + ` AS tokens
		FROM usage_logs_stats l
		WHERE l.user_id = $5 AND l.created_at >= $1 AND l.created_at < $2
		GROUP BY 1`

	rows, err := r.sql.QueryContext(ctx, query, dayStart, dayEnd, yStart, tzName, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hour int
		var tokens float64
		if err := rows.Scan(&hour, &tokens); err != nil {
			return nil, err
		}
		if hour < 0 {
			out.YesterdayTokens = tokens
		} else if hour < 24 {
			out.Hours[hour] = tokens
		}
	}
	return out, rows.Err()
}
