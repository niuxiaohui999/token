<template>
  <AppLayout>
    <TablePageLayout>
      <template #filters>
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex-1 text-sm text-gray-500 dark:text-dark-400">
            {{ t('admin.modelContext.description') }}
          </div>
          <div class="flex flex-wrap items-center justify-end gap-2">
            <button
              @click="loadItems"
              :disabled="loading"
              class="btn btn-secondary"
              :title="t('common.refresh')"
            >
              <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button @click="openCreate" class="btn btn-primary">
              <Icon name="plus" size="md" class="mr-1" />
              {{ t('admin.modelContext.add') }}
            </button>
          </div>
        </div>
      </template>

      <template #table>
        <DataTable
          :columns="columns"
          :data="items"
          :loading="loading"
        >
          <template #cell-model="{ value }">
            <span class="font-medium text-gray-900 dark:text-white">{{ value }}</span>
          </template>

          <template #cell-context_window="{ value }">
            <span class="text-sm text-gray-700 dark:text-gray-200">{{ formatNumber(value) }}</span>
          </template>

          <template #cell-max_output_tokens="{ value }">
            <span v-if="value == null" class="text-sm text-gray-400 dark:text-dark-400">
              {{ t('admin.modelContext.unlimited') }}
            </span>
            <span v-else class="text-sm text-gray-700 dark:text-gray-200">{{ formatNumber(value) }}</span>
          </template>

          <template #cell-updated_at="{ value }">
            <span class="text-sm text-gray-500 dark:text-dark-400">{{ formatDateTime(value) }}</span>
          </template>

          <template #cell-actions="{ row }">
            <div class="flex items-center gap-2">
              <button class="btn btn-secondary btn-sm" @click="openEdit(row)">
                {{ t('common.edit') }}
              </button>
              <button class="btn btn-danger btn-sm" @click="askDelete(row)">
                {{ t('common.delete') }}
              </button>
            </div>
          </template>
        </DataTable>
      </template>
    </TablePageLayout>

    <!-- Create/Edit Dialog -->
    <BaseDialog
      :show="showEditDialog"
      :title="isEditing ? t('admin.modelContext.edit') : t('admin.modelContext.add')"
      @close="closeEdit"
    >
      <form id="model-context-form" @submit.prevent="handleSave" class="space-y-3">
        <div>
          <label class="input-label">{{ t('admin.modelContext.form.model') }}</label>
          <input
            v-model="form.model"
            type="text"
            class="input"
            :disabled="isEditing"
            :placeholder="t('admin.modelContext.form.modelPlaceholder')"
            required
          />
        </div>
        <div>
          <label class="input-label">{{ t('admin.modelContext.form.contextWindow') }}</label>
          <input v-model.number="form.contextWindow" type="number" min="1" class="input" required />
          <p class="input-hint mt-1">{{ t('admin.modelContext.form.contextWindowHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.modelContext.form.maxOutputTokens') }}</label>
          <input v-model.number="form.maxOutputTokens" type="number" min="1" class="input" />
          <p class="input-hint mt-1">{{ t('admin.modelContext.form.maxOutputTokensHint') }}</p>
        </div>
      </form>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-secondary" @click="closeEdit">{{ t('common.cancel') }}</button>
          <button type="submit" form="model-context-form" class="btn btn-primary" :disabled="saving">
            {{ t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Delete Confirmation -->
    <ConfirmDialog
      :show="showDeleteDialog"
      :title="t('admin.modelContext.delete')"
      :message="t('admin.modelContext.deleteConfirm', { model: deletingItem?.model ?? '' })"
      :confirm-text="t('common.delete')"
      :cancel-text="t('common.cancel')"
      danger
      @confirm="confirmDelete"
      @cancel="showDeleteDialog = false"
    />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { formatDateTime, formatNumber } from '@/utils/format'
import { modelContextWindowAPI } from '@/api/admin'
import type { ModelContextWindow } from '@/api/admin/modelContext'
import type { Column } from '@/components/common/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const appStore = useAppStore()

const items = ref<ModelContextWindow[]>([])
const loading = ref(false)

const showEditDialog = ref(false)
const isEditing = ref(false)
const saving = ref(false)
const form = reactive({
  model: '',
  contextWindow: null as number | null,
  maxOutputTokens: null as number | null
})

const showDeleteDialog = ref(false)
const deletingItem = ref<ModelContextWindow | null>(null)

const columns = computed<Column[]>(() => [
  { key: 'model', label: t('admin.modelContext.columns.model'), sortable: true },
  { key: 'context_window', label: t('admin.modelContext.columns.contextWindow'), sortable: true },
  { key: 'max_output_tokens', label: t('admin.modelContext.columns.maxOutputTokens') },
  { key: 'updated_at', label: t('admin.modelContext.columns.updatedAt'), sortable: true },
  { key: 'actions', label: t('admin.modelContext.columns.actions') }
])

async function loadItems() {
  loading.value = true
  try {
    const data = await modelContextWindowAPI.list()
    items.value = data.items || []
  } catch (error: any) {
    console.error('Failed to load model context windows:', error)
    appStore.showError(error.response?.data?.message || t('admin.modelContext.failedToLoad'))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  isEditing.value = false
  form.model = ''
  form.contextWindow = null
  form.maxOutputTokens = null
  showEditDialog.value = true
}

function openEdit(item: ModelContextWindow) {
  isEditing.value = true
  form.model = item.model
  form.contextWindow = item.context_window
  form.maxOutputTokens = item.max_output_tokens
  showEditDialog.value = true
}

function closeEdit() {
  showEditDialog.value = false
}

async function handleSave() {
  if (saving.value) return
  const contextWindow = Number(form.contextWindow)
  if (!form.model.trim() || !Number.isInteger(contextWindow) || contextWindow <= 0) {
    appStore.showError(t('admin.modelContext.invalidForm'))
    return
  }
  let maxOutput: number | null = null
  if (form.maxOutputTokens != null && form.maxOutputTokens !== 0) {
    const v = Number(form.maxOutputTokens)
    if (!Number.isInteger(v) || v <= 0) {
      appStore.showError(t('admin.modelContext.invalidForm'))
      return
    }
    maxOutput = v
  }
  saving.value = true
  try {
    await modelContextWindowAPI.upsert({
      model: form.model.trim(),
      context_window: contextWindow,
      max_output_tokens: maxOutput
    })
    appStore.showSuccess(t('common.success'))
    closeEdit()
    await loadItems()
  } catch (error: any) {
    console.error('Failed to save model context window:', error)
    appStore.showError(error.response?.data?.message || t('admin.modelContext.failedToSave'))
  } finally {
    saving.value = false
  }
}

function askDelete(item: ModelContextWindow) {
  deletingItem.value = item
  showDeleteDialog.value = true
}

async function confirmDelete() {
  if (!deletingItem.value) return
  try {
    await modelContextWindowAPI.remove(deletingItem.value.model)
    appStore.showSuccess(t('common.success'))
    showDeleteDialog.value = false
    deletingItem.value = null
    await loadItems()
  } catch (error: any) {
    console.error('Failed to delete model context window:', error)
    appStore.showError(error.response?.data?.message || t('admin.modelContext.failedToDelete'))
  }
}

onMounted(() => {
  void loadItems()
})

defineExpose({ items, form, openCreate, openEdit, handleSave, askDelete, confirmDelete })
</script>
