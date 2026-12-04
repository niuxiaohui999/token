import { shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import {
  applyIdleMultiplierToPeriods,
  idleMultiplierFromTimePricing,
  type PricingFormEntry,
} from '../types'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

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
    time_pricing: {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [{ start_time: '00:30', end_time: '08:30', multiplier: '0.50' }],
    },
    ...overrides,
  }
}

const mountCard = (entry: PricingFormEntry) =>
  shallowMount(PricingEntryCard, { props: { entry, enableIdlePricing: true } })

describe('PricingEntryCard idle multiplier', () => {
  it('空闲倍率入口默认隐藏，仅在 enableIdlePricing 时出现', () => {
    const hidden = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(hidden.find('[data-testid="idle-multiplier"]').exists()).toBe(false)

    const shown = mountCard(createEntry())
    expect(shown.find('[data-testid="idle-multiplier"]').exists()).toBe(true)
  })

  it('空闲倍率回落到时段倍率（老数据只有 time_pricing）', () => {
    const wrapper = mountCard(createEntry())
    const input = wrapper.find('[data-testid="idle-multiplier"]')
    expect((input.element as HTMLInputElement).value).toBe('0.50')
  })

  it('改空闲倍率会同步改写每个时段的 multiplier', () => {
    const entry = createEntry({
      time_pricing: {
        timezone: 'Asia/Shanghai',
        weekdays_only: false,
        periods: [
          { start_time: '00:30', end_time: '08:30', multiplier: '0.50' },
          { start_time: '18:00', end_time: '22:00', multiplier: '0.50' },
        ],
      },
    })
    const wrapper = mountCard(entry)

    wrapper.find('[data-testid="idle-multiplier"]').setValue('0.60')

    const updated = wrapper.emitted('update')?.[0]?.[0] as PricingFormEntry
    expect(updated.idle_multiplier).toBe('0.60')
    expect(updated.time_pricing.periods.map(p => p.multiplier)).toEqual(['0.60', '0.60'])
    // 原 entry 不可变
    expect(entry.time_pricing.periods.map(p => p.multiplier)).toEqual(['0.50', '0.50'])
  })
})

describe('PricingEntryCard idle hours entry', () => {
  it('「+ 空闲时间」位于「+ 添加视频档位」左边', () => {
    const html = mountCard(createEntry()).html()
    const idleAt = html.indexOf('data-testid="add-idle-time"')
    const tierAt = html.indexOf('admin.channels.form.addVideoTier')

    expect(idleAt).toBeGreaterThan(-1)
    expect(tierAt).toBeGreaterThan(-1)
    expect(idleAt).toBeLessThan(tierAt)
  })

  it('默认隐藏，enableIdlePricing 时出现', () => {
    const hidden = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(hidden.find('[data-testid="add-idle-time"]').exists()).toBe(false)

    expect(mountCard(createEntry()).find('[data-testid="add-idle-time"]').exists()).toBe(true)
  })

  it('点击后追加时间窗，倍率沿用当前空闲倍率', () => {
    const entry = createEntry()
    const wrapper = mountCard(entry)

    wrapper.find('[data-testid="add-idle-time"]').trigger('click')

    const updated = wrapper.emitted('update')?.[0]?.[0] as PricingFormEntry
    expect(updated.time_pricing.periods).toEqual([
      { start_time: '00:30', end_time: '08:30', multiplier: '0.50' },
      { start_time: '', end_time: '', multiplier: '0.50' },
    ])
    expect(entry.time_pricing.periods).toHaveLength(1)
  })

  it('未填空闲倍率时新增时段给 1.00，不造出非法行', () => {
    const entry = createEntry({
      time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
    })
    const wrapper = mountCard(entry)

    wrapper.find('[data-testid="add-idle-time"]').trigger('click')

    const updated = wrapper.emitted('update')?.[0]?.[0] as PricingFormEntry
    expect(updated.idle_multiplier).toBe('1.00')
    expect(updated.time_pricing.periods).toEqual([
      { start_time: '', end_time: '', multiplier: '1.00' },
    ])
  })

  it('无空闲时段时不渲染空闲时段面板', () => {
    const empty = createEntry({
      time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
    })
    const exists = (entry: PricingFormEntry) =>
      mountCard(entry).findComponent({ name: 'IdleTimePricingSection' }).exists()

    expect(exists(empty)).toBe(false)
    expect(exists(createEntry())).toBe(true)
  })

  it('非 token 计费模式不渲染空闲时段面板', () => {
    const wrapper = mountCard(createEntry({ billing_mode: 'per_request' }))
    expect(wrapper.findComponent({ name: 'IdleTimePricingSection' }).exists()).toBe(false)
    // 非 token 模式下「+ 空闲时间」入口也一并收起（该入口在 token 区间区块内）
    expect(wrapper.find('[data-testid="add-idle-time"]').exists()).toBe(false)
  })
})

describe('idle multiplier helpers', () => {
  it('applyIdleMultiplierToPeriods 写空值时不静默按 1 处理', () => {
    const value = {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [
        { start_time: '00:30', end_time: '08:30', multiplier: '0.50' },
        { start_time: '18:00', end_time: '22:00', multiplier: '0.50' },
      ],
    }

    expect(applyIdleMultiplierToPeriods(value, '0.80').periods.map(p => p.multiplier))
      .toEqual(['0.80', '0.80'])
    expect(applyIdleMultiplierToPeriods(value, '').periods.map(p => p.multiplier))
      .toEqual(['', ''])
    expect(applyIdleMultiplierToPeriods(value, null).periods.map(p => p.multiplier))
      .toEqual(['', ''])
    // 不修改入参
    expect(value.periods.map(p => p.multiplier)).toEqual(['0.50', '0.50'])
  })

  it('applyIdleMultiplierToPeriods 无时段时返回默认表单', () => {
    const result = applyIdleMultiplierToPeriods(undefined, '0.70')
    expect(result.periods).toEqual([])
    expect(result.timezone).toBe('Asia/Shanghai')
  })

  it('idleMultiplierFromTimePricing 取首段倍率，无时段返回空串', () => {
    expect(idleMultiplierFromTimePricing({
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [{ start_time: '00:30', end_time: '08:30', multiplier: 0.5 }],
    })).toBe('0.5')
    expect(idleMultiplierFromTimePricing({
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [],
    })).toBe('')
    expect(idleMultiplierFromTimePricing(undefined)).toBe('')
  })
})
