import { describe, expect, it } from 'vitest'

import type {
  IntervalFormEntry,
  PricingFormEntry
} from '@/components/admin/channel/types'
import {
  composeVideoTierLabel,
  findVideoTierPriceIssue,
  isVideoTierLabel,
  parseVideoTierLabel,
  selectGroupTokenModeIntervals,
  supportsVideoTierPricingPlatform
} from '../groupsPricingIntervals'

function makeInterval(
  tierLabel: string,
  inputPrice: number | string | null = null
): IntervalFormEntry {
  return {
    min_tokens: 0,
    max_tokens: null,
    tier_label: tierLabel,
    input_price: inputPrice,
    output_price: inputPrice,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null,
    per_request_price: null,
    input_multiplier: null,
    output_multiplier: null,
    cache_write_multiplier: null,
    cache_read_multiplier: null,
    sort_order: 0
  }
}

function makeEntry(overrides: Partial<PricingFormEntry> = {}): PricingFormEntry {
  return {
    models: ['cdance2.0-0807'],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    sale_multiplier: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    max_reasoning_effort_multiplier: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
    ...overrides
  }
}

describe('isVideoTierLabel', () => {
  it('accepts the resolution ladder with and without the video suffix', () => {
    expect(['480p', '720p', '1080p', '4k', '480p+video', '1080p+video'].every(isVideoTierLabel)).toBe(true)
  })

  it('ignores case and surrounding whitespace, mirroring the backend parser', () => {
    // 后端 ParseVideoBillingTier 先 ToLower 再 TrimSpace；判据不一致会让
    // 运营者填的档位在保存时被当成上下文区间丢掉。
    expect(isVideoTierLabel(' 1080P+Video ')).toBe(true)
    expect(isVideoTierLabel('4K')).toBe(true)
  })

  it('rejects empty and unrecognised labels', () => {
    expect(isVideoTierLabel('')).toBe(false)
    expect(isVideoTierLabel('   ')).toBe(false)
    expect(isVideoTierLabel(null)).toBe(false)
    expect(isVideoTierLabel(undefined)).toBe(false)
    // 编造标签不算档位：留着只会掩盖上游改了档位名。
    expect(isVideoTierLabel('600p')).toBe(false)
    expect(isVideoTierLabel('1080p+audio')).toBe(false)
  })
})

describe('parseVideoTierLabel', () => {
  it('splits the label into resolution and video-input dimensions', () => {
    expect(parseVideoTierLabel('1080p')).toEqual({ resolution: '1080p', videoInput: false })
    expect(parseVideoTierLabel('1080p+video')).toEqual({ resolution: '1080p', videoInput: true })
  })

  it('normalises case and whitespace like the backend parser', () => {
    expect(parseVideoTierLabel(' 4K+Video ')).toEqual({ resolution: '4k', videoInput: true })
  })

  it('returns null for anything that is not a known tier', () => {
    expect(parseVideoTierLabel('')).toBeNull()
    expect(parseVideoTierLabel(null)).toBeNull()
    expect(parseVideoTierLabel('600p')).toBeNull()
    // 只有 +video 后缀算视频输入，别的后缀不是档位。
    expect(parseVideoTierLabel('1080p+audio')).toBeNull()
  })
})

describe('composeVideoTierLabel', () => {
  it('round-trips every combination with parseVideoTierLabel', () => {
    for (const resolution of ['480p', '720p', '1080p', '4k']) {
      for (const videoInput of [false, true]) {
        const label = composeVideoTierLabel(resolution, videoInput)
        expect(parseVideoTierLabel(label)).toEqual({ resolution, videoInput })
      }
    }
  })

  it('appends the +video suffix only when the input contains a video', () => {
    expect(composeVideoTierLabel('720p', false)).toBe('720p')
    expect(composeVideoTierLabel('720p', true)).toBe('720p+video')
  })
})

describe('selectGroupTokenModeIntervals', () => {
  it('keeps video tier rows and drops context interval rows', () => {
    const intervals = [
      makeInterval(''),
      makeInterval('480p'),
      makeInterval(''),
      makeInterval('1080p+video')
    ]

    expect(selectGroupTokenModeIntervals(intervals).map(iv => iv.tier_label)).toEqual([
      '480p',
      '1080p+video'
    ])
  })

  it('tolerates a missing intervals array', () => {
    expect(selectGroupTokenModeIntervals(undefined)).toEqual([])
  })
})

describe('supportsVideoTierPricingPlatform', () => {
  it('accepts exactly the two video platforms', () => {
    expect(supportsVideoTierPricingPlatform('ctyun_video')).toBe(true)
    expect(supportsVideoTierPricingPlatform('wujie_video')).toBe(true)
  })

  it('rejects text platforms so their groups keep the default cost price card', () => {
    // 文本分组没有分辨率档位，判定成视频卡会让兜底成本价无处可填、无处可看。
    for (const platform of ['deepseek', 'anthropic', 'openai', 'gemini', 'grok', 'composite', '']) {
      expect(supportsVideoTierPricingPlatform(platform)).toBe(false)
    }
  })

  it('normalises case and whitespace and tolerates nullish input', () => {
    expect(supportsVideoTierPricingPlatform(' CTYUN_VIDEO ')).toBe(true)
    expect(supportsVideoTierPricingPlatform(null)).toBe(false)
    expect(supportsVideoTierPricingPlatform(undefined)).toBe(false)
  })
})

describe('findVideoTierPriceIssue', () => {
  it('flags a token entry with neither a tier row nor a cost price', () => {
    // 隐藏兜底成本价后，这种条目会被后端兜底成空 ModelPricing ⇒ 静默按 0 出账。
    expect(findVideoTierPriceIssue([makeEntry()])).toEqual({
      kind: 'missingPrice',
      entryIndex: 0,
      models: ['cdance2.0-0807']
    })
  })

  it('flags an unpriced tier row, which the backend skips entirely', () => {
    // GetIntervalPricingByTier 要求该档「至少配了输入或输出单价」，两个都空就跳过该行
    // ⇒ 这一档取不到价。空档位行比没有这一行更糟：没有该行时请求回落基础价，
    // 而空行同样回落基础价，却让人以为这一档已经配好了。
    expect(
      findVideoTierPriceIssue([makeEntry({ intervals: [makeInterval('1080p+video')] })])
    ).toEqual({
      kind: 'unpricedTierRow',
      entryIndex: 0,
      models: ['cdance2.0-0807'],
      tierLabel: '1080p+video'
    })
  })

  it('accepts a tier row that carries a price on either side', () => {
    const entry = makeEntry({ intervals: [makeInterval('480p', 1.6)] })
    expect(findVideoTierPriceIssue([entry])).toBeNull()

    const outputOnly = makeEntry({
      intervals: [{ ...makeInterval('480p'), input_price: null, output_price: '1.6' }]
    })
    expect(findVideoTierPriceIssue([outputOnly])).toBeNull()
  })

  it('checks every tier row, not just the first', () => {
    const entry = makeEntry({
      intervals: [makeInterval('480p', 1.6), makeInterval('720p', null), makeInterval('1080p', 1.6)]
    })
    expect(findVideoTierPriceIssue([entry])?.tierLabel).toBe('720p')
  })

  it('accepts an entry that has a fallback cost price and no tier row', () => {
    expect(findVideoTierPriceIssue([makeEntry({ input_price: 1.6 })])).toBeNull()
    expect(findVideoTierPriceIssue([makeEntry({ output_price: '1.6' })])).toBeNull()
  })

  it('treats blank strings as not configured but 0 as configured', () => {
    // 表单清空价格框得到的是空串，而不是 null；空串等于没配。而 0 是「有意配成免费」。
    expect(findVideoTierPriceIssue([makeEntry({ input_price: '  ', output_price: '' })]))
      .toMatchObject({ kind: 'missingPrice' })
    expect(findVideoTierPriceIssue([makeEntry({ input_price: 0 })])).toBeNull()
  })

  it('skips non-token billing modes', () => {
    // 按次/图片/视频模式不走档位取价路径，条目价由各自的口径决定。
    const entry = makeEntry({ billing_mode: 'per_request' as PricingFormEntry['billing_mode'] })
    expect(findVideoTierPriceIssue([entry])).toBeNull()
  })

  it('returns the first offending entry and null when everything is configured', () => {
    const ok = makeEntry({ input_price: 1 })
    expect(findVideoTierPriceIssue([ok, makeEntry(), ok])).toMatchObject({
      kind: 'missingPrice',
      entryIndex: 1
    })
    expect(findVideoTierPriceIssue([ok, ok])).toBeNull()
    expect(findVideoTierPriceIssue(undefined)).toBeNull()
    expect(findVideoTierPriceIssue([])).toBeNull()
  })
})
