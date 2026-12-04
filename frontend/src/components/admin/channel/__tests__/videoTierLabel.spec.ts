import { describe, expect, it } from 'vitest'
import {
  displayVideoTierLabel,
  sortTiersForDisplay,
} from '../videoTierLabel'

describe('displayVideoTierLabel', () => {
  it('仅显示层转换：+video → +input video，落库标签不变', () => {
    expect(displayVideoTierLabel('480p')).toBe('480p')
    expect(displayVideoTierLabel('1080p+video')).toBe('1080p+input video')
    // 非视频档位原样返回（上下文档等）
    expect(displayVideoTierLabel('≤272K')).toBe('≤272K')
    expect(displayVideoTierLabel('')).toBe('')
  })
})

describe('sortTiersForDisplay', () => {
  const iv = (tier_label: string, min_tokens = 0) => ({ tier_label, min_tokens })

  it('普通上下文档在前（min_tokens 升序），视频档整体排后', () => {
    const out = sortTiersForDisplay([
      iv('480p'),
      iv('≤100K', 0),
      iv('≤200K', 100_000),
      iv('720p'),
    ])
    expect(out.map((x) => x.tier_label)).toEqual(['≤100K', '≤200K', '480p', '720p'])
  })

  it('带 +video 的整组垫底，不与不带后缀的穿插（2026-09-15 用户口径）', () => {
    // 故意用穿插顺序喂入，断言输出为「无后缀组按分辨率序 → 后缀组按分辨率序」
    const out = sortTiersForDisplay([
      iv('480p'),
      iv('480p+video'),
      iv('720p'),
      iv('720p+video'),
      iv('1080p'),
      iv('1080p+video'),
      iv('4k'),
      iv('4k+video'),
    ])
    expect(out.map((x) => x.tier_label)).toEqual([
      '480p',
      '720p',
      '1080p',
      '4k',
      '480p+video',
      '720p+video',
      '1080p+video',
      '4k+video',
    ])
  })
})
