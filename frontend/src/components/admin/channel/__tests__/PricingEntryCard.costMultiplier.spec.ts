import { shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import type { PricingFormEntry } from '../types'

/**
 * 定价卡片口径：价格字段填的是**标准价**，成本价/销售价由倍率推出
 *   成本价 = 标准价 × 成本倍率，销售价 = 标准价 × 销售倍率，
 *   空闲时段实付 = 销售价 × 空闲倍率。
 * 本文件锁住「成本倍率」这一格：能填、能提交、能当场看出推算结果。
 */
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function createEntry(overrides: Partial<PricingFormEntry> = {}): PricingFormEntry {
  return {
    models: ['deepseek-v4-flash'],
    billing_mode: 'token',
    input_price: null,
    output_price: null,
    cost_multiplier: null,
    sale_multiplier: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    max_reasoning_effort_multiplier: null,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [] },
    ...overrides,
  }
}

const mountCard = (entry: PricingFormEntry) =>
  shallowMount(PricingEntryCard, { props: { entry, enableCostMultiplier: true } })
const preview = (entry: PricingFormEntry) => mountCard(entry).find('[data-testid="derived-price-preview"]')

describe('PricingEntryCard 成本倍率', () => {
  it('成本倍率输入框渲染初值', () => {
    const wrapper = mountCard(createEntry({ cost_multiplier: '0.5' }))
    const input = wrapper.find('[data-testid="cost-multiplier"]')
    expect(input.exists()).toBe(true)
    expect((input.element as HTMLInputElement).value).toBe('0.5')
  })

  it('改动成本倍率会以字符串提交（清空得到 null）', async () => {
    const wrapper = mountCard(createEntry())
    await wrapper.find('[data-testid="cost-multiplier"]').setValue('0.4')
    expect((wrapper.emitted('update')?.[0]?.[0] as PricingFormEntry).cost_multiplier).toBe('0.4')

    await wrapper.find('[data-testid="cost-multiplier"]').setValue('')
    expect((wrapper.emitted('update')?.[1]?.[0] as PricingFormEntry).cost_multiplier).toBeNull()
  })

  it('标准价 × 成本倍率 与 标准价 × 销售倍率 当场推算出来', () => {
    const el = preview(createEntry({ input_price: 2, cost_multiplier: '0.5', sale_multiplier: '0.7' }))
    expect(el.exists()).toBe(true)
    // 2 × 0.5 = 1（成本价）；2 × 0.7 = 1.4（销售价）
    expect(el.text()).toContain('¥1')
    expect(el.text()).toContain('¥1.4')
  })

  it('未填的倍率不给推算值（留空回落分组倍率，卡片无从得知，猜数是误导）', () => {
    const text = preview(createEntry({ input_price: 2, cost_multiplier: '0.5' })).text()
    expect(text).toContain('¥1')
    expect(text).toContain('—')
  })

  it('两个倍率都没配、或没填标准价时整行不渲染', () => {
    expect(preview(createEntry({ input_price: 2 })).exists()).toBe(false)
    expect(preview(createEntry({ cost_multiplier: '0.5' })).exists()).toBe(false)
  })

  it('非 token 模式不展示（¥/MTok 口径不适用）', () => {
    expect(preview(createEntry({
      billing_mode: 'per_request', input_price: 2, cost_multiplier: '0.5',
    })).exists()).toBe(false)
  })

  it('渠道卡（enableCostMultiplier 未传）不给入口也不展示推算行', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry({ input_price: 2, cost_multiplier: '0.5' }) },
    })
    expect(wrapper.find('[data-testid="cost-multiplier"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="derived-price-preview"]').exists()).toBe(false)
  })
})
