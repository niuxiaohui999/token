package service

import (
	"context"
	"fmt"
	htmlescape "html"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	// UsageAlertDefaultRecipientsKey 是全局默认收件人列表（JSON 数组字符串）。
	// 规则的 recipients 为空时回退到它。
	UsageAlertDefaultRecipientsKey = "usage_alert_default_recipients"

	usageAlertLeaderLockKey     = "usage:alert:evaluator:leader"
	usageAlertLeaderLockTTL     = 90 * time.Second
	usageAlertEvalInterval      = 60 * time.Second
	usageAlertEmailTimeout      = 30 * time.Second
	usageAlertDetailsTopN       = 10
	usageAlertMaxWindowMinutes  = 43200
	usageAlertMinWindowMinutes  = 5
	usageAlertMaxCooldownMinute = 10080
)

// 邮件中的时间统一按东八区展示，避免管理员对着 UTC 对不上账。
var usageAlertDisplayZone = time.FixedZone("CST", 8*3600)

var usageAlertEmailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

var usageAlertLeaderScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  redis.call("PEXPIRE", KEYS[1], ARGV[2])
  return 1
end
if redis.call("SET", KEYS[1], ARGV[1], "PX", ARGV[2], "NX") then
  return 1
end
return 0
`)

// UsageAlertService 周期性扫描消费金额，超过阈值时发邮件。
//
// 判定为双轨：绝对金额阈值兜总量，相对基线（自身历史同窗口均值 × 倍数）抓异常，
// 两者任一命中即触发。基线判定有 floor 下限，避免新用户因基线接近 0 而一路误报。
type UsageAlertService struct {
	repo         UsageAlertRepository
	emailService *EmailService
	settingRepo  SettingRepository
	redisClient  *redis.Client
	instanceID   string

	mu            sync.Mutex
	cooldownUntil map[string]time.Time

	stopCh    chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	wg        sync.WaitGroup
}

func NewUsageAlertService(
	repo UsageAlertRepository,
	emailService *EmailService,
	settingRepo SettingRepository,
	redisClient *redis.Client,
) *UsageAlertService {
	return &UsageAlertService{
		repo:          repo,
		emailService:  emailService,
		settingRepo:   settingRepo,
		redisClient:   redisClient,
		instanceID:    uuid.NewString(),
		cooldownUntil: make(map[string]time.Time, 16),
		stopCh:        make(chan struct{}),
	}
}

// Start 启动后台评估循环。重复调用安全。
func (s *UsageAlertService) Start() {
	if s == nil || s.repo == nil {
		return
	}
	s.startOnce.Do(func() {
		s.wg.Add(1)
		go s.run()
	})
}

// Stop 停止后台循环。
func (s *UsageAlertService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})
	s.wg.Wait()
}

func (s *UsageAlertService) run() {
	defer s.wg.Done()
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	warmed := false
	for {
		select {
		case <-s.stopCh:
			return
		case <-timer.C:
			if !warmed {
				// 冷却表是内存态，重启即清空。不预热的话，一条持续超阈值的规则
				// 会在每次发版后立刻再发一封一模一样的邮件——运营一天发几次版，
				// 就收几封「重复告警」。这里用库里已发事件把冷却补回来。
				warmCtx, warmCancel := context.WithTimeout(context.Background(), 10*time.Second)
				s.warmCooldown(warmCtx)
				warmCancel()
				warmed = true
			}
			ctx, cancel := context.WithTimeout(context.Background(), usageAlertEvalInterval)
			if err := s.EvaluateOnce(ctx); err != nil {
				slog.Warn("usage alert evaluation failed", "error", err)
			}
			cancel()
			timer.Reset(usageAlertEvalInterval)
		}
	}
}

// warmCooldown 用库里最近一次「真正发出邮件」的时间重建内存冷却表。
//
// 只重建仍在冷却期内的条目：过期的没必要占内存，也不影响判定。
// 查询失败只记日志——降级成原来的行为（重启后可能多一封），不影响主流程。
func (s *UsageAlertService) warmCooldown(ctx context.Context) {
	rules, err := s.repo.ListUsageAlertRules(ctx)
	if err != nil {
		slog.Warn("usage alert cooldown warm failed: list rules", "error", err)
		return
	}
	cooldownMinutes := make(map[int64]int, len(rules))
	for _, rule := range rules {
		if rule != nil {
			cooldownMinutes[rule.ID] = rule.CooldownMinutes
		}
	}

	since := time.Now().UTC().Add(-time.Duration(usageAlertMaxCooldownMinute) * time.Minute)
	fires, err := s.repo.ListAlertFireTimes(ctx, since)
	if err != nil {
		slog.Warn("usage alert cooldown warm failed: list fires", "error", err)
		return
	}

	latest := make(map[string]UsageAlertFireTime, len(fires))
	for _, fire := range fires {
		key := usageAlertCooldownKey(fire.RuleID, fire.ScopeType, fire.ScopeID)
		if cur, ok := latest[key]; !ok || fire.FiredAt.After(cur.FiredAt) {
			latest[key] = fire
		}
	}

	now := time.Now().UTC()
	restored := 0
	s.mu.Lock()
	for key, fire := range latest {
		minutes := cooldownMinutes[fire.RuleID]
		if minutes <= 0 {
			continue
		}
		until := fire.FiredAt.Add(time.Duration(minutes) * time.Minute)
		if until.After(now) {
			s.cooldownUntil[key] = until
			restored++
		}
	}
	s.mu.Unlock()
	slog.Info("usage alert cooldown warmed", "restored", restored, "events", len(fires))
}

// acquireLeadership 用 Redis 抢占评估权。多实例部署时避免同一窗口重复告警。
// Redis 不可用时返回 true（降级为各实例独立评估：宁可偶发重复，不可漏报）。
func (s *UsageAlertService) acquireLeadership(ctx context.Context) bool {
	if s.redisClient == nil {
		return true
	}
	result, err := usageAlertLeaderScript.Run(ctx, s.redisClient,
		[]string{usageAlertLeaderLockKey}, s.instanceID, usageAlertLeaderLockTTL.Milliseconds()).Int()
	if err != nil {
		slog.Warn("usage alert leader lock unavailable, evaluating anyway", "error", err)
		return true
	}
	return result == 1
}

// EvaluateOnce 执行一轮评估。供后台循环与「立即检查」接口共用。
func (s *UsageAlertService) EvaluateOnce(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	if !s.acquireLeadership(ctx) {
		return nil
	}
	rules, err := s.repo.ListUsageAlertRules(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, rule := range rules {
		if rule == nil || !rule.Enabled {
			continue
		}
		if err := s.evaluateRule(ctx, rule, now); err != nil {
			slog.Warn("usage alert rule evaluation failed", "rule_id", rule.ID, "rule_name", rule.Name, "error", err)
		}
	}
	return nil
}

func (s *UsageAlertService) evaluateRule(ctx context.Context, rule *UsageAlertRule, now time.Time) error {
	windowStart := now.Add(-time.Duration(rule.WindowMinutes) * time.Minute)
	aggregates, err := s.repo.AggregateUsageWindow(ctx, rule.ScopeType, rule.ScopeID, windowStart, now)
	if err != nil {
		return err
	}
	if len(aggregates) == 0 {
		return nil
	}
	baselines := s.loadBaselines(ctx, rule)

	for _, aggregate := range aggregates {
		candidate := buildUsageAlertCandidate(rule, aggregate, baselines, windowStart, now)
		if candidate == nil {
			continue
		}
		if s.inCooldown(*rule, aggregate.ScopeID, now) {
			continue
		}
		if err := s.fire(ctx, rule, candidate); err != nil {
			return err
		}
	}
	return nil
}

func (s *UsageAlertService) loadBaselines(ctx context.Context, rule *UsageAlertRule) map[int64]float64 {
	if !rule.BaselineEnabled {
		return nil
	}
	baselines, err := s.repo.AverageUsageBaseline(ctx, rule.ScopeType, rule.ScopeID, rule.BaselineDays, rule.WindowMinutes)
	if err != nil {
		// 基线不可用不应阻塞绝对阈值判定，降级为只用绝对阈值。
		slog.Warn("usage alert baseline unavailable, falling back to absolute threshold",
			"rule_id", rule.ID, "error", err)
		return nil
	}
	return baselines
}

// buildUsageAlertCandidate 判定单个对象是否触发；未触发返回 nil。
func buildUsageAlertCandidate(rule *UsageAlertRule, aggregate UsageAlertWindowAggregate, baselines map[int64]float64, windowStart, windowEnd time.Time) *usageAlertCandidate {
	baselineKey := int64(0)
	if aggregate.ScopeID != nil {
		baselineKey = *aggregate.ScopeID
	}
	baseline, hasBaseline := baselines[baselineKey]

	thresholdHit := rule.ThresholdAmount > 0 && aggregate.Amount >= rule.ThresholdAmount

	baselineThreshold := 0.0
	baselineHit := false
	if hasBaseline && rule.BaselineEnabled && rule.BaselineMultiplier >= 1 {
		baselineThreshold = baseline * rule.BaselineMultiplier
		if baselineThreshold < rule.BaselineFloorAmount {
			baselineThreshold = rule.BaselineFloorAmount
		}
		baselineHit = baselineThreshold > 0 && aggregate.Amount >= baselineThreshold
	}

	if !thresholdHit && !baselineHit {
		return nil
	}

	reason := UsageAlertReasonAbsolute
	switch {
	case thresholdHit && baselineHit:
		reason = UsageAlertReasonBoth
	case baselineHit:
		reason = UsageAlertReasonBaseline
	}

	candidate := &usageAlertCandidate{
		Rule:       rule,
		ScopeID:    aggregate.ScopeID,
		Label:      aggregate.Label,
		Amount:     aggregate.Amount,
		Requests:   aggregate.Requests,
		Threshold:  rule.ThresholdAmount,
		Reason:     reason,
		WindowFrom: windowStart,
		WindowTo:   windowEnd,
	}
	if hasBaseline {
		value := baseline
		candidate.Baseline = &value
		multiplier := rule.BaselineMultiplier
		candidate.Multiplier = &multiplier
	}
	return candidate
}

func usageAlertCooldownKey(ruleID int64, scopeType string, scopeID *int64) string {
	scope := "all"
	if scopeID != nil {
		scope = strconv.FormatInt(*scopeID, 10)
	}
	return fmt.Sprintf("%d:%s:%s", ruleID, scopeType, scope)
}

// inCooldown 依据内存态的冷却表判断。进程重启后冷却态会丢失，最坏情况是多发一封提醒，
// 不会漏报，因此不额外持久化。
func (s *UsageAlertService) inCooldown(rule UsageAlertRule, scopeID *int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.cooldownUntil[usageAlertCooldownKey(rule.ID, rule.ScopeType, scopeID)]
	return ok && now.Before(until)
}

func (s *UsageAlertService) markCooldown(rule UsageAlertRule, scopeID *int64, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cooldownUntil[usageAlertCooldownKey(rule.ID, rule.ScopeType, scopeID)] = now.Add(time.Duration(rule.CooldownMinutes) * time.Minute)
}

// fire 落库、发信、可选止损。
func (s *UsageAlertService) fire(ctx context.Context, rule *UsageAlertRule, candidate *usageAlertCandidate) error {
	details, err := s.repo.BuildUsageAlertDetails(ctx, rule.ScopeType, candidate.ScopeID, candidate.WindowFrom, candidate.WindowTo, usageAlertDetailsTopN)
	if err != nil {
		// 明细取不到不应阻止告警：金额与阈值已足够触发人工核查。
		slog.Warn("usage alert details unavailable", "rule_id", rule.ID, "error", err)
		details = UsageAlertDetails{}
	}

	event := &UsageAlertEvent{
		RuleID:             &rule.ID,
		RuleName:           rule.Name,
		ScopeType:          rule.ScopeType,
		ScopeID:            candidate.ScopeID,
		ScopeLabel:         candidate.Label,
		WindowMinutes:      rule.WindowMinutes,
		WindowStart:        candidate.WindowFrom,
		WindowEnd:          candidate.WindowTo,
		Amount:             candidate.Amount,
		ThresholdAmount:    candidate.Threshold,
		BaselineAmount:     candidate.Baseline,
		BaselineMultiplier: candidate.Multiplier,
		TriggerReason:      candidate.Reason,
		RequestCount:       candidate.Requests,
		Details:            details,
		ActionTaken:        UsageAlertActionNone,
		FiredAt:            time.Now().UTC(),
	}

	if rule.AutoDisableKey && rule.ScopeType == UsageAlertScopeAPIKey && candidate.ScopeID != nil {
		if err := s.repo.DisableAPIKeyForUsageAlert(ctx, *candidate.ScopeID); err != nil {
			slog.Warn("usage alert auto disable key failed", "key_id", *candidate.ScopeID, "error", err)
		} else {
			event.ActionTaken = UsageAlertActionKeyDisabled
		}
	}

	if rule.NotifyEmail {
		recipients := s.resolveRecipients(ctx, rule)
		if len(recipients) == 0 {
			event.EmailError = "no recipients configured"
		} else if err := s.sendEventEmails(ctx, event, recipients); err != nil {
			event.EmailError = err.Error()
		} else {
			event.EmailSent = true
		}
	}

	if _, err := s.repo.InsertUsageAlertEvent(ctx, event); err != nil {
		return err
	}
	_ = s.repo.TouchUsageAlertRuleTriggered(ctx, rule.ID, event.FiredAt)
	s.markCooldown(*rule, candidate.ScopeID, time.Now().UTC())

	slog.Info("usage alert fired",
		"rule_id", rule.ID, "rule_name", rule.Name, "scope", rule.ScopeType,
		"scope_label", candidate.Label, "amount", candidate.Amount,
		"threshold", candidate.Threshold, "reason", candidate.Reason,
		"email_sent", event.EmailSent, "action", event.ActionTaken)
	return nil
}

func (s *UsageAlertService) resolveRecipients(ctx context.Context, rule *UsageAlertRule) []string {
	if rule != nil && len(rule.Recipients) > 0 {
		return sanitizeUsageAlertRecipients(rule.Recipients)
	}
	if s.settingRepo == nil {
		return nil
	}
	raw, err := s.settingRepo.GetValue(ctx, UsageAlertDefaultRecipientsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	entries := ParseNotifyEmails(raw)
	if len(entries) == 0 {
		return nil
	}
	emails := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Disabled {
			continue
		}
		emails = append(emails, entry.Email)
	}
	return sanitizeUsageAlertRecipients(emails)
}

func sanitizeUsageAlertRecipients(list []string) []string {
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		email := strings.TrimSpace(raw)
		if email == "" || !usageAlertEmailPattern.MatchString(email) {
			continue
		}
		lower := strings.ToLower(email)
		if _, duplicate := seen[lower]; duplicate {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, email)
	}
	return out
}

func (s *UsageAlertService) sendEventEmails(ctx context.Context, event *UsageAlertEvent, recipients []string) error {
	if s.emailService == nil {
		return fmt.Errorf("email service unavailable")
	}
	siteName := "SmartToken Foundry"
	if s.settingRepo != nil {
		if name, err := s.settingRepo.GetValue(ctx, SettingKeySiteName); err == nil && strings.TrimSpace(name) != "" {
			siteName = strings.TrimSpace(name)
		}
	}

	subject := buildUsageAlertEmailSubject(event)
	body := buildUsageAlertEmailHTML(event, siteName)

	var lastErr error
	sent := 0
	for _, recipient := range recipients {
		sendCtx, cancel := context.WithTimeout(ctx, usageAlertEmailTimeout)
		err := s.emailService.SendEmail(sendCtx, recipient, subject, body)
		cancel()
		if err != nil {
			lastErr = err
			slog.Warn("usage alert email failed", "recipient", recipient, "error", err)
			continue
		}
		sent++
	}
	if sent == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}

// SendTestEmail 向指定收件人发一封样例告警，用于验证 SMTP 与排版。
func (s *UsageAlertService) SendTestEmail(ctx context.Context, recipients []string) error {
	list := sanitizeUsageAlertRecipients(recipients)
	if len(list) == 0 {
		return ErrUsageAlertInvalidRule
	}
	now := time.Now().UTC()
	sample := &UsageAlertEvent{
		RuleName:        "测试告警（示例数据）",
		ScopeType:       UsageAlertScopeUser,
		ScopeLabel:      "user#0 (示例用户)",
		WindowMinutes:   UsageAlertWindow3h,
		WindowStart:     now.Add(-3 * time.Hour),
		WindowEnd:       now,
		Amount:          128.42,
		ThresholdAmount: 50,
		TriggerReason:   UsageAlertReasonBoth,
		RequestCount:    4831,
		ActionTaken:     UsageAlertActionNone,
		FiredAt:         now,
	}
	baseline := 12.8
	multiplier := 5.0
	sample.BaselineAmount = &baseline
	sample.BaselineMultiplier = &multiplier
	sample.Details = UsageAlertDetails{
		Users:     []UsageAlertBreakdown{{Label: "示例用户 example@test.local", Amount: 128.42, Requests: 4831}},
		APIKeys:   []UsageAlertBreakdown{{Label: "key#0 默认密钥", Amount: 128.42, Requests: 4831}},
		Models:    []UsageAlertBreakdown{{Label: "glm-5.3 -> glm-5.3", Amount: 96.10, Requests: 3204}},
		Upstreams: []UsageAlertBreakdown{{Label: "示例上游 (openai)", Amount: 128.42, Requests: 4831}},
		IPs:       []UsageAlertBreakdown{{Label: "203.0.113.7", Amount: 112.30, Requests: 4510}},
	}
	return s.sendEventEmails(ctx, sample, list)
}

// Preview 按当前数据试算所有启用规则，不发送邮件、不落库。
// 用于上线前确认阈值是否合理、当前是否已有对象处于超标状态。
func (s *UsageAlertService) Preview(ctx context.Context) ([]UsageAlertPreviewItem, error) {
	rules, err := s.repo.ListUsageAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]UsageAlertPreviewItem, 0, len(rules)*4)
	for _, rule := range rules {
		if rule == nil || !rule.Enabled {
			continue
		}
		windowStart := now.Add(-time.Duration(rule.WindowMinutes) * time.Minute)
		aggregates, err := s.repo.AggregateUsageWindow(ctx, rule.ScopeType, rule.ScopeID, windowStart, now)
		if err != nil {
			return nil, err
		}
		baselines := s.loadBaselines(ctx, rule)
		for _, aggregate := range aggregates {
			if aggregate.Amount <= 0 {
				continue
			}
			candidate := buildUsageAlertCandidate(rule, aggregate, baselines, windowStart, now)
			item := UsageAlertPreviewItem{
				RuleID:          rule.ID,
				RuleName:        rule.Name,
				ScopeType:       rule.ScopeType,
				ScopeID:         aggregate.ScopeID,
				ScopeLabel:      aggregate.Label,
				WindowMinutes:   rule.WindowMinutes,
				Amount:          aggregate.Amount,
				Requests:        aggregate.Requests,
				ThresholdAmount: rule.ThresholdAmount,
				InCooldown:      s.inCooldown(*rule, aggregate.ScopeID, now),
			}
			if candidate != nil {
				item.WouldTrigger = true
				item.Reason = candidate.Reason
			}
			if baselines != nil {
				key := int64(0)
				if aggregate.ScopeID != nil {
					key = *aggregate.ScopeID
				}
				if value, ok := baselines[key]; ok {
					base := value
					item.BaselineAmount = &base
					if base > 0 {
						multiple := aggregate.Amount / base
						item.BaselineMultiple = &multiple
					}
				}
			}
			out = append(out, item)
		}
	}
	return out, nil
}

func buildUsageAlertEmailSubject(event *UsageAlertEvent) string {
	window := formatUsageAlertWindow(event.WindowMinutes)
	return fmt.Sprintf("[用量告警] %s 消费 %s 触发 | %s · %s",
		window, formatUsageAlertMoney(event.Amount), event.ScopeLabel, event.RuleName)
}

func formatUsageAlertMoney(value float64) string {
	if value >= 100 {
		return fmt.Sprintf("¥%.2f", value)
	}
	return fmt.Sprintf("¥%.4f", value)
}

func formatUsageAlertWindow(minutes int) string {
	switch minutes {
	case UsageAlertWindow3h:
		return "近3小时"
	case UsageAlertWindow8h:
		return "近8小时"
	case UsageAlertWindow24h:
		return "近24小时"
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("近%d小时", minutes/60)
	}
	return fmt.Sprintf("近%d分钟", minutes)
}

func formatUsageAlertTime(value time.Time) string {
	return value.In(usageAlertDisplayZone).Format("2006-01-02 15:04:05")
}

func usageAlertReasonLabel(reason string) string {
	switch reason {
	case UsageAlertReasonAbsolute:
		return "超过绝对阈值"
	case UsageAlertReasonBaseline:
		return "超出历史基线"
	case UsageAlertReasonBoth:
		return "同时超过绝对阈值与历史基线"
	}
	return reason
}

func buildUsageAlertEmailHTML(event *UsageAlertEvent, siteName string) string {
	var builder strings.Builder
	escape := htmlescape.EscapeString

	builder.WriteString(`<div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#1f2937;line-height:1.6;max-width:760px">`)
	builder.WriteString(`<h2 style="margin:0 0 4px;font-size:18px;color:#b91c1c">用量告警</h2>`)
	builder.WriteString(fmt.Sprintf(`<p style="margin:0 0 16px;color:#6b7280;font-size:13px">%s · 规则「%s」</p>`, escape(siteName), escape(event.RuleName)))

	builder.WriteString(`<table style="border-collapse:collapse;width:100%;font-size:13px;margin-bottom:16px">`)
	row := func(label, value string) {
		builder.WriteString(fmt.Sprintf(`<tr><td style="padding:6px 10px;background:#f9fafb;border:1px solid #e5e7eb;width:130px;color:#6b7280">%s</td><td style="padding:6px 10px;border:1px solid #e5e7eb">%s</td></tr>`, escape(label), value))
	}
	row("触发对象", escape(event.ScopeLabel))
	row("统计窗口", fmt.Sprintf("%s（%s 至 %s）", formatUsageAlertWindow(event.WindowMinutes), formatUsageAlertTime(event.WindowStart), formatUsageAlertTime(event.WindowEnd)))
	if event.Details.FirstUsedAt != nil && event.Details.LastUsedAt != nil {
		row("实际调用跨度", fmt.Sprintf("%s 至 %s", formatUsageAlertTime(*event.Details.FirstUsedAt), formatUsageAlertTime(*event.Details.LastUsedAt)))
	}
	row("窗口消费", fmt.Sprintf(`<strong style="color:#b91c1c;font-size:15px">%s</strong>`, formatUsageAlertMoney(event.Amount)))
	row("绝对阈值", formatUsageAlertMoney(event.ThresholdAmount))
	if event.BaselineAmount != nil && event.BaselineMultiplier != nil {
		row("历史基线", fmt.Sprintf("%s × %.1f 倍 = %s",
			formatUsageAlertMoney(*event.BaselineAmount), *event.BaselineMultiplier,
			formatUsageAlertMoney(*event.BaselineAmount**event.BaselineMultiplier)))
	}
	row("请求次数", fmt.Sprintf("%d 次", event.RequestCount))
	if event.RequestCount > 0 {
		row("平均单次", formatUsageAlertMoney(event.Amount/float64(event.RequestCount)))
	}
	row("触发原因", escape(usageAlertReasonLabel(event.TriggerReason)))
	if event.ActionTaken == UsageAlertActionKeyDisabled {
		row("自动处置", `<strong style="color:#b91c1c">该 API Key 已被自动禁用</strong>`)
	}
	builder.WriteString(`</table>`)

	sections := []struct {
		title string
		list  []UsageAlertBreakdown
	}{
		{"使用账号", event.Details.Users},
		{"API Key", event.Details.APIKeys},
		{"使用模型", event.Details.Models},
		{"上游来源", event.Details.Upstreams},
		{"来源 IP", event.Details.IPs},
	}
	for _, section := range sections {
		if len(section.list) == 0 {
			continue
		}
		builder.WriteString(fmt.Sprintf(`<h3 style="margin:18px 0 8px;font-size:14px;color:#111827">%s</h3>`, escape(section.title)))
		builder.WriteString(`<table style="border-collapse:collapse;width:100%;font-size:13px">`)
		builder.WriteString(`<tr><th style="text-align:left;padding:6px 10px;border:1px solid #e5e7eb;background:#f3f4f6;font-weight:500">名称</th><th style="text-align:right;padding:6px 10px;border:1px solid #e5e7eb;background:#f3f4f6;font-weight:500;width:120px">金额</th><th style="text-align:right;padding:6px 10px;border:1px solid #e5e7eb;background:#f3f4f6;font-weight:500;width:90px">请求数</th></tr>`)
		for _, entry := range section.list {
			builder.WriteString(fmt.Sprintf(`<tr><td style="padding:6px 10px;border:1px solid #e5e7eb;word-break:break-all">%s</td><td style="padding:6px 10px;border:1px solid #e5e7eb;text-align:right">%s</td><td style="padding:6px 10px;border:1px solid #e5e7eb;text-align:right">%d</td></tr>`,
				escape(entry.Label), formatUsageAlertMoney(entry.Amount), entry.Requests))
		}
		builder.WriteString(`</table>`)
	}

	builder.WriteString(`<h3 style="margin:20px 0 8px;font-size:14px;color:#111827">建议处理</h3>`)
	builder.WriteString(`<ol style="margin:0;padding-left:20px;font-size:13px;color:#374151">`)
	builder.WriteString(`<li>核对「来源 IP」是否为已知的服务器或办公出口；出现陌生 IP 即为疑似泄露。</li>`)
	builder.WriteString(`<li>确认是否为业务侧压测、批处理或新上线任务，排除正常突增。</li>`)
	builder.WriteString(`<li>若判定为盗刷：立即在密钥管理页禁用该 Key，并在用户页临时冻结账号。</li>`)
	builder.WriteString(`<li>复盘该 Key 的分发范围（客户端内置、代码仓库、共享文档），换发新 Key 并收窄来源 IP。</li>`)
	builder.WriteString(`</ol>`)
	builder.WriteString(`<p style="margin:18px 0 0;color:#9ca3af;font-size:12px">本邮件由用量告警规则自动发送，冷却期内同一对象不会重复提醒。</p>`)
	builder.WriteString(`</div>`)
	return builder.String()
}
