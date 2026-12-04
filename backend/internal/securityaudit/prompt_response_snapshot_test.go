package securityaudit

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractResponseSnapshotProtocols(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		body     string
		first    string
		count    int
	}{
		{
			name:     "openai chat",
			protocol: "openai_chat_completions",
			body:     `{"choices":[{"message":{"role":"assistant","content":"生成的答案"}}]}`,
			first:    "生成的答案",
			count:    1,
		},
		{
			name:     "openai chat multimodal array",
			protocol: "openai_chat_completions",
			body:     `{"choices":[{"message":{"content":[{"type":"text","text":"分块文本"}]}}]}`,
			first:    "分块文本",
			count:    1,
		},
		{
			name:     "openai chat reasoning_content",
			protocol: "openai_chat_completions",
			body:     `{"choices":[{"message":{"content":"回答","reasoning_content":"思考过程"}}]}`,
			first:    "回答",
			count:    2,
		},
		{
			name:     "legacy completion text",
			protocol: "openai_chat_completions",
			body:     `{"choices":[{"text":"补全文本"}]}`,
			first:    "补全文本",
			count:    1,
		},
		{
			name:     "anthropic messages",
			protocol: "anthropic_messages",
			body:     `{"content":[{"type":"text","text":"claude 输出"},{"type":"tool_use","id":"toolu_1"}]}`,
			first:    "claude 输出",
			count:    1,
		},
		{
			name:     "gemini candidates",
			protocol: "gemini",
			body:     `{"candidates":[{"content":{"parts":[{"text":"gemini 输出"},{"inline_data":{"data":"BASE64SECRET"}}]}}]}`,
			first:    "gemini 输出",
			count:    1,
		},
		{
			name:     "responses api output",
			protocol: "openai_responses",
			body:     `{"output":[{"type":"message","content":[{"type":"output_text","text":"responses 输出"}]}]}`,
			first:    "responses 输出",
			count:    1,
		},
		{
			name:     "unknown protocol falls back to auto detect",
			protocol: "some_new_protocol",
			body:     `{"choices":[{"message":{"content":"自动识别"}}]}`,
			first:    "自动识别",
			count:    1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := ExtractPromptSnapshot(Request{
				Protocol: tt.protocol,
				Body:     []byte(tt.body),
				Stage:    StageResponse,
			})
			require.NoError(t, err)
			require.Equal(t, StageResponse, snapshot.Stage)
			require.True(t, strings.HasPrefix(snapshot.ScanText, tt.first))
			require.Equal(t, tt.count, snapshot.MessageCount)
			// 响应体里的内联载荷（base64 图片/音频）不得进入送审文本
			require.NotContains(t, snapshot.ScanText, "BASE64SECRET")
		})
	}
}

func TestExtractResponseSnapshotSkipsEmptyOutput(t *testing.T) {
	// 仅工具调用、空 choices、纯内联载荷：均视为"无可审文本"，
	// 由调用方按跳过处理（不产生事件、不报错）。
	bodies := []string{
		`{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call_1"}]}}]}`,
		`{"choices":[]}`,
		`{"candidates":[{"content":{"parts":[{"inline_data":{"data":"BASE64SECRET"}}]}}]}`,
		`{}`,
	}
	for _, body := range bodies {
		_, err := ExtractPromptSnapshot(Request{
			Protocol: "openai_chat_completions",
			Body:     []byte(body),
			Stage:    StageResponse,
		})
		require.ErrorIs(t, err, ErrNoPromptText, "body=%s", body)
	}
}

// 请求侧与响应侧是两条独立通道：把请求体当响应审、或反之，都提取不到内容。
func TestExtractSnapshotStageDispatchSeparatesDirections(t *testing.T) {
	requestBody := `{"messages":[{"role":"user","content":"用户提问"}]}`
	responseBody := `{"choices":[{"message":{"content":"模型输出"}}]}`

	requestSnapshot, err := ExtractPromptSnapshot(Request{
		Protocol: "openai_chat_completions", Body: []byte(requestBody), Stage: "http",
	})
	require.NoError(t, err)
	require.Equal(t, "用户提问", requestSnapshot.ScanText)

	responseSnapshot, err := ExtractPromptSnapshot(Request{
		Protocol: "openai_chat_completions", Body: []byte(responseBody), Stage: StageResponse,
	})
	require.NoError(t, err)
	require.Equal(t, "模型输出", responseSnapshot.ScanText)

	_, err = ExtractPromptSnapshot(Request{
		Protocol: "openai_chat_completions", Body: []byte(requestBody), Stage: StageResponse,
	})
	require.ErrorIs(t, err, ErrNoPromptText)

	_, err = ExtractPromptSnapshot(Request{
		Protocol: "openai_chat_completions", Body: []byte(responseBody), Stage: "http",
	})
	require.ErrorIs(t, err, ErrNoPromptText)
}

// 响应侧不存在"用户轮次"，blockingLatestTurnOnly 必须对响应无效，
// 否则多段输出会被裁剪到只剩一段而漏审。
func TestExtractResponseSnapshotIgnoresLatestTurnOnly(t *testing.T) {
	body := `{"choices":[{"message":{"content":"第一段"}},{"message":{"content":"第二段"}}]}`
	snapshot, err := ExtractBlockingPromptSnapshot(Request{
		Protocol: "openai_chat_completions", Body: []byte(body), Stage: StageResponse,
	}, true)
	require.NoError(t, err)
	require.Equal(t, 2, snapshot.MessageCount)
	require.Contains(t, snapshot.ScanText, "第二段")
}

func TestIsResponseStage(t *testing.T) {
	require.True(t, IsResponseStage("response"))
	require.True(t, IsResponseStage("  Response "))
	require.False(t, IsResponseStage("http"))
	require.False(t, IsResponseStage("first_turn"))
	require.False(t, IsResponseStage(""))
}
