package service

import "strings"

// modelReleaseDates 模型发布日期映射（仅用于广场排序，不下发到前端 DTO）。
//
// 数据来源：2026-09-22 web search 实测 + 模型名后缀启发（-MMDD / -YYYYMMDD）。
// 未收录的模型排在有日期者之后，按名称字典序。视频模型（cdance*）不参与日期排序。
var modelReleaseDates = map[string]string{
	// DeepSeek 系列
	"deepseek-ocr":           "2026-01-27",
	"deepseek-v3.2":          "2026-03-31",
	"deepseek-v3.2-think":    "2026-03-31",
	"deepseek-v4-flash":      "2026-04-24",
	"deepseek-v4-pro":        "2026-04-24",
	"deepseek-v4-flash-0731": "2026-07-31",
	"deepseek-v4-pro-0813":   "2026-08-13",
	"deepseek-v4.1-flash":    "2026-09-10",

	// GLM 系列（智谱）
	"glm-5":         "2026-03-16",
	"glm-5.1":       "2026-06-15",
	"glm-5.2":       "2026-09-12",
	"glm-5.2-fast":  "2026-09-12",
	"glm-5.3":       "2026-09-16",
	"glm-5.3-flash": "2026-09-16",

	// ERNIE 系列（百度文心）
	"ernie-4.5-turbo-32k":      "2026-03-15",
	"ernie-4.5-turbo-128k":     "2026-03-15",
	"ernie-4.5-turbo-vl":       "2026-03-15",
	"ernie-4.5-turbo-vl-32k":   "2026-03-15",
	"ernie-4.5-turbo-20260402": "2026-04-02",
	"ernie-5.1":                "2026-05-09",
	"ernie-x1.1":               "2026-06-01",
	"ernie-x1.1-preview":       "2026-06-01",
	"ernie-5.0":                "2026-07-01",
	"ernie-5.0-thinking-preview": "2026-07-01",

	// Kimi（月之暗面）
	"kimi-k2.6": "2026-04-20",

	// Qwen 系列（通义千问）
	"qwen3.5-27b":          "2026-03-09",
	"qwen3.5-35b-a3b":      "2026-03-09",
	"qwen3.5-122b-a10b":    "2026-03-09",
	"qwen3.5-397b-a17b":    "2026-03-09",
	"qwen3-embedding-0.6b": "2026-07-24",
	"qwen3-embedding-4b":   "2026-07-24",
	"qwen3-embedding-8b":   "2026-07-24",
	"qwen-image":           "2026-07-21",
	"qwen-image-edit":      "2026-07-21",

	// 视觉 / OCR / 文档解析
	"internvl3-38b":     "2025-04-01",
	"paddleocr-vl-0.9b": "2025-10-16",
	"pp-structurev3":    "2025-12-01",
	"qianfan-ocr":       "2026-01-01",

	// 嵌入模型（较老）
	"bge-large-en": "2024-01-01",
	"bge-large-zh": "2024-01-01",
	"embedding":    "2024-01-01",
}

// modelReleaseDate 返回模型的发布日期字符串（YYYY-MM-DD），未收录返回空串。
func modelReleaseDate(name string) string {
	return modelReleaseDates[name]
}

// plazaPinnedOrder 用户指定的置顶排序（2026-09-22 拍板）。
// 序号越小越靠前；不在表中的模型排在所有 pinned 之后，按日期 desc。
var plazaPinnedOrder = map[string]int{
	"deepseek-v4.1-flash":    1,
	"glm-5.3-flash":          2,
	"deepseek-v4-flash-0731": 3,
	"deepseek-v4-pro-0813":   4,
	"glm-5.3":                5,
}

// plazaPinnedRank 返回模型的置顶序号；不在 pinned 表中返回 0（表示无置顶）。
func plazaPinnedRank(name string) int {
	return plazaPinnedOrder[name]
}

// ─── 厂商映射 ───────────────────────────────────────────────────────────────────

// ModelVendor 模型厂商枚举（下发到前端 DTO 的 vendor 字段值）。
const (
	VendorDeepseek  = "deepseek"
	VendorByteDance = "bytedance"
	VendorZhipu     = "zhipu"
	VendorMoonshot  = "moonshot"
	VendorBaidu     = "baidu"
	VendorAlibaba   = "alibaba"
	VendorOther     = "other"
)

// vendorPrefixes 按模型名前缀推断厂商（最长前缀优先匹配）。
var vendorPrefixes = []struct {
	prefix string
	vendor string
}{
	{"deepseek", VendorDeepseek},
	{"cdance", VendorByteDance},
	{"doubao-seedance", VendorByteDance},
	{"glm", VendorZhipu},
	{"kimi", VendorMoonshot},
	{"ernie", VendorBaidu},
	{"qianfan", VendorBaidu},
	{"paddleocr", VendorBaidu},
	{"pp-structure", VendorBaidu},
	{"qwen", VendorAlibaba},
	{"internvl", VendorOther},
	{"bge", VendorOther},
	{"embedding", VendorOther},
}

// ModelVendor 根据模型名推断厂商。
func ModelVendor(name string) string {
	lower := strings.ToLower(name)
	for _, vp := range vendorPrefixes {
		if strings.HasPrefix(lower, vp.prefix) {
			return vp.vendor
		}
	}
	return VendorOther
}
