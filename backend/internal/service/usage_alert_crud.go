package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// ListRules 返回全部规则。
func (s *UsageAlertService) ListRules(ctx context.Context) ([]*UsageAlertRule, error) {
	if s == nil || s.repo == nil {
		return nil, ErrUsageAlertInvalidRule
	}
	return s.repo.ListUsageAlertRules(ctx)
}

// GetRule 返回单条规则。
func (s *UsageAlertService) GetRule(ctx context.Context, id int64) (*UsageAlertRule, error) {
	if s == nil || s.repo == nil {
		return nil, ErrUsageAlertInvalidRule
	}
	return s.repo.GetUsageAlertRule(ctx, id)
}

// CreateRule 校验并创建规则。
func (s *UsageAlertService) CreateRule(ctx context.Context, rule *UsageAlertRule) (*UsageAlertRule, error) {
	if s == nil || s.repo == nil || rule == nil {
		return nil, ErrUsageAlertInvalidRule
	}
	if err := normalizeUsageAlertRule(rule); err != nil {
		return nil, err
	}
	return s.repo.CreateUsageAlertRule(ctx, rule)
}

// UpdateRule 校验并更新规则。
func (s *UsageAlertService) UpdateRule(ctx context.Context, rule *UsageAlertRule) (*UsageAlertRule, error) {
	if s == nil || s.repo == nil || rule == nil {
		return nil, ErrUsageAlertInvalidRule
	}
	if rule.ID <= 0 {
		return nil, ErrUsageAlertInvalidRule
	}
	if err := normalizeUsageAlertRule(rule); err != nil {
		return nil, err
	}
	return s.repo.UpdateUsageAlertRule(ctx, rule)
}

// DeleteRule 删除规则。历史事件保留（rule_id 置空），仍可在事件列表查看。
func (s *UsageAlertService) DeleteRule(ctx context.Context, id int64) error {
	if s == nil || s.repo == nil {
		return ErrUsageAlertInvalidRule
	}
	return s.repo.DeleteUsageAlertRule(ctx, id)
}

// ListEvents 分页读取触发历史。
func (s *UsageAlertService) ListEvents(ctx context.Context, limit, offset int) ([]*UsageAlertEvent, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, ErrUsageAlertInvalidRule
	}
	return s.repo.ListUsageAlertEvents(ctx, limit, offset)
}

// GetDefaultRecipients 读取全局默认收件人（规则未填收件人时回退）。
func (s *UsageAlertService) GetDefaultRecipients(ctx context.Context) ([]string, error) {
	if s == nil || s.settingRepo == nil {
		return []string{}, nil
	}
	raw, err := s.settingRepo.GetValue(ctx, UsageAlertDefaultRecipientsKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	entries := ParseNotifyEmails(raw)
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Disabled {
			continue
		}
		out = append(out, entry.Email)
	}
	return out, nil
}

// SetDefaultRecipients 保存全局默认收件人。
func (s *UsageAlertService) SetDefaultRecipients(ctx context.Context, list []string) error {
	if s == nil || s.settingRepo == nil {
		return ErrUsageAlertInvalidRule
	}
	cleaned := sanitizeUsageAlertRecipients(list)
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return ErrUsageAlertInvalidRule
	}
	return s.settingRepo.Set(ctx, UsageAlertDefaultRecipientsKey, string(encoded))
}

func normalizeUsageAlertRule(rule *UsageAlertRule) error {
	rule.Name = strings.TrimSpace(rule.Name)
	if rule.Name == "" || len([]rune(rule.Name)) > 128 {
		return ErrUsageAlertInvalidRule
	}
	rule.Description = strings.TrimSpace(rule.Description)

	switch rule.ScopeType {
	case UsageAlertScopeGlobal:
		// 全站维度不接受单一对象。
		rule.ScopeID = nil
	case UsageAlertScopeUser, UsageAlertScopeAPIKey:
		if rule.ScopeID != nil && *rule.ScopeID <= 0 {
			return ErrUsageAlertInvalidRule
		}
	default:
		return ErrUsageAlertInvalidRule
	}

	if rule.WindowMinutes < usageAlertMinWindowMinutes || rule.WindowMinutes > usageAlertMaxWindowMinutes {
		return ErrUsageAlertInvalidRule
	}
	if rule.ThresholdAmount < 0 {
		return ErrUsageAlertInvalidRule
	}
	if rule.BaselineMultiplier < 1 {
		rule.BaselineMultiplier = 1
	}
	if rule.BaselineFloorAmount < 0 {
		return ErrUsageAlertInvalidRule
	}
	if rule.BaselineDays < 1 || rule.BaselineDays > 60 {
		return ErrUsageAlertInvalidRule
	}
	if rule.CooldownMinutes < 1 || rule.CooldownMinutes > usageAlertMaxCooldownMinute {
		return ErrUsageAlertInvalidRule
	}
	// 两个条件都不成立时规则永远不会触发，属于无效配置。
	if rule.ThresholdAmount <= 0 && !rule.BaselineEnabled {
		return ErrUsageAlertInvalidRule
	}
	rule.Recipients = sanitizeUsageAlertRecipients(rule.Recipients)
	return nil
}

// UsageAlertPresetSpec 是推荐规则的一行配置。
type UsageAlertPresetSpec struct {
	Name            string  `json:"name"`
	ScopeType       string  `json:"scope_type"`
	WindowMinutes   int     `json:"window_minutes"`
	ThresholdAmount float64 `json:"threshold_amount"`
}

// RecommendedUsageAlertPresets 返回 3 窗口 × 3 维度的起始阈值。
//
// 阈值依据：平台近 14 天总消费约 162 元、主要用户日耗约 11.5 元、单次均价约 0.024 元。
// 3h 阈值取正常水位 4~6 倍，能在损失有限时发现；24h 取日耗 3~6 倍作为兜底。
// 基线判定同时开启（5 倍、floor 5 元），实际触发通常由基线这一路更早命中。
// 业务量增长后应重新校准，接口返回的只是起点。
func RecommendedUsageAlertPresets() []UsageAlertPresetSpec {
	return []UsageAlertPresetSpec{
		{Name: "单Key-3小时", ScopeType: UsageAlertScopeAPIKey, WindowMinutes: UsageAlertWindow3h, ThresholdAmount: 8},
		{Name: "单Key-8小时", ScopeType: UsageAlertScopeAPIKey, WindowMinutes: UsageAlertWindow8h, ThresholdAmount: 20},
		{Name: "单Key-24小时", ScopeType: UsageAlertScopeAPIKey, WindowMinutes: UsageAlertWindow24h, ThresholdAmount: 40},
		{Name: "单用户-3小时", ScopeType: UsageAlertScopeUser, WindowMinutes: UsageAlertWindow3h, ThresholdAmount: 15},
		{Name: "单用户-8小时", ScopeType: UsageAlertScopeUser, WindowMinutes: UsageAlertWindow8h, ThresholdAmount: 35},
		{Name: "单用户-24小时", ScopeType: UsageAlertScopeUser, WindowMinutes: UsageAlertWindow24h, ThresholdAmount: 70},
		{Name: "全站-3小时", ScopeType: UsageAlertScopeGlobal, WindowMinutes: UsageAlertWindow3h, ThresholdAmount: 50},
		{Name: "全站-8小时", ScopeType: UsageAlertScopeGlobal, WindowMinutes: UsageAlertWindow8h, ThresholdAmount: 100},
		{Name: "全站-24小时", ScopeType: UsageAlertScopeGlobal, WindowMinutes: UsageAlertWindow24h, ThresholdAmount: 200},
	}
}

// ApplyRecommendedPresets 批量创建推荐规则，已存在同名规则则跳过。
// 幂等：可重复点击，只补缺失的。
func (s *UsageAlertService) ApplyRecommendedPresets(ctx context.Context) ([]*UsageAlertRule, error) {
	if s == nil || s.repo == nil {
		return nil, ErrUsageAlertInvalidRule
	}
	existing, err := s.repo.ListUsageAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	taken := make(map[string]struct{}, len(existing))
	for _, rule := range existing {
		taken[strings.ToLower(rule.Name)] = struct{}{}
	}

	created := make([]*UsageAlertRule, 0, 9)
	for _, spec := range RecommendedUsageAlertPresets() {
		if _, exists := taken[strings.ToLower(spec.Name)]; exists {
			continue
		}
		rule := &UsageAlertRule{
			Name:                spec.Name,
			Description:         "推荐模板：3/8/24 小时分层早期预警，防盗刷",
			Enabled:             true,
			ScopeType:           spec.ScopeType,
			WindowMinutes:       spec.WindowMinutes,
			ThresholdAmount:     spec.ThresholdAmount,
			BaselineEnabled:     true,
			BaselineMultiplier:  5,
			BaselineFloorAmount: 5,
			BaselineDays:        7,
			CooldownMinutes:     60,
			Recipients:          []string{},
			NotifyEmail:         true,
			AutoDisableKey:      false,
		}
		if err := normalizeUsageAlertRule(rule); err != nil {
			continue
		}
		saved, err := s.repo.CreateUsageAlertRule(ctx, rule)
		if err != nil {
			continue
		}
		created = append(created, saved)
	}
	sort.Slice(created, func(i, j int) bool {
		if created[i].WindowMinutes != created[j].WindowMinutes {
			return created[i].WindowMinutes < created[j].WindowMinutes
		}
		return created[i].ScopeType < created[j].ScopeType
	})
	return created, nil
}
