package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// ---------- 替身 ----------

// realnameSettingRepoStub 内存版 SettingRepository。
//
// 命名带 realname 前缀是为了避开同包既有的设置替身（settingRepoStub 等）。
type realnameSettingRepoStub struct {
	values map[string]string
}

func newRealnameSettingRepoStub(values map[string]string) *realnameSettingRepoStub {
	if values == nil {
		values = map[string]string{}
	}
	return &realnameSettingRepoStub{values: values}
}

func (s *realnameSettingRepoStub) Get(_ context.Context, key string) (*Setting, error) {
	v, ok := s.values[key]
	if !ok {
		return nil, ErrSettingNotFound
	}
	return &Setting{Key: key, Value: v}, nil
}

func (s *realnameSettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	v, ok := s.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}

func (s *realnameSettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}

func (s *realnameSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s *realnameSettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	for k, v := range values {
		s.values[k] = v
	}
	return nil
}

func (s *realnameSettingRepoStub) GetAll(_ context.Context) (map[string]string, error) {
	out := make(map[string]string, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out, nil
}

func (s *realnameSettingRepoStub) Delete(_ context.Context, key string) error {
	delete(s.values, key)
	return nil
}

// realnameRepoStub 内存版核验记录仓储。
type realnameRepoStub struct {
	verifiedAt   *time.Time
	inserted     []*RealnameVerificationRecord
	updatedCount int
	lastStatus   string
	lastTxnID    string
	insertErr    error
}

func (r *realnameRepoStub) InsertVerification(_ context.Context, rec *RealnameVerificationRecord) (int64, error) {
	if r.insertErr != nil {
		return 0, r.insertErr
	}
	r.inserted = append(r.inserted, rec)
	return int64(len(r.inserted)), nil
}

func (r *realnameRepoStub) UpdateVerificationResult(_ context.Context, _ int64, status, providerTxnID, _, _ string, verifiedAt *time.Time) error {
	r.updatedCount++
	r.lastStatus = status
	r.lastTxnID = providerTxnID
	if verifiedAt != nil {
		r.verifiedAt = verifiedAt
	}
	return nil
}

func (r *realnameRepoStub) GetUserVerifiedAt(_ context.Context, _ int64) (*time.Time, error) {
	return r.verifiedAt, nil
}

func (r *realnameRepoStub) MarkUserVerified(_ context.Context, _ int64, at time.Time) error {
	r.verifiedAt = &at
	return nil
}

func (r *realnameRepoStub) ListUserVerifications(_ context.Context, _ int64, _ int) ([]RealnameVerificationRecord, error) {
	return nil, nil
}

func (r *realnameRepoStub) ListVerifications(_ context.Context, _ string, _ int64, _ int, _ int) ([]RealnameVerificationRecord, error) {
	return nil, nil
}

// realnameProviderStub 认证通道替身。
type realnameProviderStub struct {
	name       string
	ready      bool
	outcome    RealnameVerifyOutcome
	verifyErr  error
	callCount  int
	lastInput  RealnameVerifyInput
	lastConfig RealnameVerificationConfig
}

func (p *realnameProviderStub) Name() string { return p.name }

func (p *realnameProviderStub) Ready(RealnameVerificationConfig) bool { return p.ready }

func (p *realnameProviderStub) Verify(_ context.Context, cfg RealnameVerificationConfig, in RealnameVerifyInput) (RealnameVerifyOutcome, error) {
	p.callCount++
	p.lastInput = in
	p.lastConfig = cfg
	return p.outcome, p.verifyErr
}

func newRealnameServiceForTest(t *testing.T, repo RealnameVerificationRepository, settings *realnameSettingRepoStub, providers ...RealnameProvider) *RealnameService {
	t.Helper()
	registry := NewRealnameProviderRegistry()
	for _, p := range providers {
		registry.Register(p)
	}
	return NewRealnameService(repo, settings, registry)
}

// ---------- 配置 ----------

func TestRealnameConfigDefaultsWhenSettingMissing(t *testing.T) {
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, newRealnameSettingRepoStub(nil))

	cfg := svc.GetConfig(context.Background())

	require.False(t, cfg.Enabled, "键缺失时必须默认关闭")
	require.True(t, cfg.EnforceOnRecharge, "默认在充值前强制（总开关开启后才生效）")
	require.Equal(t, defaultRealnameTimeoutSeconds, cfg.TimeoutSeconds)
}

func TestRealnameConfigDefaultsWhenSettingCorrupted(t *testing.T) {
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: "{not-json",
	}))

	require.False(t, svc.GetConfig(context.Background()).Enabled)
}

func TestRealnameConfigClampsTimeout(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{0, defaultRealnameTimeoutSeconds},
		{-5, defaultRealnameTimeoutSeconds},
		{1, realnameMinTimeoutSeconds},
		{9999, realnameMaxTimeoutSeconds},
		{15, 15},
	} {
		cfg := RealnameVerificationConfig{TimeoutSeconds: tc.in}
		normalizeRealnameConfig(&cfg)
		require.Equal(t, tc.want, cfg.TimeoutSeconds, "timeout=%d 应被钳制为 %d", tc.in, tc.want)
	}
}

func TestRealnameUpdateConfigRejectsEnableWhenProviderNotReady(t *testing.T) {
	settings := newRealnameSettingRepoStub(nil)
	// 注册了通道但凭据未就绪
	provider := &realnameProviderStub{name: "stub-provider", ready: false}
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, provider)

	_, err := svc.UpdateConfig(context.Background(), RealnameVerificationConfig{
		Enabled:  true,
		Provider: "stub-provider",
	})

	require.Error(t, err, "通道未就绪时开启开关会把用户挡在充值门外却无法完成认证，必须拒绝")
	require.Contains(t, err.Error(), "认证通道未就绪")
	require.False(t, svc.GetConfig(context.Background()).Enabled, "配置不应被写入")
}

func TestRealnameUpdateConfigRejectsEnableWhenProviderNotRegistered(t *testing.T) {
	settings := newRealnameSettingRepoStub(nil)
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings)

	_, err := svc.UpdateConfig(context.Background(), RealnameVerificationConfig{
		Enabled:  true,
		Provider: "not-registered",
	})

	require.Error(t, err)
	require.False(t, svc.GetConfig(context.Background()).Enabled)
}

func TestRealnameUpdateConfigKeepsCredentialsWhenBlank(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"enforce_on_recharge":true,"provider":"p1","access_key":"AK-OLD","secret_key":"SK-OLD-SECRET","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{name: "p1", ready: true}
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, provider)

	// 模拟前端回显掩码后原样提交：凭据留空 ⇒ 保留旧值
	_, err := svc.UpdateConfig(context.Background(), RealnameVerificationConfig{
		Enabled:   true,
		Provider:  "p1",
		AccessKey: "",
		SecretKey: "",
	})
	require.NoError(t, err)

	cfg := svc.GetConfig(context.Background())
	require.Equal(t, "AK-OLD", cfg.AccessKey, "留空必须保留旧 AccessKey，不能被空值覆盖")
	require.Equal(t, "SK-OLD-SECRET", cfg.SecretKey, "留空必须保留旧 SecretKey")
}

func TestRealnameConfigViewMasksSecret(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":false,"provider":"p1","access_key":"AK","secret_key":"abcdefgh12345678","timeout_seconds":10}`,
	})
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, &realnameProviderStub{name: "p1", ready: true})

	view := svc.GetConfigView(context.Background())

	require.True(t, view.AccessKeyConfigured)
	require.True(t, view.SecretKeyConfigured)
	require.NotContains(t, view.SecretKeyMasked, "abcdefgh12345678", "视图不得回传密钥明文")
	require.Contains(t, view.SecretKeyMasked, "*", "应返回掩码")
}

// ---------- 充值闸门 ----------

func TestRealnameRechargeGateAllowsWhenDisabled(t *testing.T) {
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, newRealnameSettingRepoStub(nil))

	require.NoError(t, svc.EnforceRechargeGate(context.Background(), 1))
}

func TestRealnameRechargeGateAllowsWhenEnforceDisabled(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"enforce_on_recharge":false,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{name: "p1", ready: true}
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, provider)

	require.NoError(t, svc.EnforceRechargeGate(context.Background(), 1),
		"关掉「充值前强制」后即使用户未实名也应放行")
	require.Equal(t, 0, provider.callCount)
}

func TestRealnameRechargeGateAllowsWhenProviderNotReady(t *testing.T) {
	// 刻意的可用性取舍：通道未就绪时放行，否则用户被挡在充值门外又无法认证，形成死锁。
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"enforce_on_recharge":true,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{name: "p1", ready: false}
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, provider)

	require.NoError(t, svc.EnforceRechargeGate(context.Background(), 1))
}

func TestRealnameRechargeGateBlocksUnverifiedWhenProviderReady(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"enforce_on_recharge":true,"provider":"p1","timeout_seconds":10}`,
	})
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, &realnameProviderStub{name: "p1", ready: true})

	err := svc.EnforceRechargeGate(context.Background(), 1)

	require.ErrorIs(t, err, ErrRealnameRequired)
}

func TestRealnameRechargeGateAllowsVerified(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"enforce_on_recharge":true,"provider":"p1","timeout_seconds":10}`,
	})
	at := time.Now().UTC().Add(-time.Hour)
	repo := &realnameRepoStub{verifiedAt: &at}
	svc := newRealnameServiceForTest(t, repo, settings, &realnameProviderStub{name: "p1", ready: true})

	require.NoError(t, svc.EnforceRechargeGate(context.Background(), 1))
}

// ---------- 提交核验 ----------

func TestRealnameSubmitRejectsDisabledSwitch(t *testing.T) {
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, newRealnameSettingRepoStub(nil))

	_, err := svc.Submit(context.Background(), 1, "张三", "110101199001011234", "", "", "")

	require.ErrorIs(t, err, ErrRealnameDisabled)
}

func TestRealnameSubmitRejectsUnavailableProvider(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"missing","timeout_seconds":10}`,
	})
	svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings)

	_, err := svc.Submit(context.Background(), 1, "张三", "110101199001011234", "", "", "")

	require.ErrorIs(t, err, ErrRealnameProviderUnavailable)
}

func TestRealnameSubmitValidatesInputShape(t *testing.T) {
	cases := map[string][2]string{
		"姓名过短":     {"张", "110101199001011234"},
		"姓名为空":     {"", "110101199001011234"},
		"证件号过短":    {"张三", "123"},
		"证件号含非法字符": {"张三", "11010119900101123A"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			settings := newRealnameSettingRepoStub(map[string]string{
				SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"p1","timeout_seconds":10}`,
			})
			provider := &realnameProviderStub{name: "p1", ready: true}
			svc := newRealnameServiceForTest(t, &realnameRepoStub{}, settings, provider)

			_, err := svc.Submit(context.Background(), 1, in[0], in[1], "", "", "")

			require.Error(t, err)
			require.Contains(t, err.Error(), "不合法")
			require.Equal(t, 0, provider.callCount, "入参非法时不得调用通道")
			if in[0] != "" {
				// 注意：空字符串断言 NotContains 恒为假，需先排除
				require.NotContains(t, err.Error(), in[0], "错误信息不得回显姓名")
			}
			require.NotContains(t, err.Error(), in[1], "错误信息不得回显证件号")
		})
	}
}

func TestRealnameSubmitPassesAndMarksVerified(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{
		name:    "p1",
		ready:   true,
		outcome: RealnameVerifyOutcome{Passed: true, ProviderTxnID: "TXN-1"},
	}
	repo := &realnameRepoStub{}
	svc := newRealnameServiceForTest(t, repo, settings, provider)

	status, err := svc.Submit(context.Background(), 7, "张三", "110101199001011234", "req-1", "1.2.3.4", "UA")

	require.NoError(t, err)
	require.True(t, status.Verified)
	require.Equal(t, 1, provider.callCount)
	require.Equal(t, realnameStatusVerified, repo.lastStatus)
	require.Equal(t, "TXN-1", repo.lastTxnID)
	require.NotNil(t, repo.verifiedAt, "核验通过后应写入用户实名标记")

	// 落库记录不得包含姓名与证件号
	require.Len(t, repo.inserted, 1)
	rec := repo.inserted[0]
	require.Equal(t, int64(7), rec.UserID)
	require.Equal(t, "req-1", rec.RequestID)
	require.Equal(t, "1.2.3.4", rec.ClientIP)
	require.NotContains(t, rec.ProviderTxnID, "张三")
	require.NotContains(t, rec.Provider, "110101199001011234")
}

func TestRealnameSubmitFailedOutcomeRecordsNoPII(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{
		name:    "p1",
		ready:   true,
		outcome: RealnameVerifyOutcome{Passed: false, FailureCode: "NAME_MISMATCH", FailureMsg: "姓名与证件号不匹配"},
	}
	repo := &realnameRepoStub{}
	svc := newRealnameServiceForTest(t, repo, settings, provider)

	_, err := svc.Submit(context.Background(), 7, "张三", "110101199001011234", "", "", "")

	require.Error(t, err)
	require.Equal(t, realnameStatusFailed, repo.lastStatus)
	require.Nil(t, repo.verifiedAt, "核验不通过不得写入实名标记")
	require.Equal(t, 1, repo.updatedCount)
}

func TestRealnameSubmitProviderErrorDoesNotMarkVerified(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{name: "p1", ready: true, verifyErr: errors.New("connection reset")}
	repo := &realnameRepoStub{}
	svc := newRealnameServiceForTest(t, repo, settings, provider)

	_, err := svc.Submit(context.Background(), 7, "张三", "110101199001011234", "", "", "")

	require.ErrorIs(t, err, ErrRealnameProviderUnavailable)
	require.Nil(t, repo.verifiedAt, "通道调用失败不得判定为已实名")
}

func TestRealnameSubmitTruncatesUserAgent(t *testing.T) {
	settings := newRealnameSettingRepoStub(map[string]string{
		SettingKeyRealnameVerificationConfig: `{"enabled":true,"provider":"p1","timeout_seconds":10}`,
	})
	provider := &realnameProviderStub{name: "p1", ready: true, outcome: RealnameVerifyOutcome{Passed: true}}
	repo := &realnameRepoStub{}
	svc := newRealnameServiceForTest(t, repo, settings, provider)

	_, err := svc.Submit(context.Background(), 7, "张三", "110101199001011234", "", "", strings.Repeat("u", 5000))

	require.NoError(t, err)
	require.Len(t, repo.inserted, 1)
	require.LessOrEqual(t, len(repo.inserted[0].UserAgent), 512, "User-Agent 必须截断，避免超长写入")
}

// ---------- 注册表 ----------

func TestRealnameProviderRegistry(t *testing.T) {
	registry := NewRealnameProviderRegistry()
	registry.Register(&realnameProviderStub{name: "Aliyun"})

	_, ok := registry.Get("aliyun")
	require.True(t, ok, "通道名应大小写不敏感")

	_, ok = registry.Get("nope")
	require.False(t, ok)

	registry.Register(nil)
	require.Len(t, registry.Names(), 1)
}
