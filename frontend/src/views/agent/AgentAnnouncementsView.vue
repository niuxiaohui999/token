<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="card p-3">
        <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.announcements.hint') }}</div>
      </div>

      <div class="card">
        <div class="border-b border-gray-100 px-4 py-3 dark:border-dark-700/50">
          <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.announcements.title') }}</div>
        </div>
        <LoadingSpinner v-if="loading" class="py-12" />
        <EmptyState v-else-if="rows.length === 0" :title="t('agent.announcements.empty')" class="py-10" />
        <div v-else class="divide-y divide-gray-100 dark:divide-dark-700/50">
          <div v-for="a in rows" :key="a.id" class="px-4 py-3">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-gray-900 dark:text-gray-100">{{ a.title }}</span>
              <span v-if="!a.read_at" class="rounded bg-primary-50 px-1.5 py-0.5 text-[10px] font-medium text-primary-700 dark:bg-primary-500/15 dark:text-primary-300">
                {{ t('agent.announcements.unread') }}
              </span>
              <span class="ml-auto text-xs text-gray-400">{{ formatDate(a.created_at) }}</span>
            </div>
            <div class="mt-1 whitespace-pre-wrap text-sm text-gray-600 dark:text-gray-300">{{ a.content }}</div>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import { useAppStore } from '@/stores/app'
import announcementsAPI from '@/api/announcements'
import type { UserAnnouncement } from '@/types'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const rows = ref<UserAnnouncement[]>([])

const formatDate = (s: string | undefined) => (s ? new Date(s).toLocaleDateString() : '-')

const load = async () => {
  loading.value = true
  try {
    rows.value = await announcementsAPI.list()
  } catch (error) {
    console.error('Failed to load announcements:', error)
    appStore.showError(t('agent.loadFailed'))
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
