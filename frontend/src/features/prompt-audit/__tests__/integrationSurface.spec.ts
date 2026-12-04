import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'

const here = dirname(fileURLToPath(import.meta.url))
const read = (path: string) => readFileSync(resolve(here, path), 'utf8')

describe('Prompt Audit integration surface', () => {
  it('registers an admin and risk-control guarded route', () => {
    const router = read('../../../router/index.ts')
    expect(router).toContain("path: '/admin/prompt-audit'")
    const route = router.slice(router.indexOf("path: '/admin/prompt-audit'"), router.indexOf("path: '/admin/usage'"))
    expect(route).toContain('requiresAuth: true')
    expect(route).toContain('requiresAdmin: true')
    expect(route).toContain('requiresRiskControl: true')
  })

  it('promotes Prompt Audit to a first-level security entry and drops the content moderation menu', () => {
    const sidebar = read('../../../components/layout/AppSidebar.vue')
    // 终点取下一个菜单项（affiliates）而非 redeem：redeem 排在安全审计之前，
    // 全文件 indexOf 会得到倒置区间并让断言落空（存量脆弱点，2026-09-20 修复）。
    const item = sidebar.slice(sidebar.indexOf("path: '/admin/prompt-audit'"), sidebar.indexOf("path: '/admin/affiliates'"))
    expect(item).toContain("t('nav.securityAudit')")
    expect(item).not.toContain('expandOnly')
    // 内容审核（/admin/risk-control）不再出现在侧边栏，但页面与路由保留：
    // 系统设置 → 风控中心 的入口链接仍可进入该页。
    expect(sidebar).not.toContain("path: '/admin/risk-control'")
  })

  it('keeps Prompt Audit locale trees symmetric and all operational controls named', () => {
    expect(Object.keys(zh.admin.promptAudit)).toEqual(Object.keys(en.admin.promptAudit))
    expect(zh.nav.securityAudit).toBeTruthy()
    expect(en.nav.securityAudit).toBeTruthy()
    const endpoint = read('../components/EndpointPool.vue')
    const events = read('../components/EventWorkspace.vue')
    expect(endpoint).toContain('aria-label')
    expect(events).toContain('aria-label')
    expect(events).toContain('overflow-x-auto')
    expect(events).toContain('sm:grid-cols-2')
  })
})
