<template>
  <BaseDialog :show="show" :title="t('admin.agents.bulk.title')" width="normal" @close="$emit('close')">
    <div class="space-y-3">
      <p class="text-sm text-gray-600 dark:text-gray-400">
        {{ t('admin.agents.bulk.hint', { count: selectedIds.length }) }}
      </p>

      <!-- 动作选择（每个选项一个唯一键，启用/禁用分开） -->
      <div class="space-y-2">
        <label
          v-for="opt in actions"
          :key="opt.key"
          class="flex cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors"
          :class="choice === opt.key
            ? 'border-primary-400 bg-primary-50/50 dark:border-primary-500 dark:bg-primary-900/20'
            : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'"
        >
          <input v-model="choice" type="radio" :value="opt.key" class="mt-1" />
          <span class="flex-1">
            <span class="block text-sm font-medium text-gray-900 dark:text-gray-100">{{ opt.label }}</span>
            <span class="mt-0.5 block text-xs text-gray-500 dark:text-gray-400">{{ opt.desc }}</span>
          </span>
        </label>
      </div>

      <!-- 倍率输入（仅设倍率时） -->
      <div v-if="choice === 'cost_multiplier'" class="space-y-1">
        <label class="text-xs text-gray-600 dark:text-gray-300">{{ t('admin.agents.detail.agentMultiplier') }}</label>
        <input
          v-model="multiplier"
          type="number"
          step="0.05"
          min="0"
          :placeholder="t('admin.agents.bulk.multiplierPlaceholder')"
          class="w-full rounded-md border border-gray-200 px-3 py-2 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
        />
        <p class="text-xs text-gray-400">{{ t('admin.agents.detail.agentMultiplierHint') }}</p>
      </div>

      <p
        v-if="choice === 'demote'"
        class="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-500/10 dark:text-amber-300"
      >
        {{ t('admin.agents.bulk.demoteWarn') }}
      </p>
    </div>

    <template #footer>
      <div class="flex justify-end gap-2">
        <button
          type="button"
          class="rounded-md border border-gray-200 px-3 py-1.5 text-sm text-gray-600 transition-colors hover:border-gray-300 dark:border-dark-600 dark:text-gray-300"
          @click="$emit('close')"
        >
          {{ t('common.cancel') }}
        </button>
        <button
          type="button"
          class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
          :disabled="saving || !valid"
          @click="submit"
        >
          {{ saving ? '…' : t('admin.agents.bulk.confirm') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import { batchAgents, type AgentBatchPayload } from '@/api/agent'

/** 批量动作选择键（启用/禁用各占一个键，避免同值 radio 无法区分） */
type BulkChoice = 'cost_multiplier' | 'status_active' | 'status_disabled' | 'demote'

const props = defineProps<{ show: boolean; selectedIds: number[] }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'done'): void }>()

const { t } = useI18n()
const appStore = useAppStore()

const choice = ref<BulkChoice>('cost_multiplier')
const multiplier = ref('')
const saving = ref(false)

const actions = computed<Array<{ key: BulkChoice; label: string; desc: string }>>(() => [
  { key: 'cost_multiplier', label: t('admin.agents.bulk.actionMultiplier'), desc: t('admin.agents.bulk.actionMultiplierDesc') },
  { key: 'status_active', label: t('admin.agents.bulk.actionEnable'), desc: t('admin.agents.bulk.actionEnableDesc') },
  { key: 'status_disabled', label: t('admin.agents.bulk.actionDisable'), desc: t('admin.agents.bulk.actionDisableDesc') },
  { key: 'demote', label: t('admin.agents.bulk.actionDemote'), desc: t('admin.agents.bulk.actionDemoteDesc') },
])

watch(
  () => props.show,
  (show) => {
    if (show) {
      choice.value = 'cost_multiplier'
      multiplier.value = ''
    }
  },
)

const parsedMultiplier = (): number | null => {
  // 🔴 v-model 绑 type="number" 时值可能被 Vue 转成 number，必须 String() 后再 trim
  const raw = String(multiplier.value ?? '').trim()
  if (raw === '') return null
  return Number(raw)
}

const valid = computed(() => {
  if (props.selectedIds.length === 0) return false
  if (choice.value !== 'cost_multiplier') return true
  const raw = String(multiplier.value ?? '').trim()
  if (raw === '') return true // 空 = 清除倍率（按 1 计）
  const n = Number(raw)
  return Number.isFinite(n) && n >= 0
})

const submit = async () => {
  saving.value = true
  try {
    let payload: AgentBatchPayload
    if (choice.value === 'cost_multiplier') {
      payload = { user_ids: props.selectedIds, action: 'cost_multiplier', cost_multiplier: parsedMultiplier() }
    } else if (choice.value === 'demote') {
      payload = { user_ids: props.selectedIds, action: 'demote' }
    } else {
      payload = {
        user_ids: props.selectedIds,
        action: 'status',
        status: choice.value === 'status_active' ? 'active' : 'disabled',
      }
    }
    const resp = await batchAgents(payload)
    appStore.showSuccess(t('admin.agents.bulk.done', { count: resp.affected ?? props.selectedIds.length }))
    emit('done')
    emit('close')
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  } finally {
    saving.value = false
  }
}
</script>
