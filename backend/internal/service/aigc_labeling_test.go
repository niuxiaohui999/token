package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// 复用同包 realname_verification_test.go 里的设置仓储替身（realnameSettingRepoStub），
// 避免再造一个功能相同的替身。

func newAIGCLabelingTestService(t *testing.T, values map[string]string) (*AIGCLabelingService, *realnameSettingRepoStub) {
	t.Helper()
	stub := newRealnameSettingRepoStub(values)
	return NewAIGCLabelingService(stub), stub
}

// 默认值必须**全空**：猜一个编码填进去比留空更危险（留空是可被检查的「未配置」状态）。
func TestAIGCLabelingDefaultsWhenSettingMissing(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)

	cfg := svc.GetConfig(context.Background())
	require.Equal(t, "", cfg.ProviderCode)
	require.Equal(t, "", cfg.ProviderName)

	view := svc.GetConfigView(context.Background())
	require.False(t, view.Configured)
	require.Equal(t, aigcLabelingFieldMaxLen, view.FieldMaxLen)
}

func TestAIGCLabelingDefaultsWhenSettingCorrupted(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, map[string]string{
		SettingKeyAIGCLabelingConfig: `{"provider_code":`,
	})

	cfg := svc.GetConfig(context.Background())
	require.Equal(t, "", cfg.ProviderCode)
	require.Equal(t, "", cfg.ProviderName)
	require.False(t, svc.GetConfigView(context.Background()).Configured)
}

// 读写闭环：写入 → 读回 → 落库值是可解析的 JSON。
func TestAIGCLabelingUpdateAndReadBack(t *testing.T) {
	svc, stub := newAIGCLabelingTestService(t, nil)
	ctx := context.Background()

	view, err := svc.UpdateConfig(ctx, AIGCLabelingConfig{
		ProviderCode: "  ABC-123  ",
		ProviderName: "  某某科技  ",
	})
	require.NoError(t, err)
	// 首尾空白应被归一化掉
	require.Equal(t, "ABC-123", view.ProviderCode)
	require.Equal(t, "某某科技", view.ProviderName)
	require.True(t, view.Configured)

	// 重新构造服务，从「落库值」读回，证明真的持久化了
	raw := stub.values[SettingKeyAIGCLabelingConfig]
	require.NotEmpty(t, raw)
	// 注意：配置含 bool 字段（enabled），不能解成 map[string]string
	var decoded AIGCLabelingConfig
	require.NoError(t, json.Unmarshal([]byte(raw), &decoded))
	require.Equal(t, "ABC-123", decoded.ProviderCode)

	reloaded := NewAIGCLabelingService(stub)
	require.Equal(t, "ABC-123", reloaded.GetConfig(ctx).ProviderCode)
}

// 两个字段同时留空是合法的（备案号未下发时的正常状态），用于「清空」。
func TestAIGCLabelingAllowsClearingBoth(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, map[string]string{
		SettingKeyAIGCLabelingConfig: `{"provider_code":"OLD","provider_name":"旧名称"}`,
	})
	ctx := context.Background()
	require.True(t, svc.GetConfigView(ctx).Configured)

	view, err := svc.UpdateConfig(ctx, AIGCLabelingConfig{})
	require.NoError(t, err)
	require.False(t, view.Configured)
	require.Equal(t, "", view.ProviderCode)
	require.Equal(t, "", view.ProviderName)
}

// 只填名称也算已配置（国标是「名称**或**编码」）。
func TestAIGCLabelingConfiguredWhenOnlyNameProvided(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)
	view, err := svc.UpdateConfig(context.Background(), AIGCLabelingConfig{ProviderName: "某某科技"})
	require.NoError(t, err)
	require.True(t, view.Configured)
}

func TestAIGCLabelingRejectsOverlongField(t *testing.T) {
	svc, stub := newAIGCLabelingTestService(t, nil)
	ctx := context.Background()

	tooLong := strings.Repeat("编", aigcLabelingFieldMaxLen+1)
	_, err := svc.UpdateConfig(ctx, AIGCLabelingConfig{ProviderCode: tooLong})
	require.Error(t, err)
	// 校验失败时不得落库
	require.Empty(t, stub.values[SettingKeyAIGCLabelingConfig])

	// 边界值（正好等于上限）应当通过
	_, err = svc.UpdateConfig(ctx, AIGCLabelingConfig{ProviderCode: strings.Repeat("编", aigcLabelingFieldMaxLen)})
	require.NoError(t, err)
}

func TestAIGCLabelingRejectsControlChars(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)
	for _, bad := range []string{"ABC\nDEF", "ABC\tDEF", "ABC\x00DEF"} {
		_, err := svc.UpdateConfig(context.Background(), AIGCLabelingConfig{ProviderName: bad})
		require.Error(t, err, "控制字符应被拒绝: %q", bad)
	}
}

// **刻意不校验格式**：编码格式由强制性国标规定，未见标准原文前不得臆断。
// 因此点号/斜杠/中文等一律放行。
func TestAIGCLabelingDoesNotEnforceFormat(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)
	for _, ok := range []string{"1234567890", "CN-2025-AI-0001", "网信备110108xxxxxxxx号", "a/b.c_d-e"} {
		_, err := svc.UpdateConfig(context.Background(), AIGCLabelingConfig{ProviderCode: ok})
		require.NoError(t, err, "非格式类校验不应拦截: %q", ok)
	}
}

// 公开只读信息与配置一致。
func TestAIGCLabelingLabelInfoMirrorsConfig(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, map[string]string{
		SettingKeyAIGCLabelingConfig: `{"provider_code":"CODE-1","provider_name":"名称"}`,
	})
	info := svc.LabelInfo(context.Background())
	require.Equal(t, "CODE-1", info.ProviderCode)
	require.Equal(t, "名称", info.ProviderName)
	require.True(t, info.Configured)
}

// nil 安全：服务未初始化时读取应回落默认而非 panic。
func TestAIGCLabelingNilSafety(t *testing.T) {
	var svc *AIGCLabelingService
	require.NotPanics(t, func() {
		cfg := svc.GetConfig(context.Background())
		require.Equal(t, "", cfg.ProviderCode)
		require.False(t, svc.GetConfigView(context.Background()).Configured)
		require.False(t, svc.LabelInfo(context.Background()).Configured)
		_, ok := svc.DeliveryLabel(context.Background())
		require.False(t, ok)
	})
	_, err := svc.UpdateConfig(context.Background(), AIGCLabelingConfig{ProviderCode: "X"})
	require.Error(t, err)
}

// =========================
// 交付通道标识（方案 A②）：启用开关 + 热路径缓存
// =========================

// 默认必须是「关闭」——开启意味着交付通道开始回传标识，不能靠默认值静默生效。
func TestAIGCLabelingEnabledDefaultsToFalse(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)
	cfg := svc.GetConfig(context.Background())
	require.False(t, cfg.Enabled)
	require.False(t, svc.GetConfigView(context.Background()).Enabled)

	// 只有编码、没开开关 → 依然不生效
	_, err := svc.UpdateConfig(context.Background(), AIGCLabelingConfig{ProviderCode: "CODE-001"})
	require.NoError(t, err)
	view := svc.GetConfigView(context.Background())
	require.True(t, view.Configured)
	require.False(t, view.Active, "未启用时 Active 必须为 false")
	_, ok := svc.DeliveryLabel(context.Background())
	require.False(t, ok, "未启用时不得回传标识")
}

// DeliveryLabel 的闸门：必须「已启用」且「已配置」两条同时满足。
func TestAIGCLabelingDeliveryLabelGating(t *testing.T) {
	cases := []struct {
		name   string
		cfg    AIGCLabelingConfig
		wantOK bool
	}{
		{"默认（关+空）", AIGCLabelingConfig{}, false},
		{"开但未配置", AIGCLabelingConfig{Enabled: true}, false},
		{"关但有编码", AIGCLabelingConfig{ProviderCode: "C1"}, false},
		{"开+编码", AIGCLabelingConfig{Enabled: true, ProviderCode: "C1"}, true},
		{"开+仅名称", AIGCLabelingConfig{Enabled: true, ProviderName: "某平台"}, true},
		{"开+两者", AIGCLabelingConfig{Enabled: true, ProviderCode: "C1", ProviderName: "某平台"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newAIGCLabelingTestService(t, nil)
			_, err := svc.UpdateConfig(context.Background(), tc.cfg)
			require.NoError(t, err)

			label, ok := svc.DeliveryLabel(context.Background())
			require.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				require.Equal(t, tc.cfg.ProviderCode, label.ProviderCode)
				require.Equal(t, tc.cfg.ProviderName, label.ProviderName)
			}
		})
	}
}

// 管理端写配置后，热路径缓存必须立即刷新（否则改完要等 60s TTL 才生效）。
func TestAIGCLabelingUpdateConfigRefreshesHotPathCache(t *testing.T) {
	svc, _ := newAIGCLabelingTestService(t, nil)
	ctx := context.Background()

	// 先预热缓存（此时为关闭态）
	_, ok := svc.DeliveryLabel(ctx)
	require.False(t, ok)

	_, err := svc.UpdateConfig(ctx, AIGCLabelingConfig{Enabled: true, ProviderCode: "CODE-9"})
	require.NoError(t, err)

	label, ok := svc.DeliveryLabel(ctx)
	require.True(t, ok, "写入后应立即生效，无需等待 TTL")
	require.Equal(t, "CODE-9", label.ProviderCode)

	// 关闭后同样应立即失效
	_, err = svc.UpdateConfig(ctx, AIGCLabelingConfig{Enabled: false, ProviderCode: "CODE-9"})
	require.NoError(t, err)
	_, ok = svc.DeliveryLabel(ctx)
	require.False(t, ok, "关闭后应立即停止回传标识")
}

// aigcLabelingFailingRepoStub 可注入读库错误的设置仓储替身（复用既有替身的其余方法）。
type aigcLabelingFailingRepoStub struct {
	*realnameSettingRepoStub
	getErr error
}

func (s *aigcLabelingFailingRepoStub) GetValue(ctx context.Context, key string) (string, error) {
	if s.getErr != nil {
		return "", s.getErr
	}
	return s.realnameSettingRepoStub.GetValue(ctx, key)
}

// 读库失败时热路径应回落「最近一次已知值」而不是默认值（避免抖动成"突然不标"）。
func TestAIGCLabelingCachedFallsBackToLastKnownOnError(t *testing.T) {
	stub := &aigcLabelingFailingRepoStub{
		realnameSettingRepoStub: newRealnameSettingRepoStub(map[string]string{
			SettingKeyAIGCLabelingConfig: `{"enabled":true,"provider_code":"CODE-7"}`,
		}),
	}
	svc := NewAIGCLabelingService(stub)
	ctx := context.Background()

	label, ok := svc.DeliveryLabel(ctx)
	require.True(t, ok)
	require.Equal(t, "CODE-7", label.ProviderCode)

	// 令缓存立即过期，并模拟读库失败
	stub.getErr = errors.New("db down")
	svc.storeConfigCache(svc.GetConfigCached(ctx), 0)

	label, ok = svc.DeliveryLabel(ctx)
	require.True(t, ok, "读库失败应沿用上次已知值，而非静默退回默认值")
	require.Equal(t, "CODE-7", label.ProviderCode)
}
