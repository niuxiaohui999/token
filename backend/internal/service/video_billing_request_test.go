//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// telecomVideoCreateBody 是电信（天翼云 / 火山方舟任务型协议）原版创建任务的请求体
// 形状，取自原版接口示例：顶层 model / generate_audio / ratio / duration / watermark，
// 输入全部塞在 content[] 里并用 role 标注用途。
const telecomVideoCreateBody = `{
  "model": "cdance2.0-0807",
  "content": [
    {"type": "text", "text": "一只猫在弹钢琴"},
    {"type": "image_url", "image_url": {"url": "https://example.com/a.png"}, "role": "reference_image"},
    {"type": "image_url", "image_url": {"url": "https://example.com/b.png"}, "role": "reference_image"},
    {"type": "video_url", "video_url": {"url": "https://example.com/c.mp4"}, "role": "reference_video"},
    {"type": "audio_url", "audio_url": {"url": "https://example.com/d.mp3"}, "role": "reference_audio"}
  ],
  "generate_audio": true,
  "ratio": "16:9",
  "duration": 11,
  "watermark": false
}`

// 原版示例请求体里没有 resolution —— 而「未传」与「显式传 480p」计费不同
// （上游会启用自有默认档），留档时必须把空串与有值区分开。
func TestParseVideoBillingRequestParamsTelecomFullPayload(t *testing.T) {
	t.Parallel()

	params := ParseVideoBillingRequestParams([]byte(telecomVideoCreateBody))

	require.Equal(t, "", params.Resolution, "示例请求体未传 resolution，必须留成空串而非兜底值")
	require.Equal(t, 11, params.DurationSeconds)
	require.Equal(t, "16:9", params.Ratio)
	require.NotNil(t, params.GenerateAudio)
	require.True(t, *params.GenerateAudio)
	require.NotNil(t, params.Watermark)
	require.False(t, *params.Watermark, "watermark 显式 false 必须留成 false，不能被当成未传")
	require.True(t, params.HasVideoInput, "content[] 含 video_url → 档位要带 +video 后缀")
	require.True(t, params.HasImageInput)
	require.True(t, params.HasAudioInput)
}

// 显式 false 与「字段缺失」在计费语义上不同（一个是用户要求，一个是上游默认），
// 指针语义必须能把两者分开，否则审计留档会失真。
func TestParseVideoBillingRequestParamsDistinguishesAbsentFromFalse(t *testing.T) {
	t.Parallel()

	absent := ParseVideoBillingRequestParams([]byte(`{"model":"m","duration":5}`))
	require.Nil(t, absent.GenerateAudio)
	require.Nil(t, absent.Watermark)
	require.Equal(t, "", absent.Resolution)

	explicit := ParseVideoBillingRequestParams([]byte(`{"generate_audio":false,"watermark":false,"resolution":"480p"}`))
	require.NotNil(t, explicit.GenerateAudio)
	require.False(t, *explicit.GenerateAudio)
	require.NotNil(t, explicit.Watermark)
	require.False(t, *explicit.Watermark)
	require.Equal(t, "480p", explicit.Resolution)
}

// 部分客户端省略 content[] 元素里的 type，只给 video_url.url。
// 只认 type 会让「含视频输入」漏判，档位少一个 +video 后缀 = 按低价档出账。
func TestParseVideoBillingRequestParamsInfersInputKindFromURLField(t *testing.T) {
	t.Parallel()

	params := ParseVideoBillingRequestParams([]byte(`{
		"model": "cdance2.0-0807",
		"content": [
			{"image_url": {"url": "https://example.com/a.png"}},
			{"video_url": {"url": "https://example.com/c.mp4"}}
		],
		"duration": 5
	}`))

	require.True(t, params.HasVideoInput, "缺 type 但有 video_url.url 也必须判为视频输入")
	require.True(t, params.HasImageInput)
	require.False(t, params.HasAudioInput)
}

// 只有图片输入时不得误判成视频输入——上游对二者定价不同，误判就是计费串档。
func TestParseVideoBillingRequestParamsImageOnlyIsNotVideoInput(t *testing.T) {
	t.Parallel()

	params := ParseVideoBillingRequestParams([]byte(`{
		"model": "cdance2.0-0807",
		"content": [{"type":"image_url","image_url":{"url":"https://example.com/a.png"},"role":"reference_image"}],
		"duration": 5
	}`))

	require.False(t, params.HasVideoInput)
	require.True(t, params.HasImageInput)
	require.False(t, DetectVideoInputInRequestBody([]byte(`{"content":[{"type":"image_url","image_url":{"url":"x"}}]}`)))
}

func TestParseVideoBillingRequestParamsTolerantOfBadBody(t *testing.T) {
	t.Parallel()

	for name, body := range map[string][]byte{
		"nil":         nil,
		"empty":       {},
		"invalid":     []byte(`{"model":`),
		"not-object":  []byte(`[1,2,3]`),
		"content-str": []byte(`{"content":"not-an-array","duration":9}`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			params := ParseVideoBillingRequestParams(body)
			require.False(t, params.HasVideoInput)
			require.Nil(t, params.GenerateAudio)
			require.Nil(t, params.Watermark)
			// 非数组 content 不应阻断顶层标量解析之外的行为：这里只断言不 panic 且零值合理。
			if name != "content-str" {
				require.Equal(t, 0, params.DurationSeconds)
				require.Equal(t, "", params.Ratio)
			}
		})
	}
}

// 定档优先级：上游实测 > 请求留档 > 最低档默认。
// 客户端不传 resolution 时上游会启用自有默认档（天翼云实测 720p ≈ 480p 的 2.15 倍
// token），若按「请求缺失 → 落 480p」收费，平台实收少于实付。
func TestResolveVideoBillingResolutionPriority(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		upstream   string
		requested  string
		want       string
		wantSource string
	}{
		{"上游实测优先", "1080p", "480p", "1080p", VideoResolutionSourceUpstream},
		{"上游实测归一化", "2160p", "", "4k", VideoResolutionSourceUpstream},
		{"上游缺失回退请求值", "", "720p", "720p", VideoResolutionSourceRequest},
		{"上游不可识别回退请求值", "1080i", "1080", "1080p", VideoResolutionSourceRequest},
		{"两侧都缺失落最低档", "", "", VideoBillingResolution480P, VideoResolutionSourceDefault},
		{"两侧都不可识别落最低档", "weird", "weirder", VideoBillingResolution480P, VideoResolutionSourceDefault},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, source := ResolveVideoBillingResolution(tc.upstream, tc.requested)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.wantSource, source)
		})
	}
}

func TestApplyVideoBillingResolutionFromSnapshotRecordsAudit(t *testing.T) {
	t.Parallel()

	t.Run("上游缺分辨率时用创建时留档定档", func(t *testing.T) {
		t.Parallel()
		result := &OpenAIForwardResult{VideoCount: 1}
		pending := &GrokVideoPendingBilling{
			RequestResolution:      "1080p",
			RequestDurationSeconds: 11,
			HasVideoInput:          true,
			Ratio:                  "16:9",
		}

		ApplyVideoBillingResolutionFromSnapshot(result, pending)

		require.Equal(t, VideoBillingResolution1080P, result.VideoResolution)
		require.Equal(t, 11, result.VideoDurationSeconds, "上游未回执时长时须回填创建时的请求时长")
		require.Equal(t, "1080p+video", VideoBillingTierLabelForResult(result))
		require.NotNil(t, result.VideoBillingAudit)
		require.Equal(t, "", result.VideoBillingAudit.UpstreamResolution)
		require.Equal(t, "1080p", result.VideoBillingAudit.RequestedResolution)
		require.Equal(t, "1080p", result.VideoBillingAudit.BilledResolution)
		require.Equal(t, VideoResolutionSourceRequest, result.VideoBillingAudit.ResolutionSource)
		require.Equal(t, 11, result.VideoBillingAudit.RequestedDurationSeconds)
		require.True(t, result.VideoBillingAudit.HasVideoInput)
		require.Equal(t, "16:9", result.VideoBillingAudit.Ratio)
	})

	t.Run("上游实测覆盖请求留档且原值仍留档", func(t *testing.T) {
		t.Parallel()
		result := &OpenAIForwardResult{VideoCount: 1, VideoResolution: "2160p", VideoDurationSeconds: 9}
		pending := &GrokVideoPendingBilling{RequestResolution: "480p", RequestDurationSeconds: 5}

		ApplyVideoBillingResolutionFromSnapshot(result, pending)

		require.Equal(t, VideoBillingResolution4K, result.VideoResolution)
		require.Equal(t, 9, result.VideoDurationSeconds, "上游给了时长就不得被请求值覆盖")
		require.Equal(t, "4k", VideoBillingTierLabelForResult(result))
		require.Equal(t, "2160p", result.VideoBillingAudit.UpstreamResolution, "实测原值要留档，不能只留归一化后的档位")
		require.Equal(t, "480p", result.VideoBillingAudit.RequestedResolution)
		require.Equal(t, VideoResolutionSourceUpstream, result.VideoBillingAudit.ResolutionSource)
		require.Equal(t, 5, result.VideoBillingAudit.RequestedDurationSeconds)
		require.Equal(t, 9, result.VideoBillingAudit.UpstreamDurationSeconds)
	})

	t.Run("两侧都缺时落最低档并留 source 供告警", func(t *testing.T) {
		t.Parallel()
		result := &OpenAIForwardResult{VideoCount: 1}
		pending := &GrokVideoPendingBilling{}

		ApplyVideoBillingResolutionFromSnapshot(result, pending)

		require.Equal(t, VideoBillingResolution480P, result.VideoResolution)
		require.Equal(t, VideoResolutionSourceDefault, result.VideoBillingAudit.ResolutionSource)
	})
}

func TestApplyVideoBillingResolutionFromSnapshotNilSafety(t *testing.T) {
	t.Parallel()

	require.NotPanics(t, func() {
		ApplyVideoBillingResolutionFromSnapshot(nil, &GrokVideoPendingBilling{})
		ApplyVideoBillingResolutionFromSnapshot(&OpenAIForwardResult{}, nil)
	})
}

// 布尔入参也要原样带回审计，否则「日志体现相关参数」这条要求只做了一半。
func TestApplyVideoBillingResolutionFromSnapshotCarriesBooleans(t *testing.T) {
	t.Parallel()

	genAudio := true
	watermark := false
	result := &OpenAIForwardResult{VideoCount: 1, VideoResolution: "720p"}
	pending := &GrokVideoPendingBilling{
		RequestResolution: "720p",
		GenerateAudio:     &genAudio,
		Watermark:         &watermark,
	}

	ApplyVideoBillingResolutionFromSnapshot(result, pending)

	require.NotNil(t, result.VideoBillingAudit.GenerateAudio)
	require.True(t, *result.VideoBillingAudit.GenerateAudio)
	require.NotNil(t, result.VideoBillingAudit.Watermark)
	require.False(t, *result.VideoBillingAudit.Watermark)
}

// ──────────────────────────────────────────────────────────
// StripVideoCallbackURL（H13 计费旁路封堵）
// ──────────────────────────────────────────────────────────

// 顶层 callback_url 必须被剔除，且不影响其余字段。
func TestStripVideoCallbackURLRemovesTopLevelField(t *testing.T) {
	t.Parallel()

	body := []byte(`{"model":"cdance2.0-0807","callback_url":"https://evil.example/hook","duration":5}`)
	stripped := StripVideoCallbackURL(body)

	require.NotContains(t, string(stripped), "callback_url")
	require.Contains(t, string(stripped), `"duration":5`)
	require.Contains(t, string(stripped), "cdance2.0-0807")
}

// 未含 callback_url 的请求体必须原样返回（保持契约：不做多余改写）。
func TestStripVideoCallbackURLLeavesBodyUntouchedWhenAbsent(t *testing.T) {
	t.Parallel()

	raw := []byte(`{"model":"cdance2.0-0807","duration":5}`)
	require.Equal(t, raw, StripVideoCallbackURL(raw), "无 callback_url 时不得改写字节")
}

// content[] 里嵌套的 callback_url 不动 —— 该字段契约在顶层，嵌套同名键属于
// 客户端自有数据，透传上游原样保留。
func TestStripVideoCallbackURLKeepsNestedFields(t *testing.T) {
	t.Parallel()

	body := []byte(`{"callback_url":"https://x.example/hook","content":[{"callback_url":"keep"}]}`)
	stripped := StripVideoCallbackURL(body)

	require.NotContains(t, gjson.Get(string(stripped), "callback_url").Raw, "x.example")
	require.True(t, gjson.Get(string(stripped), "content.0.callback_url").Exists())
}

// 非法 JSON / 空 body 原样返回，不 panic。
func TestStripVideoCallbackURLInvalidBody(t *testing.T) {
	t.Parallel()

	require.Equal(t, []byte(nil), StripVideoCallbackURL(nil))
	invalid := []byte(`{"model":`)
	require.Equal(t, invalid, StripVideoCallbackURL(invalid))
}

// 审核输入改写：文本拼 prompt、图片引用进 images，形状与 openai_images 提取约定一致。
func TestVideoTaskModerationBody(t *testing.T) {
	t.Parallel()

	body := VideoTaskModerationBody([]byte(telecomVideoCreateBody))
	require.NotNil(t, body)
	require.Equal(t, "一只猫在弹钢琴", gjson.GetBytes(body, "prompt").String())
	images := gjson.GetBytes(body, "images").Array()
	require.Len(t, images, 2)
	require.Equal(t, "https://example.com/a.png", images[0].Get("image_url").String())
	require.Equal(t, "https://example.com/b.png", images[1].Get("image_url").String())
	// 视频引用不进审核输入（审核侧按图片拉取 .mp4 必然失败）。
	require.Zero(t, gjson.GetBytes(body, "video_url").Num)
	require.NotContains(t, string(body), ".mp4")

	// content 为纯字符串的兼容形态。
	strBody := VideoTaskModerationBody([]byte(`{"model":"m","content":"一只猫"}`))
	require.Equal(t, "一只猫", gjson.GetBytes(strBody, "prompt").String())

	// 无文本无图片：返回 nil，调用方跳过送审。
	require.Nil(t, VideoTaskModerationBody([]byte(`{"model":"m","content":[]}`)))
	require.Nil(t, VideoTaskModerationBody(nil))
	require.Nil(t, VideoTaskModerationBody([]byte(`{"model":`)))
}
