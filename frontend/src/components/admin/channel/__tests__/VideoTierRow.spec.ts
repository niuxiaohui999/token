import { shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import VideoTierRow from '../VideoTierRow.vue'
import type { IntervalFormEntry } from '../types'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function makeInterval(overrides: Partial<IntervalFormEntry> = {}): IntervalFormEntry {
  return {
    min_tokens: 0,
    max_tokens: null,
    tier_label: '1080p',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null,
    per_request_price: null,
    input_multiplier: null,
    output_multiplier: null,
    cache_write_multiplier: null,
    cache_read_multiplier: null,
    sort_order: 0,
    ...overrides,
  }
}

// <script setup> 组件的顶层绑定以 setupState 暴露，测试据此直调内部函数。
function rowState(wrapper: { vm: unknown }): Record<string, any> {
  return (wrapper.vm as { $: { setupState: Record<string, any> } }).$.setupState
}

function lastUpdated(wrapper: { emitted: () => unknown }): IntervalFormEntry {
  const emitted = wrapper.emitted() as Record<string, unknown[][]>
  const updates = emitted.update ?? []
  return updates[updates.length - 1][0] as IntervalFormEntry
}

function priceEvent(value: string): Event {
  return { target: { value } } as unknown as Event
}

describe('VideoTierRow', () => {
  it('derives resolution and video-input state from the tier label', () => {
    const plain = shallowMount(VideoTierRow, { props: { interval: makeInterval({ tier_label: '720p' }) } })
    expect(rowState(plain).resolution).toBe('720p')
    expect(rowState(plain).videoInputValue).toBe('no')

    const withVideo = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '720p+VIDEO' }) },
    })
    expect(rowState(withVideo).resolution).toBe('720p')
    expect(rowState(withVideo).videoInputValue).toBe('yes')
  })

  it('recomposes the stored label when the resolution changes', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '480p+video' }) },
    })

    rowState(wrapper).onResolutionChange('4k')

    // 视频输入维度保持不变：改分辨率不该顺手把 +video 清掉。
    expect(lastUpdated(wrapper).tier_label).toBe('4k+video')
  })

  it('appends and drops the +video suffix from the video-input dropdown', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '1080p' }) },
    })

    rowState(wrapper).onVideoInputChange('yes')
    expect(lastUpdated(wrapper).tier_label).toBe('1080p+video')

    rowState(wrapper).onVideoInputChange('no')
    expect(lastUpdated(wrapper).tier_label).toBe('1080p')
  })

  it('keeps min/max at the placeholder values on every label change', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '480p', min_tokens: 5000, max_tokens: 9000 }) },
    })

    rowState(wrapper).onVideoInputChange('yes')
    const updated = lastUpdated(wrapper)

    // 档位行靠 tier_label 精确匹配取价，min/max 不参与任何计算，落库保持占位值。
    expect(updated.min_tokens).toBe(0)
    expect(updated.max_tokens).toBeNull()
  })

  it('writes the single cost price to both input and output sides', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '1080p' }) },
    })

    rowState(wrapper).onPriceInput(priceEvent('1.2'))
    const updated = lastUpdated(wrapper)

    // 只写输入侧会让输出侧悄悄回落到基础成本价，同一个档位出现两个单价。
    expect(updated.input_price).toBe('1.2')
    expect(updated.output_price).toBe('1.2')
  })

  it('clears both sides when the price is emptied', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '1080p', input_price: 1.2, output_price: 1.2 }) },
    })

    rowState(wrapper).onPriceInput(priceEvent(''))

    expect(lastUpdated(wrapper).input_price).toBeNull()
    expect(lastUpdated(wrapper).output_price).toBeNull()
  })

  it('mirrors an existing output-side price into the single price box', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '1080p', input_price: null, output_price: 3 }) },
    })

    expect(rowState(wrapper).priceValue).toBe(3)
  })

  it('disables resolution options already used by other tier rows', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '480p' }), usedLabels: ['720p', '480p+video'] },
    })

    const options = rowState(wrapper).resolutionOptions as { value: string; disabled: boolean }[]

    // 后端命中第一个标签相等的档位行，重复行取不到价；从下拉就禁用掉。
    expect(options.find(o => o.value === '720p')?.disabled).toBe(true)
    expect(options.find(o => o.value === '480p')?.disabled).toBe(false)
    expect(options.find(o => o.value === '1080p')?.disabled).toBe(false)
  })

  it('disables the video-input option that would collide with another row', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '480p' }), usedLabels: ['480p+video'] },
    })

    const options = rowState(wrapper).videoInputOptions as { value: string; disabled: boolean }[]

    expect(options.find(o => o.value === 'yes')?.disabled).toBe(true)
    expect(options.find(o => o.value === 'no')?.disabled).toBe(false)
  })

  it('renders the single cost price box instead of the token field set', () => {
    const wrapper = shallowMount(VideoTierRow, {
      props: { interval: makeInterval({ tier_label: '1080p' }) },
    })

    expect(wrapper.text()).toContain('admin.channels.form.videoTierUnitPrice')
    expect(wrapper.text()).toContain('admin.channels.form.videoInput')
    expect(wrapper.text()).toContain('admin.channels.form.resolution')
    expect(wrapper.findAll('input')).toHaveLength(1)
  })
})
