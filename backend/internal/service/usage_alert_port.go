package service

import (
	"context"
	"time"
)

// UsageAlertRepository 是用量告警的持久化与聚合读取端口。
// 实现位于 repository.usageAlertRepository。
type UsageAlertRepository interface {
	ListUsageAlertRules(ctx context.Context) ([]*UsageAlertRule, error)
	GetUsageAlertRule(ctx context.Context, id int64) (*UsageAlertRule, error)
	CreateUsageAlertRule(ctx context.Context, rule *UsageAlertRule) (*UsageAlertRule, error)
	UpdateUsageAlertRule(ctx context.Context, rule *UsageAlertRule) (*UsageAlertRule, error)
	DeleteUsageAlertRule(ctx context.Context, id int64) error
	TouchUsageAlertRuleTriggered(ctx context.Context, id int64, at time.Time) error

	ListUsageAlertEvents(ctx context.Context, limit, offset int) ([]*UsageAlertEvent, int64, error)
	InsertUsageAlertEvent(ctx context.Context, event *UsageAlertEvent) (int64, error)
	// ListAlertFireTimes 返回 since 之后真正发过邮件的告警 (规则 × 作用域) 最近触发时间，
	// 用于进程重启后重建冷却表。
	ListAlertFireTimes(ctx context.Context, since time.Time) ([]UsageAlertFireTime, error)

	// AggregateUsageWindow 返回 [from, to) 内按作用域分组的消费金额。
	// scopeType=global 时返回单个元素（ScopeID=nil）；user/api_key 时每个对象一个元素。
	// scopeID 非 nil 时只返回该对象。
	AggregateUsageWindow(ctx context.Context, scopeType string, scopeID *int64, from, to time.Time) ([]UsageAlertWindowAggregate, error)

	// AverageUsageBaseline 返回过去 days 天内、以 windowMinutes 分桶的「有流量桶」平均金额。
	// 返回 map 的 key 是 user_id / api_key_id，global 维度用 0 占位。
	AverageUsageBaseline(ctx context.Context, scopeType string, scopeID *int64, days, windowMinutes int) (map[int64]float64, error)

	// BuildUsageAlertDetails 生成告警明细快照（按用户/密钥/模型/上游/IP 的金额 Top N）。
	BuildUsageAlertDetails(ctx context.Context, scopeType string, scopeID *int64, from, to time.Time, topN int) (UsageAlertDetails, error)

	// DisableAPIKeyForUsageAlert 把密钥置为 disabled，用于 auto_disable_key 规则。
	DisableAPIKeyForUsageAlert(ctx context.Context, keyID int64) error
}

// UsageAlertFireTime 是一次已发出的告警，只保留重建冷却所需的最小字段。
type UsageAlertFireTime struct {
	RuleID    int64
	ScopeType string
	ScopeID   *int64
	FiredAt   time.Time
}
