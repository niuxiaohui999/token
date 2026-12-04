<template>
  <BaseDialog :show="show" :title="t('admin.agents.promote.title')" width="normal" @close="$emit('close')">
    <div class="space-y-3">
      <p class="text-sm text-gray-600 dark:text-gray-400">{{ t('admin.agents.promote.hint') }}</p>

      <div class="relative">
        <input
          v-model="keyword"
          type="text"
          :placeholder="t('admin.agents.promote.placeholder')"
          class="w-full rounded-md border border-gray-200 px-3 py-2 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
          @input="onInput"
        />
        <span v-if="loading" class="absolute right-3 top-2.5 text-xs text-gray-400">…</span>
      </div>

      <div v-if="results.length > 0" class="max-h-72 overflow-y-auto rounded-lg border border-gray-100 dark:border-dark-700/50">
        <button
          v-for="u in results"
          :key="u.user_id"
          type="button"
          class="flex w-full items-center gap-2 border-b border-gray-50 px-3 py-2 text-left text-sm last:border-0 hover:bg-gray-50 dark:border-dark-700/30 dark:hover:bg-dark-700"
          @click="doPromote(u)"
        >
          <span class="font-medium text-gray-900 dark:text-gray-100">{{ u.email }}</span>
          <span v-if="u.username" class="text-xs text-gray-500 dark:text-gray-400">{{ u.username }}</span>
          <span class="ml-auto rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-500 dark:bg-dark-700 dark:text-gray-400">{{ u.role }}</span>
        </button>
      </div>
      <div v-else-if="keyword.trim() && !loading" class="rounded-lg border border-dashed border-gray-200 px-3 py-2 text-center text-xs text-gray-400 dark:border-dark-600">
        {{ t('admin.agents.promote.notFound') }}
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import { promoteAgent, searchAgentUsers, type AgentUserRef } from '@/api/agent'

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'promoted', user: AgentUserRef): void }>()

const { t } = useI18n()
const appStore = useAppStore()

const keyword = ref('')
const results = ref<AgentUserRef[]>([])
const loading = ref(false)

watch(
  () => props.show,
  (show) => {
    if (show) {
      keyword.value = ''
      results.value = []
    }
  },
)

const onInput = async () => {
  if (!keyword.value.trim()) {
    results.value = []
    return
  }
  loading.value = true
  try {
    results.value = await searchAgentUsers(keyword.value, 'all')
  } catch (error) {
    console.error(error)
    results.value = []
  } finally {
    loading.value = false
  }
}

const doPromote = async (u: AgentUserRef) => {
  try {
    await promoteAgent(u.user_id)
    appStore.showSuccess(t('admin.agents.promote.done', { email: u.email }))
    emit('promoted', u)
    emit('close')
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  }
}
</script>
