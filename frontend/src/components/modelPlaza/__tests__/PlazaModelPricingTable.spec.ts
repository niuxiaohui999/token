import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaModelPricingTable from '../PlazaModelPricingTable.vue'
import type { PlazaModel, PlazaPricing, PlazaPricingInterval } from '@/api/modelPlaza'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

function pricing(overrides: Partial<PlazaPricing> = {}): PlazaPricing {
  return {
    billing_mode: 'token',
    input_price: 3e-6,
    output_price: 1.5e-5,
    cache_write_price: 3.75e-6,
    cache_read_price: 3e-7,
    image_input_price: null,
    image_output_price: null,
    per_request_price: null,
    intervals: [],
    ...overrides
  }
}

function tokenModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'claude-sonnet',
    platform: 'anthropic',
    pricing: pricing(),
    ...overrides
  }
}

function mountTable(models: PlazaModel[], platform?: string) {
  return mount(PlazaModelPricingTable, { props: { models, platform } })
}

describe('PlazaModelPricingTable 实付价展示', () => {
  it('按 ¥/1M 展示后端下发的最终单价,价格保底 2 位小数', () => {
    const wrapper = mountTable([tokenModel()])
    const text = wrapper.text()
    expect(text).toContain('¥3.00')
    expect(text).toContain('¥15.00')
    // 缓存写 / 读(超过 2 位小数原样保留)
    expect(text).toContain('¥3.75')
    expect(text).toContain('¥0.30')
  })

  it('单价已是最终实付价,前端不再二次乘算', () => {
    const model = tokenModel()
    // 旧版会拿 sale_multiplier 再乘一遍；该字段已从广场 DTO 移除。
    Object.assign(model.pricing!, { sale_multiplier: 2 })
    const text = mountTable([model]).text()
    expect(text).toContain('¥3.00')
    expect(text).not.toContain('¥6.00')
  })

  it('不渲染官方价列与倍率列,任何倍率角标都不出现', () => {
    const wrapper = mountTable([tokenModel()])
    const text = wrapper.text()
    expect(text).not.toContain('modelPlaza.table.officialPrice')
    expect(text).not.toContain('modelPlaza.table.rate')
    expect(text).not.toContain('modelPlaza.table.maxReasoningMultiplierBadge')
    expect(text).not.toMatch(/\d+(\.\d+)?x/)
  })

  it('实付价分别展示自定义 5m 与 1h 缓存写入价', () => {
    const model = tokenModel({
      pricing: pricing({ cache_write_1h_price: 6e-6 })
    })
    const text = mountTable([model]).text()
    expect(text).toContain('¥3.75')
    expect(text).toContain('¥6.00')
  })
})

describe('PlazaModelPricingTable 排序', () => {
  it('按实付输出价从高到低排序', () => {
    const cheap = tokenModel({ name: 'cheap', pricing: pricing({ output_price: 1e-6 }) })
    const pricey = tokenModel({ name: 'pricey', pricing: pricing({ output_price: 9e-5 }) })
    const wrapper = mountTable([cheap, pricey])
    const names = wrapper.findAll('tbody tr td:first-child').map((td) => td.text())
    expect(names[0]).toContain('pricey')
  })

  it('按图片/按次计费的模型沉到末尾,不与 token 模型混排', () => {
    const image = tokenModel({
      name: 'img-model',
      pricing: pricing({ billing_mode: 'image', per_request_price: 1e-3 })
    })
    const token = tokenModel({ name: 'token-model' })
    const wrapper = mountTable([image, token])
    const names = wrapper.findAll('tbody tr td:first-child').map((td) => td.text())
    expect(names[0]).toContain('token-model')
    expect(names[1]).toContain('img-model')
  })

  it('输出价相同时按模型名降序(新版本号在前)', () => {
    const v55 = tokenModel({ name: 'gpt-5.5' })
    const v56 = tokenModel({ name: 'gpt-5.6' })
    const wrapper = mountTable([v55, v56])
    const names = wrapper.findAll('tbody tr td:first-child').map((td) => td.text())
    expect(names[0]).toContain('gpt-5.6')
  })
})

describe('PlazaModelPricingTable 阶梯与缓存', () => {
  function ladderModel(intervals: PlazaPricingInterval[]): PlazaModel {
    return tokenModel({
      name: 'gpt-5.6-sol',
      platform: 'openai',
      pricing: pricing({ input_price: 5e-6, output_price: 3e-5, intervals })
    })
  }

  it('token 阶梯内联进输入/输出列,档位标签只在输入列', () => {
    const wrapper = mountTable([
      ladderModel([
        { min_tokens: 0, max_tokens: 272000, tier_label: '', input_price: 5e-6, output_price: 3e-5, cache_write_price: null, cache_read_price: null, per_request_price: null },
        { min_tokens: 272000, max_tokens: null, tier_label: '', input_price: 1e-5, output_price: 6e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
      ])
    ])
    const text = wrapper.text()
    expect(text).toContain('≤272K')
    expect(text).toContain('>272K')
    expect(text).toContain('¥5.00')
    expect(text).toContain('¥10.00')
    expect(text).toContain('¥60.00')
  })

  it('无标签的多档按区间生成统一形态并按下限升序展示', () => {
    const wrapper = mountTable([
      ladderModel([
        { min_tokens: 200000, max_tokens: null, tier_label: '', input_price: 2e-5, output_price: 9e-5, cache_write_price: null, cache_read_price: null, per_request_price: null },
        { min_tokens: 0, max_tokens: 100000, tier_label: '', input_price: 5e-6, output_price: 3e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
      ])
    ])
    const text = wrapper.text()
    expect(text).toContain('≤100K')
    expect(text).toContain('>200K')
    // 升序:≤100K 的价先出现
    expect(text.indexOf('¥5.00')).toBeLessThan(text.indexOf('¥20.00'))
  })

  it('实付缓存列按档分行,与输入/输出列对齐', () => {
    const wrapper = mountTable([
      ladderModel([
        { min_tokens: 0, max_tokens: 272000, tier_label: '≤272K', input_price: 5e-6, output_price: 3e-5, cache_write_price: 1e-6, cache_read_price: 1e-7, per_request_price: null },
        { min_tokens: 272000, max_tokens: null, tier_label: '>272K', input_price: 1e-5, output_price: 6e-5, cache_write_price: 2e-6, cache_read_price: 2e-7, per_request_price: null }
      ])
    ])
    const text = wrapper.text()
    expect(text).toContain('¥1.00')
    expect(text).toContain('¥2.00')
    expect(text).toContain('¥0.10')
    expect(text).toContain('¥0.20')
  })

  it('边际计价在模型名旁加徽章并换用边际说明', () => {
    const wrapper = mountTable([
      tokenModel({
        long_context_basis: 'marginal',
        pricing: pricing({
          intervals: [
            { min_tokens: 0, max_tokens: null, tier_label: '', input_price: 1e-5, output_price: 1e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
          ]
        })
      })
    ])
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.marginalBadge')
    expect(wrapper.find('[title="modelPlaza.table.tierHintMarginal"]').exists()).toBe(true)
  })
})

describe('PlazaModelPricingTable 分时计价', () => {
  it('标准行 + 每时段一行,时段行价格取该时段单价', () => {
    const model = tokenModel({
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '00:30:00', end_time: '08:30:00', input_price: 1.5e-6, output_price: 7.5e-6 }]
      }
    })
    const wrapper = mountTable([model])
    const text = wrapper.text()
    expect(text).toContain('00:30–08:30')
    // 标准价与时段价都在
    expect(text).toContain('¥3.00')
    expect(text).toContain('¥1.50')
    expect(text).toContain('¥7.50')
  })

  it('仅工作日生效时时段行带工作日前缀', () => {
    const model = tokenModel({
      time_pricing: {
        timezone: 'Asia/Shanghai',
        weekdays_only: true,
        periods: [{ start_time: '00:30:00', end_time: '08:30:00', input_price: 1.5e-6 }]
      }
    })
    const text = mountTable([model]).text()
    expect(text).toContain('modelPlaza.table.timePricingWeekdays')
  })

  it('无分时配置时只有一行,不渲染时段标注', () => {
    const wrapper = mountTable([tokenModel()])
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
  })
})

describe('PlazaModelPricingTable 视频档位', () => {
  function videoModel(periods?: PlazaModel['time_pricing']): PlazaModel {
    return tokenModel({
      name: 'cdance2.0-0807',
      platform: 'ctyun_video',
      video_tier_pricing: true,
      pricing: pricing({
        billing_mode: 'token',
        input_price: 1.6e-5,
        output_price: 1.6e-5,
        intervals: [
          { min_tokens: 0, max_tokens: null, tier_label: '480p', input_price: 3.68e-5, output_price: 3.68e-5, cache_write_price: null, cache_read_price: null, per_request_price: null },
          { min_tokens: 0, max_tokens: null, tier_label: '480p+video', input_price: 2.24e-5, output_price: 2.24e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
        ]
      }),
      ...(periods ? { time_pricing: periods } : {})
    })
  }

  it('整块合成一列档位表,同一个档位价不再写三遍', () => {
    const wrapper = mountTable([videoModel()])
    const text = wrapper.text()
    expect(text).toContain('480p')
    // 2026-09-15 展示口径：+video → +input video（落库标签不变，仅显示层转换）
    expect(text).toContain('480p+input video')
    expect(text).not.toContain('+video')
    expect(text).toContain('¥36.80')
    expect(text).toContain('¥22.40')
    expect(text.split('¥36.80')).toHaveLength(2)
  })

  it('时段行的档位价取该时段的档位价,不是拿兜底平价算', () => {
    const wrapper = mountTable([
      videoModel({
        timezone: 'Asia/Shanghai',
        periods: [
          {
            start_time: '00:30:00',
            end_time: '08:30:00',
            input_price: 8e-6,
            intervals: [
              { min_tokens: 0, max_tokens: null, tier_label: '480p', input_price: 1.84e-5, output_price: 1.84e-5, cache_write_price: null, cache_read_price: null, per_request_price: null },
              { min_tokens: 0, max_tokens: null, tier_label: '480p+video', input_price: 1.12e-5, output_price: 1.12e-5, cache_write_price: null, cache_read_price: null, per_request_price: null }
            ]
          }
        ]
      })
    ])
    const text = wrapper.text()
    expect(text).toContain('¥18.40')
    expect(text).toContain('¥11.20')
    // 兜底平价 × 时段倍率 = ¥8.00，是失真的数，不得出现
    expect(text).not.toContain('¥8.00')
  })

  it('未标记 video_tier_pricing 时保持输入/输出/缓存三列(契约回归)', () => {
    const wrapper = mountTable([tokenModel()])
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.input')
    expect(text).toContain('modelPlaza.table.output')
    expect(text).toContain('modelPlaza.table.cache')
  })
})

describe('PlazaModelPricingTable 按次/按图计费', () => {
  it('按次模型展示单次价与单位后缀', () => {
    const model = tokenModel({
      pricing: pricing({ billing_mode: 'per_request', per_request_price: 0.02 })
    })
    const text = mountTable([model]).text()
    expect(text).toContain('¥0.02')
    expect(text).toContain('modelPlaza.table.perUnitRequest')
  })

  it('按图模型展示阶梯芯片,不把 image_output_price(每 token)当按次价', () => {
    const model = tokenModel({
      pricing: pricing({
        billing_mode: 'image',
        image_input_price: 1e-5,
        image_output_price: 3e-5,
        per_request_price: null,
        intervals: [
          { min_tokens: 0, max_tokens: null, tier_label: '1024x1024', input_price: null, output_price: null, cache_write_price: null, cache_read_price: null, per_request_price: 0.04 }
        ]
      })
    })
    const text = mountTable([model]).text()
    expect(text).toContain('1024x1024')
    expect(text).toContain('¥0.04')
    expect(text).toContain('modelPlaza.table.perUnitImage')
  })
})

describe('PlazaModelPricingTable 缺价展示（G8）', () => {
  it('pricing_unavailable 的 token 模型显示「价格未配置」，不显示 0.00', () => {
    const model = tokenModel({
      pricing_unavailable: true,
      pricing: pricing({ input_price: 0, output_price: 0, cache_write_price: null, cache_read_price: null })
    })
    const wrapper = mountTable([model])
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.pricingUnavailable')
    expect(text).not.toContain('¥0.00')
    expect(wrapper.find('[title="modelPlaza.table.pricingUnavailableHint"]').exists()).toBe(true)
  })

  it('未标记缺价的模型不受影响（契约回归）', () => {
    const text = mountTable([tokenModel()]).text()
    expect(text).not.toContain('modelPlaza.table.pricingUnavailable')
    expect(text).toContain('¥3.00')
  })
})

describe('PlazaModelPricingTable 平台徽章', () => {
  // 供货平台是内部路由信息，广场对客一律不下发/不展示（后端把 models[].platform
  // 泛化为分组平台）。同名多平台的行不再用徽章区分 —— 泄露供货渠道的代价更大。
  it('不展示平台徽章（即使模型平台与分组平台不同）', () => {
    const a = tokenModel({ name: 'same', platform: 'anthropic' })
    const b = tokenModel({ name: 'same', platform: 'openai' })
    const text = mountTable([a, b], 'composite').text()
    expect(text).not.toContain('Anthropic')
    expect(text).not.toContain('OpenAI')
    expect(text.match(/same/g)).toHaveLength(2)
  })
})
