import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaModelCard from '../PlazaModelCard.vue'
import type { PlazaModel } from '@/api/modelPlaza'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

/**
 * 视频分档模型：档位标签是「分辨率[+video]」，档位行输入输出同价。
 * 价格全部为后端折算后的最终实付价——前端不再乘任何倍率。
 */
function videoTierModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'cdance2.0-0807',
    platform: 'ctyun_video',
    video_tier_pricing: true,
    pricing: {
      billing_mode: 'token',
      input_price: 1.6e-5,
      output_price: 1.6e-5,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: [
        { min_tokens: 0, max_tokens: null, tier_label: '480p', input_price: 3.68e-5, output_price: 3.68e-5 },
        { min_tokens: 0, max_tokens: null, tier_label: '480p+video', input_price: 2.24e-5, output_price: 2.24e-5 }
      ]
    },
    ...overrides
  }
}

/** 普通 token 阶梯模型（对照组）。 */
function tokenLadderModel(): PlazaModel {
  return {
    name: 'gpt-5.4',
    platform: 'openai',
    pricing: {
      billing_mode: 'token',
      input_price: 2.5e-6,
      output_price: 1e-5,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: [
        { min_tokens: 0, max_tokens: 272000, tier_label: '≤272K', input_price: 2.5e-6, output_price: 1e-5 },
        { min_tokens: 272000, max_tokens: null, tier_label: '>272K', input_price: 5e-6, output_price: 2e-5 }
      ]
    }
  }
}

function mountCard(model: PlazaModel) {
  return mount(PlazaModelCard, { props: { model } })
}

describe('PlazaModelCard 视频档位价单列形态', () => {
  it('标记为视频档位价时按单列「档位 → 单价」渲染,不出现输入/输出两列', () => {
    const wrapper = mountCard(videoTierModel())

    expect(wrapper.text()).toContain('modelPlaza.table.videoTier')
    // 档位标签 + 实付单价(3.68e-5 × 1e6 = 36.80 / 2.24e-5 × 1e6 = 22.40)
    expect(wrapper.text()).toContain('480p')
    // 2026-09-15 展示口径：+video → +input video（落库标签不变，仅显示层转换）
    expect(wrapper.text()).toContain('480p+input video')
    expect(wrapper.text()).not.toContain('+video')
    expect(wrapper.text()).toContain('¥36.80')
    expect(wrapper.text()).toContain('¥22.40')
    // 单列形态下不再渲染 token 的输入/输出表头
    expect(wrapper.text()).not.toContain('modelPlaza.table.input')
    expect(wrapper.text()).not.toContain('modelPlaza.table.output')
    // 每个档位价只出现一次(两列渲染会各写一遍)
    expect(wrapper.text().split('¥36.80')).toHaveLength(2)
  })

  it('单价为后端折算后的最终价,前端不再二次乘算', () => {
    // 旧版会拿 pricing.sale_multiplier 再乘一遍；该字段已从广场 DTO 移除，
    // 即便数据里残留也不得影响展示价。
    const model = videoTierModel()
    Object.assign(model.pricing!, { sale_multiplier: 1.5 })
    const wrapper = mountCard(model)
    expect(wrapper.text()).toContain('¥36.80')
    expect(wrapper.text()).not.toContain('¥55.20')
  })

  it('不渲染倍率角标与官方参考价区块', () => {
    const wrapper = mountCard(videoTierModel())
    const text = wrapper.text()
    expect(text).not.toContain('modelPlaza.table.officialPrice')
    // 任何 `N.NNx` 形态的倍率角标都不应出现
    expect(text).not.toMatch(/\d+(\.\d+)?x/)
  })

  it('兜底基础价不参与展示:档位列表只列档位价', () => {
    const wrapper = mountCard(videoTierModel())
    // 兜底价 1.6e-5 × 1e6 = 16.00，不应作为单价出现
    expect(wrapper.text()).not.toContain('¥16.00')
  })

  it('未标记视频档位价时保持 token 两列形态(契约回归)', () => {
    const wrapper = mountCard(tokenLadderModel())
    expect(wrapper.text()).not.toContain('modelPlaza.table.videoTier')
    expect(wrapper.text()).toContain('modelPlaza.table.input')
    expect(wrapper.text()).toContain('modelPlaza.table.output')
    expect(wrapper.text()).toContain('¥2.50')
  })

  it('标记为视频档位价但没有档位时回落 token 形态,不出现空的档位表', () => {
    const model = videoTierModel()
    model.pricing!.intervals = []
    const wrapper = mountCard(model)
    expect(wrapper.text()).not.toContain('modelPlaza.table.videoTier')
    expect(wrapper.text()).toContain('modelPlaza.table.input')
    // 无档位时展示兜底基础价
    expect(wrapper.text()).toContain('¥16.00')
  })

  it('视频档位模式下的分时时段行逐档展示该时段档位价,不用兜底价硬算', () => {
    const model = videoTierModel()
    model.time_pricing = {
      timezone: 'Asia/Shanghai',
      periods: [
        {
          start_time: '00:30:00',
          end_time: '08:30:00',
          input_price: 8e-6,
          intervals: [
            { min_tokens: 0, max_tokens: null, tier_label: '480p', input_price: 1.84e-5, output_price: 1.84e-5 },
            { min_tokens: 0, max_tokens: null, tier_label: '480p+video', input_price: 1.12e-5, output_price: 1.12e-5 }
          ]
        }
      ]
    }
    const wrapper = mountCard(model)
    const text = wrapper.text()
    expect(text).toContain('00:30–08:30')
    // 时段档位价：1.84e-5 × 1e6 = 18.40；1.12e-5 × 1e6 = 11.20
    expect(text).toContain('¥18.40')
    expect(text).toContain('¥11.20')
    // 兜底平价 8e-6 × 1e6 = 8.00，是失真的数，不得作为单价出现
    expect(text).not.toContain('¥8.00')
  })
})

describe('PlazaModelCard 折扣角标（数字来自模型的销售倍率）', () => {
  const badge = (model: PlazaModel) =>
    mountCard(model).find('[data-testid="plaza-discount-badge"]')

  it('后端下发 discount 时按下发的折数渲染角标', () => {
    const wrapper = mountCard({ ...tokenLadderModel(), discount: 7 })
    const el = wrapper.find('[data-testid="plaza-discount-badge"]')
    expect(el.exists()).toBe(true)
    expect(el.text()).toContain('官方价')
    expect(el.text()).toContain('7')
    expect(el.text()).toContain('折！')
  })

  it('折数带小数按原值渲染（0.75 倍率 → 7.5 折）', () => {
    expect(badge({ ...tokenLadderModel(), discount: 7.5 }).text()).toContain('7.5')
  })

  it('抹掉浮点尾巴（0.7 × 10 的 7.000000000000001）', () => {
    const text = badge({ ...tokenLadderModel(), discount: 0.7 * 10 }).text()
    expect(text).toContain('7')
    expect(text).not.toContain('7.0000')
  })

  it('未配销售倍率（后端不下发）时不渲染角标', () => {
    expect(badge(tokenLadderModel()).exists()).toBe(false)
    expect(badge({ ...tokenLadderModel(), discount: 0 }).exists()).toBe(false)
  })
})

describe('PlazaModelCard 分时时段价（token 形态）', () => {
  it('时段行直接渲染后端折算好的时段输入/输出单价', () => {
    const model = tokenLadderModel()
    model.pricing!.intervals = []
    model.time_pricing = {
      timezone: 'Asia/Shanghai',
      periods: [
        {
          start_time: '00:30:00',
          end_time: '08:30:00',
          input_price: 1.25e-6,
          output_price: 5e-6
        }
      ]
    }
    const wrapper = mountCard(model)
    const text = wrapper.text()
    expect(text).toContain('00:30–08:30')
    expect(text).toContain('¥1.25')
    expect(text).toContain('¥5.00')
  })
})

describe('PlazaModelCard 维护中（上游停止调度）', () => {
  it('maintenance 时右上角渲染「维护中」角标,整卡灰化且去掉 hover 交互', () => {
    const wrapper = mountCard({ ...tokenLadderModel(), maintenance: true })
    const badge = wrapper.find('[data-testid="plaza-maintenance-badge"]')
    expect(badge.exists()).toBe(true)
    expect(badge.text()).toBe('维护中')
    const cls = (wrapper.element as HTMLElement).classList
    expect(cls.contains('grayscale')).toBe(true)
    expect(cls.contains('opacity-70')).toBe(true)
    expect(cls.contains('hover:-translate-y-0.5')).toBe(false)
  })

  it('维护中的模型不再渲染折扣角标', () => {
    const wrapper = mountCard({ ...tokenLadderModel(), maintenance: true, discount: 7 })
    expect(wrapper.find('[data-testid="plaza-maintenance-badge"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="plaza-discount-badge"]').exists()).toBe(false)
  })

  it('未下发 maintenance 时保持原交互,不出现维护中角标', () => {
    const wrapper = mountCard(tokenLadderModel())
    expect(wrapper.find('[data-testid="plaza-maintenance-badge"]').exists()).toBe(false)
    const cls = (wrapper.element as HTMLElement).classList
    expect(cls.contains('grayscale')).toBe(false)
    expect(cls.contains('hover:-translate-y-0.5')).toBe(true)
  })
})
