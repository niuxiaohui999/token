package securityaudit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// 「客户端预置文本」段级豁免。
//
// 背景（2026-11-16）：0.6.17 已按 role 豁免 system / developer，但 AI 编码工具
// （Claude Code 的 /security-review 之类的子 agent）会把上万字符的固定说明书
// 当成 **user 消息** 发送。护栏按词匹配把「Refuse destructive techniques,
// DoS attacks, supply chain compromise」判成 critical/Block，10 天积压 1637 条
// 纯误报（类别全是 non_violent_illegal_acts）。role 豁免对这类 payload 无效。
//
// 这里只用一条可观测事实判断：**同一用户的同一段长文本在多次请求里逐字重复**。
// 真实对话输入几乎不会整段复现，而客户端预置的说明书每轮都会重新发一遍。
// 因此做法是「段级」的：把长文本按空行切成段，逐段按内容哈希计数，
// 只有上一次请求里已经出现过的段，才从本轮送审文本里剔除；首次出现一律照审。
//
// 三条设计取舍：
//  1. 不做词表/语义判断 —— 词表必然误伤安全类文案，这正是本次事故的成因。
//  2. 作用域按用户隔离（user_id，缺省退化到 api_key_id）。跨用户重复不豁免，
//     否则别人发过的文本可以替攻击者"洗白"。
//  3. 命中阈值 >= 2（即本请求之前出现过），且每段独立判断。攻击者往预置文本
//     后面追加越狱段落时，新增段落没有历史计数，依旧会被送审。
//
// 关闭方式：环境变量 STF_PROMPT_AUDIT_PRESET_SKIP=0（重启服务生效）。
const (
	PresetKeyPrefix = "stf:prompt_audit:preset:"

	presetSkipEnvKey = "STF_PROMPT_AUDIT_PRESET_SKIP"

	// presetChunkMinRunes 低于此长度的段不参与重复计数：短句重复的偶然性太高，
	// 且它们本身不是「上万字符说明书」这类误报的来源。
	presetChunkMinRunes = 256
	// presetChunkMaxRunes 与默认 InputLimit 对齐：一段超过这个长度就硬切，
	// 避免单段哈希把整篇文本绑成一个不可分割的单位。
	presetChunkMaxRunes = 4000
	// presetRecordTTL 是计数器存活时长。客户端预置文本在会话期内反复出现，
	// 48 小时足以覆盖连续两天的工作；再长没有收益，只是把 Redis 内存耗在
	// 一次性长文本上（线上 Redis 有 256MB / noeviction 上限）。
	presetRecordTTL = 48 * time.Hour
	// presetMaxFingerprints 单次请求最多登记多少段。超长 transcript（72 轮）
	// 会产生上百个段，截断既控内存也控单次 MGET 的耗时；预置文本通常在最前面，
	// 按会话顺序截断不影响命中。
	presetMaxFingerprints = 256
)

// presetDetector 维护「文本段 -> 出现次数」。拆成读/写两个方法而不是一个
// 「读并自增」，是因为两个调用方的语义不同：
//   - 异步审计：请求已经返回给客户端，登记它的文本是安全的；
//   - 阻塞审计：只有在判定放行之后才可以登记，否则攻击者只要先被拦一次、
//     再原样重发一次，第二次就会因为"已出现过"而被豁免。
//
// 任一方法失败时调用方按「无历史」处理，即全部送审（fail-closed）。
type presetDetector interface {
	Known(ctx context.Context, scope string, fingerprints []string) (map[string]struct{}, error)
	Record(ctx context.Context, scope string, fingerprints []string) error
}

// presetStats 是本轮剔除的统计，仅用于日志观测，不进入快照。
type presetStats struct {
	Chunks   int  // 被剔除的段数
	Segments int  // 因整段都被剔除而消失的条数
	Degraded bool // 计数器不可用，本轮未做豁免
}

func (s presetStats) Empty() bool { return s.Chunks == 0 && s.Segments == 0 && !s.Degraded }

// RedisPresetDetector 用 Redis 计数，key 为「作用域 + 段指纹」。
type RedisPresetDetector struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisPresetDetector(client *redis.Client) *RedisPresetDetector {
	return &RedisPresetDetector{client: client, ttl: presetRecordTTL}
}

func (d *RedisPresetDetector) Known(ctx context.Context, scope string, fingerprints []string) (map[string]struct{}, error) {
	if d == nil || d.client == nil || scope == "" || len(fingerprints) == 0 {
		return nil, nil
	}
	unique := dedupeFingerprints(fingerprints)
	keys := make([]string, len(unique))
	for index, fingerprint := range unique {
		keys[index] = presetRecordKey(scope, fingerprint)
	}
	counts, err := d.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	known := make(map[string]struct{}, len(unique))
	for index, count := range counts {
		// 计数只由"已经放行过的请求"写入，所以 >= 1 就代表此前出现过。
		if occurrences, ok := count.(string); ok && occurrences != "" {
			known[unique[index]] = struct{}{}
		}
	}
	return known, nil
}

func (d *RedisPresetDetector) Record(ctx context.Context, scope string, fingerprints []string) error {
	if d == nil || d.client == nil || scope == "" || len(fingerprints) == 0 {
		return nil
	}
	unique := dedupeFingerprints(fingerprints)
	pipe := d.client.Pipeline()
	for _, fingerprint := range unique {
		key := presetRecordKey(scope, fingerprint)
		pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, d.ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// dedupeFingerprints 去掉同一条请求内的重复段：否则一次请求就能把计数顶到
// 阈值，等于自己证明自己是"预置文本"。
func dedupeFingerprints(fingerprints []string) []string {
	unique := make([]string, 0, len(fingerprints))
	seen := make(map[string]struct{}, len(fingerprints))
	for _, fingerprint := range fingerprints {
		if _, duplicate := seen[fingerprint]; duplicate {
			continue
		}
		seen[fingerprint] = struct{}{}
		unique = append(unique, fingerprint)
	}
	return unique
}

func presetRecordKey(scope, fingerprint string) string {
	return PresetKeyPrefix + scope + ":" + fingerprint
}

// presetScope 隔离计数作用域。匿名流量（无 user / api key）返回空串，
// 表示不做豁免 —— 没有稳定身份就无法证明"同一调用方反复发送"。
func presetScope(req Request) string {
	if req.UserID > 0 {
		return "u" + strconv.FormatInt(req.UserID, 10)
	}
	if req.APIKeyID > 0 {
		return "k" + strconv.FormatInt(req.APIKeyID, 10)
	}
	return ""
}

func presetFingerprint(chunk string) string {
	sum := sha256.Sum256([]byte(chunk))
	return hex.EncodeToString(sum[:16])
}

// presetChunks 把一条消息正文按空行切成可计数的段。
// 返回的是原文的子串（已 trim），调用方据此从原文里做定点删除，
// 从而保留未命中的短行与真正的对话内容。
func presetChunks(text string) []string {
	normalized := normalizeNewlines(text)
	if strings.TrimSpace(normalized) == "" {
		return nil
	}
	paragraphs := strings.Split(normalized, "\n\n")
	chunks := make([]string, 0, len(paragraphs))
	for _, paragraph := range paragraphs {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if utf8Len(paragraph) <= presetChunkMaxRunes {
			if utf8Len(paragraph) >= presetChunkMinRunes {
				chunks = append(chunks, paragraph)
			}
			continue
		}
		// 超长段落（无空行的整篇）按固定宽度硬切，切点固定所以跨请求稳定。
		runes := []rune(paragraph)
		for start := 0; start < len(runes); start += presetChunkMaxRunes {
			end := start + presetChunkMaxRunes
			if end > len(runes) {
				end = len(runes)
			}
			if end-start >= presetChunkMinRunes {
				chunks = append(chunks, string(runes[start:end]))
			}
		}
	}
	return chunks
}

// presetResult 把「剔除统计」与「本轮登记所需的指纹」一起带给调用方。
// 登记时机由调用方决定：异步路径立刻登记，阻塞路径只在放行后登记。
type presetResult struct {
	Stats        presetStats
	Scope        string
	Fingerprints []string
}

// stripPresetSegments 返回剔除「历史已出现的预置段」之后的段列表。
// 检测器不可用时原样返回（fail-closed：宁可多审，不可漏审）。
func stripPresetSegments(ctx context.Context, detector presetDetector, req Request, segments []promptSegment) ([]promptSegment, presetResult) {
	outcome := presetResult{}
	scope := presetScope(req)
	if detector == nil || scope == "" || len(segments) == 0 {
		return segments, outcome
	}
	perSegment := make([][]string, len(segments))
	fingerprints := make([]string, 0, len(segments)*4)
	for index, segment := range segments {
		chunks := presetChunks(segment.text)
		if len(chunks) == 0 {
			continue
		}
		perSegment[index] = chunks
		for _, chunk := range chunks {
			fingerprints = append(fingerprints, presetFingerprint(chunk))
		}
	}
	if len(fingerprints) == 0 {
		return segments, outcome
	}
	if len(fingerprints) > presetMaxFingerprints {
		fingerprints = fingerprints[:presetMaxFingerprints]
	}
	outcome.Scope, outcome.Fingerprints = scope, fingerprints
	known, err := detector.Known(ctx, scope, fingerprints)
	if err != nil {
		outcome.Stats.Degraded = true
		return segments, outcome
	}
	if len(known) == 0 {
		return segments, outcome
	}
	kept := make([]promptSegment, 0, len(segments))
	for index, segment := range segments {
		chunks := perSegment[index]
		if len(chunks) == 0 {
			kept = append(kept, segment)
			continue
		}
		// 定点删除必须和切段用同一份换行归一化文本，否则 CRLF 报文里的段
		// 会"计数命中但删不掉"（chunk 用 \n，原文用 \r\n）。
		trimmed, stripped := normalizeNewlines(segment.text), 0
		for _, chunk := range chunks {
			if _, hit := known[presetFingerprint(chunk)]; !hit {
				continue
			}
			trimmed = strings.Replace(trimmed, chunk, "", 1)
			stripped++
		}
		if stripped == 0 {
			kept = append(kept, segment)
			continue
		}
		outcome.Stats.Chunks += stripped
		// 定点删除只拿掉命中的段，剩余文本（短行、真实指令）原样保留。
		remainder := collapseBlankLines(trimmed)
		if remainder == "" {
			outcome.Stats.Segments++
			continue
		}
		kept = append(kept, promptSegment{text: remainder, user: segment.user, role: segment.role, msgID: segment.msgID})
	}
	if len(kept) == 0 {
		return nil, outcome
	}
	return kept, outcome
}

func collapseBlankLines(value string) string {
	lines := strings.Split(value, "\n")
	result := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		result = append(result, line)
	}
	return strings.TrimSpace(strings.Join(result, "\n"))
}

func utf8Len(value string) int {
	return len([]rune(value))
}

func normalizeNewlines(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}

// newPresetDetector 从 payload store 派生检测器。非 Redis 实现（测试替身）、
// Redis 未连接、或环境变量关闭时返回 nil —— nil 即"不豁免"，行为与改造前一致。
func newPresetDetector(payload PayloadStore) presetDetector {
	if !presetSkipEnabled() {
		return nil
	}
	store, ok := payload.(*RedisPayloadStore)
	if !ok || store == nil || store.client == nil {
		return nil
	}
	return NewRedisPresetDetector(store.client)
}

func presetSkipEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(presetSkipEnvKey))) {
	case "0", "false", "off", "no", "disabled":
		return false
	default:
		return true
	}
}
