import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import ApiDocsView from '../ApiDocsView.vue'

const { appStore } = vi.hoisted(() => ({
  appStore: {
    cachedPublicSettings: {} as Record<string, unknown>,
    publicSettingsLoaded: true,
    fetchPublicSettings: vi.fn(),
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => appStore,
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

function mountView(settings: Record<string, unknown> = {}) {
  appStore.cachedPublicSettings = { ...settings }

  return mount(ApiDocsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div data-testid="layout"><slot /></div>' },
        Icon: { template: '<span data-testid="icon" />' },
      },
    },
  })
}

describe('ApiDocsView', () => {
  beforeEach(() => {
    appStore.publicSettingsLoaded = true
    appStore.fetchPublicSettings.mockClear()
  })

  it('renders admin HTML content inline', () => {
    const wrapper = mountView({ api_docs: '<h2 id="quickstart">Quickstart</h2>' })

    expect(wrapper.get('#quickstart').text()).toBe('Quickstart')
    expect(wrapper.find('iframe').exists()).toBe(false)
  })

  it('embeds http(s) content in an iframe and trims whitespace', () => {
    const wrapper = mountView({ api_docs: ' https://docs.example.com/api ' })

    expect(wrapper.get('iframe').attributes('src')).toBe('https://docs.example.com/api')
    expect(wrapper.find('.api-docs-content').exists()).toBe(false)
  })

  it('does not treat non-http schemes as iframe URLs', () => {
    const wrapper = mountView({ api_docs: 'javascript:alert(1)' })

    expect(wrapper.find('iframe').exists()).toBe(false)
    // 非 URL 输入按正文渲染，且不会出现在 iframe src 中
    expect(wrapper.get('.api-docs-content').text()).toContain('javascript:alert(1)')
  })

  it('falls back to the empty state when content is blank', () => {
    const wrapper = mountView({ api_docs: '  \n\t ' })

    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.find('.api-docs-content').exists()).toBe(false)
    expect(wrapper.text()).toContain('apiDocs.emptyTitle')
  })

  it('fetches public settings once when they are not loaded yet', async () => {
    appStore.publicSettingsLoaded = false

    mountView({ api_docs: '' })

    expect(appStore.fetchPublicSettings).toHaveBeenCalledOnce()
  })

  it('does not refetch public settings when they are already loaded', () => {
    mountView({ api_docs: '' })

    expect(appStore.fetchPublicSettings).not.toHaveBeenCalled()
  })
})
