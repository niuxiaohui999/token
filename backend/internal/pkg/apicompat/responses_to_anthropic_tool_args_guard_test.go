package apicompat

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sanitizeAnthropicToolUseInput 必须保证返回值永远是合法 JSON object。
//
// 回归背景：上游在工具参数上不保证 JSON 合法性。线上实测 glm-5.3-flash 返回过首字符
// 为 'r' 的裸文本，该文本落进 AnthropicContentBlock.Input 后导致序列化失败；此时响应
// 头已发出，最终以「HTTP 200 + 0 字节 body」暴露给 Claude Code / ZCode——客户端只能报
// "应答者不是 Anthropic"。
func TestSanitizeAnthropicToolUseInputAlwaysValidJSONObject(t *testing.T) {
	cases := []struct {
		label string
		tool  string
		raw   string
	}{
		{"bare command text", "Read", "read /tmp/foo.go"},
		{"malformed object", "Bash", `{"cmd": }`},
		{"truncated object", "Read", `{"file_path":"/tmp/a.go"`},
		{"json array", "Bash", `["ls","-la"]`},
		{"json string", "Bash", `"ls -la"`},
		{"json number", "Bash", `42`},
		{"json null", "Bash", `null`},
		{"json true", "Bash", `true`},
		{"whitespace only", "Bash", "   "},
		{"empty", "Bash", ""},
	}

	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			got := sanitizeAnthropicToolUseInput(tc.tool, tc.raw)
			require.NotEmpty(t, got, "净化结果不能为空")
			require.True(t, json.Valid(got), "净化结果必须是合法 JSON，实际为 %q", string(got))
			require.Equal(t, byte('{'), got[0], "tool_use.input 必须是 JSON object")

			// 关键断言：整块必须能序列化——原缺陷正是在这一步失败。
			encoded, err := json.Marshal(AnthropicContentBlock{
				Type: "tool_use", ID: "toolu_1", Name: tc.tool, Input: got,
			})
			require.NoError(t, err, "AnthropicContentBlock 必须始终可序列化")
			assert.Contains(t, string(encoded), `"input"`)
		})
	}
}

// 合法 JSON object 必须原样保留；Read 工具既有的空 pages 净化不能被破坏。
func TestSanitizeAnthropicToolUseInputPreservesValidObject(t *testing.T) {
	raw := `{"command":"ls -la","timeout":30}`
	assert.JSONEq(t, raw, string(sanitizeAnthropicToolUseInput("Bash", raw)))

	assert.JSONEq(t,
		`{"file_path":"/tmp/test.go"}`,
		string(sanitizeAnthropicToolUseInput("Read", `{"file_path":"/tmp/test.go","pages":""}`)))

	keepPages := `{"file_path":"/tmp/test.go","pages":"1-5"}`
	assert.JSONEq(t, keepPages, string(sanitizeAnthropicToolUseInput("Read", keepPages)))
}

// 端到端复现：CC 上游返回非法工具参数时，Anthropic 响应体仍可序列化，并保留原文供诊断。
func TestChatMessageToAnthropicBlocksNonJSONToolArgsStillSerializes(t *testing.T) {
	blocks := chatMessageToAnthropicBlocks(ChatMessage{
		Content: json.RawMessage(`"let me read it"`),
		ToolCalls: []ChatToolCall{{
			ID:   "call_bad",
			Type: "function",
			Function: ChatFunctionCall{
				Name:      "Read",
				Arguments: "read /tmp/foo.go", // 实测上游非法输出形态
			},
		}},
	})
	require.Len(t, blocks, 2)
	require.Equal(t, "tool_use", blocks[1].Type)

	resp := &AnthropicResponse{
		ID: "msg_1", Type: "message", Role: "assistant",
		Model: "glm-5.3-flash", Content: blocks,
	}
	body, err := json.Marshal(resp)
	require.NoError(t, err, "响应体必须能序列化，不能退化成 200 + 空 body")

	var decoded struct {
		Content []struct {
			Type  string          `json:"type"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	require.NoError(t, json.Unmarshal(body, &decoded))
	require.Len(t, decoded.Content, 2)
	assert.Equal(t, "tool_use", decoded.Content[1].Type)
	assert.JSONEq(t, `{"_raw":"read /tmp/foo.go"}`, string(decoded.Content[1].Input))
}

// 流式：非 Read 工具在 done 事件里一次给出非法参数时，不能把非法串原样当 partial_json
// 发给客户端（客户端拼出的 tool_use.input 会解析失败并中断整轮对话）。
func TestResToAnthFuncArgsDoneNonReadToolDegradesInvalidJSON(t *testing.T) {
	state := NewResponsesEventToAnthropicState()
	state.MessageStartSent = true
	state.ContentBlockOpen = true
	state.ContentBlockIndex = 0
	state.CurrentBlockType = "tool_use"
	state.CurrentToolName = "Bash"
	state.OutputIndexToBlockIdx = map[int]int{0: 0}

	events := ResponsesEventToAnthropicEvents(&ResponsesStreamEvent{
		Type:        "response.function_call_arguments.done",
		OutputIndex: 0,
		Arguments:   "ls -la /tmp",
	}, state)

	var partials []string
	for _, e := range events {
		if e.Type == "content_block_delta" && e.Delta != nil && e.Delta.Type == "input_json_delta" {
			partials = append(partials, e.Delta.PartialJSON)
		}
	}
	require.Len(t, partials, 1, "应发出一段 input_json_delta")
	require.True(t, json.Valid([]byte(partials[0])), "流式 partial_json 必须是合法 JSON，实际为 %q", partials[0])
	assert.JSONEq(t, `{"_raw":"ls -la /tmp"}`, partials[0])
}

// 合法参数在流式 done 路径必须保持原样（不得被 _raw 包裹，避免污染正常工具调用）。
func TestResToAnthFuncArgsDoneValidJSONUnchanged(t *testing.T) {
	state := NewResponsesEventToAnthropicState()
	state.MessageStartSent = true
	state.ContentBlockOpen = true
	state.ContentBlockIndex = 0
	state.CurrentBlockType = "tool_use"
	state.CurrentToolName = "Bash"
	state.OutputIndexToBlockIdx = map[int]int{0: 0}

	events := ResponsesEventToAnthropicEvents(&ResponsesStreamEvent{
		Type:        "response.function_call_arguments.done",
		OutputIndex: 0,
		Arguments:   `{"command":"ls -la /tmp"}`,
	}, state)

	var partials []string
	for _, e := range events {
		if e.Type == "content_block_delta" && e.Delta != nil && e.Delta.Type == "input_json_delta" {
			partials = append(partials, e.Delta.PartialJSON)
		}
	}
	require.Len(t, partials, 1)
	assert.JSONEq(t, `{"command":"ls -la /tmp"}`, partials[0])
}
