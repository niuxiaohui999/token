import { describe, expect, it } from 'vitest'
import {
  formatVideoBilledResolution,
  formatVideoBillingSource,
  formatVideoBillingTier,
  formatVideoDurationSeconds,
  formatVideoInputFlag,
  formatVideoOptionalBool,
  formatVideoRatio,
  formatVideoRequestedResolution,
  formatVideoUpstreamResolution,
  isVideoUsage
} from '../videoUsage'

// 测试里用 key 原样回显，断言才能直接看出「取到了哪条词条」，
// 不必先猜 i18n 文案。
const t = (key: string): string => key

describe('videoUsage helpers', () => {
  it('detects video usage by video_count', () => {
    expect(isVideoUsage({ video_count: 1 })).toBe(true)
    expect(isVideoUsage({ video_count: 0 })).toBe(false)
    expect(isVideoUsage(null)).toBe(false)
    expect(isVideoUsage({})).toBe(false)
  })

  it('prefers the snapshot tier label, then billing_tier, then the resolution column', () => {
    expect(
      formatVideoBillingTier({ video_billing_params: { has_video_input: true, tier_label: '1080p+video' } }, t)
    ).toBe('1080p+video')
    // 旧行没有留档：退回 billing_tier 列，再退回 video_resolution 列。
    expect(formatVideoBillingTier({ billing_tier: '720p' }, t)).toBe('720p')
    expect(formatVideoBillingTier({ video_resolution: '480p' }, t)).toBe('480p')
    expect(formatVideoBillingTier({}, t)).toBe('usage.videoNotRecorded')
  })

  it('distinguishes "not passed" from "not reported" from "not recorded"', () => {
    // 客户端未传 resolution → 上游会启用自有默认档，与「传了 480p」计费不同，
    // 故作弊不能显示成「未记录」。
    expect(formatVideoRequestedResolution({ video_billing_params: { has_video_input: false } }, t)).toBe(
      'usage.videoResolutionNotPassed'
    )
    expect(
      formatVideoRequestedResolution(
        { video_billing_params: { has_video_input: false, requested_resolution: '1080p' } },
        t
      )
    ).toBe('1080p')

    expect(formatVideoUpstreamResolution({ video_billing_params: { has_video_input: false } }, t)).toBe(
      'usage.videoResolutionNotReported'
    )
    expect(
      formatVideoUpstreamResolution(
        { video_billing_params: { has_video_input: false, upstream_resolution: '2160p' } },
        t
      )
    ).toBe('2160p')
  })

  it('falls back to the resolution column when the snapshot is absent', () => {
    expect(formatVideoBilledResolution({ video_resolution: '720p' }, t)).toBe('720p')
    expect(formatVideoBilledResolution({}, t)).toBe('usage.videoNotRecorded')
  })

  it('maps every known tier source and tolerates unknown ones', () => {
    expect(formatVideoBillingSource({ video_billing_params: { has_video_input: false, resolution_source: 'upstream_actual' } }, t)).toBe(
      'usage.videoBillingSourceUpstreamActual'
    )
    expect(formatVideoBillingSource({ video_billing_params: { has_video_input: false, resolution_source: 'request_snapshot' } }, t)).toBe(
      'usage.videoBillingSourceRequestSnapshot'
    )
    expect(formatVideoBillingSource({ video_billing_params: { has_video_input: false, resolution_source: 'default' } }, t)).toBe(
      'usage.videoBillingSourceDefault'
    )
    expect(formatVideoBillingSource({ video_billing_params: { has_video_input: false, resolution_source: 'weird' as never } }, t)).toBe(
      'usage.videoBillingSourceUnknown'
    )
  })

  it('prefers upstream duration, then requested, then the usage_logs column', () => {
    expect(
      formatVideoDurationSeconds(
        { video_duration_seconds: 5, video_billing_params: { has_video_input: false, upstream_duration_seconds: 9, requested_duration_seconds: 11 } },
        t
      )
    ).toBe('9s')
    expect(
      formatVideoDurationSeconds(
        { video_duration_seconds: 5, video_billing_params: { has_video_input: false, requested_duration_seconds: 11 } },
        t
      )
    ).toBe('11s')
    expect(formatVideoDurationSeconds({ video_duration_seconds: 5 }, t)).toBe('5s')
    expect(formatVideoDurationSeconds({ video_duration_seconds: 0 }, t)).toBe('usage.videoNotRecorded')
    expect(formatVideoDurationSeconds({}, t)).toBe('usage.videoNotRecorded')
  })

  it('renders the has-video-input flag that decides the +video suffix', () => {
    expect(formatVideoInputFlag({ video_billing_params: { has_video_input: true } }, t)).toBe('usage.videoYes')
    expect(formatVideoInputFlag({ video_billing_params: { has_video_input: false } }, t)).toBe('usage.videoNo')
    expect(formatVideoInputFlag({}, t)).toBe('usage.videoNo')
  })

  it('keeps absent booleans apart from explicit false', () => {
    expect(formatVideoOptionalBool(undefined, t)).toBe('usage.videoNotRecorded')
    expect(formatVideoOptionalBool(null, t)).toBe('usage.videoNotRecorded')
    expect(formatVideoOptionalBool(false, t)).toBe('usage.videoNo')
    expect(formatVideoOptionalBool(true, t)).toBe('usage.videoYes')
  })

  it('trims the ratio and returns empty when absent', () => {
    expect(formatVideoRatio({ video_billing_params: { has_video_input: false, ratio: ' 16:9 ' } })).toBe('16:9')
    expect(formatVideoRatio({ video_billing_params: { has_video_input: false } })).toBe('')
    expect(formatVideoRatio({})).toBe('')
  })
})
