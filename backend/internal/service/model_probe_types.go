package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	// ModelProbeConfigKey 是模型探测配置在 settings 表里的键。
	ModelProbeConfigKey = "model_probe_config"

	modelProbeLeaderLockKey   = "model:probe:runner:leader"
	modelProbeLeaderLockTTL   = 15 * time.Minute
	modelProbeResultRetention = 7 * 24 * time.Hour
	modelProbeRouteLookback   = 7 * 24 * time.Hour
	modelProbeEmailTimeout    = 30 * time.Second
	// modelProbeAttemptGap 是同一模型两次尝试之间的间隔。留出间隔是为了避开
	// 「上游瞬时抖动」被误判成离线：3 次连续、彼此间隔 2 秒，比瞬时打 3 发更可信。
	modelProbeAttemptGap = 2 * time.Second

	modelProbeMinIntervalMinutes = 1
	modelProbeMaxIntervalMinutes = 1440
	modelProbeMinAttempts        = 1
	modelProbeMaxAttempts        = 10
	modelProbeMinOfflineRounds   = 1
	modelProbeMaxOfflineRounds   = 12
)

// ErrModelProbeDisabled 表示探测功能未开启。
var ErrModelProbeDisabled = errors.New("model probe disabled")

// ModelProbeConfig 是模型探测的运行配置。
type ModelProbeConfig struct {
	Enabled bool `json:"enabled"`
	// IntervalMinutes 为探测周期，默认 10 分钟。
	IntervalMinutes int `json:"interval_minutes"`
	// Attempts 为单模型每轮尝试次数，默认 3；全部失败才判定离线。
	Attempts int `json:"attempts"`
	// TimeoutSeconds 为单次探测超时。
	TimeoutSeconds int `json:"timeout_seconds"`
	// CooldownMinutes 为同一模型两次告警的最小间隔，避免每轮都发。
	CooldownMinutes int `json:"cooldown_minutes"`
	// OfflineRounds 为「连续多少轮判离线」才发告警。
	//
	// 单轮里的 3 次尝试只能过滤秒级抖动；免费模型、限流模型常见「这一轮 500、
	// 下一轮 200」的分钟级抖动，按轮判离线会让告警和恢复邮件交替轰炸。
	// 默认 2 轮（约 20 分钟），代价是多等一轮才收到告警。
	OfflineRounds int `json:"offline_rounds"`
	// NotifyRecovery 控制模型恢复时是否补发一封恢复邮件。
	NotifyRecovery bool `json:"notify_recovery"`
	// Recipients 为空时回退到用量告警的全局默认收件人。
	Recipients []string `json:"recipients"`
}

// DefaultModelProbeConfig 是线上默认值：10 分钟一轮、3 次尝试、20 秒超时。
func DefaultModelProbeConfig() ModelProbeConfig {
	return ModelProbeConfig{
		Enabled:         true,
		IntervalMinutes: 10,
		Attempts:        3,
		TimeoutSeconds:  20,
		OfflineRounds:   2,
		CooldownMinutes: 60,
		NotifyRecovery:  true,
		Recipients:      []string{},
	}
}

// Normalize 把越界值收敛回安全区间，并补齐默认值。
func (c *ModelProbeConfig) Normalize() {
	def := DefaultModelProbeConfig()
	if c.IntervalMinutes <= 0 {
		c.IntervalMinutes = def.IntervalMinutes
	}
	if c.IntervalMinutes < modelProbeMinIntervalMinutes {
		c.IntervalMinutes = modelProbeMinIntervalMinutes
	}
	if c.IntervalMinutes > modelProbeMaxIntervalMinutes {
		c.IntervalMinutes = modelProbeMaxIntervalMinutes
	}
	if c.Attempts <= 0 {
		c.Attempts = def.Attempts
	}
	if c.Attempts < modelProbeMinAttempts {
		c.Attempts = modelProbeMinAttempts
	}
	if c.Attempts > modelProbeMaxAttempts {
		c.Attempts = modelProbeMaxAttempts
	}
	if c.TimeoutSeconds <= 0 {
		c.TimeoutSeconds = def.TimeoutSeconds
	}
	if c.TimeoutSeconds > 120 {
		c.TimeoutSeconds = 120
	}
	if c.CooldownMinutes < 0 {
		c.CooldownMinutes = 0
	}
	if c.OfflineRounds <= 0 {
		c.OfflineRounds = def.OfflineRounds
	}
	if c.OfflineRounds < modelProbeMinOfflineRounds {
		c.OfflineRounds = modelProbeMinOfflineRounds
	}
	if c.OfflineRounds > modelProbeMaxOfflineRounds {
		c.OfflineRounds = modelProbeMaxOfflineRounds
	}
	c.Recipients = sanitizeUsageAlertRecipients(c.Recipients)
}

// ModelProbeStatus 是单个模型的当前探测状态（model_probe_status 一行）。
type ModelProbeStatus struct {
	Model               string `json:"model"`
	Platform            string `json:"platform"`
	AccountID           *int64 `json:"account_id,omitempty"`
	AccountName         string `json:"account_name"`
	UpstreamModel       string `json:"upstream_model"`
	Probed              bool   `json:"probed"`
	Healthy             bool   `json:"healthy"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	// OfflineRounds 是连续判离线的轮数（每轮内部已做 attempts 次重试）。
	OfflineRounds  int        `json:"offline_rounds"`
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	LastSuccessAt  *time.Time `json:"last_success_at,omitempty"`
	LastLatencyMs  *int       `json:"last_latency_ms,omitempty"`
	LastStatusCode *int       `json:"last_status_code,omitempty"`
	LastError      string     `json:"last_error"`
	AlertedAt      *time.Time `json:"alerted_at,omitempty"`
	RecoveredAt    *time.Time `json:"recovered_at,omitempty"`
	// SkipReason 仅用于运行期展示（不落库）：说明为什么这个模型不可探测。
	SkipReason string `json:"skip_reason,omitempty"`
}

// ModelProbeAttempt 是单次探测的结果。
type ModelProbeAttempt struct {
	Model         string    `json:"model"`
	AccountID     *int64    `json:"account_id,omitempty"`
	AccountName   string    `json:"account_name"`
	UpstreamModel string    `json:"upstream_model"`
	Attempt       int       `json:"attempt"`
	OK            bool      `json:"ok"`
	StatusCode    *int      `json:"status_code,omitempty"`
	LatencyMs     *int      `json:"latency_ms,omitempty"`
	Error         string    `json:"error"`
	CheckedAt     time.Time `json:"checked_at"`
}

// ModelProbeOverview 是仪表盘「模型探测」窗口所需的数据。
type ModelProbeOverview struct {
	Config    ModelProbeConfig   `json:"config"`
	Models    []ModelProbeStatus `json:"models"`
	UpdatedAt *time.Time         `json:"updated_at,omitempty"`
	Healthy   int                `json:"healthy"`
	Offline   int                `json:"offline"`
	Unprobed  int                `json:"unprobed"`
	Running   bool               `json:"running"`
}

// ModelRouteRef 是「对外模型 → 一次真实调用的上游落点」的映射结果。
type ModelRouteRef struct {
	Model         string
	AccountID     int64
	UpstreamModel string
}

// probeTarget 是一轮探测里单个模型的实际执行上下文。
type probeTarget struct {
	Model         string
	Platform      string
	AccountID     *int64
	AccountName   string
	UpstreamModel string
	Provider      string
	Endpoint      string
	APIKey        string
	// SkipReason 非空表示本轮跳过探测（仍会写入 status，probed=false）。
	SkipReason string
}

// decodeModelProbeConfig 解析 settings 里的 JSON；损坏时回退默认值而不是报错，
// 否则一条脏配置会让整个探测功能停摆。
func decodeModelProbeConfig(raw string) ModelProbeConfig {
	cfg := DefaultModelProbeConfig()
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return DefaultModelProbeConfig()
	}
	cfg.Normalize()
	return cfg
}

// probeProviderFor 把账号平台映射成渠道探测适配器支持的 provider。
//
// 这里刻意返回 ok=false 而不是硬套 openai：ctyun_video / wujie_video 这类
// 视频平台没有 chat 端点，硬探测只会得到 404，把正常模型误判成离线。
// 平台常量与 MonitorProvider* 的取值在支持范围内完全一致，因此直接透传。
func probeProviderFor(platform string) (string, bool) {
	p := strings.ToLower(strings.TrimSpace(platform))
	switch p {
	case PlatformOpenAI, PlatformKimi, PlatformZhipu, PlatformDeepseek,
		PlatformMiniMax, PlatformAnthropic, PlatformGemini, PlatformGrok:
		return p, true
	default:
		return "", false
	}
}

// ModelProbeRepository 是模型探测的持久化接口。
type ModelProbeRepository interface {
	// UpsertModelProbeStatus 按 model 主键写入当前态。
	UpsertModelProbeStatus(ctx context.Context, status *ModelProbeStatus) error
	ListModelProbeStatuses(ctx context.Context) ([]*ModelProbeStatus, error)
	// DeleteModelProbeStatusesNotIn 删除不在给定模型清单内的状态行——
	// 模型从系统（渠道/账号 mapping）下架后，探测表里的旧行如果不清，
	// 仪表盘探测卡会一直挂着「残留模型」。每轮探测按当前目标清单收敛一次。
	DeleteModelProbeStatusesNotIn(ctx context.Context, models []string) (int64, error)
	InsertModelProbeAttempts(ctx context.Context, attempts []*ModelProbeAttempt) error
	ListModelProbeAttempts(ctx context.Context, model string, since time.Time) ([]*ModelProbeAttempt, error)
	DeleteModelProbeAttemptsBefore(ctx context.Context, before time.Time) (int64, error)
	// ListRecentModelRoutes 返回每个对外模型最近一次真实调用命中的账号与上游模型名。
	ListRecentModelRoutes(ctx context.Context, since time.Time) ([]ModelRouteRef, error)
	// ListAccountModelRoutes 返回账号凭据里 model_mapping 声明过的「对外模型 → 上游落点」。
	// 零流量模型没有历史调用可反查，只能靠这层声明兜底，否则新上架模型会一直「未探测」。
	ListAccountModelRoutes(ctx context.Context) ([]ModelRouteRef, error)
}
