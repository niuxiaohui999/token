package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
)

type realtimeQueriesRepository struct {
	db *sql.DB
}

// NewRealtimeQueriesRepository 创建实时看板专用的轻量查询仓库。
//
// 单独一个接口而不是往 UsageLogRepository 上加方法：后者被十几个测试桩实现，
// 加方法会连带改一堆无关文件，收益为零。
func NewRealtimeQueriesRepository(db *sql.DB) service.RealtimeQueriesRepository {
	return &realtimeQueriesRepository{db: db}
}

func (r *realtimeQueriesRepository) ListRecentUsage(ctx context.Context, limit int) ([]service.RecentUsageRow, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id,
		       l.created_at,
		       COALESCE(u.email, ''),
		       COALESCE(u.username, ''),
		       COALESCE(k.name, ''),
		       COALESCE(NULLIF(l.requested_model, ''), l.model),
		       COALESCE(NULLIF(l.upstream_model, ''), ''),
		       COALESCE(a.name, ''),
		       COALESCE(l.input_tokens, 0) + COALESCE(l.output_tokens, 0)
		           + COALESCE(l.cache_read_tokens, 0) + COALESCE(l.cache_creation_tokens, 0),
		       COALESCE(l.duration_ms, 0),
		       COALESCE(l.actual_cost, 0)::float8,
		       COALESCE(l.stream, false)
		FROM usage_logs l
		LEFT JOIN users u ON u.id = l.user_id
		LEFT JOIN api_keys k ON k.id = l.api_key_id
		LEFT JOIN accounts a ON a.id = l.account_id
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]service.RecentUsageRow, 0, limit)
	for rows.Next() {
		var row service.RecentUsageRow
		if err := rows.Scan(&row.ID, &row.CreatedAt, &row.Email, &row.Username, &row.APIKeyName,
			&row.Model, &row.UpstreamModel, &row.AccountName, &row.Tokens, &row.DurationMs,
			&row.ActualCost, &row.Stream); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// CountRecentUsage 返回窗口内的请求数，用于「滚动窗口是否真的有流量」的判断。
func (r *realtimeQueriesRepository) CountRecentUsage(ctx context.Context, since time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var count int64
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_logs WHERE created_at >= $1`, since).Scan(&count)
	return count, err
}
