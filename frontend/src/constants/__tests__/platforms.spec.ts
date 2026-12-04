import { describe, expect, it } from 'vitest'
import { CONCRETE_PLATFORM_OPTIONS, GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'

// 本站保留的上游链路：deepseek（显示名「百度千帆」）、ctyun_video（天翼云视频模型）、
// wujie_video（科华minimax，火山方舟任务型协议）。value 是后端路由用的内部标识，显示名不参与路由。
const concretePlatforms = ['deepseek', 'ctyun_video', 'wujie_video']

describe('platform option catalogs', () => {
  it('exposes every concrete account platform', () => {
    expect(CONCRETE_PLATFORM_OPTIONS.map((option) => option.value)).toEqual(concretePlatforms)
  })

  it('renders the retained platforms under their business display names', () => {
    expect(CONCRETE_PLATFORM_OPTIONS.map((option) => option.label)).toEqual([
      '百度千帆',
      '天翼云视频模型',
      '科华minimax'
    ])
  })

  it('adds composite for group-backed filters', () => {
    expect(GROUP_PLATFORM_OPTIONS.map((option) => option.value)).toEqual([
      ...concretePlatforms,
      'composite'
    ])
  })
})
