/**
 * Model Plaza API（公开端点，可匿名访问）
 * 以分组为中心的模型价目：分组信息 + 模型渠道定价。
 *
 * 注意：广场接口只下发**最终实付价**，服务端已把分组/用户专属/条目级/分时/阶梯
 * 各层倍率全部折算进单价，响应报文里不含任何倍率字段（连键名都没有）。
 * 因此这里独立定义一套只含绝对价的类型，不复用 channels.ts 的共享结构
 * （UserSupportedModelPricing 里带 *_multiplier / sale_multiplier）。
 */

import { apiClient } from './client'
import type { BillingMode } from '@/constants/channel'

/**
 * 多档时的计价基准：
 * - whole_request：整单按所在档单价计价（目录阶梯、渠道区间）；
 * - marginal：仅超出阈值的部分按该档单价计价（平台旧规则）。
 */
export type PlazaLongContextBasis = 'whole_request' | 'marginal'

/** 广场定价区间：档位信息 + 已折算的绝对单价。 */
export interface PlazaPricingInterval {
  min_tokens: number
  max_tokens: number | null
  tier_label?: string
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_read_price: number | null
  per_request_price: number | null
}

/** 广场定价：所有价格均为已折算的最终实付价（标准时段）。 */
export interface PlazaPricing {
  billing_mode: BillingMode
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_read_price: number | null
  image_input_price: number | null
  image_output_price: number | null
  per_request_price: number | null
  intervals: PlazaPricingInterval[]
}

/** 分时时段：配置时区当天 [start_time, end_time) 内的实付单价（已折算，不含倍率）。 */
export interface PlazaTimePricingPeriod {
  start_time: string
  end_time: string
  input_price?: number | null
  output_price?: number | null
  cache_write_price?: number | null
  cache_read_price?: number | null
  per_request_price?: number | null
  /**
   * 档位价在该时段的取值（视频分档模型才有）。
   *
   * 上面那组平价字段对视频分档模型无意义——那里装的是「兜底基础价 × 时段倍率」，
   * 而该模型按档位计价，兜底价不是任何一档的真实单价。故档位价逐档下发，前端逐档渲染。
   */
  intervals?: PlazaPricingInterval[]
}

/** 计费会生效的分时时段（仅倍率 ≠ 1 的时段，已按开始时间升序）。 */
export interface PlazaTimePricing {
  /** IANA 时区名，如 Asia/Shanghai。 */
  timezone: string
  /** true 时时段仅周一至周五生效，周末整天按标准价计费。 */
  weekdays_only?: boolean
  periods: PlazaTimePricingPeriod[]
}

export interface PlazaModel {
  name: string
  platform: string
  /** 实收口径的最终展示定价：档位与单价均为已折算绝对值。 */
  pricing: PlazaPricing | null
  /**
   * true 表示该模型的官方价目带多档阶梯。官方参考价本身不下发，
   * 此标记仅用于「分组关闭阶梯计费时实付只展示基础档」的提示文案。
   */
  has_official_ladder?: boolean
  /** 仅多档模型返回。 */
  long_context_basis?: PlazaLongContextBasis
  /** 仅配置了分时计费的模型返回。 */
  time_pricing?: PlazaTimePricing
  /**
   * true 表示 pricing.intervals 是视频档位价（<分辨率>[+video]），
   * 而不是 token 上下文阶梯：档位价与 token 数无关、输入与输出同价，
   * 展示时用单列「档位 → 单价」而不是输入/输出两列。
   */
  video_tier_pricing?: boolean
  /**
   * true 表示该模型「定价条目命中但一个价都没配 / 没条目且不在内置价卡」——
   * 与计费侧 fail-closed（ErrModelPricingUnavailable）同一判据。此时 pricing 里
   * 全是探针 0，展示层必须渲染「-」而不是 0.00（后者会被误读成免费）。
   */
  pricing_unavailable?: boolean
  /**
   * true 表示该模型属视频生成平台（ctyun_video / wujie_video）。
   * 前端据此提供「文本 / 视频」模态筛选标签。
   */
  is_video?: boolean
  /**
   * 模型厂商（按名称前缀推断）：deepseek / bytedance / zhipu / moonshot / baidu / alibaba / other。
   * 前端据此提供厂商筛选 chip。
   */
  vendor?: string
  /**
   * 折扣（折）：该模型生效的销售倍率 × 10，只在该倍率落在 (0,1) 时下发，
   * 供卡片右上角「官方价 N 折」角标使用；未下发即不打折（不渲染角标）。
   * 注意这是个折算好的展示数，不是倍率字段 —— 广场仍然只给绝对价。
   */
  discount?: number
  /**
   * true 表示该模型当前没有可调度上游在供（仅由暂停调度的账号映射而来）：
   * 卡片整卡灰化，右上角显示「维护中」。上游恢复调度后该标记自动消失。
   */
  maintenance?: boolean
}

export interface ModelPlazaGroup {
  id: number
  name: string
  description: string
  platform: string
  /** 'standard' | 'subscription' */
  subscription_type: string
  /** 高峰窗口仅披露时段，不披露倍数（价格已在各模型价目里折算）。 */
  peak_rate_enabled: boolean
  peak_start: string
  peak_end: string
  is_exclusive: boolean
  /** 分组是否启用长上下文阶梯计费；false 时实付列只展示最低档。 */
  long_context_pricing_enabled: boolean
  models: PlazaModel[]
}

export interface ModelPlazaResponse {
  /** 管理员配置的全局价格说明（Markdown）。 */
  description: string
  groups: ModelPlazaGroup[]
}

/** 获取模型广场数据。开关未启用时后端返回 404。 */
export async function getModelPlaza(options?: { signal?: AbortSignal }): Promise<ModelPlazaResponse> {
  const { data } = await apiClient.get<ModelPlazaResponse>('/model-plaza', {
    signal: options?.signal
  })
  return data
}

export const modelPlazaAPI = { getModelPlaza }

export default modelPlazaAPI
