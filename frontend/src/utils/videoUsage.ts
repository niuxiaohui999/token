import type { UsageLog, VideoBillingParams, VideoResolutionSource } from '@/types'

type Translate = (key: string) => string

type VideoUsageRow = Pick<
  UsageLog,
  'video_count' | 'video_resolution' | 'video_duration_seconds' | 'video_billing_params'
> & { billing_tier?: string | null }

/** Whether the row is a video-generation request (video_count > 0). */
export const isVideoUsage = (row: VideoUsageRow | null | undefined): boolean =>
  (row?.video_count ?? 0) > 0

const trimmed = (value: string | null | undefined): string => value?.trim() ?? ''

const videoParams = (row: VideoUsageRow | null | undefined): VideoBillingParams | null =>
  row?.video_billing_params ?? null

/**
 * 实际命中的计费档位标签（分辨率[+video]）。
 *
 * 优先取留档里的 tier_label —— 它由后端在定档那一刻算出，是「真正用于取价的」那一档；
 * 退而取 billing_tier 列（同一值，仅管理端返回）与 video_resolution 列，保证旧行也显示。
 */
export const formatVideoBillingTier = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const tier = trimmed(videoParams(row)?.tier_label) || trimmed(row?.billing_tier) || trimmed(row?.video_resolution)
  return tier || t('usage.videoNotRecorded')
}

/** 实际取价用的分辨率（已归一化）。 */
export const formatVideoBilledResolution = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const resolution = trimmed(videoParams(row)?.billed_resolution) || trimmed(row?.video_resolution)
  return resolution || t('usage.videoNotRecorded')
}

/** 客户端创建任务时传的 resolution；空串有明确含义：未传 → 上游会启用自有默认档。 */
export const formatVideoRequestedResolution = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const resolution = trimmed(videoParams(row)?.requested_resolution)
  return resolution || t('usage.videoResolutionNotPassed')
}

/** 上游回执里的 resolution。多数上游不回执该字段，缺失即「未回执」而非「未定档」。 */
export const formatVideoUpstreamResolution = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const resolution = trimmed(videoParams(row)?.upstream_resolution)
  return resolution || t('usage.videoResolutionNotReported')
}

const knownVideoResolutionSources = new Set<VideoResolutionSource>([
  'upstream_actual',
  'request_snapshot',
  'default',
])

/**
 * 把蛇形枚举值转成词条键后缀：`upstream_actual` → `UpstreamActual`。
 *
 * 不能只大写首字母 —— 那样会拼出 `Upstream_actual`，与 i18n 键对不上，
 * 前端会静默显示成原始键名。
 */
const pascalCase = (value: string): string =>
  value
    .split('_')
    .filter((part) => part.length > 0)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join('')

/** 定档来源：上游实测 / 请求留档 / 最低档默认兜底。 */
export const formatVideoBillingSource = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const source = trimmed(videoParams(row)?.resolution_source).toLowerCase() as VideoResolutionSource
  if (knownVideoResolutionSources.has(source)) {
    return t(`usage.videoBillingSource${pascalCase(source)}`)
  }
  return t('usage.videoBillingSourceUnknown')
}

/** 输入是否含参考视频 —— 决定档位标签是否带 +video 后缀。 */
export const formatVideoInputFlag = (row: VideoUsageRow | null | undefined, t: Translate): string =>
  videoParams(row)?.has_video_input ? t('usage.videoYes') : t('usage.videoNo')

/**
 * 视频时长（秒）。优先上游实测，其次创建时请求值，最后回退 usage_logs 列，
 * 避免只配了其中一侧时显示成「未记录」。
 */
export const formatVideoDurationSeconds = (row: VideoUsageRow | null | undefined, t: Translate): string => {
  const params = videoParams(row)
  const seconds =
    params?.upstream_duration_seconds ??
    params?.requested_duration_seconds ??
    row?.video_duration_seconds ??
    0
  return seconds > 0 ? `${seconds}s` : t('usage.videoNotRecorded')
}

/** 请求构成里的其余原版入参（ratio / generate_audio / watermark），空则返回空串。 */
export const formatVideoRatio = (row: VideoUsageRow | null | undefined): string =>
  trimmed(videoParams(row)?.ratio)

/** 布尔型入参：undefined 表示请求未显式给出，与显式 false 不同。 */
export const formatVideoOptionalBool = (
  value: boolean | undefined | null,
  t: Translate,
): string => {
  if (value === undefined || value === null) {
    return t('usage.videoNotRecorded')
  }
  return value ? t('usage.videoYes') : t('usage.videoNo')
}
