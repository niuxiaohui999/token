package service

import "strings"

const (
	VideoBillingResolution480P  = "480p"
	VideoBillingResolution720P  = "720p"
	VideoBillingResolution1080P = "1080p"
	// VideoBillingResolution4K 豆包 Seedance 2.0 系列确有 4k 输出档且单价独立。
	// 缺这一档时 NormalizeVideoBillingResolutionOrDefault 会把 4k 折算成 480p，
	// 等于把最高价档按最低价档出账。
	VideoBillingResolution4K = "4k"
)

// VideoBillingTierVideoInputSuffix 是「输入含视频」的档位标签后缀。
//
// token 模式的视频定价用一维标签同时表达两个维度：分辨率 + 有无视频输入，
// 例如 "1080p"（不含视频）/ "1080p+video"（含视频）。上游豆包 Seedance 2.0 系列
// 正是按「输出分辨率 × 输入是否含视频」分档定 token 单价，档位标签必须能表达
// 这两个维度，否则含视频与不含视频会被算成同一档。
const VideoBillingTierVideoInputSuffix = "+video"

// xAI 视频生成按秒计费，duration 请求参数允许 1-15 秒；未指定时上游默认生成 8 秒。
// 计费时长必须与上游实际消耗对齐，否则用户可通过拉长 duration 套利（提交时长由用户控制）。
const (
	VideoBillingMinDurationSeconds     = 1
	VideoBillingMaxDurationSeconds     = 15
	VideoBillingDefaultDurationSeconds = 8
)

// NormalizeVideoBillingDurationSecondsOrDefault 归一化计费用视频时长：
// 未指定（<=0）按上游默认 8 秒计，超出上游允许区间按边界收敛。
func NormalizeVideoBillingDurationSecondsOrDefault(durationSeconds int) int {
	if durationSeconds <= 0 {
		return VideoBillingDefaultDurationSeconds
	}
	if durationSeconds < VideoBillingMinDurationSeconds {
		return VideoBillingMinDurationSeconds
	}
	if durationSeconds > VideoBillingMaxDurationSeconds {
		return VideoBillingMaxDurationSeconds
	}
	return durationSeconds
}

// LookupVideoBillingResolution 归一化分辨率并报告是否为已知档位。
// 配置解析路径必须用它而不是 OrDefault：把无法识别的档位（如拼错的 "1080i"）
// 静默折算成 480p，会让管理员配的高分辨率单价被挂到低分辨率档上。
func LookupVideoBillingResolution(resolution string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "480", "480p", "sd":
		return VideoBillingResolution480P, true
	case "720", "720p", "hd":
		return VideoBillingResolution720P, true
	case "1080", "1080p", "full_hd", "full-hd", "fhd":
		return VideoBillingResolution1080P, true
	case "2160", "2160p", "4k", "uhd":
		return VideoBillingResolution4K, true
	default:
		return "", false
	}
}

// NormalizeVideoBillingResolutionOrDefault 用于运行时计费：上游回传的分辨率
// 缺失或无法识别时按最低档兜底，保证请求仍可计费。
func NormalizeVideoBillingResolutionOrDefault(resolution string) string {
	if normalized, ok := LookupVideoBillingResolution(resolution); ok {
		return normalized
	}
	return VideoBillingResolution480P
}

// VideoBillingTierLabel 构造 token 模式的视频计费档位标签：分辨率 [+ "+video"]。
//
// 分辨率无法识别时返回空串——调用方据此跳过档位定价，回落到基础价，
// 而不是用一个编造的档位标签去匹配（编造标签只会全部落空，却掩盖了上游改了档位名）。
func VideoBillingTierLabel(resolution string, hasVideoInput bool) string {
	normalized, ok := LookupVideoBillingResolution(resolution)
	if !ok {
		return ""
	}
	if hasVideoInput {
		return normalized + VideoBillingTierVideoInputSuffix
	}
	return normalized
}

// VideoBillingTierLabelForResult 由转发结果推导 token 计费的视频档位标签。
//
// 仅对视频请求（VideoCount > 0）返回标签；非视频请求或结果为空时返回空串，
// 调用方据此完全跳过档位取价，行为与历史一致。
// 分辨率缺失或无法识别时按 NormalizeVideoBillingResolutionOrDefault 兜底到最低档，
// 与 usage_logs.video_resolution 的记录口径保持同档——「记录的分辨率」与
// 「实际扣费的分辨率」必须是同一个档，否则账单会自相矛盾。
// 该档若未配置 token 单价，GetIntervalPricingByTier 返回 nil；条目已启用档位
// 定价（存在档位行）时计费侧直接报「无价可循」，不再回落基础价（用户拍板 2026-09-15）。
func VideoBillingTierLabelForResult(result *OpenAIForwardResult) string {
	if result == nil || result.VideoCount <= 0 {
		return ""
	}
	return VideoBillingTierLabel(NormalizeVideoBillingResolutionOrDefault(result.VideoResolution), result.HasVideoInput)
}

// ParseVideoBillingTier 解析档位标签，返回 (分辨率, 是否含视频输入, 是否合法)。
// 仅接受本包定义的档位格式，供「这是视频档位还是 token 区间」的判定复用。
func ParseVideoBillingTier(label string) (string, bool, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(label))
	if trimmed == "" {
		return "", false, false
	}
	hasVideoInput := strings.HasSuffix(trimmed, VideoBillingTierVideoInputSuffix)
	if hasVideoInput {
		trimmed = strings.TrimSuffix(trimmed, VideoBillingTierVideoInputSuffix)
	}
	resolution, ok := LookupVideoBillingResolution(trimmed)
	if !ok {
		return "", false, false
	}
	return resolution, hasVideoInput, true
}

// IsVideoBillingTierLabel 报告某个定价区间的标签是否为视频档位（分辨率 / 分辨率+video）。
//
// token 模式的区间定价与视频档位定价共用 groups.model_pricing[].intervals 一个数组
// （ResolvedPricing.Intervals 与 RequestTiers 同源）。档位区间通常由前端按
// min_tokens=0 / max_tokens=null 生成，若不隔离，FindMatchingInterval 会把任意
// token 数都命中第一个档位区间，让 token 区间定价取到档位价。故 token 区间匹配
// 前必须先用本函数剔除档位型区间。
func IsVideoBillingTierLabel(label string) bool {
	_, _, ok := ParseVideoBillingTier(label)
	return ok
}
