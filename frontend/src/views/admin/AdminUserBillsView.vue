<template>
  <AppLayout>
    <div class="space-y-3">
      <!-- 面包屑：用户管理 > 账单中心（点「用户管理」返回列表） -->
      <nav class="flex items-center gap-1.5 text-sm">
        <RouterLink :to="{ name: 'AdminUsers' }" class="text-primary-600 hover:underline dark:text-primary-400">
          {{ t('admin.users.title') }}
        </RouterLink>
        <span class="text-gray-300 dark:text-dark-500">/</span>
        <span class="text-gray-700 dark:text-gray-300">{{ t('admin.users.bills.title') }}</span>
      </nav>

      <div class="card">
        <!-- 头部：用户信息 + 账期 -->
        <div class="flex flex-wrap items-center gap-3 border-b border-gray-100 px-3 py-2 dark:border-dark-700/50">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-primary-100 dark:bg-primary-900/30">
            <span class="text-base font-semibold text-primary-700 dark:text-primary-300">
              {{ (userEmail || '?').charAt(0).toUpperCase() }}
            </span>
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">
              {{ userEmail || t('common.loading') }}
            </div>
            <div class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.users.bills.subtitle') }} · ID {{ userId }}
            </div>
          </div>
          <div class="flex items-center gap-2">
            <label for="admin-billing-period" class="text-sm text-gray-500 dark:text-gray-400">
              {{ t('billing.period') }}
            </label>
            <input
              id="admin-billing-period"
              v-model="period"
              type="month"
              class="input w-40"
              :title="t('billing.periodHint')"
              @change="reloadActiveTab"
            />
            <button class="btn btn-secondary" :disabled="loading" :title="t('common.refresh')" @click="reloadActiveTab">
              <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
            </button>
          </div>
        </div>

        <!-- 标签页 -->
        <div class="flex flex-wrap gap-1 border-b border-gray-100 px-3 dark:border-dark-700/50">
          <button
            v-for="tab in tabs"
            :key="tab.value"
            type="button"
            class="-mb-px border-b-2 px-3 py-2 text-sm transition-colors"
            :class="activeTab === tab.value
              ? 'border-primary-500 font-medium text-primary-600 dark:text-primary-400'
              : 'border-transparent text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="switchTab(tab.value)"
          >
            {{ tab.label }}
          </button>
        </div>

        <!-- ① 对账单 -->
        <div v-if="activeTab === 'statement'" class="space-y-3 px-3 py-2">
          <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <StatCard :title="t('billing.balance.opening')" :value="statement?.opening_balance ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.income')" :value="statement?.income ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.expense')" :value="statement?.expense ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.consume')" :value="statement?.consume ?? 0" :format-value="formatMoney" />
          </div>

          <div class="rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
            {{ t('billing.balance.equation') }} ·
            {{ t('billing.balance.closing') }}: <b>{{ formatMoney(statement?.closing_balance ?? 0) }}</b> ·
            {{ t('billing.balance.current') }}: <b>{{ formatMoney(statement?.current_balance ?? 0) }}</b>
          </div>

          <div
            class="rounded-xl border p-3 text-sm"
            :class="statement?.coverage_complete
              ? 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-900/40 dark:bg-emerald-900/10 dark:text-emerald-300'
              : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900/40 dark:bg-amber-900/10 dark:text-amber-300'"
          >
            <div class="font-medium">{{ t('billing.coverage.title') }}</div>
            <div class="mt-1 text-xs">
              <span v-if="statement?.ledger_since">{{ t('billing.coverage.since', { time: formatDateTimeText(statement?.ledger_since) }) }}</span>
              <span v-else>{{ t('billing.coverage.none') }}</span>
            </div>
            <div class="mt-1 text-xs">
              <span v-if="statement?.consume_ledger_since">{{ t('billing.coverage.consumeSince', { time: formatDateTimeText(statement?.consume_ledger_since) }) }}</span>
              <span v-else>{{ t('billing.coverage.consumeNone') }}</span>
            </div>
            <div v-if="statement?.coverage_complete" class="mt-1 text-xs">{{ t('billing.coverage.complete') }}</div>
            <div v-else class="mt-1 text-xs font-medium">{{ t('billing.coverage.incomplete') }}</div>
          </div>

          <div>
            <h2 class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.statement.byKind') }}</h2>
            <DataTable :columns="kindColumns" :data="statement?.by_kind ?? []" :loading="loading">
              <template #cell-amount="{ row }">
                <span :class="amountClass(row.amount)">{{ formatMoney(row.amount) }}</span>
              </template>
            </DataTable>
          </div>

          <div>
            <h2 class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.statement.byModel') }}</h2>
            <DataTable :columns="modelColumns" :data="statement?.by_model ?? []" :loading="loading">
              <template #cell-actual_cost="{ row }">
                <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
              </template>
            </DataTable>
          </div>

          <div class="rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
            <div class="text-xs uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ t('billing.statement.tokens') }}</div>
            <div class="mt-2 grid grid-cols-2 gap-3 sm:grid-cols-5">
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.statement.requests') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatCount(statement?.requests ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.inputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.input_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.outputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.output_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheCreationTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.cache_creation_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheReadTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.cache_read_tokens ?? 0) }}</div></div>
            </div>
          </div>
        </div>

        <!-- ② 流水账单 -->
        <div v-if="activeTab === 'bills'" class="space-y-3 px-3 py-2">
          <DataTable :columns="billsColumns" :data="billRecords" :loading="loading">
            <template #cell-bill_no="{ row }">
              <span class="font-mono text-xs text-gray-700 dark:text-gray-300">{{ row.bill_no }}</span>
            </template>
            <template #cell-period="{ row }">
              <span class="text-xs text-gray-600 dark:text-gray-300">{{ row.day }} 00:00 ~ 23:59</span>
            </template>
            <template #cell-actual_cost="{ row }">
              <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
            </template>
            <template #cell-status_label="{ row }">
              <span
                class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium"
                :class="row.status === 'running'
                  ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/20 dark:text-blue-300'
                  : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300'"
              >
                {{ row.status_label }}
              </span>
            </template>
          </DataTable>
        </div>

        <!-- ③ 账户明细 -->
        <div v-if="activeTab === 'ledger'" class="space-y-3 px-3 py-2">
          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="ledgerCategory" :options="categoryOptions" class="w-40" @change="reloadLedger" />
            <button class="btn btn-secondary" @click="reloadLedger">{{ t('common.search') }}</button>
          </div>

          <DataTable :columns="ledgerColumns" :data="ledgerItems" :loading="loading">
            <template #cell-amount="{ row }">
              <span :class="amountClass(row.amount)">{{ formatSignedMoney(row.amount) }}</span>
            </template>
            <template #cell-category="{ row }">
              <span class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
                {{ t('billing.categories.' + row.category, row.category) }}
              </span>
            </template>
            <template #cell-balance_after="{ row }">
              <span class="text-sm text-gray-700 dark:text-gray-300">{{ row.balance_after === null ? '—' : formatMoney(row.balance_after) }}</span>
            </template>
            <template #cell-created_at="{ row }">
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatDateTimeText(row.created_at) }}</span>
            </template>
          </DataTable>

          <Pagination
            v-if="ledgerPagination.total > 0"
            :page="ledgerPagination.page"
            :total="ledgerPagination.total"
            :page-size="ledgerPagination.page_size"
            @update:page="handleLedgerPageChange"
            @update:pageSize="handleLedgerPageSizeChange"
          />
        </div>

        <!-- ④ 消费拆分 -->
        <div v-if="activeTab === 'consume'" class="space-y-3 px-3 py-2">
          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="dimension" :options="dimensionOptions" class="w-44" @change="loadBreakdown" />
            <span class="text-xs text-gray-400 dark:text-dark-500">{{ t('billing.periodHint') }}</span>
          </div>

          <DataTable :columns="breakdownColumns" :data="breakdownItems" :loading="loading">
            <template #cell-label="{ row }">
              <span v-if="dimension === 'day_model'" class="text-sm">
                <span class="font-mono text-xs text-gray-500 dark:text-gray-400">{{ row.key }}</span>
                <span class="mx-1.5 text-gray-300 dark:text-dark-500">/</span>{{ row.label }}
              </span>
            </template>
            <template #cell-actual_cost="{ row }">
              <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
            </template>
            <template #cell-input_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.input_tokens) }}</span></template>
            <template #cell-output_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.output_tokens) }}</span></template>
            <template #cell-requests="{ row }"><span class="text-sm">{{ formatCount(row.requests) }}</span></template>
          </DataTable>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores'
import { adminAPI } from '@/api/admin'
import type { BalanceLedgerItem, BillBreakdownItem, BillRecord, BillStatement, BreakdownDimension } from '@/api/billing'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatCurrency, formatDateTime, formatTokensK, formatNumberLocaleString } from '@/utils/format'
import type { Column } from '@/components/common/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import Select from '@/components/common/Select.vue'
import StatCard from '@/components/common/StatCard.vue'
import DataTable from '@/components/common/DataTable.vue'
import Icon from '@/components/icons/Icon.vue'

type TabValue = 'statement' | 'bills' | 'ledger' | 'consume'

const { t } = useI18n()
const route = useRoute()
const appStore = useAppStore()

const userId = Number(route.params.id)
const userEmail = ref(String(route.query.email || ''))
const activeTab = ref<TabValue>('statement')
const loading = ref(false)

/** 账期：YYYY-MM，按北京时间自然月切分。 */
const period = ref(currentMonth())

const statement = ref<BillStatement | null>(null)
const billRecords = ref<BillRecord[]>([])
const ledgerItems = ref<BalanceLedgerItem[]>([])
const ledgerCategory = ref('')
const ledgerPagination = reactive({ page: 1, page_size: 20, total: 0 })
const breakdownItems = ref<BillBreakdownItem[]>([])
const dimension = ref<BreakdownDimension>('model')

const tabs = computed(() => [
  { value: 'statement' as TabValue, label: t('billing.tabs.statement') },
  { value: 'bills' as TabValue, label: t('billing.tabs.bills') },
  { value: 'ledger' as TabValue, label: t('billing.tabs.ledger') },
  { value: 'consume' as TabValue, label: t('billing.tabs.consume') },
])

const categoryOptions = computed(() => [
  { value: '', label: t('billing.ledger.allCategories') },
  { value: 'income', label: t('billing.categories.income') },
  { value: 'expense', label: t('billing.categories.expense') },
  { value: 'consume', label: t('billing.categories.consume') },
  { value: 'frozen', label: t('billing.categories.frozen') },
])

const dimensionOptions = computed(() => [
  { value: 'model', label: t('billing.breakdown.model') },
  { value: 'api_key', label: t('billing.breakdown.apiKey') },
  { value: 'group', label: t('billing.breakdown.group') },
  { value: 'day_model', label: t('billing.breakdown.dayModel') },
])

const kindColumns = computed<Column[]>(() => [
  { key: 'kind_label', label: t('billing.ledger.kind') },
  { key: 'category', label: t('billing.ledger.category') },
  { key: 'count', label: t('billing.statement.count') },
  { key: 'amount', label: t('billing.statement.amount'), formatter: () => '' },
])

const modelColumns = computed<Column[]>(() => [
  { key: 'label', label: t('billing.breakdown.name') },
  { key: 'requests', label: t('billing.statement.requests') },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
])

const billsColumns = computed<Column[]>(() => [
  { key: 'bill_no', label: t('billing.bills.billNo') },
  { key: 'period', label: t('billing.bills.period'), formatter: () => '' },
  { key: 'model', label: t('billing.breakdown.model') },
  { key: 'requests', label: t('billing.breakdown.requests'), formatter: () => '' },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
  { key: 'status_label', label: t('billing.bills.status'), formatter: () => '' },
])

const ledgerColumns = computed<Column[]>(() => [
  { key: 'created_at', label: t('billing.ledger.time'), formatter: () => '' },
  { key: 'kind_label', label: t('billing.ledger.kind') },
  { key: 'category', label: t('billing.ledger.category'), formatter: () => '' },
  { key: 'amount', label: t('billing.ledger.amount'), formatter: () => '' },
  { key: 'balance_after', label: t('billing.ledger.balanceAfter'), formatter: () => '' },
  { key: 'ref_no', label: t('billing.ledger.refNo') },
  { key: 'note', label: t('billing.ledger.note') },
])

const breakdownColumns = computed<Column[]>(() => [
  { key: 'label', label: t('billing.breakdown.name'), formatter: () => '' },
  { key: 'requests', label: t('billing.breakdown.requests'), formatter: () => '' },
  { key: 'input_tokens', label: t('billing.breakdown.inputTokens'), formatter: () => '' },
  { key: 'output_tokens', label: t('billing.breakdown.outputTokens'), formatter: () => '' },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
])

function currentMonth(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

function formatMoney(value: number | string | null | undefined): string {
  const amount = typeof value === 'string' ? Number(value) : (value ?? 0)
  return formatCurrency(Number.isFinite(amount) ? amount : 0, 'CNY')
}

function formatSignedMoney(value: number): string {
  const formatted = formatMoney(Math.abs(value))
  return value >= 0 ? `+${formatted}` : `-${formatted}`
}

function amountClass(_value: number): string {
  // 金额文字统一灰阶（正负由 +/- 符号表达，不用颜色）——2026-10-15 用户设计口径
  return 'font-medium text-gray-900 dark:text-gray-100'
}

function formatCount(value: number): string {
  return formatNumberLocaleString(value)
}

function formatDateTimeText(value: string | null | undefined): string {
  if (!value) return '—'
  return formatDateTime(value) || '—'
}

function showError(err: unknown) {
  appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('billing.loadFailed')))
}

// ── 数据加载（管理端接口：admin 任意用户 / 代理商仅名下子用户） ─────────────

async function loadStatement() {
  loading.value = true
  try {
    const res = await adminAPI.userBilling.getStatement(userId, { period: period.value })
    statement.value = res.data
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadBills() {
  loading.value = true
  try {
    const res = await adminAPI.userBilling.getRunningBills(userId, { period: period.value })
    billRecords.value = res.data.items || []
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadLedger() {
  loading.value = true
  try {
    const res = await adminAPI.userBilling.getLedger(userId, {
      period: period.value,
      page: ledgerPagination.page,
      page_size: ledgerPagination.page_size,
      category: ledgerCategory.value || undefined,
    })
    ledgerItems.value = res.data.items || []
    ledgerPagination.total = res.data.total || 0
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadBreakdown() {
  loading.value = true
  try {
    const res = await adminAPI.userBilling.getBreakdown(userId, { period: period.value, dimension: dimension.value })
    breakdownItems.value = res.data.items || []
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

function reloadLedger() {
  ledgerPagination.page = 1
  loadLedger()
}

function handleLedgerPageChange(page: number) {
  ledgerPagination.page = page
  loadLedger()
}

function handleLedgerPageSizeChange(size: number) {
  ledgerPagination.page_size = size
  ledgerPagination.page = 1
  loadLedger()
}

function reloadActiveTab() {
  switch (activeTab.value) {
    case 'statement':
      loadStatement()
      break
    case 'bills':
      loadBills()
      break
    case 'ledger':
      reloadLedger()
      break
    case 'consume':
      loadBreakdown()
      break
  }
}

function switchTab(tab: TabValue) {
  activeTab.value = tab
  reloadActiveTab()
}

onMounted(async () => {
  if (!userEmail.value && Number.isFinite(userId)) {
    try {
      const res = await adminAPI.users.getById(userId)
      userEmail.value = res.email
    } catch {
      /* 头部以 ID 兜底展示 */
    }
  }
  loadStatement()
})
</script>
