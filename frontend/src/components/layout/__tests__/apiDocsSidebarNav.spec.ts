import { existsSync, readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

/**
 * 「接口文档拆三级菜单」的源码级守护（2026-09-21）。
 *
 * 为什么用源码断言而不是渲染断言：这里要守的是**宿主的接线**与**菜单/路由的对应关系**
 * —— AppSidebar 一旦回退成平铺 v-for，组件本身仍然「正常」，渲染测试看不出任何异常，
 * 但三级菜单会凭空消失。同类做法见 views/admin/__tests__/groupsVideoTierCardUsage.spec.ts。
 */
const dir = dirname(fileURLToPath(import.meta.url))
const sidebarSource = readFileSync(resolve(dir, '../AppSidebar.vue'), 'utf8')
const navListSource = readFileSync(resolve(dir, '../SidebarNavList.vue'), 'utf8')
const routerSource = readFileSync(resolve(dir, '../../../router/index.ts'), 'utf8')
const styleSource = readFileSync(resolve(dir, '../../../style.css'), 'utf8')

describe('接口文档三级菜单 · AppSidebar 接线', () => {
  it('引入并使用了递归侧边栏组件（两处：我的账户 + 用户端主菜单）', () => {
    expect(sidebarSource).toContain("import SidebarNavList from '@/components/layout/SidebarNavList.vue'")
    expect(sidebarSource.split('<SidebarNavList').length - 1).toBe(2)
    expect(sidebarSource).toContain(':items="personalNavItems"')
    expect(sidebarSource).toContain(':items="userNavItems"')
  })

  it('不再保留平铺 v-for（回退即三级菜单消失）', () => {
    expect(sidebarSource).not.toContain('v-for="item in personalNavItems"')
    expect(sidebarSource).not.toContain('v-for="item in userNavItems"')
  })

  it('接口文档项是分组：expandOnly + 子项来自文档内容派生', () => {
    expect(sidebarSource).toContain("const apiDocsContent = computed(() => appStore.cachedPublicSettings?.api_docs || '')")
    expect(sidebarSource).toContain('parseApiDocsAgents(apiDocsContent.value)')
    expect(sidebarSource).toContain(
      "{ path: '/api-docs', label: t('nav.apiDocs'), icon: ApiDocsIcon, expandOnly: true, children: apiDocsChildren }",
    )
    expect(sidebarSource).toContain("{ path: '/api-docs/text', label: t('nav.apiDocsText'), icon: ApiDocsTextIcon }")
    expect(sidebarSource).toContain("{ path: '/api-docs/video', label: t('nav.apiDocsVideo'), icon: ApiDocsVideoIcon }")
  })

  it('三个子页各用独立图标（2026-09-21 用户口径：全用书本太单调，不许退回同一个）', () => {
    // 三个子页 + Agent 组的图标各不相同
    expect(sidebarSource).toContain('const ApiDocsTextIcon = {')
    expect(sidebarSource).toContain('const ApiDocsVideoIcon = {')
    expect(sidebarSource).toContain('const ApiDocsAgentIcon = {')
    // 文本页必须是「chat」而不是书本
    expect(sidebarSource).toContain("render: () => h(Icon, { name: 'chat' })")
    // 视频页必须是摄像机路径（Heroicons video-camera）
    expect(sidebarSource).toContain('m15.75 10.5 4.72-4.72a.75.75 0 0 1 1.28.53v11.38')
    // Agent 组必须是拼图块（Heroicons puzzle-piece）
    expect(sidebarSource).toContain('M14.25 6.087c0-.355.186-.676.401-.959')
  })

  it('claude 用 Claude 星芒 logo，workbuddy 用官方 logo 图，未配的 Agent 回落拼图块', () => {
    expect(sidebarSource).toContain('const ClaudeSparkIcon = {')
    expect(sidebarSource).toContain('const WorkBuddyLogoIcon = {')
    // Claude 星芒：品牌陶土色硬编码在图标里（明暗主题都可读）
    expect(sidebarSource).toContain("stroke: '#D97757'")
    // WorkBuddy：用产品自身的 logo 位图，不是近似线稿
    expect(sidebarSource).toContain("src: '/workbuddy-logo.png'")
    // 分派：已配 slug 各回自己的图标，其余回落拼图块
    expect(sidebarSource).toContain("if (slug === 'claude') return ClaudeSparkIcon")
    expect(sidebarSource).toContain("if (slug === 'workbuddy') return WorkBuddyLogoIcon")
    expect(sidebarSource).toContain('return ApiDocsAgentIcon')
    expect(sidebarSource).toContain('icon: agentIcon(agent.slug)')
  })

  it('codex / zcode 用各自官方 logo 位图，不回落拼图块（2026-09-21 用户口径：logo 必须找对）', () => {
    expect(sidebarSource).toContain('const CodexLogoIcon = {')
    expect(sidebarSource).toContain('const ZcodeLogoIcon = {')
    expect(sidebarSource).toContain("src: '/codex-logo-128.png'")
    expect(sidebarSource).toContain("src: '/zcode-logo-128.png'")
    expect(sidebarSource).toContain("if (slug === 'codex') return CodexLogoIcon")
    expect(sidebarSource).toContain("if (slug === 'zcode') return ZcodeLogoIcon")
    // 四个已配 slug 的分派分支齐全（防误删分支回落拼图块）
    for (const branch of ["slug === 'claude'", "slug === 'workbuddy'", "slug === 'codex'", "slug === 'zcode'"]) {
      expect(sidebarSource.split(`if (${branch})`).length - 1).toBe(1)
    }
  })

  it('WorkBuddy/Codex/ZCode logo 位图资源确实在 public 目录（否则图标会 404 变空白）', () => {
    expect(existsSync(resolve(dir, '../../../../public/workbuddy-logo.png'))).toBe(true)
    expect(existsSync(resolve(dir, '../../../../public/codex-logo-128.png'))).toBe(true)
    expect(existsSync(resolve(dir, '../../../../public/zcode-logo-128.png'))).toBe(true)
  })
})

describe('接口文档三级菜单 · 递归组件', () => {
  it('在模板里自引用渲染下一层', () => {
    expect(navListSource).toContain('<SidebarNavList')
    expect(navListSource).toContain("defineOptions({ name: 'SidebarNavList' })")
  })

  it('分组只切换展开态、不导航', () => {
    expect(navListSource).toContain('function handleGroupClick(item: SidebarNavItem)')
    // 折叠态下点了不展开（与拆分前的 AppSidebar 行为一致）
    expect(navListSource).toContain('if (props.collapsed) return')
  })
})

describe('接口文档三级菜单 · 菜单与路由同源', () => {
  it('旧入口重定向到文本对话页', () => {
    expect(routerSource).toContain("path: '/api-docs',")
    expect(routerSource).toContain("redirect: '/api-docs/text'")
  })

  it('三个子路由齐备，且 pageKey 与菜单路径一一对应', () => {
    for (const path of ["'/api-docs/text'", "'/api-docs/video'", "'/api-docs/agent/:slug'"]) {
      expect(routerSource).toContain(path)
    }
    expect(routerSource).toContain("props: { pageKey: 'text' }")
    expect(routerSource).toContain("props: { pageKey: 'video' }")
    expect(routerSource).toContain('pageKey: `agent:${String(route.params.slug')
  })
})

describe('接口文档三级菜单 · 共用样式必须在全局', () => {
  it('sidebar-* 共用类定义在 style.css（scoped 不穿透子组件）', () => {
    for (const rule of ['.sidebar-link-collapsed {', '.sidebar-label {', '.sidebar-label-flex {', '.sidebar-label-collapsed {', '.sidebar-svg-icon {']) {
      expect(styleSource).toContain(rule)
    }
  })
})
