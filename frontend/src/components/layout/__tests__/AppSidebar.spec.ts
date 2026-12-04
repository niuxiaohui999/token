import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

describe('AppSidebar custom SVG styles', () => {
  // 2026-09-21：这几条 sidebar-* 类被 AppSidebar 与递归子组件 SidebarNavList 共用，
  // 已从本组件的 <style scoped> 搬到全局 style.css —— scoped 样式不穿透子组件内部元素，
  // 留在 scoped 块里子组件会丢样式。断言改为「规则存在于全局样式表」，
  // 同时保留「不得覆盖上传 SVG 的 fill/stroke」这条不变量（两个来源一起查）。
  const combinedSource = componentSource + styleSource

  it('defines the shared SVG icon rule in the global stylesheet', () => {
    expect(styleSource).toContain('.sidebar-svg-icon {')
    expect(styleSource).toContain('color: currentColor;')
    expect(styleSource).toContain('display: block;')
    expect(styleSource).toContain('.sidebar-svg-icon svg {')
  })

  it('does not override uploaded SVG fill or stroke colors', () => {
    expect(combinedSource).not.toContain('stroke: currentColor;')
    expect(combinedSource).not.toContain('fill: none;')
  })

  it('keeps the shared collapse classes out of the scoped block', () => {
    // 反向守卫：这几个类回迁到 AppSidebar 的 scoped 块会再次让 SidebarNavList 丢样式
    expect(componentSource).not.toContain('.sidebar-label {')
    expect(componentSource).not.toContain('.sidebar-label-collapsed {')
    expect(componentSource).not.toContain('.sidebar-link-collapsed {')
  })
})

describe('AppSidebar scroll position persistence', () => {
  it('binds a template ref to the sidebar nav element', () => {
    expect(componentSource).toContain('ref="sidebarNavRef"')
    expect(componentSource).toContain('sidebar-nav')
  })

  it('declares sidebarNavRef in script setup', () => {
    expect(componentSource).toContain("const sidebarNavRef = ref<HTMLElement | null>(null)")
  })

  it('saves scroll position on beforeUnmount', () => {
    expect(componentSource).toContain('onBeforeUnmount')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('sidebarNavRef.value.scrollTop')
  })

  it('restores scroll position on mount', () => {
    expect(componentSource).toContain('onMounted')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('nextTick')
  })
})

describe('AppSidebar collapsible groups', () => {
  it('lets the user collapse a group even while a child route is active', () => {
    // The expand state must come from the user's override first, falling back
    // to the active-route heuristic only when the user has not clicked yet.
    expect(componentSource).toContain('const groupExpandOverrides = ref<Map<string, boolean>>(new Map())')
    expect(componentSource).not.toContain('expandedGroups.value.has(item.path) || isGroupActive(item)')
  })
})

describe('AppSidebar header styles', () => {
  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
  })
})

describe('用户端隐藏的导航项（2026-09-21 用户口径）', () => {
  const routerPath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../router/index.ts')
  const routerSource = readFileSync(routerPath, 'utf8')
  // 「代码行」判定：行首（可有缩进）直接是 { path: '/monitor' / '/subscriptions' —— 注释掉的行首是 //
  const activeEntryLines = componentSource
    .split('\n')
    .filter((line) => /^\s*\{ path: '\/(monitor|subscriptions)'/.test(line))

  it('「渠道状态」与「我的订阅」不再出现在用户端菜单里', () => {
    expect(activeEntryLines).toEqual([])
  })

  it('隐藏方式是「注释掉 + 留回退说明」，不是删掉（回退只需还原一行）', () => {
    expect(componentSource).toContain("// { path: '/monitor', label: t('nav.channelStatus')")
    expect(componentSource).toContain("// { path: '/subscriptions', label: t('nav.mySubscriptions')")
    expect(componentSource).toContain('只是**从导航隐藏**')
  })

  it('路由与页面保留（隐藏导航不等于删功能）', () => {
    expect(routerSource).toContain("path: '/monitor',")
    expect(routerSource).toContain("path: '/subscriptions',")
  })

  it('管理端同名入口不受影响（/admin/channels/monitor、/admin/subscriptions 仍在）', () => {
    expect(componentSource).toContain("path: '/admin/channels/monitor'")
    expect(componentSource).toContain("path: '/admin/subscriptions'")
  })
})
