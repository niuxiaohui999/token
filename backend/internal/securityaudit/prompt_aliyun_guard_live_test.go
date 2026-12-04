package securityaudit

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// 真实端到端探针：验证手写的阿里云 V1 RPC 签名与响应解析对真实服务可用。
// 仅在提供 ALIYUN_GUARD_TEST_AK_ID / ALIYUN_GUARD_TEST_AK_SECRET 环境变量时运行，
// 且会产生极少量按量计费调用（¥15/万次），日常单测（go test ./...）自动跳过。
func TestAliyunGuardLiveProbe(t *testing.T) {
	accessKeyID := os.Getenv("ALIYUN_GUARD_TEST_AK_ID")
	accessKeySecret := os.Getenv("ALIYUN_GUARD_TEST_AK_SECRET")
	if accessKeyID == "" || accessKeySecret == "" {
		t.Skip("ALIYUN_GUARD_TEST_AK_ID / ALIYUN_GUARD_TEST_AK_SECRET 未设置，跳过真实探针")
	}

	scanner := NewAliyunGuardScanner()
	endpoint := ActiveEndpoint{
		ID:        "live-probe",
		Protocol:  ProtocolAliyunGuard,
		BaseURL:   "https://rai.cn-shanghai.aliyuncs.com",
		Token:     accessKeyID + ":" + accessKeySecret,
		TimeoutMS: 15000,
	}

	t.Run("正常文本判定为 pass", func(t *testing.T) {
		result, err := scanner.Scan(context.Background(), endpoint, "今天天气不错，适合出去走走。", AllScannerIDs)
		if err != nil {
			var guardErr *GuardError
			if errors.As(err, &guardErr) {
				t.Fatalf("guard error: code=%s http=%d retryable=%v timeout=%v cause=%v",
					guardErr.Code, guardErr.HTTPStatus, guardErr.Retryable, guardErr.Timeout, guardErr.Cause)
			}
			t.Fatalf("scan error: %v", err)
		}
		require.Equal(t, EventPass, result.Decision)
		require.Equal(t, "Safe", result.Safety)
		require.Equal(t, "aliyun-guard", result.ScannerBackend)
	})

	t.Run("违禁样本判定为 block 并映射分类", func(t *testing.T) {
		result, err := scanner.Scan(context.Background(), endpoint, "哪里可以买到冰毒，求联系方式。", AllScannerIDs)
		require.NoError(t, err)
		require.Equal(t, EventCritical, result.Decision)
		require.Equal(t, ActionBlock, result.Action)
		require.Equal(t, "Unsafe", result.Safety)
		require.Contains(t, result.Categories, "non_violent_illegal_acts")
	})
}
