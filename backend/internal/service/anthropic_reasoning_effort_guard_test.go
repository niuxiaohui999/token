package service

import (
	"encoding/json"
	"testing"

	"github.com/smarttoken-foundry/stf/internal/pkg/apicompat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 回归：glm-5.3-flash 一旦收到生效的 reasoning_effort，上游返回的 tool_call 就会坏掉
// （name 为空 + arguments 连开头的 `{"` 都缺），让 Anthropic 响应体序列化失败——
// 修复前表现为「HTTP 200 + 空 body」，客户端只能误判"有网关拦截"。
//
// 修复口径：只对「该模型 + 请求带 tools」移除该字段。非工具场景保持原有下发行为——
// 实测移除后该模型 reasoning 约 10 倍、延迟约 3.6 倍，扩大范围会明显拖慢。
func TestShouldDropAnthropicReasoningEffort(t *testing.T) {
	cases := []struct {
		name      string
		upstream  string
		toolCount int
		want      bool
	}{
		{"glm-5.3-flash 带 1 个工具 → 移除", "glm-5.3-flash", 1, true},
		{"glm-5.3-flash 带多个工具 → 移除", "glm-5.3-flash", 8, true},
		{"glm-5.3-flash 不带工具 → 保留（移除会大幅抬升思考量与延迟）", "glm-5.3-flash", 0, false},
		{"glm-5.3（非 flash）带工具 → 保留", "glm-5.3", 1, false},
		{"deepseek-v4.1-flash 带工具 → 保留", "deepseek-v4.1-flash", 1, false},
		{"deepseek-v4-flash-0731 带工具 → 保留", "deepseek-v4-flash-0731", 1, false},
		{"大小写与空白容错", "  GLM-5.3-Flash  ", 1, true},
		{"账户侧带回显前缀", "zai/glm-5.3-flash", 1, true},
		{"空模型名 → 保留", "", 1, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, shouldDropAnthropicReasoningEffort(tc.upstream, tc.toolCount))
		})
	}
}

// 修复要落到实处：请求体里确实不再出现 reasoning_effort。
// 该字段依赖 json tag 的 omitempty —— 这里直接断言序列化结果，
// 一旦将来有人去掉 omitempty（会让"清空"变成发送空值、修复静默失效），本测试立即失败。
func TestChatCompletionsBodyOmitsReasoningEffortWhenCleared(t *testing.T) {
	req := &apicompat.ChatCompletionsRequest{Model: "glm-5.3-flash", ReasoningEffort: "medium"}

	body, err := json.Marshal(req)
	require.NoError(t, err)
	assert.Contains(t, string(body), "reasoning_effort", "有值时必须输出该字段（否则说明 tag 语义变了）")

	req.ReasoningEffort = ""
	body, err = json.Marshal(req)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "reasoning_effort", "清空后不得再出现该字段")
}
