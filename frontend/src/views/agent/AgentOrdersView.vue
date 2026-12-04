<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="card p-3">
        <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.orders.caveat') }}</div>
      </div>

      <div class="card">
        <div class="border-b border-gray-100 px-4 py-3 dark:border-dark-700/50">
          <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.orders.title') }}</div>
        </div>
        <LoadingSpinner v-if="loading" class="py-12" />
        <EmptyState v-else-if="rows.length === 0" :title="t('agent.orders.empty')" class="py-10" />
        <div v-else class="overflow-x-auto">
          <table class="w-full text-sm">
            <thead>
              <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                <th class="px-4 py-2 font-medium">{{ t('agent.orders.orderNo') }}</th>
                <th class="px-4 py-2 font-medium">{{ t('agent.columns.user') }}</th>
                <th class="px-4 py-2 text-right font-medium">{{ t('agent.orders.amount') }}</th>
                <th class="px-4 py-2 text-right font-medium">{{ t('agent.orders.payAmount') }}</th>
                <th class="px-4 py-2 font-medium">{{ t('agent.orders.status') }}</th>
                <th class="px-4 py-2 font-medium">{{ t('agent.orders.type') }}</th>
                <th class="px-4 py-2 text-right font-medium">{{ t('agent.orders.createdAt') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="o in rows" :key="o.id" class="border-b border-gray-50 last:border-0 dark:border-dark-700/30">
                <td class="px-4 py-2 font-mono text-xs text-gray-500 dark:text-gray-400">{{ o.out_trade_no || `#${o.id}` }}</td>
                <td class="px-4 py-2 text-gray-900 dark:text-gray-100">{{ o.user_email }}</td>
                <td class="px-4 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">¥{{ formatMoney(o.amount) }}</td>
                <td class="px-4 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">¥{{ formatMoney(o.pay_amount) }}</td>
                <td class="px-4 py-2 text-gray-600 dark:text-gray-300">{{ o.status || '-' }}</td>
                <td class="px-4 py-2 text-gray-600 dark:text-gray-300">{{ o.payment_type || '-' }}</td>
                <td class="px-4 py-2 text-right text-xs text-gray-500 dark:text-gray-400">{{ formatTime(o.created_at) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="total > pageSize" class="border-t border-gray-100 px-4 py-3 dark:border-dark-700/50">
          <Pagination :page="page" :page-size="pageSize" :total="total" @update:page="onPage" @update:pageSize="onPageSize" />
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
import Pagination from '@/components/common/Pagination.vue'
import { useAppStore } from '@/stores/app'
import { getAgentOrders, type AgentOrderRow } from '@/api/agent'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const rows = ref<AgentOrderRow[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)

const formatMoney = (n: number | undefined) => (n ?? 0).toFixed(2)
const formatTime = (s: string) => (s ? new Date(s).toLocaleString() : '-')

const load = async () => {
  loading.value = true
  try {
    const resp = await getAgentOrders({ page: page.value, page_size: pageSize.value })
    rows.value = resp.items || []
    total.value = resp.total || 0
  } catch (error) {
    console.error('Failed to load agent orders:', error)
    appStore.showError(t('agent.loadFailed'))
  } finally {
    loading.value = false
  }
}

const onPage = (p: number) => { page.value = p; void load() }
const onPageSize = (s: number) => { pageSize.value = s; page.value = 1; void load() }

onMounted(load)
</script>
