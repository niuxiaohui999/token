<template>
  <AppLayout>
    <div class="space-y-3">
      <!-- Loading -->
      <div v-if="loading" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else>
        <!-- 筛选 -->
        <div class="card p-3">
          <div class="flex flex-wrap items-center gap-3">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
                {{ t('admin.profit.timeRange') }}:
              </span>
              <DateRangePicker v-model:start-date="startDate" v-model:end-date="endDate" @change="loadProfitStats" />
            </div>
            <button :disabled="chartsLoading" class="btn btn-secondary" @click="loadProfitStats">
              {{ t('admin.profit.refresh') }}
            </button>
          </div>
        </div>

        <!-- 总览卡 -->
        <div v-if="overview" class="grid grid-cols-2 gap-3 lg:grid-cols-5">
          <div class="card p-3">
            <div class="flex items-center gap-3">
              <div class="rounded-lg bg-gray-100 p-2 dark:bg-dark-700">
                <Icon name="dollar" size="md" class="text-gray-500 dark:text-gray-300" :stroke-width="2" />
              </div>
              <div>
                <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.profit.sales') }}</p>
                <p class="text-xl font-bold text-gray-900 dark:text-white">¥{{ formatCost(overview.actual_cost) }}</p>
                <p class="text-xs text-gray-400">{{ t('admin.profit.salesHint') }}</p>
              </div>
            </div>
          </div>
          <div class="card p-3">
            <div class="flex items-center gap-3">
              <div class="rounded-lg bg-gray-100 p-2 dark:bg-dark-700">
                <Icon name="server" size="md" class="text-gray-500 dark:text-gray-300" :stroke-width="2" />
              </div>
              <div>
                <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.profit.accountCost') }}</p>
                <p class="text-xl font-bold text-gray-900 dark:text-white">¥{{ formatCost(overview.account_cost) }}</p>
                <p class="text-xs text-gray-400">{{ t('admin.profit.accountCostHint') }}</p>
              </div>
            </div>
          </div>
          <div class="card p-3">
            <div class="flex items-center gap-3">
              <div class="rounded-lg bg-gray-100 p-2 dark:bg-dark-700">
                <Icon name="chart" size="md" class="text-gray-500 dark:text-gray-300" :stroke-width="2" />
              </div>
              <div>
                <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.profit.profit') }}</p>
                <p class="text-xl font-bold text-gray-900 dark:text-white">
                  ¥{{ formatCost(overview.profit) }}
                </p>
                <p class="text-xs text-gray-400">{{ t('admin.profit.baseCost') }}: ¥{{ formatCost(overview.cost_standard) }}</p>
              </div>
            </div>
          </div>
          <div class="card p-3">
            <div class="flex items-center gap-3">
              <div class="rounded-lg bg-gray-100 p-2 dark:bg-dark-700">
                <Icon name="bolt" size="md" class="text-gray-500 dark:text-gray-300" :stroke-width="2" />
              </div>
              <div>
                <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.profit.margin') }}</p>
                <p class="text-xl font-bold text-gray-900 dark:text-white">
                  {{ overview.margin_percent.toFixed(1) }}%
                </p>
              </div>
            </div>
          </div>
          <div class="card p-3">
            <div class="flex items-center gap-3">
              <div class="rounded-lg bg-gray-100 p-2 dark:bg-dark-700">
                <Icon name="document" size="md" class="text-gray-500 dark:text-gray-300" :stroke-width="2" />
              </div>
              <div>
                <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.profit.requests') }}</p>
                <p class="text-xl font-bold text-gray-900 dark:text-white">{{ overview.total_requests.toLocaleString() }}</p>
                <p class="text-xs text-gray-400">{{ overview.start_date_label }}</p>
              </div>
            </div>
          </div>
        </div>

        <!-- 图表区 -->
        <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
          <div class="card p-3">
            <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.profit.accountCompare') }}</h3>
            <div class="h-48">
              <Bar v-if="accountChartData" :data="accountChartData" :options="barOptions" />
              <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
                {{ t('admin.profit.noData') }}
              </div>
            </div>
          </div>
          <div class="card p-3">
            <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.profit.modelShare') }}</h3>
            <div class="h-48">
              <Pie v-if="modelChartData" :data="modelChartData" :options="pieOptions" />
              <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
                {{ t('admin.profit.noData') }}
              </div>
            </div>
          </div>
        </div>

        <div class="card p-3">
          <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.profit.dailyTrend') }}</h3>
          <div class="h-48">
            <Line v-if="dailyChartData" :data="dailyChartData" :options="lineOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.profit.noData') }}
            </div>
          </div>
        </div>

        <!-- 代理商利润细节（仅管理员：代理商端复用本组件，不门控会泄露其他代理商数据） -->
        <div v-if="isAdmin" class="card p-3">
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('admin.profit.agentDetail') }}</h3>
            <span class="text-xs text-gray-400 dark:text-gray-500">{{ t('admin.profit.agentDetailHint') }}</span>
          </div>
          <div class="h-48">
            <Bar v-if="agentChartData" :data="agentChartData" :options="barOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
              {{ t('admin.profit.noData') }}
            </div>
          </div>
          <div v-if="agentRows.length > 0" class="mt-3 overflow-x-auto">
            <table class="w-full text-xs">
              <thead>
                <tr class="border-b border-gray-200 text-left text-xs uppercase text-gray-500 dark:border-dark-600 dark:text-gray-400">
                  <th class="py-2">{{ t('admin.agents.detail.agentCode') }}</th>
                  <th class="py-2">{{ t('admin.profit.agentCol') }}</th>
                  <th class="py-2 text-right">{{ t('admin.agents.analytics.subUsers') }}</th>
                  <th class="py-2 text-right">{{ t('admin.profit.seriesSales') }}</th>
                  <th class="py-2 text-right">{{ t('admin.agents.analytics.cost') }}</th>
                  <th class="py-2 text-right">{{ t('admin.profit.profit') }}</th>
                  <th class="py-2 text-right">{{ t('admin.agents.analytics.margin') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="a in agentRows" :key="a.agent_id" class="border-b border-gray-100 dark:border-dark-700/50">
                  <td class="py-2 text-gray-500 dark:text-gray-400">{{ a.agent_code || '-' }}</td>
                  <td class="py-2 text-gray-700 dark:text-gray-300">{{ a.username || a.email }}</td>
                  <td class="py-2 text-right text-gray-600 dark:text-gray-300">{{ a.sub_user_count }}</td>
                  <td class="py-2 text-right text-gray-900 dark:text-white">¥{{ formatCost(a.revenue) }}</td>
                  <td class="py-2 text-right text-gray-600 dark:text-gray-300">¥{{ formatCost(a.cost) }}</td>
                  <td class="py-2 text-right text-gray-900 dark:text-white">¥{{ formatCost(a.profit) }}</td>
                  <td class="py-2 text-right" :class="marginClass(a.margin * 100)">{{ (a.margin * 100).toFixed(1) }}%</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- 模型维度明细 -->
        <div class="card p-3">
          <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.profit.modelTable') }} · {{ t('admin.profit.topN', { n: byModel.length }) }}
          </h3>
          <div class="overflow-x-auto">
            <table class="w-full text-xs">
              <thead>
                <tr class="border-b border-gray-200 text-left text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">
                  <th class="py-2 pr-4">{{ t('admin.profit.colModel') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colRequests') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colSales') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colCost') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colProfit') }}</th>
                  <th class="py-2 text-right">{{ t('admin.profit.colMargin') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr v-for="row in byModel" :key="row.model">
                  <td class="py-2 pr-4 font-medium text-gray-900 dark:text-white">{{ row.model }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ row.total_requests.toLocaleString() }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.actual_cost) }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.account_cost) }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.profit) }}</td>
                  <td class="py-2 text-right tabular-nums" :class="marginClass(row.margin_percent)">{{ row.margin_percent.toFixed(1) }}%</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- 上游维度明细 -->
        <div class="card p-3">
          <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('admin.profit.accountTable') }} · {{ t('admin.profit.topN', { n: byAccount.length }) }}
          </h3>
          <div class="overflow-x-auto">
            <table class="w-full text-xs">
              <thead>
                <tr class="border-b border-gray-200 text-left text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">
                  <th class="py-2 pr-4">{{ t('admin.profit.colAccount') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colRequests') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colSales') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colCost') }}</th>
                  <th class="py-2 pr-4 text-right">{{ t('admin.profit.colProfit') }}</th>
                  <th class="py-2 text-right">{{ t('admin.profit.colMargin') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr v-for="row in byAccount" :key="row.account_id">
                  <td class="py-2 pr-4 font-medium text-gray-900 dark:text-white">{{ row.account_name }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ row.total_requests.toLocaleString() }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.actual_cost) }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.account_cost) }}</td>
                  <td class="py-2 pr-4 text-right tabular-nums text-gray-900 dark:text-white">¥{{ formatCost(row.profit) }}</td>
                  <td class="py-2 text-right tabular-nums" :class="marginClass(row.margin_percent)">{{ row.margin_percent.toFixed(1) }}%</td>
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
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { adminAPI } from '@/api/admin'
import type { ProfitOverview, ProfitDailyPoint, ProfitModelRow, ProfitAccountRow } from '@/api/admin/profit'
import { getAgentAnalytics, type AgentAnalyticsRow } from '@/api/agent'

import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  ArcElement,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line, Pie, Bar } from 'vue-chartjs'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, BarElement, ArcElement, Tooltip, Legend, Filler)

const { t } = useI18n()
const appStore = useAppStore()
const loading = ref(true)
const chartsLoading = ref(false)
const overview = ref<(ProfitOverview & { start_date_label?: string }) | null>(null)
const daily = ref<ProfitDailyPoint[]>([])
const byModel = ref<ProfitModelRow[]>([])
const byAccount = ref<ProfitAccountRow[]>([])
const startDate = ref('')
const endDate = ref('')

// 默认近 30 天
const initDates = () => {
  const fmt = (d: Date) => d.toISOString().slice(0, 10)
  const end = new Date()
  const start = new Date(end.getTime() - 29 * 24 * 3600 * 1000)
  endDate.value = fmt(end)
  startDate.value = fmt(start)
}

const loadProfitStats = async () => {
  chartsLoading.value = true
  try {
    const data = await adminAPI.profit.getProfitStats({
      start_date: startDate.value || undefined,
      end_date: endDate.value || undefined,
      limit: 50
    })
    overview.value = { ...data.overview, start_date_label: `${data.start_date} ~ ${data.end_date}` }
    daily.value = data.daily
    byModel.value = data.by_model
    byAccount.value = data.by_account
    // 代理商利润细节（仅管理员）：单独请求、失败不影响上面的平台利润主数据
    if (isAdmin.value) void loadAgentAnalytics()
  } catch (e: any) {
    // 接口报错必须可见：静默吞错会表现为「看板没数据」，无法定位
    appStore.showError(e?.message || t('admin.profit.noData'))
  } finally {
    loading.value = false
    chartsLoading.value = false
  }
}

const formatCost = (v: number) => (Math.abs(v) >= 1000 ? v.toLocaleString(undefined, { maximumFractionDigits: 2 }) : v.toFixed(4).replace(/\.?0+$/, '') || '0')

const marginClass = (_m: number) => 'text-gray-900 dark:text-white'

const COLOR_SALES = '#34d399'
const COLOR_COST = '#fdba74'
const COLOR_PROFIT = '#60a5fa'

// ─────────────────────────────────────────────────────────────────────────────
// 代理商利润细节（仅管理员）
//
// 🔴 代理商端复用同一个 ProfitView，必须按角色门控 —— 否则代理商会看到其他代理商的利润。
// 口径与「管理端仪表盘 · 代理商板块」「代理商详情概览」同源（Σ actual_cost / Σ total_cost）。
// ─────────────────────────────────────────────────────────────────────────────
const authStore = useAuthStore()
const isAdmin = computed(() => authStore.isAdmin)
const agentRows = ref<AgentAnalyticsRow[]>([])

/** 同页日期控件是 YYYY-MM-DD，后端 parseAgentWindow 只认 RFC3339 ⇒ 按本地日界转换。 */
const toRFC3339 = (date: string, endOfDay: boolean): string =>
  new Date(`${date}T${endOfDay ? '23:59:59' : '00:00:00'}`).toISOString()

const loadAgentAnalytics = async () => {
  try {
    const data = await getAgentAnalytics({
      start_time: startDate.value ? toRFC3339(startDate.value, false) : undefined,
      end_time: endDate.value ? toRFC3339(endDate.value, true) : undefined,
    })
    agentRows.value = data.agents
  } catch (e) {
    console.error('Failed to load agent profit detail:', e)
    agentRows.value = []
  }
}

/** 收入/成本/毛利三列并排 —— 与上方「上游对比」图同一视觉口径。 */
const agentChartData = computed(() => {
  const rows = agentRows.value.filter((r) => r.revenue > 0 || r.cost > 0).slice(0, 8)
  if (rows.length === 0) return null
  return {
    labels: rows.map((r) => r.agent_code || r.email),
    datasets: [
      { label: t('admin.profit.seriesSales'), data: rows.map((r) => r.revenue), backgroundColor: COLOR_SALES, borderRadius: 4 },
      { label: t('admin.agents.analytics.cost'), data: rows.map((r) => r.cost), backgroundColor: COLOR_COST, borderRadius: 4 },
      { label: t('admin.profit.seriesProfit'), data: rows.map((r) => r.profit), backgroundColor: COLOR_PROFIT, borderRadius: 4 },
    ],
  }
})

const hasDaily = computed(() => daily.value.length > 0)

const dailyChartData = computed(() => {
  if (!hasDaily.value) return null
  return {
    labels: daily.value.map((p) => p.date),
    datasets: [
      { label: t('admin.profit.seriesSales'), data: daily.value.map((p) => p.actual_cost), borderColor: COLOR_SALES, backgroundColor: COLOR_SALES + '20', fill: true, tension: 0.3, pointRadius: 3, pointHoverRadius: 5 },
      { label: t('admin.profit.seriesCost'), data: daily.value.map((p) => p.account_cost), borderColor: COLOR_COST, backgroundColor: COLOR_COST + '20', fill: true, tension: 0.3, pointRadius: 3, pointHoverRadius: 5 },
      { label: t('admin.profit.seriesProfit'), data: daily.value.map((p) => p.profit), borderColor: COLOR_PROFIT, backgroundColor: COLOR_PROFIT + '20', fill: true, tension: 0.3, pointRadius: 3, pointHoverRadius: 5 }
    ]
  }
})

const PIE_PALETTE = ['#93c5fd', '#6ee7b7', '#fde68a', '#c4b5fd', '#fca5a5', '#67e8f9', '#f9a8d4', '#bef264', '#fdba74', '#a5b4fc']

const modelChartData = computed(() => {
  const rows = byModel.value.filter((r) => r.actual_cost > 0)
  if (rows.length === 0) return null
  const top = rows.slice(0, 8)
  const rest = rows.slice(8)
  const labels = top.map((r) => r.model)
  const values = top.map((r) => r.actual_cost)
  const colors = top.map((_, i) => PIE_PALETTE[i % PIE_PALETTE.length])
  if (rest.length > 0) {
    labels.push('…')
    values.push(rest.reduce((s, r) => s + r.actual_cost, 0))
    colors.push('#9ca3af')
  }
  return { labels, datasets: [{ data: values, backgroundColor: colors, borderWidth: 0 }] }
})

const accountChartData = computed(() => {
  const rows = byAccount.value.slice(0, 10)
  if (rows.length === 0) return null
  return {
    labels: rows.map((r) => r.account_name),
    datasets: [
      { label: t('admin.profit.seriesSales'), data: rows.map((r) => r.actual_cost), backgroundColor: COLOR_SALES, borderRadius: 4 },
      { label: t('admin.profit.seriesCost'), data: rows.map((r) => r.account_cost), backgroundColor: COLOR_COST, borderRadius: 4 }
    ]
  }
})

const gridColor = 'rgba(156, 163, 175, 0.2)'

const lineOptions = {
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: {
    legend: { position: 'bottom' as const, labels: { usePointStyle: true, pointStyle: 'circle' as const, padding: 15, font: { size: 11 } } }
  },
  scales: {
    x: { grid: { color: gridColor } },
    y: { grid: { color: gridColor }, ticks: { callback: (v: string | number) => '¥' + v } }
  }
}

const pieOptions = {
  responsive: true,
  maintainAspectRatio: false,
  plugins: {
    legend: { position: 'right' as const },
    tooltip: {
      callbacks: {
        label: (ctx: { label: string; parsed: number }) => `${ctx.label}: ¥${ctx.parsed.toFixed(2)}`
      }
    }
  }
}

const barOptions = {
  responsive: true,
  maintainAspectRatio: false,
  plugins: { legend: { position: 'bottom' as const } },
  scales: {
    x: { grid: { display: false } },
    y: { grid: { color: gridColor }, ticks: { callback: (v: string | number) => '¥' + v } }
  }
}

onMounted(() => {
  if (!startDate.value) initDates()
  loadProfitStats()
})
</script>
