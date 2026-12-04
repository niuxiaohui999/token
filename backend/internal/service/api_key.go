package service

import (
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/ip"
)

// API Key status constants
const (
	StatusAPIKeyActive         = "active"
	StatusAPIKeyDisabled       = "disabled"
	StatusAPIKeyQuotaExhausted = "quota_exhausted"
	StatusAPIKeyExpired        = "expired"
)

// Rate limit window durations
const (
	RateLimitWindow5h = 5 * time.Hour
	RateLimitWindow1d = 24 * time.Hour
	RateLimitWindow7d = 7 * 24 * time.Hour
)

// RateLimitMonthlyLocation 是月限额的账期时区。
//
// 月限额按自然月切窗，必须与 SQL 侧（api_key_repo 里出现的
// 'Asia/Shanghai'）以及账单期口径同源。这里刻意用 FixedZone 而不是
// timezone.Location()：后者跟随全局配置，一旦部署把时区改成别的，
// Go 侧和 SQL 侧就会对"哪个月"产生分歧，表现为月初多算/少算一天。
var RateLimitMonthlyLocation = time.FixedZone("CST", 8*60*60)

// IsMonthlyWindowExpired 判断月窗口是否已跨月（自然月，东八区）。
// 与 IsWindowExpired 的区别：月窗口没有固定时长，1 月/2 月天数不同，
// 只能比较「是否还在同一个自然月」。
func IsMonthlyWindowExpired(windowStart *time.Time) bool {
	if windowStart == nil {
		return true
	}
	start := windowStart.In(RateLimitMonthlyLocation)
	now := time.Now().In(RateLimitMonthlyLocation)
	return start.Year() != now.Year() || start.Month() != now.Month()
}

// MonthlyWindowStart 返回给定时刻所在自然月的起点（东八区 1 日 00:00）。
func MonthlyWindowStart(t time.Time) time.Time {
	local := t.In(RateLimitMonthlyLocation)
	return time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, RateLimitMonthlyLocation)
}

// NextMonthlyWindowStart 返回给定时刻之后的下一个自然月起点（东八区 1 日 00:00）。
func NextMonthlyWindowStart(t time.Time) time.Time {
	start := MonthlyWindowStart(t)
	return start.AddDate(0, 1, 0)
}

// IsWindowExpired returns true if the window starting at windowStart has exceeded the given duration.
// A nil windowStart is treated as expired — no initialized window means any accumulated usage is stale.
func IsWindowExpired(windowStart *time.Time, duration time.Duration) bool {
	return windowStart == nil || time.Since(*windowStart) >= duration
}

type APIKey struct {
	ID          int64
	UserID      int64
	// Key 的语义（2026-09-14 H-1 哈希化后）：
	//   - repo 层返回 / DB 存储：SHA-256(明文) 的 hex
	//   - 认证链路（GetByKey/缓存命中）：回填为请求的明文（快照不含本字段，
	//     明文不落 Redis，仅内存流转）
	// 修改/失效缓存等以 DB 值为准的调用方一律把本字段当哈希用。
	Key string
	// 明文 key 的前 12 字符（repo 映射 / Create 时填充），仅用于展示与运维日志快照。
	KeyPrefix string
	// 仅 Create 返回时填充明文（DTO 输出给用户一次），其余路径恒为空。
	PlainKey string `json:"-"`
	Name     string
	GroupID     *int64
	Status      string
	IPWhitelist []string
	IPBlacklist []string
	// 预编译的 IP 规则，用于认证热路径避免重复 ParseIP/ParseCIDR。
	CompiledIPWhitelist *ip.CompiledIPRules `json:"-"`
	CompiledIPBlacklist *ip.CompiledIPRules `json:"-"`
	LastUsedAt          *time.Time
	LastUsedIP          *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	User                *User
	Group               *Group
	CurrentConcurrency  int

	// Quota fields
	Quota     float64    // Quota limit in USD (0 = unlimited)
	QuotaUsed float64    // Used quota amount
	ExpiresAt *time.Time // Expiration time (nil = never expires)

	// Rate limit fields
	RateLimit5h   float64    // Rate limit in USD per 5h (0 = unlimited)
	RateLimit1d   float64    // Rate limit in USD per 1d (0 = unlimited)
	RateLimit7d   float64    // Rate limit in USD per 7d (0 = unlimited)
	Usage5h       float64    // Used amount in current 5h window
	Usage1d       float64    // Used amount in current 1d window
	Usage7d       float64    // Used amount in current 7d window
	Window5hStart *time.Time // Start of current 5h window
	Window1dStart *time.Time // Start of current 1d window
	Window7dStart *time.Time // Start of current 7d window

	// Monthly rate limit (natural calendar month, Asia/Shanghai)
	RateLimit30d   float64    // Monthly limit in USD (0 = unlimited)
	Usage30d       float64    // Used amount in current calendar month
	Window30dStart *time.Time // Start of current monthly window (1st day 00:00 +08:00)
}

func (k *APIKey) IsActive() bool {
	return k.Status == StatusActive
}

// displayKeyForDTO 返回 DTO 的 key 字段输出值：
// Create 场景输出明文（PlainKey，仅此一次），其余场景输出展示前缀。
func (k *APIKey) DisplayKeyForDTO() string {
	if k.PlainKey != "" {
		return k.PlainKey
	}
	return k.KeyPrefix
}

// EffectiveGroupID 返回该 key 实际生效的分组 ID，nil 表示按「无分组」处理。
//
// 统一路由（2026-09-12 二开决策）后分组退化为「定价挂载点」，key 可以不挂分组；
// 分组加载带 deleted_at IS NULL 过滤，因此 group_id 指向已软删分组时会出现
// GroupID != nil 而 Group == nil 的「悬空分组」。若各处判定口径不一致，就会出现
// 「倍率按无分组算、账号统计按旧分组算」的分叉（同一请求两套账）。
// 一律以 Group 是否加载成功为准，悬空分组视同无分组；返回的 ID 可直接解引用。
func (k *APIKey) EffectiveGroupID() *int64 {
	if k == nil || k.Group == nil || k.GroupID == nil {
		return nil
	}
	return k.GroupID
}

// HasRateLimits returns true if any rate limit window is configured
func (k *APIKey) HasRateLimits() bool {
	return k.RateLimit5h > 0 || k.RateLimit1d > 0 || k.RateLimit7d > 0 || k.RateLimit30d > 0
}

// IsExpired checks if the API key has expired
func (k *APIKey) IsExpired() bool {
	if k.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*k.ExpiresAt)
}

// IsQuotaExhausted checks if the API key quota is exhausted
func (k *APIKey) IsQuotaExhausted() bool {
	if k.Quota <= 0 {
		return false // unlimited
	}
	return k.QuotaUsed >= k.Quota
}

// GetQuotaRemaining returns remaining quota (-1 for unlimited)
func (k *APIKey) GetQuotaRemaining() float64 {
	if k.Quota <= 0 {
		return -1 // unlimited
	}
	remaining := k.Quota - k.QuotaUsed
	if remaining < 0 {
		return 0
	}
	return remaining
}

// GetDaysUntilExpiry returns days until expiry (-1 for never expires)
func (k *APIKey) GetDaysUntilExpiry() int {
	if k.ExpiresAt == nil {
		return -1 // never expires
	}
	duration := time.Until(*k.ExpiresAt)
	if duration < 0 {
		return 0
	}
	return int(duration.Hours() / 24)
}

// EffectiveUsage5h returns the 5h window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage5h() float64 {
	if IsWindowExpired(k.Window5hStart, RateLimitWindow5h) {
		return 0
	}
	return k.Usage5h
}

// EffectiveUsage1d returns the 1d window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage1d() float64 {
	if IsWindowExpired(k.Window1dStart, RateLimitWindow1d) {
		return 0
	}
	return k.Usage1d
}

// EffectiveUsage7d returns the 7d window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage7d() float64 {
	if IsWindowExpired(k.Window7dStart, RateLimitWindow7d) {
		return 0
	}
	return k.Usage7d
}

// APIKeyListFilters holds optional filtering parameters for listing API keys.
type APIKeyListFilters struct {
	Search  string
	Status  string
	GroupID *int64 // nil=不筛选, 0=无分组, >0=指定分组
}
