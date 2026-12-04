import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import ModelContextView from '../ModelContextView.vue'
import type { ModelContextWindow } from '@/api/admin/modelContext'

const listMock = vi.fn()
const upsertMock = vi.fn()
const removeMock = vi.fn()
const showErrorMock = vi.fn()
const showSuccessMock = vi.fn()

vi.mock('@/api/admin', () => ({
  modelContextWindowAPI: {
    list: (...args: unknown[]) => listMock(...args),
    upsert: (...args: unknown[]) => upsertMock(...args),
    remove: (...args: unknown[]) => removeMock(...args)
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: (...args: unknown[]) => showErrorMock(...args),
    showSuccess: (...args: unknown[]) => showSuccessMock(...args)
  })
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

const slotPassThrough = { template: '<div><slot /><slot name="filters" /><slot name="table" /></div>' }
const dialogStub = {
  props: ['show', 'title'],
  template: '<div v-if="show" class="dialog-stub"><slot /><slot name="footer" /></div>'
}
const confirmStub = {
  props: ['show', 'title', 'message'],
  template: '<div v-if="show" class="confirm-stub"><button class="confirm-btn" @click="$emit(\'confirm\')">ok</button></div>',
  emits: ['confirm', 'cancel']
}
const iconStub = { template: '<i />' }

const SAMPLE: ModelContextWindow = {
  model: 'qwen3.8-27b',
  context_window: 262144,
  max_output_tokens: null,
  updated_at: '2026-11-26T15:00:00Z'
}

function mountView() {
  return mount(ModelContextView, {
    global: {
      stubs: {
        AppLayout: slotPassThrough,
        TablePageLayout: slotPassThrough,
        DataTable: { template: '<div class="dt"><slot /><slot name="cell-model" v-for="r in []" /></div>' },
        BaseDialog: dialogStub,
        ConfirmDialog: confirmStub,
        Icon: iconStub,
        EmptyState: true
      }
    }
  })
}

describe('ModelContextView', () => {
  beforeEach(() => {
    listMock.mockReset()
    upsertMock.mockReset()
    removeMock.mockReset()
    showErrorMock.mockReset()
    showSuccessMock.mockReset()
    listMock.mockResolvedValue({ items: [SAMPLE] })
    upsertMock.mockResolvedValue({ model: 'm' })
    removeMock.mockResolvedValue({ model: 'm' })
  })

  it('loads and renders registered models', async () => {
    const wrapper = mountView()
    await new Promise((r) => setTimeout(r, 0))
    await wrapper.vm.$nextTick()
    expect(listMock).toHaveBeenCalled()
    // 表格单元格插槽被 stub 掉时至少校验数据已载入（通过组件内部状态）
    expect((wrapper.vm as any).items).toHaveLength(1)
    expect((wrapper.vm as any).items[0].model).toBe('qwen3.8-27b')
  })

  it('saves a new entry via upsert with the expected payload', async () => {
    const wrapper = mountView()
    await wrapper.vm.$nextTick()
    const vm = wrapper.vm as any
    vm.openCreate()
    vm.form.model = 'New-Model'
    vm.form.contextWindow = 131072
    vm.form.maxOutputTokens = 32768
    await vm.handleSave()
    await wrapper.vm.$nextTick()
    expect(upsertMock).toHaveBeenCalledWith({
      model: 'new-model',
      context_window: 131072,
      max_output_tokens: 32768
    })
    expect(showSuccessMock).toHaveBeenCalled()
  })

  it('saves without max_output_tokens as null', async () => {
    const wrapper = mountView()
    await wrapper.vm.$nextTick()
    const vm = wrapper.vm as any
    vm.openCreate()
    vm.form.model = 'bare-model'
    vm.form.contextWindow = 8192
    vm.form.maxOutputTokens = null
    await vm.handleSave()
    expect(upsertMock).toHaveBeenCalledWith({
      model: 'bare-model',
      context_window: 8192,
      max_output_tokens: null
    })
  })

  it('rejects a non-positive context window without calling upsert', async () => {
    const wrapper = mountView()
    await wrapper.vm.$nextTick()
    const vm = wrapper.vm as any
    vm.openCreate()
    vm.form.model = 'bad-model'
    vm.form.contextWindow = 0
    await vm.handleSave()
    expect(upsertMock).not.toHaveBeenCalled()
    expect(showErrorMock).toHaveBeenCalled()
  })

  it('deletes via the remove endpoint with the model name', async () => {
    const wrapper = mountView()
    await wrapper.vm.$nextTick()
    const vm = wrapper.vm as any
    vm.askDelete(SAMPLE)
    await vm.confirmDelete()
    await wrapper.vm.$nextTick()
    expect(removeMock).toHaveBeenCalledWith('qwen3.8-27b')
    expect(showSuccessMock).toHaveBeenCalled()
  })

  it('surfaces load errors through the toast', async () => {
    listMock.mockRejectedValueOnce(new Error('boom'))
    const wrapper = mountView()
    await new Promise((r) => setTimeout(r, 0))
    await wrapper.vm.$nextTick()
    expect(showErrorMock).toHaveBeenCalled()
  })
})
