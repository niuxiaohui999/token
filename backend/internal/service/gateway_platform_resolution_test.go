//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// ============================================================================
// 无分组 key 的平台解析（统一路由）
//
// 背景：去掉 key 的分组选择后，平台只能从请求模型名推断。本部署大量「聚合中转」
// 账号登记在厂商平台名下（经千帆中转的 glm-5.3-flash 挂在 platform=deepseek 账号），
// 只按模型名前缀推平台会推出 zhipu（账号池为空）→ 新建无分组 key 恒 503
// "No available accounts"。以下用例即该故障的回归护栏。
// ============================================================================

// resolvePlatformRepo 嵌入 mockAccountRepoForPlatform，仅覆写 ListSchedulable。
type resolvePlatformRepo struct {
	*mockAccountRepoForPlatform
	schedulable []Account
}

func (r *resolvePlatformRepo) ListSchedulable(context.Context) ([]Account, error) {
	return r.schedulable, nil
}

func platformResolutionAccount(id int64, platform string, mapping map[string]any) Account {
	creds := map[string]any{}
	if mapping != nil {
		creds["model_mapping"] = mapping
	}
	return Account{
		ID:          id,
		Platform:    platform,
		Status:      StatusActive,
		Schedulable: true,
		Credentials: creds,
	}
}

func newResolvePlatformService(accounts ...Account) *GatewayService {
	return &GatewayService{
		accountRepo: &resolvePlatformRepo{
			mockAccountRepoForPlatform: &mockAccountRepoForPlatform{},
			schedulable:                accounts,
		},
	}
}

// TestResolvePlatformUngroupedKeyFallsBackToAccountMapping 钉死 503 根因：
// glm-* 前缀会被检测成 zhipu，但池中无任何 zhipu 账号；此时必须回落到
// 「哪个账号声明支持该模型」——即 deepseek（千帆中转），而不是返回 zhipu 空池。
func TestResolvePlatformUngroupedKeyFallsBackToAccountMapping(t *testing.T) {
	svc := newResolvePlatformService(
		platformResolutionAccount(2, PlatformDeepseek,
			map[string]any{"glm-5.3-flash": "glm-5.3-flash"}),
	)

	platform, forced, err := svc.ResolveRequestPlatform(context.Background(), nil, nil, "glm-5.3-flash")
	require.NoError(t, err)
	require.False(t, forced)
	require.Equal(t, PlatformDeepseek, platform,
		"无分组 key 应按账号 model_mapping 反查平台，不能按模型名前缀硬推 zhipu")
}

// TestResolvePlatformUngroupedKeyPrefersDetectedPlatformWhenServable 保证原语义不回退：
// 检测平台确有账号显式声明支持该模型时，仍采信模型名检测结果。
func TestResolvePlatformUngroupedKeyPrefersDetectedPlatformWhenServable(t *testing.T) {
	svc := newResolvePlatformService(
		platformResolutionAccount(2, PlatformDeepseek,
			map[string]any{"deepseek-v4-flash": "deepseek-v4-flash"}),
		platformResolutionAccount(9, PlatformZhipu,
			map[string]any{"glm-5.3-flash": "glm-5.3-flash"}),
	)

	platform, _, err := svc.ResolveRequestPlatform(context.Background(), nil, nil, "glm-5.3-flash")
	require.NoError(t, err)
	require.Equal(t, PlatformZhipu, platform, "zhipu 账号确实承接该模型时应采信检测结果")
}

// TestResolvePlatformUngroupedKeyIgnoresAllowAllAccounts 护栏：反查只认「显式声明」，
// 不能落到无 model_mapping 的账号（IsModelSupported 对无映射返回 true = 允许所有），
// 否则会把 claude-* 之类的请求误判给只有视频账号的平台。
func TestResolvePlatformUngroupedKeyIgnoresAllowAllAccounts(t *testing.T) {
	svc := newResolvePlatformService(
		platformResolutionAccount(6, PlatformWujieVideo, nil), // 无映射 = 允许所有
	)

	platform, _, err := svc.ResolveRequestPlatform(context.Background(), nil, nil, "claude-sonnet-4-5")
	require.NoError(t, err)
	require.Equal(t, PlatformAnthropic, platform, "无映射账号不得把请求拉到自己平台上")
}

// TestResolvePlatformUngroupedKeyVideoCustomModel 保持既有能力：
// 自定义模型名（检测不出平台）仍按账号 model_mapping 反查到 ctyun_video。
func TestResolvePlatformUngroupedKeyVideoCustomModel(t *testing.T) {
	svc := newResolvePlatformService(
		platformResolutionAccount(5, PlatformCtyunVideo,
			map[string]any{"cdance2.0-mini-0807": "cdance2.0-mini-0807"}),
	)

	platform, _, err := svc.ResolveRequestPlatform(context.Background(), nil, nil, "cdance2.0-mini-0807")
	require.NoError(t, err)
	require.Equal(t, PlatformCtyunVideo, platform)
}
