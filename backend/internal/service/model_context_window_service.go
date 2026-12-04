package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"github.com/tiktoken-go/tokenizer"
	"go.uber.org/zap"
)

// ModelContextWindow 是「模型上下文窗口登记」的一行记录（表 model_context_windows，迁移 261）。
type ModelContextWindow struct {
	Model           string    `json:"model"`
	ContextWindow   int       `json:"context_window"`
	MaxOutputTokens *int      `json:"max_output_tokens"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ModelContextWindowRepository 模型上下文窗口登记仓储（热路径只读 List，管理端低频写）。
type ModelContextWindowRepository interface {
	List(ctx context.Context) ([]ModelContextWindow, error)
	Upsert(ctx context.Context, model string, contextWindow int, maxOutputTokens *int) error
	Delete(ctx context.Context, model string) error
}

// 预检判定结果。
type ContextWindowVerdict int

const (
	// ContextWindowSkip 模型未登记窗口（或估算失败）——不改请求、不拦截，保持现状。
	ContextWindowSkip ContextWindowVerdict = iota
	// ContextWindowOK 登记了窗口但请求无需调整。
	ContextWindowOK
	// ContextWindowClamped max_tokens 被钳制（EnforceChatCompletions 返回的 newBody 已改写）。
	ContextWindowClamped
	// ContextWindowTooLong 输入单独就超窗口——只能 400。
	ContextWindowTooLong
)

// ModelContextWindowService 提供模型上下文窗口的热路径查询（带 60s 内存缓存）
// 与 ChatCompletions 预检（本地估算输入 token + max_tokens 钳制）。
//
// 设计约束：
//   - 热路径零上游请求、零 DB 抖动——估算用本地 tiktoken（与 count_tokens 本地估算同口径），
//     窗口数据走内存缓存（TTL 60s，管理端保存后主动失效）；
//   - 一切不确定都退化为 Skip：模型未登记、body 解析失败、估算失败——宁可不检查，
//     绝不因预检本身把能成功的请求拦下来。
type ModelContextWindowService struct {
	repo ModelContextWindowRepository

	mu       sync.RWMutex
	cache    map[string]ModelContextWindow
	loadedAt time.Time
	ttl      time.Duration
}

// NewModelContextWindowService 创建服务（repo 为 nil 时所有查询返回 Skip，等价于关闭预检）。
func NewModelContextWindowService(repo ModelContextWindowRepository) *ModelContextWindowService {
	return &ModelContextWindowService{
		repo:  repo,
		ttl:   60 * time.Second,
		cache: map[string]ModelContextWindow{},
	}
}

// contextWindowEstimateOverhead 输入估算的保守缓冲：本地 tiktoken 与上游真实
// tokenizer（qwen 系为自家 BPE）存在系统性偏差，且 JSON 结构化消息的 role 标记、
// 采样参数等不含量词开销。10% + 512 在 9 万 token 量级给出 ~1 万 token 余量，
// 足以覆盖偏差而不致把可用窗口白白让掉。
const contextWindowEstimateOverheadPct = 10
const contextWindowEstimateOverheadFlat = 512

// contextWindowHeadroom 钳制后仍要为上游保留的最小输出余量（token）：
// 上游对「输入+输出」的统计与本地估算不可能完全一致，必须留一条安全缝。
func contextWindowHeadroom(window int) int {
	pct := window / 100 // 1%
	if pct < 1024 {
		pct = 1024
	}
	return pct
}

// Get 返回模型的窗口登记；ok=false 表示未登记（调用方应跳过预检）。
func (s *ModelContextWindowService) Get(ctx context.Context, model string) (ModelContextWindow, bool) {
	if s == nil || s.repo == nil {
		return ModelContextWindow{}, false
	}
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return ModelContextWindow{}, false
	}

	s.mu.RLock()
	if time.Since(s.loadedAt) < s.ttl {
		item, ok := s.cache[key]
		s.mu.RUnlock()
		return item, ok
	}
	s.mu.RUnlock()

	items, err := s.repo.List(ctx)
	if err != nil {
		// DB 抖动：沿用旧缓存（哪怕过期）而不是整体关闭预检或把错误抛上热路径。
		logger.L().Warn("model_context_window.list_failed", zap.Error(err))
		s.mu.RLock()
		item, ok := s.cache[key]
		s.mu.RUnlock()
		return item, ok
	}
	fresh := make(map[string]ModelContextWindow, len(items))
	for _, it := range items {
		fresh[it.Model] = it
	}
	s.mu.Lock()
	s.cache = fresh
	s.loadedAt = time.Now()
	s.mu.Unlock()

	item, ok := fresh[key]
	return item, ok
}

// Refresh 管理端写操作后调用：立即失效缓存，让下一次热路径查询读到新值。
func (s *ModelContextWindowService) Refresh() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.loadedAt = time.Time{}
	s.mu.Unlock()
}

// List 管理端列表。
func (s *ModelContextWindowService) List(ctx context.Context) ([]ModelContextWindow, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	return s.repo.List(ctx)
}

// Upsert 管理端保存（同时失效缓存）。
func (s *ModelContextWindowService) Upsert(ctx context.Context, model string, contextWindow int, maxOutputTokens *int) error {
	if s == nil || s.repo == nil {
		return fmt.Errorf("model context window service unavailable")
	}
	if err := s.repo.Upsert(ctx, model, contextWindow, maxOutputTokens); err != nil {
		return err
	}
	s.Refresh()
	return nil
}

// Delete 管理端删除（同时失效缓存）。
func (s *ModelContextWindowService) Delete(ctx context.Context, model string) error {
	if s == nil || s.repo == nil {
		return fmt.Errorf("model context window service unavailable")
	}
	if err := s.repo.Delete(ctx, model); err != nil {
		return err
	}
	s.Refresh()
	return nil
}

// EnforceChatCompletions 对 OpenAI ChatCompletions 请求体做上下文窗口预检。
//
// 返回：
//   - newBody：Clamped 时为重写 max_tokens 后的新 body（其余判定下与入参相同）；
//   - verdict：判定结果；
//   - err：仅 TooLong 时非 nil，错误文案即对客 400 的 message。
//
// 钳制规则（window = 登记窗口，est = 本地估算输入 token，headroom = max(1024, 1%窗口)）：
//  1. est + headroom > window                → TooLong（输入单独超窗，怎么调 max_tokens 都没救）。
//     注意这里用**未加缓冲**的 est 判定：本地 tiktoken 与上游 tokenizer 有 ±10% 级偏差，
//     加缓冲后判定会把「上游其实能接」的边缘请求误杀成 400；缓冲只用于钳制上限（保守方向）。
//  2. max_tokens 存在且 est×1.1+512 + mt > window - headroom → 钳制 mt = window - est×1.1 - 512 - headroom；
//     若登记了 max_output_tokens 硬上限，再取 min
//  3. 其余 → OK / Skip
func (s *ModelContextWindowService) EnforceChatCompletions(body []byte, model string) ([]byte, ContextWindowVerdict, error) {
	item, ok := s.Get(context.Background(), model)
	if !ok || item.ContextWindow <= 0 {
		return body, ContextWindowSkip, nil
	}
	est, err := EstimateChatInputTokens(body)
	if err != nil {
		return body, ContextWindowSkip, nil
	}
	// 取客户端声明的输出预算：max_tokens 优先，其次 max_completion_tokens。
	var mtKey string
	var mt int
	if v := gjson.GetBytes(body, "max_tokens"); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
		mtKey, mt = "max_tokens", int(v.Int())
	} else if v := gjson.GetBytes(body, "max_completion_tokens"); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
		mtKey, mt = "max_completion_tokens", int(v.Int())
	}
	return s.applyWindowVerdict(body, model, item, est, mt, mtKey)
}

// EnforceMessages 对 Anthropic Messages（/v1/messages）请求体做上下文窗口预检。
// 输出预算字段固定为 max_tokens（Anthropic 协议必填）；输入口径见 EstimateMessagesInputTokens。
//
// 0.6.75：0.6.73 的预检只挂在 /v1/chat/completions 两条处理路径上，11-26 生产发现同类
// harness 客户端（max_tokens = 窗口 − 输入 + 1）走 /v1/messages 直撞上游 litellm 400，补此入口。
// 返回语义与 EnforceChatCompletions 完全一致。
func (s *ModelContextWindowService) EnforceMessages(body []byte, model string) ([]byte, ContextWindowVerdict, error) {
	item, ok := s.Get(context.Background(), model)
	if !ok || item.ContextWindow <= 0 {
		return body, ContextWindowSkip, nil
	}
	est, err := EstimateMessagesInputTokens(body)
	if err != nil {
		return body, ContextWindowSkip, nil
	}
	var mt int
	if v := gjson.GetBytes(body, "max_tokens"); v.Exists() && v.Type == gjson.Number && v.Int() > 0 {
		mt = int(v.Int())
	}
	return s.applyWindowVerdict(body, model, item, est, mt, "max_tokens")
}

// applyWindowVerdict 是 EnforceChatCompletions / EnforceMessages 共用的判定核心
// （规则注释见 EnforceChatCompletions）。mtKey 为空或 mt<=0 表示无输出预算可钳制。
func (s *ModelContextWindowService) applyWindowVerdict(body []byte, model string, item ModelContextWindow, est int, mt int, mtKey string) ([]byte, ContextWindowVerdict, error) {
	estBuffered := est + est*contextWindowEstimateOverheadPct/100 + contextWindowEstimateOverheadFlat
	headroom := contextWindowHeadroom(item.ContextWindow)

	if est+headroom > item.ContextWindow {
		return body, ContextWindowTooLong, fmt.Errorf(
			"prompt too long: estimated input %d tokens exceeds %s context window of %d tokens; reduce the prompt length",
			est, model, item.ContextWindow)
	}
	if mtKey == "" || mt <= 0 {
		return body, ContextWindowOK, nil
	}

	maxCap := item.ContextWindow - estBuffered - headroom
	if item.MaxOutputTokens != nil && *item.MaxOutputTokens < maxCap {
		maxCap = *item.MaxOutputTokens
	}
	if maxCap < 1 {
		return body, ContextWindowTooLong, fmt.Errorf(
			"prompt too long: estimated input %d tokens leaves no output budget within %s context window of %d tokens; reduce the prompt length",
			est, model, item.ContextWindow)
	}
	if mt <= maxCap {
		return body, ContextWindowOK, nil
	}

	nb, serr := sjson.Set(string(body), mtKey, maxCap)
	if serr != nil {
		// 重写失败属于极端情况：原样放行，绝不能因预检把能成功的请求拦下。
		logger.L().Warn("gateway.context_window_clamp_failed", zap.Error(serr))
		return body, ContextWindowOK, nil
	}
	newBody := []byte(nb)
	logger.L().Info("gateway.context_window_clamped",
		zap.String("model", model),
		zap.Int("estimated_input_tokens", est),
		zap.Int("requested_max_tokens", mt),
		zap.Int("clamped_max_tokens", maxCap),
		zap.Int("context_window", item.ContextWindow))
	return newBody, ContextWindowClamped, nil
}

// EstimateChatInputTokens 本地估算 OpenAI ChatCompletions 请求的输入 token 数
// （tiktoken o200k_base，与 count_tokens 本地估算同口径；不发任何上游请求）。
//
// 口径：messages 逐条计 content（字符串或 content parts，块计量见 addContentBlockTokens）
// + assistant 消息的 tool_calls[].function.arguments（工具调用参数，长会话主因）
// + 每条 4 token 的 role 标记开销；tools/tool_choice 按原始 JSON 计（工具定义是大头，必须算）。
// 不含采样参数等小开销——由 applyWindowVerdict 的缓冲项覆盖。
func EstimateChatInputTokens(body []byte) (int, error) {
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	if err != nil {
		return 0, err
	}
	count := func(text string) (int, error) {
		if strings.TrimSpace(text) == "" {
			return 0, nil
		}
		return codec.Count(text)
	}

	msgs := gjson.GetBytes(body, "messages")
	if !msgs.Exists() || !msgs.IsArray() {
		return 0, fmt.Errorf("chat completions body has no messages array")
	}
	total := 0
	for _, m := range msgs.Array() {
		total += 4 // role 标记 + 分隔符开销（OpenAI 系每条约 4 token）

		// assistant 历史里的工具调用（OpenAI 协议里对应 Anthropic 的 tool_use）：
		// arguments 是 JSON 字符串，上游会原样拼进 prompt。0.6.76 前完全没算。
		if tcs := m.Get("tool_calls"); tcs.IsArray() {
			for _, tc := range tcs.Array() {
				total += 4 // id / type / function.name 标记开销
				args := tc.Get("function.arguments")
				var text string
				switch {
				case args.Type == gjson.String:
					text = args.Str
				case args.Type == gjson.JSON: // 非标准但可跑：arguments 直接给对象
					text = args.Raw
				}
				n, err := count(text)
				if err != nil {
					return 0, err
				}
				total += n
			}
		}

		// 推理模型回传的思维链（vLLM/qwen 系的 reasoning_content）。部分客户端会把它
		// 一并回传，上游是否计入取决于 chat template；这里按「计入」保守处理——
		// 少算会直撞上游 400，多算只是把 max_tokens 钳得略紧，代价小得多。
		if rc := m.Get("reasoning_content"); rc.Type == gjson.String {
			n, err := count(rc.Str)
			if err != nil {
				return 0, err
			}
			total += n
		}

		content := m.Get("content")
		if content.Type == gjson.String {
			n, err := count(content.Str)
			if err != nil {
				return 0, err
			}
			total += n
		} else if content.IsArray() {
			for _, part := range content.Array() {
				n, err := addContentBlockTokens(part, count)
				if err != nil {
					return 0, err
				}
				total += n
			}
		}
	}
	for _, path := range []string{"tools", "tool_choice", "functions", "function_call"} {
		if v := gjson.GetBytes(body, path); v.Exists() && v.Type == gjson.JSON {
			n, err := codec.Count(v.Raw)
			if err != nil {
				return 0, err
			}
			total += n
		}
	}
	return total, nil
}

// EstimateMessagesInputTokens 本地估算 Anthropic Messages 请求的输入 token 数
// （tiktoken o200k_base，与 chat 口径一致；不发任何上游请求）。
//
// 口径：顶层 system（字符串或 block 数组）+ messages 逐条 content
// （字符串 / text / tool_use / tool_result / thinking / image，块计量统一走
// addContentBlockTokens）+ 每条 4 token 的 role 标记开销；顶层 tools/tool_choice
// 按原始 JSON 计（工具定义是大头，必须算）。
//
// 0.6.76 修：tool_use 与 image 此前不计。前者是长会话最大的一块（写文件参数），
// 漏算导致 precheck 形同虚设、请求直撞上游 400；后者按 src 里的图片上限折算，
// 绝不展开 base64。
func EstimateMessagesInputTokens(body []byte) (int, error) {
	codec, err := tokenizer.Get(tokenizer.O200kBase)
	if err != nil {
		return 0, err
	}
	count := func(text string) (int, error) {
		if strings.TrimSpace(text) == "" {
			return 0, nil
		}
		return codec.Count(text)
	}

	total := 0
	if sys := gjson.GetBytes(body, "system"); sys.Exists() {
		if sys.Type == gjson.String {
			n, err := count(sys.Str)
			if err != nil {
				return 0, err
			}
			total += n
		} else if sys.IsArray() {
			for _, part := range sys.Array() {
				var text string
				if part.Type == gjson.String {
					text = part.Str
				} else if t := part.Get("text"); t.Exists() {
					text = t.Str
				}
				n, err := count(text)
				if err != nil {
					return 0, err
				}
				total += n
			}
		}
	}
	msgs := gjson.GetBytes(body, "messages")
	if !msgs.Exists() || !msgs.IsArray() {
		return 0, fmt.Errorf("messages body has no messages array")
	}
	for _, m := range msgs.Array() {
		total += 4 // role 标记 + 分隔符开销（与 chat 口径一致）
		content := m.Get("content")
		switch {
		case content.Type == gjson.String:
			n, err := count(content.Str)
			if err != nil {
				return 0, err
			}
			total += n
		case content.IsArray():
			for _, part := range content.Array() {
				n, err := addContentBlockTokens(part, count)
				if err != nil {
					return 0, err
				}
				total += n
			}
		}
	}
	for _, path := range []string{"tools", "tool_choice"} {
		if v := gjson.GetBytes(body, path); v.Exists() && v.Type == gjson.JSON {
			n, err := codec.Count(v.Raw)
			if err != nil {
				return 0, err
			}
			total += n
		}
	}
	return total, nil
}

// contextWindowImageTokens 单张图片的输入 token 折算值。
//
// 上游按像素切块折算，Anthropic 官方口径约 (宽×高)/750、上限约 1600 token/图，
// OpenAI high detail 同量级，这里一律取上限（保守方向）。
// 关键：绝不展开 base64/data URL 去 tokenize——一段 1MB 的 base64 会被 tiktoken
// 算成十几万假 token，直接把正常请求判成 TooLong。
const contextWindowImageTokens = 1600

// imageContentBlock 判断 content block 是否为图片：
// Anthropic 的 image，OpenAI 的 image_url / input_image。
func imageContentBlock(part gjson.Result) bool {
	if part.Type != gjson.JSON {
		return false
	}
	switch part.Get("type").Str {
	case "image", "image_url", "input_image":
		return true
	}
	// 少数客户端省略 type 只给字段。
	return part.Get("image_url").Exists()
}

// addContentBlockTokens 累加单个 content block 的输入 token（tool_result 内嵌块递归）。
//
// 计量口径（0.6.76 修）：
//   - 纯字符串 / text block → 文本本身；
//   - tool_use block → input（JSON 对象序列化后的原文）。**长会话里最大的一块**：
//     写文件内容、打补丁的 old/new 字符串全在 input 里。0.6.76 前此块返回空串，
//     实测 6 轮 Write 会话平台估算 3,451 而上游实吃 54,763，漏算 93.7%，
//     约 27 轮后必然撞上游 400——这就是「加了窗口容忍仍报错」的根因；
//   - tool_result block → 递归其 content（字符串或 block 数组，可含图片）；
//   - image block → 固定 contextWindowImageTokens，不展开 base64；
//   - thinking block → thinking 字段：Anthropic 回传历史 thinking（带 signature 的
//     tool-use 循环）时上游确实计入输入，必须算；
//   - 其余（redacted_thinking / document / audio 等）→ 0，暂不计量。
func addContentBlockTokens(part gjson.Result, count func(string) (int, error)) (int, error) {
	if part.Type == gjson.String {
		return count(part.Str)
	}
	if part.Type != gjson.JSON {
		return 0, nil
	}
	if imageContentBlock(part) {
		return contextWindowImageTokens, nil
	}
	switch part.Get("type").Str {
	case "tool_use":
		in := part.Get("input")
		switch {
		case in.Type == gjson.JSON:
			return count(in.Raw)
		case in.Type == gjson.String: // 非标准但可跑：input 被写成字符串
			return count(in.Str)
		}
		return 0, nil
	case "tool_result":
		c := part.Get("content")
		switch {
		case c.Type == gjson.String:
			return count(c.Str)
		case c.IsArray():
			total := 0
			for _, sub := range c.Array() {
				n, err := addContentBlockTokens(sub, count)
				if err != nil {
					return 0, err
				}
				total += n
			}
			return total, nil
		}
		return 0, nil
	case "thinking":
		if t := part.Get("thinking"); t.Exists() && t.Type == gjson.String {
			return count(t.Str)
		}
		return 0, nil
	}
	if t := part.Get("text"); t.Exists() && t.Type == gjson.String {
		return count(t.Str)
	}
	return 0, nil
}
