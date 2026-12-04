import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const STATS = 'src/components/user/dashboard/UserDashboardStats.vue'
const CHARTS = 'src/components/user/dashboard/UserDashboardCharts.vue'
const BAR = 'src/components/user/dashboard/UserDashboardBarChart.vue'

const readSource = (path: string) => readFileSync(resolve(path), 'utf8')

/**
 * 用户端仪表盘只暴露「扣费」，不暴露成本口径。
 *
 * 背景：这批组件**只被** `views/user/DashboardView.vue` 使用（管理端有自己的
 * `views/admin/DashboardView.vue` + `admin.dashboard.*` 键），所以是直接删除展示，
 * 而不是像 `components/charts/*DistributionChart.vue`（用户端与管理端共用）那样加 prop。
 *
 * 三处组件曾有 4 个展示位点露出「标准」成本（`total_cost` / `today_cost`）：
 *   1. Stats 今日费用行 ` / ¥today_cost`
 *   2. Stats 累计费用行 ` / ¥total_cost`
 *   3. Charts 模型分布表「标准」列（表头 + 单元格 `model.cost`）
 *   4. RecentUsage 最近使用行 ` / ¥total_cost`（该组件已随用户端仪表盘改版删除）
 *   5. BarChart 新增的两张柱状图（消费金额 / Tokens）只许取 `actual_cost` / `total_tokens`
 *
 * 这些断言是源码级的：要守的是「模板里不再引用该字段」，渲染测试反而会被
 * props 的默认值/可选链掩盖（字段缺失时渲染出空串，断言容易写成永远通过）。
 */
describe('用户端仪表盘不暴露成本口径', () => {
  it.each([STATS, CHARTS, BAR])('%s 不再引用「实际 / 标准」这对键', (file) => {
    const src = readSource(file)
    expect(src).not.toContain("'dashboard.actual'")
    expect(src).not.toContain("'dashboard.standard'")
  })

  it('UserDashboardStats 不再渲染 today_cost / total_cost', () => {
    const src = readSource(STATS)
    expect(src).not.toContain('formatCost(stats?.today_cost')
    expect(src).not.toContain('formatCost(stats?.total_cost')
  })

  it('UserDashboardCharts 不再渲染 model.cost 列', () => {
    const src = readSource(CHARTS)
    expect(src).not.toContain('formatCost(model.cost)')
  })

  it('UserDashboardBarChart 只取 actual_cost / total_tokens', () => {
    const src = readSource(BAR)
    expect(src).toContain('p.actual_cost')
    expect(src).toContain('p.total_tokens')
    expect(src).not.toContain('p.cost')
    expect(src).not.toContain('total_cost')
  })

  it('仍在展示「金额」的组件使用 dashboard.amount 键', () => {
    for (const file of [STATS, CHARTS]) {
      expect(readSource(file)).toContain('dashboard.amount')
    }
  })
})
