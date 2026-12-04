package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testRule() *UsageAlertRule {
	return &UsageAlertRule{
		ID:                  1,
		Name:                "单Key-3小时",
		Enabled:             true,
		ScopeType:           UsageAlertScopeAPIKey,
		WindowMinutes:       UsageAlertWindow3h,
		ThresholdAmount:     50,
		BaselineEnabled:     true,
		BaselineMultiplier:  5,
		BaselineFloorAmount: 5,
		BaselineDays:        7,
		CooldownMinutes:     60,
	}
}

func testAggregate(scopeID int64, amount float64) UsageAlertWindowAggregate {
	id := scopeID
	return UsageAlertWindowAggregate{
		ScopeID:  &id,
		Label:    "key#1 demo",
		Amount:   amount,
		Requests: 100,
	}
}

func TestBuildCandidateAbsoluteOnly(t *testing.T) {
	rule := testRule()
	now := time.Now().UTC()
	// 基线 20 元 × 5 = 100；金额 60 只过绝对阈值 50，基线未到。
	candidate := buildUsageAlertCandidate(rule, testAggregate(1, 60), map[int64]float64{1: 20}, now.Add(-3*time.Hour), now)
	require.NotNil(t, candidate)
	require.Equal(t, UsageAlertReasonAbsolute, candidate.Reason)
	require.InDelta(t, 60, candidate.Amount, 0.0001)
}

func TestBuildCandidateBaselineOnly(t *testing.T) {
	rule := testRule()
	now := time.Now().UTC()
	// 绝对阈值抬到 500 使其不命中；基线 20 × 5 = 100，金额 150 只过基线。
	rule.ThresholdAmount = 500
	candidate := buildUsageAlertCandidate(rule, testAggregate(1, 150), map[int64]float64{1: 20}, now.Add(-3*time.Hour), now)
	require.NotNil(t, candidate)
	require.Equal(t, UsageAlertReasonBaseline, candidate.Reason)
	require.NotNil(t, candidate.Baseline)
	require.InDelta(t, 20, *candidate.Baseline, 0.0001)
}

func TestBuildCandidateBoth(t *testing.T) {
	rule := testRule()
	now := time.Now().UTC()
	candidate := buildUsageAlertCandidate(rule, testAggregate(1, 120), map[int64]float64{1: 20}, now.Add(-3*time.Hour), now)
	require.NotNil(t, candidate)
	require.Equal(t, UsageAlertReasonBoth, candidate.Reason)
}

func TestBuildCandidateNoTrigger(t *testing.T) {
	rule := testRule()
	now := time.Now().UTC()
	// 金额 4，绝对阈值 50 未到，基线 0.1 × 5 = 0.5 但被 floor 5 抬到 5，仍未到。
	candidate := buildUsageAlertCandidate(rule, testAggregate(1, 4), map[int64]float64{1: 0.1}, now.Add(-3*time.Hour), now)
	require.Nil(t, candidate)
}

func TestBuildCandidateBaselineFloorProtectsNewAccounts(t *testing.T) {
	rule := testRule()
	rule.ThresholdAmount = 1000
	now := time.Now().UTC()
	// 该对象历史基线为 0（首次出现）：floor 把判定线抬到 5 元，避免 0×5=0 导致一来就报。
	require.Nil(t, buildUsageAlertCandidate(rule, testAggregate(1, 4.9), map[int64]float64{1: 0}, now.Add(-3*time.Hour), now))
	candidate := buildUsageAlertCandidate(rule, testAggregate(1, 5.1), map[int64]float64{1: 0}, now.Add(-3*time.Hour), now)
	require.NotNil(t, candidate)
	require.Equal(t, UsageAlertReasonBaseline, candidate.Reason)
}

// 完全没有基线记录时（历史查不到该对象），基线不参与判定，
// 只按绝对阈值兜底 —— 否则任何新对象都会因基线缺失而被误报。
func TestBuildCandidateWithoutBaselineUsesAbsoluteOnly(t *testing.T) {
	rule := testRule()
	rule.ThresholdAmount = 1000
	now := time.Now().UTC()
	require.Nil(t, buildUsageAlertCandidate(rule, testAggregate(1, 900), map[int64]float64{}, now.Add(-3*time.Hour), now))
	rule.ThresholdAmount = 500
	hit := buildUsageAlertCandidate(rule, testAggregate(1, 900), map[int64]float64{}, now.Add(-3*time.Hour), now)
	require.NotNil(t, hit)
	require.Equal(t, UsageAlertReasonAbsolute, hit.Reason)
}

func TestBuildCandidateBaselineDisabled(t *testing.T) {
	rule := testRule()
	rule.BaselineEnabled = false
	rule.ThresholdAmount = 1000
	now := time.Now().UTC()
	require.Nil(t, buildUsageAlertCandidate(rule, testAggregate(1, 900), map[int64]float64{1: 1}, now.Add(-3*time.Hour), now))
}

func TestNormalizeRuleRejectsInvalidConfig(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*UsageAlertRule)
	}{
		{"空名称", func(r *UsageAlertRule) { r.Name = "  " }},
		{"非法维度", func(r *UsageAlertRule) { r.ScopeType = "tenant" }},
		{"窗口过小", func(r *UsageAlertRule) { r.WindowMinutes = 1 }},
		{"窗口过大", func(r *UsageAlertRule) { r.WindowMinutes = 50000 }},
		{"负数阈值", func(r *UsageAlertRule) { r.ThresholdAmount = -1 }},
		{"冷却过长", func(r *UsageAlertRule) { r.CooldownMinutes = 99999 }},
		{"两个条件都关闭", func(r *UsageAlertRule) {
			r.ThresholdAmount = 0
			r.BaselineEnabled = false
		}},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			rule := testRule()
			item.mutate(rule)
			require.Error(t, normalizeUsageAlertRule(rule))
		})
	}
}

func TestNormalizeRuleClearsScopeIDForGlobal(t *testing.T) {
	rule := testRule()
	rule.ScopeType = UsageAlertScopeGlobal
	value := int64(9)
	rule.ScopeID = &value
	require.NoError(t, normalizeUsageAlertRule(rule))
	require.Nil(t, rule.ScopeID)
}

func TestNormalizeRuleKeepsValidConfig(t *testing.T) {
	rule := testRule()
	rule.Recipients = []string{" Ops@Example.com ", "ops@example.com", "bad-email", ""}
	require.NoError(t, normalizeUsageAlertRule(rule))
	require.Equal(t, []string{"Ops@Example.com"}, rule.Recipients)
}

func TestCooldownKeyDistinguishesScopes(t *testing.T) {
	first := int64(1)
	second := int64(2)
	require.NotEqual(t,
		usageAlertCooldownKey(1, UsageAlertScopeAPIKey, &first),
		usageAlertCooldownKey(1, UsageAlertScopeAPIKey, &second))
	require.NotEqual(t,
		usageAlertCooldownKey(1, UsageAlertScopeAPIKey, &first),
		usageAlertCooldownKey(2, UsageAlertScopeAPIKey, &first))
	require.NotEqual(t,
		usageAlertCooldownKey(1, UsageAlertScopeAPIKey, nil),
		usageAlertCooldownKey(1, UsageAlertScopeAPIKey, &first))
}

func TestFormatWindow(t *testing.T) {
	require.Equal(t, "近3小时", formatUsageAlertWindow(180))
	require.Equal(t, "近8小时", formatUsageAlertWindow(480))
	require.Equal(t, "近24小时", formatUsageAlertWindow(1440))
	require.Equal(t, "近40分钟", formatUsageAlertWindow(40))
	require.Equal(t, "近48小时", formatUsageAlertWindow(2880))
}

func TestRecommendedPresetsCoverThreeWindows(t *testing.T) {
	presets := RecommendedUsageAlertPresets()
	require.Len(t, presets, 9)

	byWindow := map[int]int{}
	for _, preset := range presets {
		byWindow[preset.WindowMinutes]++
		// 3h 阈值必须比 24h 低，才能形成「短窗口先报警」的分层。
		require.Greater(t, preset.ThresholdAmount, 0.0)
	}
	require.Equal(t, 3, byWindow[UsageAlertWindow3h])
	require.Equal(t, 3, byWindow[UsageAlertWindow8h])
	require.Equal(t, 3, byWindow[UsageAlertWindow24h])

	// 每个维度内，窗口越长阈值越高。
	thresholds := map[string]map[int]float64{}
	for _, preset := range presets {
		if thresholds[preset.ScopeType] == nil {
			thresholds[preset.ScopeType] = map[int]float64{}
		}
		thresholds[preset.ScopeType][preset.WindowMinutes] = preset.ThresholdAmount
	}
	for scope, byMinutes := range thresholds {
		require.Less(t, byMinutes[UsageAlertWindow3h], byMinutes[UsageAlertWindow8h], scope)
		require.Less(t, byMinutes[UsageAlertWindow8h], byMinutes[UsageAlertWindow24h], scope)
	}
}
