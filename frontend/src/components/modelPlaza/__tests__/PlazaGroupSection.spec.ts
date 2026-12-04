import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaGroupSection from '../PlazaGroupSection.vue'
import PlazaModelCard from '../PlazaModelCard.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { ModelPlazaGroup, PlazaModel } from '@/api/modelPlaza'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    // 带参调用时把插值参数也拼进文本，便于断言「窗口已渲染但倍数未出现」。
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key} ${Object.values(params).join(' ')}` : key
    })
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ cachedPublicSettings: null })
}))

/** 官方带多档阶梯的模型：广场只下发 has_official_ladder 标记，不下发官方价。 */
function ladderModel(tiers: number): PlazaModel {
  return {
    name: 'gpt-5.6-sol',
    platform: 'openai',
    has_official_ladder: tiers > 1,
    pricing: {
      billing_mode: 'token',
      input_price: 5e-6,
      output_price: 3e-5,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    }
  }
}

function group(overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup {
  return {
    id: 1,
    name: 'g',
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    is_exclusive: false,
    long_context_pricing_enabled: true,
    models: [ladderModel(2)],
    ...overrides
  }
}

function mountSection(g: ModelPlazaGroup) {
  return mount(PlazaGroupSection, {
    props: { group: g },
    global: {
      stubs: {
        Icon: true,
        PlatformIcon: true,
        PlazaModelCard: true
      }
    }
  })
}

const NOTE = 'modelPlaza.detail.longContextDisabledNote'

describe('PlazaGroupSection 长上下文说明', () => {
  it('分组关闭阶梯且组内有官方阶梯模型时显示说明', () => {
    const wrapper = mountSection(group({ long_context_pricing_enabled: false }))
    expect(wrapper.text()).toContain(NOTE)
  })

  it('分组开启阶梯时不显示', () => {
    const wrapper = mountSection(group({ long_context_pricing_enabled: true }))
    expect(wrapper.text()).not.toContain(NOTE)
  })

  it('分组关闭但组内模型无官方阶梯时不显示', () => {
    const wrapper = mountSection(
      group({ long_context_pricing_enabled: false, models: [ladderModel(1)] })
    )
    expect(wrapper.text()).not.toContain(NOTE)
  })

  it('旧后端缺少开关字段时不显示', () => {
    const g = group()
    delete (g as Partial<ModelPlazaGroup>).long_context_pricing_enabled
    const wrapper = mountSection(g)
    expect(wrapper.text()).not.toContain(NOTE)
  })
})

describe('PlazaGroupSection 高峰提示', () => {
  it('分组启用高峰时只披露时段,不带倍数', () => {
    const wrapper = mountSection(
      group({
        peak_rate_enabled: true,
        peak_start: '14:00',
        peak_end: '18:00'
      })
    )
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.detail.peakNote')
    expect(text).toContain('14:00-18:00')
    // 倍率不对外：窗口描述里不得出现 `×N` 形态
    expect(text).not.toContain('×')
  })

  it('分组未启用高峰时不显示高峰提示', () => {
    const wrapper = mountSection(group())
    expect(wrapper.text()).not.toContain('modelPlaza.detail.peakNote')
  })
})

describe('PlazaGroupSection 倍率不外泄', () => {
  it('分组徽章关闭倍率展示', () => {
    const wrapper = mountSection(group())
    expect(wrapper.findComponent(GroupBadge).props('showRate')).toBe(false)
  })

  it('模型卡片不再接收任何倍率类 props', () => {
    const wrapper = mountSection(group())
    const card = wrapper.findComponent(PlazaModelCard)
    const props = Object.keys(card.props())
    expect(props.some((p) => /rate|multiplier/i.test(p))).toBe(false)
  })

  it('卡片保持后端返回顺序（前端不再二次排序）', () => {
    const cheap: PlazaModel = {
      ...ladderModel(1),
      name: 'cheap',
      pricing: { ...ladderModel(1).pricing!, output_price: 1e-6 }
    }
    const pricey: PlazaModel = {
      ...ladderModel(1),
      name: 'pricey',
      pricing: { ...ladderModel(1).pricing!, output_price: 9e-5 }
    }
    const wrapper = mountSection(group({ models: [cheap, pricey] }))
    const cards = wrapper.findAllComponents(PlazaModelCard)
    expect(cards[0].props('model').name).toBe('cheap')
    expect(cards[1].props('model').name).toBe('pricey')
  })
})
