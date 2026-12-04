package service

import "time"

// 用量告警的作用域维度。
const (
	UsageAlertScopeGlobal = "global"
	UsageAlertScopeUser   = "user"
	UsageAlertScopeAPIKey = "api_key"
)

// 触发原因，写入 usage_alert_events.trigger_reason。
const (
	UsageAlertReasonAbsolute = "absolute"
	UsageAlertReasonBaseline = "baseline"
	UsageAlertReasonBoth     = "both"
)

// 触发后的处置动作。
const (
	UsageAlertActionNone        = "none"
	UsageAlertActionKeyDisabled = "key_disabled"
)

// 常用窗口预设。规则本身允许任意分钟数，这三个只是前端预设与内置模板用。
const (
	UsageAlertWindow3h  = 180
	UsageAlertWindow8h  = 480
	UsageAlertWindow24h = 1440
)

// UsageAlertRule 是一条用量告警规则。
//
// ScopeID 语义：
//   - ScopeType=global 时恒为 nil；
//   - ScopeType=user/api_key 时为 nil 表示「该维度下每个对象分别判定」，
//     非 nil 表示只盯住这一个对象。
type UsageAlertRule struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`

	ScopeType string `json:"scope_type"`
	ScopeID   *int64 `json:"scope_id"`

	WindowMinutes   int     `json:"window_minutes"`
	ThresholdAmount float64 `json:"threshold_amount"`

	BaselineEnabled     bool    `json:"baseline_enabled"`
	BaselineMultiplier  float64 `json:"baseline_multiplier"`
	BaselineFloorAmount float64 `json:"baseline_floor_amount"`
	BaselineDays        int     `json:"baseline_days"`

	CooldownMinutes int      `json:"cooldown_minutes"`
	Recipients      []string `json:"recipients"`
	NotifyEmail     bool     `json:"notify_email"`
	AutoDisableKey  bool     `json:"auto_disable_key"`

	LastTriggeredAt *time.Time `json:"last_triggered_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// UsageAlertBreakdown 是告警邮件里一组聚合明细（按模型/上游/密钥/IP）。
type UsageAlertBreakdown struct {
	Label    string  `json:"label"`
	Amount   float64 `json:"amount"`
	Requests int64   `json:"requests"`
}

// UsageAlertDetails 是触发瞬间的明细快照，落库为 JSONB 并渲染进邮件。
// 每类只保留金额 Top N，避免邮件被上万条请求撑爆。
type UsageAlertDetails struct {
	Users       []UsageAlertBreakdown `json:"users,omitempty"`
	APIKeys     []UsageAlertBreakdown `json:"api_keys,omitempty"`
	Models      []UsageAlertBreakdown `json:"models,omitempty"`
	Upstreams   []UsageAlertBreakdown `json:"upstreams,omitempty"`
	IPs         []UsageAlertBreakdown `json:"ips,omitempty"`
	FirstUsedAt *time.Time            `json:"first_used_at,omitempty"`
	LastUsedAt  *time.Time            `json:"last_used_at,omitempty"`
}

// UsageAlertEvent 是一次已触发的告警。
type UsageAlertEvent struct {
	ID       int64  `json:"id"`
	RuleID   *int64 `json:"rule_id"`
	RuleName string `json:"rule_name"`

	ScopeType  string `json:"scope_type"`
	ScopeID    *int64 `json:"scope_id"`
	ScopeLabel string `json:"scope_label"`

	WindowMinutes int       `json:"window_minutes"`
	WindowStart   time.Time `json:"window_start"`
	WindowEnd     time.Time `json:"window_end"`

	Amount             float64  `json:"amount"`
	ThresholdAmount    float64  `json:"threshold_amount"`
	BaselineAmount     *float64 `json:"baseline_amount"`
	BaselineMultiplier *float64 `json:"baseline_multiplier"`

	TriggerReason string            `json:"trigger_reason"`
	RequestCount  int64             `json:"request_count"`
	Details       UsageAlertDetails `json:"details"`

	EmailSent   bool   `json:"email_sent"`
	EmailError  string `json:"email_error"`
	ActionTaken string `json:"action_taken"`

	FiredAt time.Time `json:"fired_at"`
}

// UsageAlertWindowAggregate 是某个对象在一个窗口内的消费聚合。
type UsageAlertWindowAggregate struct {
	ScopeID  *int64
	Label    string
	Amount   float64
	Requests int64
	FirstAt  *time.Time
	LastAt   *time.Time
}

// usageAlertCandidate 是一条规则的评估结果，尚未落库。
type usageAlertCandidate struct {
	Rule       *UsageAlertRule
	ScopeID    *int64
	Label      string
	Amount     float64
	Requests   int64
	Threshold  float64
	Baseline   *float64
	Multiplier *float64
	Reason     string
	WindowFrom time.Time
	WindowTo   time.Time
}

// UsageAlertPreviewItem 是「试算」接口返回的单条结果，用于上线前确认阈值是否合理。
type UsageAlertPreviewItem struct {
	RuleID           int64    `json:"rule_id"`
	RuleName         string   `json:"rule_name"`
	ScopeType        string   `json:"scope_type"`
	ScopeID          *int64   `json:"scope_id"`
	ScopeLabel       string   `json:"scope_label"`
	WindowMinutes    int      `json:"window_minutes"`
	Amount           float64  `json:"amount"`
	Requests         int64    `json:"requests"`
	ThresholdAmount  float64  `json:"threshold_amount"`
	BaselineAmount   *float64 `json:"baseline_amount"`
	BaselineMultiple *float64 `json:"baseline_multiple"`
	WouldTrigger     bool     `json:"would_trigger"`
	Reason           string   `json:"reason"`
	InCooldown       bool     `json:"in_cooldown"`
}
