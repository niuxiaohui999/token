package service

import (
	"context"
	"time"
)

// RecentUsageRow 是实时滚动窗口里的一行使用记录。
//
// 只取定位问题必需的字段：谁、哪个 Key、哪个模型、打到哪个上游、多少 token、
// 多久、花了多少。完整明细仍在「使用记录」页，这里的窗口只负责「正在发生什么」。
type RecentUsageRow struct {
	ID            int64     `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	Email         string    `json:"email"`
	Username      string    `json:"username"`
	APIKeyName    string    `json:"api_key_name"`
	Model         string    `json:"model"`
	UpstreamModel string    `json:"upstream_model"`
	AccountName   string    `json:"account_name"`
	Tokens        int64     `json:"tokens"`
	DurationMs    int64     `json:"duration_ms"`
	ActualCost    float64   `json:"actual_cost"`
	Stream        bool      `json:"stream"`
}

// RealtimeQueriesRepository 是实时看板需要的额外查询（不塞进 UsageLogRepository，
// 避免给十几个测试桩平白加方法）。
type RealtimeQueriesRepository interface {
	ListRecentUsage(ctx context.Context, limit int) ([]RecentUsageRow, error)
	CountRecentUsage(ctx context.Context, since time.Time) (int64, error)
}
