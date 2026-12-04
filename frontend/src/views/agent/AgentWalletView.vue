<template>
  <AppLayout>
    <div class="space-y-4">
      <!-- 口径说明：这个页面是"钱从哪来、能不能再分出去"的唯一解释处 -->
      <div class="card p-3">
        <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.caveat') }}</div>
      </div>

      <LoadingSpinner v-if="loading && !wallet" class="py-16" />

      <template v-else>
        <!-- 余额构成 -->
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.balance') }}</div>
            <div class="mt-1 text-xl font-semibold text-gray-900 dark:text-gray-100">
              ¥{{ formatMoney(wallet?.balance) }}
            </div>
          </div>
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.allocatable') }}</div>
            <div class="mt-1 text-xl font-semibold text-emerald-600 dark:text-emerald-400">
              ¥{{ formatMoney(wallet?.allocatable_balance) }}
            </div>
            <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
              {{ t('agent.wallet.allocatableHint') }}
            </div>
          </div>
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.selfRecharge') }}</div>
            <div class="mt-1 text-xl font-semibold text-gray-900 dark:text-gray-100">
              ¥{{ formatMoney(wallet?.self_recharge_total) }}
            </div>
            <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
              {{ t('agent.wallet.selfRechargeHint') }}
            </div>
          </div>
          <div class="card p-4">
            <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.userRecharge') }}</div>
            <div class="mt-1 text-xl font-semibold text-gray-900 dark:text-gray-100">
              ¥{{ formatMoney(wallet?.user_recharge_total) }}
            </div>
            <div class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
              {{ t('agent.wallet.userRechargeHint') }}
            </div>
          </div>
        </div>

        <!-- 出款申请 -->
        <div class="card p-4">
          <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.wallet.withdrawal.title') }}</div>
          <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.withdrawal.hint') }}</div>
          <div class="mt-3 flex flex-wrap items-end gap-3">
            <div>
              <label class="mb-1 block text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.withdrawal.amount') }}</label>
              <input
                v-model="withdrawalAmount"
                type="number"
                min="0.01"
                step="0.01"
                class="w-32 rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs text-gray-500 dark:text-gray-400">{{ t('agent.wallet.withdrawal.note') }}</label>
              <input
                v-model="withdrawalNote"
                type="text"
                class="w-56 rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
              />
            </div>
            <button
              type="button"
              class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
              :disabled="withdrawing"
              @click="submitWithdrawal"
            >
              {{ withdrawing ? t('agent.wallet.withdrawal.submitting') : t('agent.wallet.withdrawal.submit') }}
            </button>
          </div>
        </div>

        <!-- 出款记录 -->
        <div class="card">
          <div class="border-b border-gray-100 px-4 py-3 dark:border-dark-700/50">
            <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.wallet.withdrawals.title') }}</div>
          </div>
          <LoadingSpinner v-if="wLoading" class="py-12" />
          <EmptyState v-else-if="wRows.length === 0" :title="t('agent.wallet.withdrawals.empty')" class="py-10" />
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead>
                <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.withdrawals.time') }}</th>
                  <th class="px-4 py-2 text-right font-medium">{{ t('agent.wallet.withdrawals.amount') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.withdrawals.status') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.withdrawals.note') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.withdrawals.approval') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="w in wRows" :key="w.id" class="border-b border-gray-50 last:border-0 dark:border-dark-700/30">
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ formatTime(w.applied_at || w.created_at) }}</td>
                  <td class="px-4 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ formatMoney(w.amount) }}</td>
                  <td class="px-4 py-2">
                    <span :class="withdrawalStatusClass(w.status)">{{ withdrawalStatusLabel(w.status) }}</span>
                  </td>
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ w.note || '-' }}</td>
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">
                    <!-- 审批信息：approved 显示审批人+时间；rejected 显示理由；paid 显示转账备注 -->
                    <template v-if="w.status === 'approved'">{{ [w.applied_name, formatTime(w.applied_at)].filter(Boolean).join(' · ') || '-' }}</template>
                    <template v-else-if="w.status === 'rejected'">{{ w.reject_reason || '-' }}</template>
                    <template v-else-if="w.status === 'paid'">{{ w.paid_note || '-' }}</template>
                    <template v-else>-</template>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="wTotal > wPageSize" class="border-t border-gray-100 px-4 py-3 dark:border-dark-700/50">
            <Pagination :page="wPage" :page-size="wPageSize" :total="wTotal" @update:page="onWPage" @update:pageSize="onWPageSize" />
          </div>
        </div>

        <!-- 明细流水 -->
        <div class="card">
          <div class="flex items-center justify-between border-b border-gray-100 px-4 py-3 dark:border-dark-700/50">
            <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('agent.wallet.ledger') }}</div>
            <div class="text-xs text-gray-400 dark:text-gray-500">
              {{ t('agent.wallet.allocated') }}：¥{{ formatMoney(wallet?.allocated_total) }}
            </div>
          </div>
          <LoadingSpinner v-if="loading" class="py-12" />
          <EmptyState v-else-if="rows.length === 0" :title="t('agent.wallet.empty')" class="py-10" />
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead>
                <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.time') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.kind') }}</th>
                  <th class="px-4 py-2 text-right font-medium">{{ t('agent.wallet.amount') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.counterparty') }}</th>
                  <th class="px-4 py-2 text-right font-medium">{{ t('agent.wallet.allocatableAfter') }}</th>
                  <th class="px-4 py-2 font-medium">{{ t('agent.wallet.note') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in rows" :key="row.id" class="border-b border-gray-50 last:border-0 dark:border-dark-700/30">
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ formatTime(row.created_at) }}</td>
                  <td class="px-4 py-2">
                    <span :class="kindClass(row.kind)">{{ kindLabel(row.kind) }}</span>
                  </td>
                  <td class="px-4 py-2 text-right tabular-nums" :class="kindAmountClass(row.kind)">
                    {{ kindSign(row.kind) }}¥{{ formatMoney(row.amount) }}
                  </td>
                  <td class="px-4 py-2 text-gray-600 dark:text-gray-300">{{ row.user_email || '-' }}</td>
                  <td class="px-4 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">
                    ¥{{ formatMoney(row.allocatable_after) }}
                  </td>
                  <td class="px-4 py-2 text-xs text-gray-500 dark:text-gray-400">{{ row.note || '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-if="total > pageSize" class="border-t border-gray-100 px-4 py-3 dark:border-dark-700/50">
            <Pagination :page="page" :page-size="pageSize" :total="total" @update:page="onPage" @update:pageSize="onPageSize" />
          </div>
        </div>
      </template>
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
import { getAgentWallet, getAgentWithdrawals, requestAgentWithdrawal, type AgentWallet, type AgentWalletLedgerRow, type AgentWithdrawal } from '@/api/agent'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const wallet = ref<AgentWallet | null>(null)
const rows = ref<AgentWalletLedgerRow[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)

const formatMoney = (n: number | null | undefined) => (n ?? 0).toFixed(2)
const formatTime = (s?: string) => (s ? new Date(s).toLocaleString() : '-')

/** 流水类型文案（后端 kind 字面量，别改）。 */
const kindLabel = (kind: string) => {
  const key = `agent.wallet.kinds.${kind}`
  const label = t(key)
  return label === key ? kind : label
}
const kindClass = (kind: string) => {
  const base = 'rounded px-1.5 py-0.5 text-[11px]'
  if (kind === 'allocate' || kind === 'withdrawal') return `${base} bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-400`
  if (kind === 'reclaim') return `${base} bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-400`
  return `${base} bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-400`
}
/** 从可分配池扣的记负数视觉（出款同样扣余额），入账记正数（出款退回 = 入账）。 */
const kindSign = (kind: string) => (kind === 'allocate' || kind === 'withdrawal' ? '-' : '+')
const kindAmountClass = (kind: string) =>
  kind === 'allocate' || kind === 'withdrawal' ? 'text-amber-600 dark:text-amber-400' : 'text-emerald-600 dark:text-emerald-400'

// ── 出款申请 + 出款记录 ──
const withdrawalAmount = ref<number | string>('')
const withdrawalNote = ref('')
const withdrawing = ref(false)
const wRows = ref<AgentWithdrawal[]>([])
const wTotal = ref(0)
const wPage = ref(1)
const wPageSize = ref(20)
const wLoading = ref(false)

const withdrawalStatusClass = (s: string) => {
  const base = 'rounded px-1.5 py-0.5 text-[11px]'
  if (s === 'pending') return `${base} bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-400`
  if (s === 'approved') return `${base} bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-400`
  if (s === 'paid') return `${base} bg-emerald-50 text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-400`
  if (s === 'rejected') return `${base} bg-red-50 text-red-700 dark:bg-red-500/10 dark:text-red-400`
  return `${base} bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400`
}
const withdrawalStatusLabel = (s: string) => {
  const map: Record<string, string> = {
    pending: 'agent.wallet.withdrawals.statusPending',
    approved: 'agent.wallet.withdrawals.statusApproved',
    rejected: 'agent.wallet.withdrawals.statusRejected',
    paid: 'agent.wallet.withdrawals.statusPaid',
  }
  const key = map[s]
  return key ? t(key) : s
}

const loadWithdrawals = async () => {
  wLoading.value = true
  try {
    const resp = await getAgentWithdrawals({ page: wPage.value, page_size: wPageSize.value })
    wRows.value = resp.items || []
    wTotal.value = resp.total || 0
  } catch (error) {
    console.error('Failed to load agent withdrawals:', error)
    appStore.showError(t('agent.loadFailed'))
  } finally {
    wLoading.value = false
  }
}

const submitWithdrawal = async () => {
  // 🔴 v-model 绑 type="number" 输入框时值可能被 Vue 转成 number，先 String() 再解析。
  const raw = String(withdrawalAmount.value ?? '').trim()
  const amount = Number(raw)
  if (raw === '' || !Number.isFinite(amount) || amount <= 0) {
    appStore.showError(t('agent.wallet.withdrawal.invalidAmount'))
    return
  }
  withdrawing.value = true
  try {
    await requestAgentWithdrawal({ amount, note: withdrawalNote.value.trim() || undefined })
    withdrawalAmount.value = ''
    withdrawalNote.value = ''
    appStore.showSuccess(t('agent.wallet.withdrawal.submitted'))
    wPage.value = 1
    await Promise.all([load(), loadWithdrawals()])
  } catch (error) {
    // 余额不足等错误：后端 message 原样回显
    const message = (error as { message?: string } | null)?.message
    appStore.showError(message || t('agent.loadFailed'))
  } finally {
    withdrawing.value = false
  }
}

const onWPage = (p: number) => { wPage.value = p; void loadWithdrawals() }
const onWPageSize = (s: number) => { wPageSize.value = s; wPage.value = 1; void loadWithdrawals() }

const load = async () => {
  loading.value = true
  try {
    const resp = await getAgentWallet({ page: page.value, page_size: pageSize.value })
    wallet.value = resp
    rows.value = resp.ledger_items || []
    total.value = resp.ledger_total || 0
  } catch (error) {
    console.error('Failed to load agent wallet:', error)
    appStore.showError(t('agent.loadFailed'))
  } finally {
    loading.value = false
  }
}

const onPage = (p: number) => { page.value = p; void load() }
const onPageSize = (s: number) => { pageSize.value = s; page.value = 1; void load() }

onMounted(() => {
  void load()
  void loadWithdrawals()
})
</script>
