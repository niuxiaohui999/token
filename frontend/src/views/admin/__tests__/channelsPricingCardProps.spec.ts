import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

function readSource(path: string): string {
  return readFileSync(resolve(path), 'utf8')
}

/**
 * `ChannelsView` 是 `PricingEntryCard` 的另一个调用方（分组卡是 `GroupsView`）。
 * 分组卡那边有 `groupsVideoTierCardUsage.spec.ts` 守着，渠道卡这边一直没有 ——
 * 而两者的 prop 契约**恰好相反**，误传的后果是静默丢能力，所以在这里钉住。
 *
 * 1. **不传 `video-tiers-only`**。渠道层没有「上游按分辨率分档」这一说：它的 token
 *    定价兜底成本价是真实生效的（`applyTokenOverrides` 把渠道价写进 BasePricing），
 *    一旦进视频卡形态，这张兜底价会被整块隐藏 —— 运营者配了却看不见，等于丢配置。
 * 2. **不传 `hide-add-interval-button`**。渠道层的上下文区间**真实生效**
 *    （`filterValidIntervals(chPricing.Intervals)` 保留非档位行），入口必须保留；
 *    分组层才需要收掉它（`GroupVideoTierIntervals` 只留档位行）。
 * 3. **必须传 `enable-time-pricing` + `enable-tier-multipliers`**。分时倍率与分层倍率
 *    是渠道侧独有的能力，漏传不会报错，只会让功能凭空消失。
 */
describe('ChannelsView pricing card wiring', () => {
  const source = readSource('src/views/admin/ChannelsView.vue')

  it('does not put the channel cards into the video-tier form', () => {
    // 渠道卡必须保持普通 token 定价卡：兜底成本价可见可改。
    expect(source.match(/video-tiers-only/g) || []).toHaveLength(0)
  })

  it('keeps the context-interval entry on the channel cards', () => {
    // 渠道层上下文区间真实生效，入口不能收。
    expect(source.match(/hide-add-interval-button/g) || []).toHaveLength(0)
  })

  it('renders exactly two pricing cards bound to the section platform', () => {
    expect(source.match(/<PricingEntryCard/g) || []).toHaveLength(2)
    // 两处的平台都来自真实配置源，不是写死的常量。
    // 收窄到「定价卡块内」：页面上还有 PlatformIcon 之类的其它组件也用 section.platform。
    const bound = source.match(/<PricingEntryCard[\s\S]{0,400}?:platform="section\.platform"/g) || []
    expect(bound).toHaveLength(2)
  })

  it('keeps the channel-only time pricing and tier multiplier capabilities', () => {
    expect(source.match(/enable-time-pricing/g) || []).toHaveLength(1)
    expect(source.match(/enable-tier-multipliers/g) || []).toHaveLength(1)
  })

  it('does not offer the cost multiplier on channel cards', () => {
    // 渠道定价落在独立表 `channel_model_pricing`（每价格一列），该表既没有
    // cost_multiplier 也没有 sale_multiplier 列 —— 填了会在写库时被静默丢弃。
    // 与其摆一个不生效的输入框，不如不给入口；等渠道表补列后再打开这里
    // （同时把 PricingEntryCard 的 enableCostMultiplier 默认值一并复核）。
    expect(source.match(/enable-cost-multiplier/g) || []).toHaveLength(0)
  })
})
