package service

import (
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// DetectVideoInputInRequestBody 报告视频生成请求体的输入是否包含视频。
//
// 火山方舟（及其转售方天翼云 / 科华minimax）的视频生成请求把输入放在 content 数组里，
// 输入视频元素形如：
//
//	{"type":"video_url","video_url":{"url":"..."},"role":"reference_video"}
//
// 上游豆包 Seedance 2.0 系列的 token 单价按「输出分辨率 × 输入是否含视频」分档，
// 而计费发生在任务查询阶段（GET 查询任务，此时请求体为空），因此必须在创建任务时
// 解析本函数并写入 GrokVideoPendingBilling 快照，查询计费时再从快照取回。
//
// 判定同时兼容两种写法：显式 type=video_url，或仅给出 video_url.url（部分客户端
// 省略 type）。图片输入（image_url）不计为视频输入——上游对二者定价不同。
func DetectVideoInputInRequestBody(body []byte) bool {
	return ParseVideoBillingRequestParams(body).HasVideoInput
}

// VideoBillingRequestParams 是创建视频任务的请求体里与「计费 / 留档」相关的参数快照。
//
// 天翼云 / 无界（火山方舟任务型协议）的计费时点在**任务查询**阶段：查询是 GET，
// 请求体为空，因此分辨率、时长、输入构成这些定档要素只有在创建那一刻可见，必须
// 解析后随 GrokVideoPendingBilling 快照持久化，否则查询时无从判定档位、也无从审计。
//
// 本结构只做「留档 + 定档」，**不改写请求**：原版接口的全部入参仍原样透传上游，
// 以保证与上游接口契约完全一致（见 ForwardCtyunVideo / ForwardWujieVideo）。
type VideoBillingRequestParams struct {
	// Resolution 是顶层 resolution（如 "480p" / "720p" / "1080p"）。缺省时上游
	// 自有默认档（实测天翼云为 720p），故「未传」与「传 480p」计费结果不同，
	// 留档时必须区分空串与有值。
	Resolution string
	// DurationSeconds 是顶层 duration（秒）。未传时按上游默认处理。
	DurationSeconds int
	// Ratio 是顶层 ratio（如 "16:9"），仅作审计留档。
	Ratio string
	// GenerateAudio / Watermark 是顶层布尔入参，nil 表示请求未显式给出。
	GenerateAudio *bool
	Watermark     *bool
	// HasVideoInput 报告 content[] 是否含 video_url 输入（含 role=reference_video）。
	HasVideoInput bool
	// HasImageInput / HasAudioInput 报告 content[] 是否含图片 / 音频输入，供审计留档。
	HasImageInput bool
	HasAudioInput bool
}

// ParseVideoBillingRequestParams 解析创建视频任务请求体里的计费相关参数。
// body 非法或为空时返回零值（全部字段为空 / false），调用方按「未提供」处理。
func ParseVideoBillingRequestParams(body []byte) VideoBillingRequestParams {
	params := VideoBillingRequestParams{}
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return params
	}
	params.Resolution = strings.TrimSpace(gjson.GetBytes(body, "resolution").String())
	if d := gjson.GetBytes(body, "duration"); d.Exists() {
		params.DurationSeconds = int(d.Int())
	}
	params.Ratio = strings.TrimSpace(gjson.GetBytes(body, "ratio").String())
	params.GenerateAudio = gjsonBoolPtr(body, "generate_audio")
	params.Watermark = gjsonBoolPtr(body, "watermark")

	content := gjson.GetBytes(body, "content")
	if !content.IsArray() {
		return params
	}
	for _, item := range content.Array() {
		itemType := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
		switch {
		case itemType == "video_url" || strings.TrimSpace(item.Get("video_url.url").String()) != "":
			params.HasVideoInput = true
		case itemType == "image_url" || strings.TrimSpace(item.Get("image_url.url").String()) != "":
			params.HasImageInput = true
		case itemType == "audio_url" || strings.TrimSpace(item.Get("audio_url.url").String()) != "":
			params.HasAudioInput = true
		}
	}
	return params
}

// VideoTaskModerationBody 把创建视频任务的请求体改写成内容审核输入：
// content[] 里的文本拼为 prompt，图片引用 URL 以 images 数组带上，形状与
// ContentModerationProtocolOpenAIImages 的提取约定（prompt + images）一致，
// 因此 handler 侧可复用该协议送审。视频引用 URL 不进 images —— 审核侧按图片
// 拉取 .mp4 必然失败，video 输入的有无已由 ParseVideoBillingRequestParams
// 留档。无文本且无图片引用时返回 nil，调用方跳过送审。
func VideoTaskModerationBody(body []byte) []byte {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return nil
	}
	var parts []string
	var images []string
	content := gjson.GetBytes(body, "content")
	if content.IsArray() {
		for _, item := range content.Array() {
			if text := strings.TrimSpace(item.Get("text").String()); text != "" {
				parts = append(parts, text)
			}
			if url := strings.TrimSpace(item.Get("image_url.url").String()); url != "" {
				images = append(images, url)
			}
		}
	} else if text := strings.TrimSpace(content.String()); content.Exists() && text != "" {
		parts = append(parts, text)
	}
	payload := map[string]any{}
	if prompt := strings.Join(parts, "\n"); prompt != "" {
		payload["prompt"] = prompt
	}
	if len(images) > 0 {
		list := make([]map[string]string, 0, len(images))
		for _, u := range images {
			list = append(list, map[string]string{"image_url": u})
		}
		payload["images"] = list
	}
	if len(payload) == 0 {
		return nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil
	}
	return encoded
}

// StripVideoCallbackURL 从创建任务的请求体顶层剔除 callback_url。
// 本站视频计费时点在任务查询（TaskGet）：callback_url 原样透传时上游会把生成
// 结果直接回调给客户端，客户端无需轮询即可拿到视频且永不触发计费（收入侧漏洞），
// 因此创建任务时强制剔除，结果获取只保留轮询一条路径。body 非法或未含该字段时
// 原样返回；请求体其余字段不受影响。
func StripVideoCallbackURL(body []byte) []byte {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return body
	}
	if !gjson.GetBytes(body, "callback_url").Exists() {
		return body
	}
	if stripped, err := sjson.DeleteBytes(body, "callback_url"); err == nil {
		return stripped
	}
	return body
}

// gjsonBoolPtr 读取顶层布尔字段，字段缺失时返回 nil（区别于显式 false）。
func gjsonBoolPtr(body []byte, path string) *bool {
	v := gjson.GetBytes(body, path)
	if !v.Exists() {
		return nil
	}
	value := v.Bool()
	return &value
}

// 视频计费分辨率的定档来源，落 usage_logs.video_billing_params.resolution_source，
// 用于回答「这个价是按谁定的」。
const (
	// VideoResolutionSourceUpstream：上游回执给了可识别分辨率，以实测为准（成本口径）。
	VideoResolutionSourceUpstream = "upstream_actual"
	// VideoResolutionSourceRequest：上游未回执分辨率，回退创建时留档的请求值。
	VideoResolutionSourceRequest = "request_snapshot"
	// VideoResolutionSourceDefault：两侧都拿不到，按最低档兜底（应告警，属数据缺失）。
	VideoResolutionSourceDefault = "default"
)

// VideoBillingAudit 是视频计费的参数留档，序列化后落 usage_logs.video_billing_params。
//
// 字段刻意同时保留「请求值」与「上游实测值」，而不是只记一个最终档位：档位标签
// （billing_tier）只能说明「按哪档收费」，无法说明「客户端到底要了什么、上游实际给了
// 什么、两者是否一致」。分辨率默认档陷阱（客户端不传 resolution → 上游给 720p，
// 是 480p 的 2.15 倍 token）正是靠这组对照才能被事后发现。
type VideoBillingAudit struct {
	// RequestedResolution 是创建任务时请求体的 resolution 原样留档（空 = 未传）。
	RequestedResolution string `json:"requested_resolution,omitempty"`
	// UpstreamResolution 是任务查询回执里的 resolution 原样留档。
	UpstreamResolution string `json:"upstream_resolution,omitempty"`
	// BilledResolution 是实际用于取价的分辨率（已归一化）。
	BilledResolution string `json:"billed_resolution,omitempty"`
	// ResolutionSource 见 VideoResolutionSource* 常量。
	ResolutionSource string `json:"resolution_source,omitempty"`
	// TierLabel 是最终命中的 token 档位标签（分辨率[+video]）。
	TierLabel string `json:"tier_label,omitempty"`
	// RequestedDurationSeconds / UpstreamDurationSeconds 同分辨率口径的时长对照。
	RequestedDurationSeconds int `json:"requested_duration_seconds,omitempty"`
	UpstreamDurationSeconds  int `json:"upstream_duration_seconds,omitempty"`
	// HasVideoInput 决定档位是否带 +video 后缀，是二维分档的另一半。
	HasVideoInput bool `json:"has_video_input"`
	// Ratio / GenerateAudio / Watermark 是原版接口的其余入参，原样透传上游的同时留档备查。
	Ratio         string `json:"ratio,omitempty"`
	GenerateAudio *bool  `json:"generate_audio,omitempty"`
	Watermark     *bool  `json:"watermark,omitempty"`
}

// ResolveVideoBillingResolution 决定计费用的分辨率并标注来源。
//
// 优先级刻意是「上游实测 > 请求留档 > 最低档默认」：
//
//   - 上游实测优先 —— 上游按实际输出档位计费，平台成本由实测决定；且客户端**不传**
//     resolution 时上游会启用自有默认档（天翼云实测 720p = 480p 的 2.15 倍 token），
//     此时若按「请求值缺失 → 无档位 → 落 480p」收费，平台会实收少于实付。
//   - 请求留档兜底 —— 上游回执缺分辨率时，用创建时保存的请求值，避免静默落最低档。
//   - 最低档兜底 —— 两侧都不可识别，保证请求仍可计费（同时留 source 供告警筛出）。
func ResolveVideoBillingResolution(upstreamResolution, requestedResolution string) (string, string) {
	if normalized, ok := LookupVideoBillingResolution(upstreamResolution); ok {
		return normalized, VideoResolutionSourceUpstream
	}
	if normalized, ok := LookupVideoBillingResolution(requestedResolution); ok {
		return normalized, VideoResolutionSourceRequest
	}
	return VideoBillingResolution480P, VideoResolutionSourceDefault
}

// ApplyVideoBillingResolutionFromSnapshot 用创建时留档的请求参数为转发结果定档，
// 并生成审计留档。天翼云 / 无界（火山方舟任务型协议）的任务查询阶段共用本函数。
//
// 定档与「留档」一次做完，避免两处各自推导出现分叉：result.VideoResolution 会被写成
// 最终取价用的分辨率，而原始的上游值 / 请求值都原样保留在 result.VideoBillingAudit 里。
// 上游实测值在审计里单独留一份，是因为 result.VideoResolution 定档后已不再等于实测值。
//
// HasVideoInput 也在这里一并回填，而不是让调用方自己在外面补一行：档位标签是
// 「分辨率 + 是否含视频」两个维度拼出来的，若由调用方负责其中一半，漏写一处就会
// 静默退化成「按不含视频的低价档收」，而日志里两列看起来都"有值"，查不出来。
func ApplyVideoBillingResolutionFromSnapshot(result *OpenAIForwardResult, pending *GrokVideoPendingBilling) {
	if result == nil || pending == nil {
		return
	}
	upstreamResolution := strings.TrimSpace(result.VideoResolution)
	upstreamDuration := result.VideoDurationSeconds

	billedResolution, source := ResolveVideoBillingResolution(upstreamResolution, pending.RequestResolution)
	result.VideoResolution = billedResolution
	// 含视频输入在创建任务时判定、查询阶段回填（查询请求体为空，此处无从再判）。
	result.HasVideoInput = pending.HasVideoInput
	if result.VideoDurationSeconds <= 0 {
		result.VideoDurationSeconds = pending.RequestDurationSeconds
	}
	result.VideoBillingAudit = &VideoBillingAudit{
		RequestedResolution:      pending.RequestResolution,
		UpstreamResolution:       upstreamResolution,
		BilledResolution:         billedResolution,
		ResolutionSource:         source,
		RequestedDurationSeconds: pending.RequestDurationSeconds,
		UpstreamDurationSeconds:  upstreamDuration,
		HasVideoInput:            pending.HasVideoInput,
		Ratio:                    pending.Ratio,
		GenerateAudio:            pending.GenerateAudio,
		Watermark:                pending.Watermark,
	}
}
