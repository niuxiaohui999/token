<template>
  <AppLayout>
    <TablePageLayout>
      <!-- 工具栏：搜索 + 筛选（左）｜ 批量 / 刷新 / 列设置 / 提升（右） -->
      <template #filters>
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex flex-1 flex-wrap items-center gap-3">
            <!-- 搜索 -->
            <div class="relative">
              <span class="pointer-events-none absolute left-2.5 top-2.5 text-gray-400">
                <Icon name="search" size="sm" />
              </span>
              <input
                v-model="keyword"
                type="text"
                :placeholder="t('admin.agents.searchPlaceholder')"
                class="w-56 rounded-md border border-gray-200 py-1.5 pl-8 pr-3 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100 md:w-72"
                @keyup.enter="applyFilters"
              />
            </div>

            <!-- 状态筛选 -->
            <Select
              v-model="statusFilter"
              :options="statusOptions"
              :placeholder="t('admin.agents.toolbar.statusAll')"
              class="w-36"
              @update:model-value="applyFilters"
            />

            <!-- 代理商倍率筛选 -->
            <Select
              v-model="multiplierFilter"
              :options="multiplierOptions"
              :placeholder="t('admin.agents.toolbar.multiplierAll')"
              class="w-44"
              @update:model-value="applyFilters"
            />
          </div>

          <div class="flex items-center gap-2">
            <!-- 批量操作（有勾选时才出现，与用户管理一致） -->
            <button
              v-if="selectedIds.length > 0"
              type="button"
              class="rounded-md border border-primary-200 bg-primary-50 px-3 py-1.5 text-sm font-medium text-primary-700 transition-colors hover:bg-primary-100 dark:border-primary-500/30 dark:bg-primary-500/10 dark:text-primary-300"
              @click="bulkOpen = true"
            >
              {{ t('admin.agents.bulk.action', { count: selectedIds.length }) }}
            </button>

            <!-- 刷新 -->
            <button
              type="button"
              class="rounded-md border border-gray-200 p-2 text-gray-600 transition-colors hover:border-gray-300 dark:border-dark-600 dark:text-gray-300"
              :title="t('admin.agents.refresh')"
              @click="reload"
            >
              <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            </button>

            <!-- 列设置 -->
            <div class="relative">
              <button
                type="button"
                class="rounded-md border border-gray-200 p-2 text-gray-600 transition-colors hover:border-gray-300 dark:border-dark-600 dark:text-gray-300"
                :title="t('admin.agents.toolbar.columnSettings')"
                @click="showColumnDropdown = !showColumnDropdown"
              >
                <Icon name="cog" size="sm" />
              </button>
              <div
                v-if="showColumnDropdown"
                class="absolute right-0 z-20 mt-1 w-56 rounded-lg border border-gray-200 bg-white p-2 shadow-lg dark:border-dark-600 dark:bg-dark-700"
                @click.stop
              >
                <div class="px-2 py-1 text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.agents.toolbar.columnSettings') }}
                </div>
                <label
                  v-for="col in allColumns"
                  :key="col.key"
                  class="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm hover:bg-gray-50 dark:hover:bg-dark-600"
                >
                  <input type="checkbox" :checked="!hiddenColumns.includes(col.key)" @change="toggleColumn(col.key)" />
                  <span class="text-gray-700 dark:text-gray-300">{{ col.label }}</span>
                </label>
              </div>
            </div>

            <!-- 提升代理商 -->
            <button
              type="button"
              class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700"
              @click="promoteOpen = true"
            >
              <Icon name="plus" size="sm" class="mr-1 inline" />
              {{ t('admin.agents.promote.title') }}
            </button>
          </div>
        </div>
      </template>

      <!-- 列表 -->
      <template #table>
        <DataTable
          :columns="columns"
          :data="rows"
          :loading="loading"
          row-key="user_id"
          selectable
          clickable-rows
          :selected-keys="selectedIds"
          :selection-label="selectionLabel"
          :actions-count="2"
          :server-side-sort="true"
          default-sort-key="id"
          default-sort-order="desc"
          :sort-storage-key="SORT_STORAGE_KEY"
          @sort="onSort"
          @update:selected-keys="onSelectedKeys"
          @rowClick="openDetail"
        >
          <template #cell-email="{ row }">
            <div class="flex items-center gap-2">
              <div class="flex h-8 w-8 items-center justify-center rounded-full bg-primary-100 dark:bg-primary-900/30">
                <span class="text-sm font-medium text-primary-700 dark:text-primary-300">
                  {{ String(row.email || '?').charAt(0).toUpperCase() }}
                </span>
              </div>
              <div class="min-w-0">
                <div class="truncate font-medium text-gray-900 dark:text-white">{{ row.email }}</div>
                <div v-if="row.username" class="truncate text-xs text-gray-500 dark:text-gray-400">{{ row.username }}</div>
              </div>
            </div>
          </template>

          <template #cell-status="{ value }">
            <StatusBadge :status="value" :label="statusLabel(value)" />
          </template>

          <template #cell-invite_code="{ value }">
            <code class="text-xs text-gray-600 dark:text-gray-300">{{ value || '-' }}</code>
          </template>

          <template #cell-agent_cost_multiplier="{ value }">
            <span v-if="value != null" class="badge badge-purple">×{{ Number(value).toFixed(2) }}</span>
            <span v-else class="text-xs text-gray-400">{{ t('admin.agents.toolbar.multiplierUnset') }}</span>
          </template>

          <template #cell-sub_user_count="{ value }">
            <span class="tabular-nums text-gray-600 dark:text-gray-300">{{ value }}</span>
          </template>

          <template #cell-group_count="{ value }">
            <span class="tabular-nums text-gray-600 dark:text-gray-300">{{ value }}</span>
          </template>

          <template #cell-tokens="{ value }">
            <span class="tabular-nums text-gray-600 dark:text-gray-300">{{ formatInt(value) }}</span>
          </template>

          <template #cell-sales_amount="{ value }">
            <span class="tabular-nums text-gray-600 dark:text-gray-300">¥{{ formatMoney(value) }}</span>
          </template>

          <template #cell-balance="{ value }">
            <span class="tabular-nums text-gray-600 dark:text-gray-300">¥{{ formatMoney(value) }}</span>
          </template>

          <template #cell-created_at="{ value }">
            <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatDate(value) }}</span>
          </template>

          <template #cell-actions="{ row }">
            <div class="flex items-center justify-end gap-1">
              <button
                type="button"
                class="rounded px-2 py-1 text-xs font-medium text-primary-600 transition-colors hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-500/10"
                @click.stop="openDetail(row)"
              >
                {{ t('admin.agents.detail.open') }}
              </button>
            </div>
          </template>

          <template #empty>
            <EmptyState :title="t('admin.agents.empty')" class="py-10" />
          </template>
        </DataTable>
      </template>

      <template #pagination>
        <Pagination
          :page="page"
          :page-size="pageSize"
          :total="total"
          @update:page="onPage"
          @update:pageSize="onPageSize"
        />
      </template>
    </TablePageLayout>

    <!-- 提升代理商 -->
    <AgentPromoteModal :show="promoteOpen" @close="promoteOpen = false" @promoted="reload" />

    <!-- 批量操作 -->
    <AgentBulkModal :show="bulkOpen" :selected-ids="selectedIds" @close="bulkOpen = false" @done="onBulkDone" />
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import TablePageLayout from '@/components/layout/TablePageLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import Pagination from '@/components/common/Pagination.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import AgentPromoteModal from '@/components/admin/agent/AgentPromoteModal.vue'
import AgentBulkModal from '@/components/admin/agent/AgentBulkModal.vue'
import type { Column } from '@/components/common/types'
import { useAppStore } from '@/stores/app'
import { listAgents, type AgentSummary } from '@/api/agent'

const { t } = useI18n()
const appStore = useAppStore()
const router = useRouter()

// --- 列表状态 ---
const keyword = ref('')
const statusFilter = ref<string>('')
const multiplierFilter = ref<string>('')
const loading = ref(false)
const rows = ref<AgentSummary[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)
const sortKey = ref('id')
const sortOrder = ref<'asc' | 'desc'>('desc')

const selectedIds = ref<number[]>([])
const promoteOpen = ref(false)
const bulkOpen = ref(false)

const SORT_STORAGE_KEY = 'stf_admin_agents_sort'
const HIDDEN_COLUMNS_KEY = 'stf_admin_agents_hidden_columns'

const formatInt = (n: number | undefined) => (n ?? 0).toLocaleString()
const formatMoney = (n: number | undefined) => (n ?? 0).toFixed(2)
const formatDate = (s: string | undefined) => (s ? new Date(s).toLocaleDateString() : '-')
/** 账号状态文案（StatusBadge 需要 status + label 两个属性） */
const statusLabel = (s: string) => {
  if (s === 'active') return t('admin.agents.toolbar.statusActive')
  if (s === 'disabled') return t('admin.agents.toolbar.statusDisabled')
  return s
}

const selectionLabel = (row: AgentSummary) => t('admin.agents.toolbar.selectAgent', { email: row.email })

// --- 列定义（列设置里可勾选）---
const allColumns = computed<Column[]>(() => [
  { key: 'email', label: t('admin.agents.columns.email'), sortable: true },
  { key: 'status', label: t('admin.agents.columns.status') },
  { key: 'agent_cost_multiplier', label: t('admin.agents.columns.multiplier'), sortable: true },
  { key: 'sub_user_count', label: t('admin.agents.columns.subUsers'), sortable: true },
  { key: 'group_count', label: t('admin.agents.columns.groups'), sortable: true },
  { key: 'tokens', label: t('admin.agents.columns.tokens'), sortable: true },
  { key: 'sales_amount', label: t('admin.agents.columns.sales'), sortable: true },
  { key: 'balance', label: t('admin.agents.columns.balance'), sortable: true },
  { key: 'invite_code', label: t('admin.agents.columns.inviteCode') },
  { key: 'created_at', label: t('admin.agents.columns.created'), sortable: true },
])

const hiddenColumns = ref<string[]>(loadHiddenColumns())
const showColumnDropdown = ref(false)

function loadHiddenColumns(): string[] {
  try {
    const raw = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    const parsed = raw ? JSON.parse(raw) : []
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

const toggleColumn = (key: string) => {
  const set = new Set(hiddenColumns.value)
  if (set.has(key)) set.delete(key)
  else set.add(key)
  hiddenColumns.value = [...set]
  localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify(hiddenColumns.value))
}

const columns = computed<Column[]>(() => {
  const visible = allColumns.value.filter((c) => !hiddenColumns.value.includes(c.key))
  return [...visible, { key: 'actions', label: t('admin.agents.columns.actions') }]
})

// --- 筛选项 ---
const statusOptions = computed(() => [
  { value: '', label: t('admin.agents.toolbar.statusAll') },
  { value: 'active', label: t('admin.agents.toolbar.statusActive') },
  { value: 'disabled', label: t('admin.agents.toolbar.statusDisabled') },
])

const multiplierOptions = computed(() => [
  { value: '', label: t('admin.agents.toolbar.multiplierAll') },
  { value: '1', label: t('admin.agents.toolbar.multiplierSet') },
  { value: '0', label: t('admin.agents.toolbar.multiplierUnset') },
])

// --- 取数 ---
const reload = async () => {
  loading.value = true
  try {
    const resp = await listAgents({
      page: page.value,
      page_size: pageSize.value,
      keyword: keyword.value.trim() || undefined,
      status: statusFilter.value || undefined,
      multiplier_set: multiplierFilter.value === '' ? undefined : (Number(multiplierFilter.value) as 0 | 1),
      sort: sortKey.value,
      order: sortOrder.value,
    })
    rows.value = resp.items || []
    total.value = resp.total || 0
  } catch (error) {
    console.error('Failed to load agents:', error)
    appStore.showError(t('admin.agents.loadFailed'))
  } finally {
    loading.value = false
  }
}

const applyFilters = () => {
  page.value = 1
  void reload()
}

const onPage = (p: number) => {
  page.value = p
  void reload()
}
const onPageSize = (s: number) => {
  pageSize.value = s
  page.value = 1
  void reload()
}

const onSort = (key: string, order: 'asc' | 'desc') => {
  sortKey.value = key
  sortOrder.value = order
  page.value = 1
  void reload()
}

const onSelectedKeys = (keys: Array<string | number>) => {
  selectedIds.value = keys.map((k) => Number(k))
}

const onBulkDone = () => {
  selectedIds.value = []
  void reload()
}

// --- 详情 ---
/** 详情改整页（2026-10-12）：跳转 /admin/agents/:id，面包屑「代理商管理」返回列表。
 *  「撤销代理商」入口移到详情页（概览 → 注册时间下方），列表不再提供。 */
const openDetail = (row: AgentSummary) => {
  void router.push({ name: 'AdminAgentDetail', params: { id: row.user_id } })
}

// 点击空白处收起列设置下拉
watch(showColumnDropdown, (open) => {
  if (!open) return
  const close = () => {
    showColumnDropdown.value = false
    document.removeEventListener('click', close)
  }
  setTimeout(() => document.addEventListener('click', close), 0)
})

onMounted(reload)
</script>
