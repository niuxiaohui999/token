import { shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import IntervalRow from '../IntervalRow.vue'
import PricingEntryCard from '../PricingEntryCard.vue'
import VideoTierRow from '../VideoTierRow.vue'
import type { IntervalFormEntry, PricingFormEntry } from '../types'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function makeInterval(tierLabel: string): IntervalFormEntry {
  return {
    min_tokens: 0,
    max_tokens: null,
    tier_label: tierLabel,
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
  }
}

function createEntry(overrides: Partial<PricingFormEntry> = {}): PricingFormEntry {
  return {
    models: [],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    max_reasoning_effort_multiplier: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: { timezone: 'Asia/Shanghai', periods: [] },
    ...overrides,
  }
}

// <script setup> 组件的顶层绑定以 setupState 暴露，测试据此直调内部函数。
function cardState(wrapper: { vm: unknown }): Record<string, () => void> {
  return (wrapper.vm as { $: { setupState: Record<string, () => void> } }).$.setupState
}

function lastEmittedEntry(wrapper: { emitted: () => unknown }): PricingFormEntry {
  const emitted = wrapper.emitted() as Record<string, unknown[][]>
  const updates = emitted.update ?? []
  return updates[updates.length - 1][0] as PricingFormEntry
}

describe('PricingEntryCard video tier entry (token mode)', () => {
  // 视频分层定价靠 token 模式的档位行承载（同一模型按「输出分辨率 × 输入是否含视频」
  // 收不同 token 单价）。没有这个入口，后端档位取价就是配不出来的死代码。
  it('offers a video tier adder in token mode', () => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })

    expect(wrapper.text()).toContain('admin.channels.form.addVideoTier')
    expect(wrapper.text()).toContain('admin.channels.form.addInterval')
  })

  it('skips tier labels that are already configured', () => {
    const entry = createEntry({
      intervals: [makeInterval('480p'), makeInterval('720p')],
    })
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })

    cardState(wrapper).addVideoTier()
    const added = lastEmittedEntry(wrapper).intervals.at(-1) as IntervalFormEntry

    expect(added.tier_label).toBe('1080p')
    // 单价必须由运营者填：凭空给价等于绕过手工价基准。
    expect(added.input_price).toBeNull()
    expect(added.output_price).toBeNull()
    // 档位行不参与上下文区间定价，min/max 固定成「不限」。
    expect(added.min_tokens).toBe(0)
    expect(added.max_tokens).toBeNull()
  })

  it('stops inventing labels once the whole ladder is used', () => {
    const entry = createEntry({
      intervals: [
        makeInterval('480p'), makeInterval('720p'), makeInterval('1080p'), makeInterval('4k'),
        makeInterval('480p+video'), makeInterval('720p+video'), makeInterval('1080p+video'),
        makeInterval('4k+video'),
      ],
    })
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })

    cardState(wrapper).addVideoTier()
    const added = lastEmittedEntry(wrapper).intervals.at(-1) as IntervalFormEntry

    // 编造一个不存在的档位名只会让取价全部落空，还掩盖上游改了档位名。
    expect(added.tier_label).toBe('')
  })

  // 分组「按 token 计费」卡片用 videoTiersOnly：档位行是分档单价入口，上下文阶梯
  // 由官方预设驱动、分组不提供入口，多给一个按钮只会造出后端必然丢弃的行。
  it('hides the context interval adder in video-tiers-only mode', () => {
    const entry = createEntry()
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry, videoTiersOnly: true },
    })

    expect(wrapper.text()).toContain('admin.channels.form.addVideoTier')
    expect(wrapper.text()).toContain('admin.channels.form.videoTierPricing')
    expect(wrapper.text()).not.toContain('admin.channels.form.addInterval')
    expect(wrapper.text()).not.toContain('admin.channels.form.intervals')

    cardState(wrapper).addVideoTier()
    expect(lastEmittedEntry(wrapper).intervals).toHaveLength(1)
  })

  it('keeps the context interval adder everywhere else', () => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })

    expect(wrapper.text()).toContain('admin.channels.form.addInterval')
    expect(wrapper.text()).toContain('admin.channels.form.intervals')
  })

  // 分组卡（非视频分组）也要收掉「+ 添加区间」：分组层的 token 区间只留档位行，
  // 上下文区间提交时被前端过滤、后端也丢弃 ⇒ 留着按钮等于让人「填了保存后不见」。
  it('hides the context interval adder when the layer drops context intervals', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), hideAddIntervalButton: true },
    })

    expect(wrapper.text()).not.toContain('admin.channels.form.addInterval')
    // 区间区块本身仍在：已存在的行照常可改，视频档位入口保留，兜底成本价不被牵连隐藏。
    expect(wrapper.text()).toContain('admin.channels.form.intervals')
    expect(wrapper.text()).toContain('admin.channels.form.defaultPrices')
    expect(wrapper.text()).toContain('admin.channels.form.addVideoTier')
  })

  // 视频分档定价卡片里每个分辨率档位各自给成本单价，兜底成本价（未命中区间时使用）
  // 不适用；留着只会让人以为还要再填一份价。空档位时则必须给出空态提示。
  it('drops the fallback default cost prices in video-tiers-only mode', () => {
    const withFallback = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(withFallback.text()).toContain('admin.channels.form.defaultPrices')
    expect(withFallback.text()).toContain('admin.channels.form.inputPrice')

    const tiered = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), videoTiersOnly: true },
    })
    expect(tiered.text()).not.toContain('admin.channels.form.defaultPrices')
    expect(tiered.text()).not.toContain('admin.channels.form.inputPrice')
    expect(tiered.text()).not.toContain('admin.channels.form.outputPrice')
    expect(tiered.text()).not.toContain('admin.channels.form.cacheReadPrice')
    expect(tiered.text()).toContain('admin.channels.form.noVideoTiersYet')
  })

  it('renders the video tier row instead of the token interval row in video-tiers-only mode', () => {
    const entry = createEntry({ intervals: [makeInterval('1080p+video')] })

    const tiered = shallowMount(PricingEntryCard, {
      props: { entry, videoTiersOnly: true },
    })
    expect(tiered.findComponent(VideoTierRow).exists()).toBe(true)

    const plain = shallowMount(PricingEntryCard, { props: { entry } })
    expect(plain.findComponent(VideoTierRow).exists()).toBe(false)
  })
})

describe('PricingEntryCard per-second video tiers', () => {
  it('offers 4k as the fourth tier', () => {
    const entry = createEntry({
      billing_mode: 'video',
      intervals: [makeInterval('480p'), makeInterval('720p'), makeInterval('1080p')],
    })
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })

    cardState(wrapper).addMediaTier()
    const intervals = lastEmittedEntry(wrapper).intervals

    expect(intervals[3].tier_label).toBe('4k')
  })
})

describe('IntervalRow token interval tier label', () => {
  // token 模式的档位行必须能填标签，否则运营者无法表达 1080p+video 这类档位。
  it('renders the optional video tier label input', () => {
    const wrapper = shallowMount(IntervalRow, {
      props: { interval: makeInterval(''), mode: 'token' },
    })

    expect(wrapper.text()).toContain('admin.channels.form.tierLabelVideo')
    expect(wrapper.text()).toContain('admin.channels.form.inputPrice')
    expect(wrapper.text()).toContain('admin.channels.form.outputPrice')
  })
})
