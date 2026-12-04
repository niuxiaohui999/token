import { beforeEach, describe, expect, it, vi } from 'vitest'
import { RouterLinkStub, mount } from '@vue/test-utils'
import { ref } from 'vue'

/**
 * SidebarNavList 是「接口文档拆三级菜单」引入的递归组件。
 * 它替换了 AppSidebar 里两处平铺 v-for，因此这几个行为是回归重点：
 *   1. 分组项只切换展开态，不导航（与 AppSidebar 原 handleGroupClick 语义一致）；
 *   2. 命中子路由时祖先链**自动展开**（否则刷新页面后子项是收起的，用户找不到当前页）；
 *   3. 第三层（接入 Agent 下的工具页）能被渲染出来 —— 递归自引用一旦写坏就是空白。
 */
const routePath = ref('/keys')

vi.mock('vue-router', () => ({
  useRoute: () => ({
    get path() {
      return routePath.value
    },
  }),
}))

import SidebarNavList, { type SidebarNavItem } from '../SidebarNavList.vue'

const items: SidebarNavItem[] = [
  { path: '/keys', label: 'API 密钥' },
  {
    path: '/api-docs',
    label: '接口文档',
    expandOnly: true,
    children: [
      { path: '/api-docs/text', label: '文本对话' },
      { path: '/api-docs/video', label: '视频生成' },
      {
        path: '/api-docs/agent',
        label: '接入 Agent',
        expandOnly: true,
        children: [{ path: '/api-docs/agent/claude', label: 'Claude Code' }],
      },
    ],
  },
]

function mountList() {
  return mount(SidebarNavList, {
    props: { items },
    global: { stubs: { RouterLink: RouterLinkStub } },
  })
}

describe('SidebarNavList', () => {
  beforeEach(() => {
    routePath.value = '/keys'
  })

  it('渲染顶层普通项为可导航链接', () => {
    const links = mountList().findAllComponents(RouterLinkStub)
    expect(links.map((link) => link.props('to'))).toContain('/keys')
  })

  it('分组项渲染成按钮，点击只切换展开态、不触发导航', async () => {
    const wrapper = mountList()
    const group = wrapper.findAll('button').find((btn) => btn.text().includes('接口文档'))
    expect(group).toBeTruthy()

    expect(wrapper.emitted('navigate')).toBeUndefined()
    await group!.trigger('click')
    expect(wrapper.emitted('navigate')).toBeUndefined()
  })

  it('当前路由命中子项时祖先链自动展开', () => {
    routePath.value = '/api-docs/video'
    const texts = mountList().text()
    expect(texts).toContain('文本对话')
    expect(texts).toContain('视频生成')
    // 未命中「接入 Agent」分支时它保持收起
    expect(texts).not.toContain('Claude Code')
  })

  it('递归渲染到第三层（接入 Agent 下的工具页）', () => {
    routePath.value = '/api-docs/agent/claude'
    const wrapper = mountList()
    const links = wrapper.findAllComponents(RouterLinkStub)
    expect(links.map((link) => link.props('to'))).toContain('/api-docs/agent/claude')
    expect(wrapper.text()).toContain('Claude Code')
  })

  it('子项点击后向上冒泡 navigate 事件（供宿主关闭移动端抽屉）', async () => {
    routePath.value = '/api-docs/text'
    const wrapper = mountList()
    const link = wrapper
      .findAllComponents(RouterLinkStub)
      .find((candidate) => candidate.props('to') === '/api-docs/text')
    await link!.trigger('click')
    expect(wrapper.emitted('navigate')).toEqual([['/api-docs/text']])
  })

  it('折叠态下不展开子层', async () => {
    routePath.value = '/api-docs/video'
    const wrapper = mount(SidebarNavList, {
      props: { items, collapsed: true },
      global: { stubs: { RouterLink: RouterLinkStub } },
    })
    const group = wrapper.findAll('button').find((btn) => btn.text().includes('接口文档'))
    await group!.trigger('click')
    expect(wrapper.text()).not.toContain('视频生成')
  })
})
