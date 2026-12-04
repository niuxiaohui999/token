package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// stubMCWRepo 内存版 ModelContextWindowRepository。
type stubMCWRepo struct {
	items []ModelContextWindow
}

func (r *stubMCWRepo) List(ctx context.Context) ([]ModelContextWindow, error) { return r.items, nil }
func (r *stubMCWRepo) Upsert(ctx context.Context, model string, contextWindow int, maxOutputTokens *int) error {
	return nil
}
func (r *stubMCWRepo) Delete(ctx context.Context, model string) error { return nil }

func newTestMCWService(items ...ModelContextWindow) *ModelContextWindowService {
	return NewModelContextWindowService(&stubMCWRepo{items: items})
}

// countingMCWRepo 在 stubMCWRepo 基础上记录 List 调用次数（验证缓存命中）。
type countingMCWRepo struct {
	items []ModelContextWindow
	lists int
}

func (r *countingMCWRepo) List(ctx context.Context) ([]ModelContextWindow, error) {
	r.lists++
	return r.items, nil
}
func (r *countingMCWRepo) Upsert(ctx context.Context, model string, contextWindow int, maxOutputTokens *int) error {
	return nil
}
func (r *countingMCWRepo) Delete(ctx context.Context, model string) error { return nil }

// 未登记模型 → Skip，body 原样返回。
func TestEnforceChatCompletions_UnregisteredModelSkips(t *testing.T) {
	svc := newTestMCWService()
	body := []byte(`{"model":"unknown-model","messages":[{"role":"user","content":"hi"}]}`)
	newBody, verdict, err := svc.EnforceChatCompletions(body, "unknown-model")
	require.NoError(t, err)
	require.Equal(t, ContextWindowSkip, verdict)
	require.Equal(t, body, newBody)
}

// 注册了窗口但 body 无 messages → 估算失败 → Skip（绝不因预检误伤）。
func TestEnforceChatCompletions_MalformedBodySkips(t *testing.T) {
	svc := newTestMCWService(ModelContextWindow{Model: "qwen3.8-27b", ContextWindow: 262144})
	body := []byte(`{"model":"qwen3.8-27b","nope":true}`)
	_, verdict, err := svc.EnforceChatCompletions(body, "qwen3.8-27b")
	require.NoError(t, err)
	require.Equal(t, ContextWindowSkip, verdict)
}

// 输入单独超窗（哪怕 max_tokens 很小）→ TooLong，错误文案含模型名与窗口值。
// 窗口按实测估算值动态设置（BPE 合并让重复文本的 token 量不可预测）。
func TestEnforceChatCompletions_InputAloneTooLong(t *testing.T) {
	// 带递增编号的长文（数字防 BPE 过度合并）
	var b strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, "Section %04d: the quick brown fox %d jumps over the lazy dog near river bank %d while other animals watch closely. ", i, i, i)
	}
	body := []byte(`{"model":"tiny-model","messages":[{"role":"user","content":"` + b.String() + `"}],"max_tokens":16}`)
	est, err := EstimateChatInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 3000, "sanity: 估算应 > 3000，见 %d", est)

	// 窗口比估算输入还小 → 必然 TooLong
	window := est - 500
	svc := newTestMCWService(ModelContextWindow{Model: "tiny-model", ContextWindow: window})
	_, verdict, err := svc.EnforceChatCompletions(body, "tiny-model")
	require.Equal(t, ContextWindowTooLong, verdict)
	require.Error(t, err)
	require.Contains(t, err.Error(), "tiny-model")
	require.Contains(t, err.Error(), fmt.Sprintf("%d", window))
	require.Contains(t, err.Error(), "reduce the prompt length")
}

// 复现生产事故形态（2026-11-26 #2115）：harness 按「窗口 - 输入 + 1」推算
// max_tokens，总和超窗 1 个 token → 上游 400。预检应把 max_tokens 钳到窗口内。
// 窗口按实测估算值动态设置，避免 BPE 合并让 token 量不可预测。
func TestEnforceChatCompletions_HarnessOffByOneIsClamped(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"model":"qwen3.8-27b","messages":[{"role":"system","content":"You are a helpful coding assistant."},{"role":"user","content":"`)
	for i := 0; i < 1500; i++ {
		fmt.Fprintf(&b, "Chapter %04d: the quick brown fox %d jumps over the lazy dog near river bank %d while other animals watch closely and sleep. ", i, i, i)
	}
	b.WriteString(`"}],"stream":true,"max_tokens":1}`)
	body := []byte(b.String())

	est, err := EstimateChatInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 30000, "sanity: 估算应 > 3 万 token，见 %d", est)

	// 窗口给足余量（真实场景：输入 9 万 / 窗口 26 万）
	window := est * 2
	svc := newTestMCWService(ModelContextWindow{Model: "qwen3.8-27b", ContextWindow: window})

	// harness 形态：max_tokens = 窗口 - 输入 + 1（顶满窗口，上游多算 1 个即炸）
	bh, err := sjson.Set(string(body), "max_tokens", window-est+1)
	require.NoError(t, err)
	bodyHarness := []byte(bh)

	newBody, verdict, err := svc.EnforceChatCompletions(bodyHarness, "qwen3.8-27b")
	require.NoError(t, err)
	require.Equal(t, ContextWindowClamped, verdict)

	clamped := int(gjson.GetBytes(newBody, "max_tokens").Int())
	require.Less(t, clamped, window-est+1, "钳制后必须小于原请求")
	// 核心不变量：钳制后「缓冲估算 + 输出」仍落在窗口 - headroom 内
	require.LessOrEqual(t, est+est*10/100+512+clamped, window-contextWindowHeadroom(window))
	// 其余字段无损
	require.True(t, gjson.GetBytes(newBody, "stream").Bool())
	require.Equal(t, "qwen3.8-27b", gjson.GetBytes(newBody, "model").String())
}

// max_completion_tokens 同样被钳制。
func TestEnforceChatCompletions_MaxCompletionTokensClamped(t *testing.T) {
	const window = 8192
	svc := newTestMCWService(ModelContextWindow{Model: "m", ContextWindow: window})
	big := strings.Repeat("hello world foo bar baz qux ", 400) // ~7k 字符 ≈ 1.8k token
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"` + big + `"}],"max_completion_tokens":7000}`)
	newBody, verdict, err := svc.EnforceChatCompletions(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowClamped, verdict)
	clamped := int(gjson.GetBytes(newBody, "max_completion_tokens").Int())
	require.Less(t, clamped, 7000)
	require.LessOrEqual(t, clamped, window)
	require.False(t, gjson.GetBytes(newBody, "max_tokens").Exists(), "不应凭空多一个 max_tokens")
}

// 登记的 max_output_tokens 硬上限取 min。
func TestEnforceChatCompletions_MaxOutputHardCap(t *testing.T) {
	const window = 262144
	svc := newTestMCWService(ModelContextWindow{Model: "m", ContextWindow: window, MaxOutputTokens: intPtr(32768)})
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":100000}`)
	newBody, verdict, err := svc.EnforceChatCompletions(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowClamped, verdict)
	require.EqualValues(t, 32768, gjson.GetBytes(newBody, "max_tokens").Int())
}

// 请求在预算内 → OK，body 不变。
func TestEnforceChatCompletions_WithinBudgetUntouched(t *testing.T) {
	svc := newTestMCWService(ModelContextWindow{Model: "m", ContextWindow: 262144})
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"short prompt"}],"max_tokens":4096}`)
	newBody, verdict, err := svc.EnforceChatCompletions(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowOK, verdict)
	require.Equal(t, body, newBody)
}

// 未带 max_tokens → 不做钳制（只守输入侧），verdict OK。
func TestEnforceChatCompletions_NoMaxTokensOnlyInputGuarded(t *testing.T) {
	svc := newTestMCWService(ModelContextWindow{Model: "m", ContextWindow: 262144})
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"short"}]}`)
	_, verdict, err := svc.EnforceChatCompletions(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowOK, verdict)
}

// 模型名大小写不敏感。
func TestEnforceChatCompletions_ModelNameCaseInsensitive(t *testing.T) {
	svc := newTestMCWService(ModelContextWindow{Model: "qwen3.8-27b", ContextWindow: 262144})
	body := []byte(`{"model":"QWEN3.8-27B","messages":[{"role":"user","content":"short"}],"max_tokens":4096}`)
	_, verdict, err := svc.EnforceChatCompletions(body, "QWEN3.8-27B")
	require.NoError(t, err)
	require.Equal(t, ContextWindowOK, verdict)
}

// content parts 数组（多模态形态）与 tools 都计入估算。
func TestEstimateChatInputTokens_PartsAndTools(t *testing.T) {
	simple := []byte(`{"messages":[{"role":"user","content":"hello"}]}`)
	rich := []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"hello"},{"type":"text","text":" world"}]}],"tools":[{"type":"function","function":{"name":"get_weather","description":"a quite long tool description to make the json non-trivial in size","parameters":{"type":"object","properties":{}}}}]}`)
	simpleEst, err1 := EstimateChatInputTokens(simple)
	richEst, err2 := EstimateChatInputTokens(rich)
	require.NoError(t, err1)
	require.NoError(t, err2)
	require.Greater(t, richEst, simpleEst, "parts + tools 应比纯字符串估算更大")
}

// 估算失败（无 messages）返回 error。
func TestEstimateChatInputTokens_NoMessages(t *testing.T) {
	_, err := EstimateChatInputTokens([]byte(`{"model":"m"}`))
	require.Error(t, err)
}

// 缓存与 Refresh：Repo 只 List 一次；Refresh 后再次触库。
func TestModelContextWindowService_CacheAndRefresh(t *testing.T) {
	repo := &countingMCWRepo{items: []ModelContextWindow{{Model: "m", ContextWindow: 100}}}
	svc := NewModelContextWindowService(repo)

	_, ok1 := svc.Get(context.Background(), "m")
	_, ok2 := svc.Get(context.Background(), "m")
	require.True(t, ok1)
	require.True(t, ok2)
	require.Equal(t, 1, repo.lists, "TTL 内第二次 Get 走缓存")

	svc.Refresh()
	_, ok3 := svc.Get(context.Background(), "m")
	require.True(t, ok3)
	require.Equal(t, 2, repo.lists, "Refresh 后重新触库")
}

// Upsert/Delete 写后自动失效缓存。
func TestModelContextWindowService_WriteInvalidatesCache(t *testing.T) {
	repo := &countingMCWRepo{}
	svc := NewModelContextWindowService(repo)
	_, _ = svc.Get(context.Background(), "m") // 触库 1 次（空列表）
	require.Equal(t, 1, repo.lists)

	repo.items = []ModelContextWindow{{Model: "m", ContextWindow: 512}}
	require.NoError(t, svc.Upsert(context.Background(), "m", 512, nil))
	item, ok := svc.Get(context.Background(), "m") // 必须读到新值
	require.True(t, ok)
	require.Equal(t, 512, item.ContextWindow)

	require.NoError(t, svc.Delete(context.Background(), "m"))
}

// 服务为 nil repo 时全链路 Skip（wire 未装配的防御）。
func TestModelContextWindowService_NilRepoSkips(t *testing.T) {
	svc := NewModelContextWindowService(nil)
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"x"}],"max_tokens":1}`)
	_, verdict, err := svc.EnforceChatCompletions(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowSkip, verdict)
}

// 短文本下 1% headroom 的 1024 下限生效（避免小窗口模型 headroom 过小）。
func TestContextWindowHeadroom_Floor(t *testing.T) {
	require.Equal(t, 1024, contextWindowHeadroom(8192))   // 81 < 1024 → 1024
	require.Equal(t, 2621, contextWindowHeadroom(262144)) // 1%
}

// 复现生产事故形态（2026-11-26 20:40，/v1/messages 路径）：harness 按「窗口 - 输入 + 1」
// 推算 max_tokens（输入 198145 + 64000 = 262145 > 262144）→ 上游 litellm 400。
// 预检应把 max_tokens 钳到窗口内。窗口按实测估算值动态设置。
func TestEnforceMessages_HarnessOffByOneIsClamped(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"model":"qwen3.8-27b","stream":true,"max_tokens":1,`)
	b.WriteString(`"system":[{"type":"text","text":"You are a helpful coding assistant."}],`)
	b.WriteString(`"messages":[{"role":"user","content":[{"type":"text","text":"`)
	for i := 0; i < 1500; i++ {
		fmt.Fprintf(&b, "Chapter %04d: the quick brown fox %d jumps over the lazy dog near river bank %d while other animals watch closely and sleep. ", i, i, i)
	}
	b.WriteString(`"}]},`)
	b.WriteString(`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"search","input":{"q":"x"}}]},`)
	b.WriteString(`{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":"tool output payload"}]}]})`)
	b.WriteString(`,"tools":[{"name":"search","description":"search things","input_schema":{"type":"object","properties":{"q":{"type":"string"}}}}]}`)
	body := []byte(b.String())

	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 30000, "sanity: 估算应 > 3 万 token，见 %d", est)

	window := est * 2
	svc := newTestMCWService(ModelContextWindow{Model: "qwen3.8-27b", ContextWindow: window})

	// harness 形态：max_tokens = 窗口 - 输入 + 1
	bh, err := sjson.Set(string(body), "max_tokens", window-est+1)
	require.NoError(t, err)

	newBody, verdict, err := svc.EnforceMessages([]byte(bh), "qwen3.8-27b")
	require.NoError(t, err)
	require.Equal(t, ContextWindowClamped, verdict)

	clamped := int(gjson.GetBytes(newBody, "max_tokens").Int())
	require.Less(t, clamped, window-est+1, "钳制后必须小于原请求")
	require.LessOrEqual(t, est+est*10/100+512+clamped, window-contextWindowHeadroom(window))
	// 其余字段无损
	require.True(t, gjson.GetBytes(newBody, "stream").Bool())
	require.Equal(t, "qwen3.8-27b", gjson.GetBytes(newBody, "model").String())
}

// /v1/messages 输入单独超窗 → TooLong（与 chat 路径同文案）。
func TestEnforceMessages_InputAloneTooLong(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, "Section %04d: the quick brown fox %d jumps over the lazy dog near river bank %d while other animals watch closely. ", i, i, i)
	}
	body := []byte(`{"model":"tiny-model","max_tokens":16,"messages":[{"role":"user","content":"` + b.String() + `"}]}`)
	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 3000, "sanity: 估算应 > 3000，见 %d", est)

	window := est - 500
	svc := newTestMCWService(ModelContextWindow{Model: "tiny-model", ContextWindow: window})
	_, verdict, err := svc.EnforceMessages(body, "tiny-model")
	require.Equal(t, ContextWindowTooLong, verdict)
	require.Error(t, err)
	require.Contains(t, err.Error(), "tiny-model")
}

// /v1/messages 未带 max_tokens（罕见但合法）→ 只做输入保护，输出预算不钳制。
func TestEnforceMessages_NoMaxTokensOnlyInputGuarded(t *testing.T) {
	svc := newTestMCWService(ModelContextWindow{Model: "m", ContextWindow: 100000})
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
	newBody, verdict, err := svc.EnforceMessages(body, "m")
	require.NoError(t, err)
	require.Equal(t, ContextWindowOK, verdict)
	require.Equal(t, body, newBody)
}

// 估算口径：system（数组形式）、text block、tool_result、tool_use 都计入。
func TestEstimateMessagesInputTokens_SystemAndToolResult(t *testing.T) {
	body := []byte(`{
		"system":[{"type":"text","text":"system prompt abcdef"}],
		"messages":[
			{"role":"user","content":[{"type":"text","text":"user hello world"}]},
			{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"f","input":{"a":1}}]},
			{"role":"user","content":[{"type":"tool_result","content":"tool result text here"}]}
		]
	}`)
	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 0)
	// 与「只算 messages 的 user 文本」相比，必须把 system + tool_result 也算进来
	estOnlyUser, err := EstimateMessagesInputTokens([]byte(`{"messages":[{"role":"user","content":"user hello world"}]}`))
	require.NoError(t, err)
	require.Greater(t, est, estOnlyUser, "system 与 tool_result 必须计入估算")
}

// 回归（0.6.76 生产事故）：assistant 历史里的 tool_use.input 必须计入估算。
// 修复前 messageBlockText 对 tool_use 返回空串，6 轮 Write 会话平台估算 3,451
// 而上游实吃 54,763（漏算 93.7%），预检形同虚设，请求直撞上游 400。
func TestEstimateMessagesInputTokens_ToolUseInputCounted(t *testing.T) {
	// ~4.5KB 的文件正文，模拟一次 Write 工具调用的参数
	payload := strings.Repeat("func handler(w http.ResponseWriter, r *http.Request) { log.Println(\"req\") }\n", 60)
	withInput := fmt.Sprintf(`{"messages":[
		{"role":"user","content":"write the file"},
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"/a.go","content":%q}}]}
	]}`, payload)
	emptyInput := `{"messages":[
		{"role":"user","content":"write the file"},
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Write","input":{}}]}
	]}`
	estWith, err := EstimateMessagesInputTokens([]byte(withInput))
	require.NoError(t, err)
	estEmpty, err := EstimateMessagesInputTokens([]byte(emptyInput))
	require.NoError(t, err)
	require.Greater(t, estWith-estEmpty, 500,
		"tool_use.input 必须计入估算，实得差值 %d（≈0 说明又漏算了）", estWith-estEmpty)
}

// 回归：6 轮工具写文件的长会话，估算量级必须体现实质内容。
// 这条守的是「量级」而不是精确值——修复前整段 tool_use 都被跳过，估算只有几百。
func TestEstimateMessagesInputTokens_ToolUseSessionMagnitude(t *testing.T) {
	chunk := strings.Repeat("func handler(w http.ResponseWriter, r *http.Request) { log.Println(\"req\") }\n", 100) // ~7.2KB
	var b strings.Builder
	b.WriteString(`{"system":"You are a coding agent.","messages":[{"role":"user","content":"build the service"}`)
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&b, `,{"role":"assistant","content":[{"type":"tool_use","id":"t%d","name":"Write","input":{"file_path":"/pkg/file%d.go","content":%q}}]}`, i, i, chunk)
		fmt.Fprintf(&b, `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":"file written"}]}`, i)
	}
	b.WriteString(`]}`)
	est, err := EstimateMessagesInputTokens([]byte(b.String()))
	require.NoError(t, err)
	require.Greater(t, est, 8000,
		"6 轮 ~7KB 写入应估算出 >8000 token，实得 %d（几百 = tool_use.input 又漏算了）", est)
}

// 回归：OpenAI 协议下 assistant 的 tool_calls[].function.arguments 必须计入
// （它等价于 Anthropic 的 tool_use.input）。
func TestEstimateChatInputTokens_ToolCallArgumentsCounted(t *testing.T) {
	payload := strings.Repeat("const value = compute(input, options, context);\n", 80) // ~4KB
	argsJSON := `{"path":"/a.ts","content":"` + payload + `"}`
	body := []byte(fmt.Sprintf(`{"messages":[
		{"role":"user","content":"refactor"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"write_file","arguments":%q}}]}
	]}`, argsJSON))
	est, err := EstimateChatInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 800, "tool_calls.arguments 必须计入估算，实得 %d", est)
}

// 回归：图片按固定值折算，绝不展开 base64 —— 否则 100KB base64 会被算成几万假 token，
// 把正常的多模态请求直接判成 TooLong。
func TestEstimateMessagesInputTokens_ImageFoldedNotExpanded(t *testing.T) {
	bigB64 := strings.Repeat("iVBORw0KGgoAAAANSUhEUg", 5000) // ~100KB base64
	body := []byte(fmt.Sprintf(`{"messages":[{"role":"user","content":[
		{"type":"image","source":{"type":"base64","media_type":"image/png","data":%q}},
		{"type":"text","text":"what is this"}
	]}]}`, bigB64))
	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.GreaterOrEqual(t, est, contextWindowImageTokens, "图片应按 %d token 折算", contextWindowImageTokens)
	require.Less(t, est, contextWindowImageTokens+500,
		"base64 不得被展开 tokenize，实得 %d（>2000 说明展开算了假 token）", est)
}

// 回归：tool_result 内嵌图片同样折算（截图类工具的常见形态）。
func TestEstimateMessagesInputTokens_ToolResultImageCounted(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":[
		{"type":"tool_result","tool_use_id":"t1","content":[
			{"type":"text","text":"screenshot"},
			{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}
		]}
	]}]}`)
	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.GreaterOrEqual(t, est, contextWindowImageTokens, "tool_result 内嵌图片也要折算，实得 %d", est)
}

// 回归：thinking 块计入（Anthropic 在 tool-use 循环里回传带 signature 的 thinking，上游计入输入）。
func TestEstimateMessagesInputTokens_ThinkingCounted(t *testing.T) {
	thought := strings.Repeat("Let me check the failing test and trace the handler path. ", 40)
	body := []byte(fmt.Sprintf(`{"messages":[
		{"role":"assistant","content":[{"type":"thinking","thinking":%q,"signature":"sig"}]}
	]}`, thought))
	est, err := EstimateMessagesInputTokens(body)
	require.NoError(t, err)
	require.Greater(t, est, 300, "thinking 必须计入估算，实得 %d", est)
}
