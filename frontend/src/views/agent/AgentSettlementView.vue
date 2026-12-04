<template>
  <AppLayout>
    <div class="space-y-4">
      <LoadingSpinner v-if="loading && !settlement" class="py-16" />
      <EmptyState v-else-if="!settlement" :title="t('agent.wallet.settlement.loadFailed')" class="py-16" />

      <template v-else>
        <!-- 月份 + 下载 -->
        <div class="card flex flex-wrap items-center justify-between gap-3 p-4">
          <div>
            <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.wallet.settlement.title') }}</div>
            <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.settlement.description') }}</div>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model="month"
              type="month"
              class="rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
            />
            <button
              type="button"
              class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
              :disabled="downloading"
              @click="doDownload"
            >
              {{ downloading ? t('agent.wallet.settlement.downloading') : t('agent.wallet.settlement.download') }}
            </button>
          </div>
        </div>

        <!-- 月度汇总 -->
        <div>
          <div class="mb-2 text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('agent.wallet.settlement.summaryTitle') }}</div>
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
            <div v-for="c in summaryCards" :key="c.key" class="card p-4">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ c.label }}</div>
              <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">{{ c.value }}</div>
            </div>
          </div>
        </div>

        <!-- 明细 -->
        <div class="card">
          <div class="border-b border-gray-100 px-4 py-3 dark:border-dark-700/50">
            <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.wallet.settlement.detailTitle') }}</div>
          </div>
          <LoadingSpinner v-if="loading" class="py-12" />
          <EmptyState v-else-if="rows.length === 0" :title="t('agent.wallet.settlement.empty')" class="py-10" />
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead>
                <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.settlement.kind') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.settlement.time') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.settlement.party') }}</th>
                  <th class="px-4 py-2 text-right font-medium">{{ t('agent.wallet.settlement.amount') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.settlement.note') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(row, idx) in rows" :key="`${row.kind}:${row.time}:${idx}`" class="border-b border-gray-50 last:border-0 dark:border-dark-700/30">
                  <td class="px-4 py-2">
                    <span :class="kindClass(row.kind)">{{ kindLabel(row.kind) }}</span>
                  </td>
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ formatTime(row.time) }}</td>
                  <td class="px-4 py-2 text-gray-600 dark:text-gray-300">{{ row.party || '-' }}</td>
                  <td class="px-4 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ formatMoney(row.amount) }}</td>
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ row.note || '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import { useAppStore } from '@/stores/app'
import { getAgentSettlement, downloadAgentSettlementCSV, type AgentSettlement, type AgentSettlementRow } from '@/api/agent'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const settlement = ref<AgentSettlement | null>(null)
const rows = computed<AgentSettlementRow[]>(() => settlement.value?.rows ?? [])
const month = ref(currentMonth())
const downloading = ref(false)

function currentMonth(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

const formatMoney = (n: number | null | undefined) => (n ?? 0).toFixed(2)
const formatTime = (s: string) => (s ? new Date(s).toLocaleString() : '-')

/** 明细类型文案：复用钱包流水 kinds 命名空间（含 withdrawal_pending），缺失时回退原值。 */
const kindLabel = (kind: string) => {
  const key = `agent.wallet.kinds.${kind}`
  const label = t(key)
  return label === key ? kind : label
}
const kindClass = (kind: string) => {
  const base = 'rounded px-1.5 py-0.5 text-[11px]'
  if (kind === 'allocate' || kind === 'withdrawal' || kind === 'withdrawal_pending') {
    return `${base} bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-400`
  }
  if (kind === 'reclaim') return `${base} bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-400`
  return `${base} bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-400`
}

/** 汇总卡片（口径与后端 AgentSettlementSummary 一一对应） */
const summaryCards = computed(() => {
  const s = settlement.value?.summary
  const money = (v: number | undefined) => `¥${formatMoney(v)}`
  return [
    { key: 'selfRecharge', label: t('agent.wallet.settlement.summary.selfRecharge'), value: money(s?.self_recharge) },
    { key: 'subUserRecharge', label: t('agent.wallet.settlement.summary.subUserRecharge'), value: money(s?.sub_user_recharge) },
    { key: 'allocated', label: t('agent.wallet.settlement.summary.allocated'), value: money(s?.allocated) },
    { key: 'reclaimed', label: t('agent.wallet.settlement.summary.reclaimed'), value: money(s?.reclaimed) },
    { key: 'withdrawalsPaid', label: t('agent.wallet.settlement.summary.withdrawalsPaid'), value: money(s?.withdrawals_paid) },
    { key: 'subUserConsumeActual', label: t('agent.wallet.settlement.summary.subUserConsumeActual'), value: money(s?.sub_user_consume_actual) },
    { key: 'subUserConsumeCost', label: t('agent.wallet.settlement.summary.subUserConsumeCost'), value: money(s?.sub_user_consume_cost) },
    { key: 'subUserCount', label: t('agent.wallet.settlement.summary.subUserCount'), value: String(s?.sub_user_count ?? 0) },
    { key: 'currentBalance', label: t('agent.wallet.settlement.summary.currentBalance'), value: money(s?.current_balance) },
    { key: 'currentAllocatable', label: t('agent.wallet.settlement.summary.currentAllocatable'), value: money(s?.current_allocatable) },
  ]
})

const load = async () => {
  if (!month.value) return
  loading.value = true
  try {
    settlement.value = await getAgentSettlement(month.value)
  } catch (error) {
    console.error('Failed to load agent settlement:', error)
    settlement.value = null
    appStore.showError(t('agent.wallet.settlement.loadFailed'))
  } finally {
    loading.value = false
  }
}

const doDownload = async () => {
  if (!month.value) return
  downloading.value = true
  try {
    await downloadAgentSettlementCSV(month.value)
  } catch (error) {
    const message = (error as { message?: string } | null)?.message
    appStore.showError(message || t('agent.wallet.settlement.downloadFailed'))
  } finally {
    downloading.value = false
  }
}

watch(month, () => void load())
onMounted(load)
</script>
