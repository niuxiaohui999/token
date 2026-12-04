import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const USAGE_TABLE = 'src/components/admin/usage/UsageTable.vue'
const USAGE_STATS = 'src/components/admin/usage/UsageStatsCards.vue'
const USER_VIEW = 'src/views/user/UsageView.vue'
const ADMIN_VIEW = 'src/views/admin/UsageView.vue'

const readSource = (path: string) => readFileSync(resolve(path), 'utf8')

/**
 * 「使用记录」页的成本口径屏蔽规则 —— 源码级守护。
 *
 * 规则于 2026-09-14 经三轮收敛定稿，**两端不同**：
 *
 * 用户端（/usage）屏蔽两类：
 *   ① 倍率：费率 × 扣费可反推成本
 *   ② 原始价：成本总价（统计卡上的「标准」是同一个 total_cost，一并屏蔽）
 * 其余一律保留 —— 输出费用、输出单价、输入费用、输入单价、缓存费用，以及
 * 计费档位 / 定档来源 / 请求·取价·上游实测分辨率等「为什么是这个价」的透明度信息。
 * （2026-09-14 追加收敛：输出侧两行曾一并屏蔽，按用户口径恢复。）
 * （2026-09-14 再追加：视频行例外 —— output_cost 即整单成本（等同「原始价」），
 *   组件内按 isVideoUsage 行级隐藏「输出费用」；文本行不受影响。）
 *
 * 管理端（/admin/usage）只屏蔽：输出费用（视频 / Token 计费下它恒等于「原始」行，属重复口径）。
 * 倍率、原始价、输出单价、输入费用等一律保留。
 *
 * 【2026-09-21 增补 · 管理端口径变更】管理端另传 `hideChatCostBreakdown`：**纯对话模型
 * （token 计费、非图像/视频）行的弹卡收起整块「费用明细」，卡片自「服务档位」起**
 * （费用分项与单价不再与 Token 明细重复占版面）。图像 / 视频行不受影响 ——
 * 计费档位、定档来源、分辨率等透明度信息就在该块内。**用户端不传此 prop，语义不变**。
 * 注意与 2026-09-14 回退的那版区分：那一版是**无差别的整块开关**（标识符 `showCostBreakdown`
 * 仍在本文件被禁），本版按「管理端 + 纯对话行」双重限定，用户端与视频透明度不受损。
 *
 * 两端共同下线项：账号倍率 / 账号计费（组件内分支已整体删除，不再是"永远传 false 的开关"）。
 *
 * ⚠️ 用源码断言而非渲染断言：要守的是「宿主在调用点传了什么」。渲染断言会被组件的
 * prop 默认值掩盖（默认 true 时任何宿主看起来都"正常"），是这个仓库踩过的假测试陷阱。
 */
describe('使用记录页成本口径屏蔽规则（调用点契约）', () => {
  it('组件层：账号倍率 / 账号计费分支已下线，旧的粗粒度开关不复存在', () => {
    const src = readSource(USAGE_TABLE)
    // 账号口径整体删除 —— 两端都不要，留着就是"永远为 false 的死开关"
    expect(src).not.toContain('showAccountBilling')
    expect(src).not.toContain('accountBilled')
    expect(src).not.toContain('usage.accountMultiplier')
    expect(src).not.toContain('usage.accountBilled')
    // 上一版 `showCostBreakdown` 会把整块「费用明细」关掉（无差别屏蔽过度），已由逐行开关取代。
    // 该标识符**永久禁用**：2026-09-21 管理端新需求改用 `hideChatCostBreakdown` + `costBreakdownVisible`，
    // 双重限定（管理端才传、纯对话行才收），不得退回成无差别开关。
    expect(src).not.toContain('showCostBreakdown')
    expect(src).toContain('hideChatCostBreakdown')
    expect(src).toContain('costBreakdownVisible')
    expect(src).toContain('showOutputCost')
    expect(src).toContain('showOutputTokenPrice')
    expect(src).toContain('showRate')
    expect(src).toContain('showOriginal')
  })

  it('组件层：视频行的「输出费用」行级隐藏（output_cost 即整单成本）', () => {
    const src = readSource(USAGE_TABLE)
    // 2026-09-14：视频按档位整单计费，output_cost = 整单成本（等同「原始价」），
    // 用户端不得外露；文本行不受影响。管理端本就整体屏蔽此行，此条件对其为 no-op。
    expect(src).toContain('showOutputCost && tooltipData && tooltipData.output_cost > 0 && !isVideoUsage(tooltipData)')
  })

  it('组件层：/1M token 单价按乘销售倍率后的实付价展示', () => {
    // 2026-09-14 用户口径：明细分项（input_cost 等）是原价口径，后端契约
    // ActualCost = TotalCost × rate_multiplier；浮层单价必须按同一倍率换算，
    // 保证「单价 × 用量 = 用户计费」。禁止直接用明细分项反推原价单价。
    const src = readSource(USAGE_TABLE)
    expect(src).toContain('billedTokenPricePerMillion')
    expect(src).not.toContain('formatTokenPricePerMillion(tooltipData')
  })

  it('统计卡：「标准」段已整体移除（2026-09-15 口径：标准既非成本也非售价）', () => {
    const src = readSource(USAGE_STATS)
    expect(src).not.toContain('strikeStandardCost')
    expect(src).not.toContain('showStandardCost')
    expect(src).not.toContain('usage.standardCost')
  })

  it('用户端：只屏蔽倍率 / 原始，统计卡「标准」一并屏蔽；输出侧两行保留', () => {
    const src = readSource(USER_VIEW)
    // 2026-09-14 追加收敛：用户端多删了输出费用/输出单价，按用户口径恢复 —— 只留倍率与原始
    expect(src).toContain(':show-rate="false"')
    expect(src).toContain(':show-original="false"')
    expect(src).not.toContain(':show-output-cost="false"')
    expect(src).not.toContain(':show-output-token-price="false"')
    // 2026-09-15：showStandardCost prop 已删除（两端都不展示），调用点不再传参
    expect(src).not.toContain(':show-standard-cost')
    // 2026-09-21：用户端**不得**传 hideChatCostBreakdown —— 用户侧保留完整计费透明度
    expect(src).not.toContain('hide-chat-cost-breakdown')
  })

  it('管理端：只屏蔽输出费用，倍率与原始价保留；纯对话行收起费用明细块', () => {
    const src = readSource(ADMIN_VIEW)
    expect(src).toContain(':show-output-cost="false"')
    expect(src).not.toContain(':show-output-token-price="false"')
    expect(src).not.toContain(':show-rate="false"')
    expect(src).not.toContain(':show-original="false"')
    // 2026-09-21 新增：管理端启用「纯对话行收起费用明细块」
    expect(src).toContain(':hide-chat-cost-breakdown="true"')
  })

  it('导出列与浮层口径一致：不再带输出费用 / 账号倍率 / 账号计费', () => {
    const admin = readSource(ADMIN_VIEW)
    expect(admin).not.toContain("t('admin.usage.outputCost')")
    expect(admin).not.toContain("t('usage.accountMultiplier')")
    expect(admin).not.toContain("t('usage.accountBilled')")
    // 用户端 CSV 早已收敛：只剩扣费，不含原始价 / 费率
    const user = readSource(USER_VIEW)
    expect(user).not.toContain('total_cost')
    expect(user).not.toContain('rate_multiplier')
  })
})
