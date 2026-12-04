<template>
  <AppLayout>
    <div class="space-y-3">
      <!-- Loading State -->
      <div v-if="loading" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>

      <template v-else-if="stats">
        <!-- Hero 大卡片：问候 + 今日 Token 曲线 + 原 8 卡汇总（颗粒跟随鼠标浮现）
             0.6.26：管理端改为实时监控面板（吞吐/流量/探测/滚动记录/24h 排行），
             hero 只保留给代理商端——那里是「我的经营概览」，与运维实时态无关。 -->
        <div
          v-if="authStore.isAgent"
          ref="heroCardRef"
          class="dash-hero relative overflow-hidden rounded-2xl p-4"
          @mousemove="onHeroMousemove"
          @mouseleave="onHeroMouseleave"
        >
          <div ref="grainRef" class="dash-grain pointer-events-none absolute inset-0" aria-hidden="true">
            <svg class="absolute inset-0 h-full w-full">
              <defs>
                <filter id="dashGrainF">
                  <feTurbulence type="fractalNoise" baseFrequency="0.9" numOctaves="2" stitchTiles="stitch"></feTurbulence>
                  <feColorMatrix type="saturate" values="0"></feColorMatrix>
                </filter>
                <pattern id="dashDotP" width="20" height="20" patternUnits="userSpaceOnUse">
                  <circle cx="1.1" cy="1.1" r="1.1" fill="#6a94f4" opacity="0.16"></circle>
                </pattern>
              </defs>
              <rect width="100%" height="100%" fill="url(#dashDotP)"></rect>
              <rect width="100%" height="100%" filter="url(#dashGrainF)" opacity="0.08"></rect>
            </svg>
          </div>
          <div class="relative">
            <div class="flex items-start justify-between gap-3">
              <div>
                <p class="text-[32px] font-medium leading-tight text-[#e9efff]">{{ greeting }}，{{ displayName }}</p>
                <div class="mt-2.5 flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
                  <span class="text-xs text-[#93a6c9]">{{ t('admin.dashboard.todayTokens') }}</span>
                  <span class="text-[21px] font-medium text-[#e9efff]">{{ formatTokens(stats.today_tokens) }}</span>
                  <span v-if="tokenDelta !== null" class="text-xs text-[#93a6c9]">
                    {{ tokenDelta >= 0 ? '↑' : '↓' }} {{ Math.abs(tokenDelta).toFixed(1) }}% {{ t('admin.dashboard.vsYesterday') }}
                  </span>
                  <span class="text-xs">
                    <span class="text-[#c7d5f2]">¥{{ formatCost(stats.today_actual_cost) }}</span>
                    <span class="text-[#93a6c9]"> {{ t('admin.dashboard.actual') }} / </span>
                    <span class="text-[#c7d5f2]">¥{{ formatCost(stats.today_account_cost) }}</span>
                    <span class="text-[#93a6c9]"> {{ t('admin.dashboard.accountCost') }}</span>
                  </span>
                </div>
              </div>
              <div class="flex-shrink-0 text-right text-[11px] leading-relaxed text-[#93a6c9]">
                {{ t('admin.dashboard.updatedAt') }} {{ updatedAt }}<br />
                RPM {{ formatTokens(stats.rpm) }} · TPM {{ formatTokens(stats.tpm) }}
              </div>
            </div>

            <div class="relative mt-2.5">
              <svg
                ref="chartRef"
                viewBox="0 0 640 126"
                preserveAspectRatio="none"
                class="block h-32 w-full"
                @mousemove="onChartMousemove"
                @mouseleave="onChartMouseleave"
              >
                <defs>
                  <linearGradient id="dashAreaG" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0" stop-color="#4f86f0" stop-opacity="0.3"></stop>
                    <stop offset="1" stop-color="#4f86f0" stop-opacity="0"></stop>
                  </linearGradient>
                </defs>
                <clipPath id="dashDrawClip"><rect x="0" y="-2" :width="drawClipW" height="130"></rect></clipPath>
                <g clip-path="url(#dashDrawClip)">
                  <path :d="areaPath" fill="url(#dashAreaG)"></path>
                  <path :d="linePath" fill="none" stroke="#6a94f4" stroke-width="2" stroke-linecap="round" vector-effect="non-scaling-stroke"></path>
                </g>
                <line v-show="chartHover" ref="hoverLineRef" y1="6" y2="118" stroke="#8fb3ff" stroke-opacity="0.4" stroke-dasharray="3 3" vector-effect="non-scaling-stroke"></line>
                <circle v-show="chartHover" ref="hoverDotRef" r="3.5" fill="#6a94f4" stroke="#fff" stroke-width="1.5"></circle>
              </svg>
              <div
                v-show="chartHover"
                ref="tipRef"
                class="pointer-events-none absolute z-10 whitespace-nowrap rounded-md border border-white/10 bg-[#0b1130] px-2 py-0.5 text-[11px] text-[#e9efff]"
              >{{ hoverLabel }}</div>
            </div>
            <div class="mt-0.5 flex justify-between text-[10px] text-[#93a6c9]">
              <span>00:00</span><span>04:00</span><span>08:00</span><span>12:00</span><span>16:00</span><span>20:00</span><span>23:00</span>
            </div>

            <div class="-mx-5 mt-3.5 border-t border-white/10"></div>
            <div class="mt-3 grid grid-cols-2 gap-x-4 gap-y-3 md:grid-cols-4">
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.apiKeys') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatNumber(stats.total_api_keys) }}</p>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.recentActive7d', { n: stats.active_api_keys_7d }) }}</p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.accounts') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatNumber(stats.total_accounts) }}</p>
                <p class="text-[11px]">
                  <span class="text-[#93a6c9]">{{ t('admin.dashboard.accountsHealthy', { n: stats.normal_accounts }) }}</span>
                  <span v-if="stats.error_accounts > 0" class="text-[#93a6c9]"> · {{ stats.error_accounts }} {{ t('common.error') }}</span>
                </p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.todayRequests') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatNumber(stats.today_requests) }}</p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.totalTokens') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatTokens(stats.total_tokens) }}</p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.users') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ t('admin.dashboard.userTodayNew', { n: formatNumber(stats.today_new_users) }) }}</p>
                <p class="text-[11px] text-[#93a6c9]">{{ t('common.total') }} {{ formatNumber(stats.total_users) }}</p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.todaySpend') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#c7d5f2]">¥{{ formatCost(stats.today_actual_cost) }}</p>
                <p class="text-[11px] text-[#93a6c9]">
                  {{ t('admin.dashboard.grossProfit') }} ¥{{ formatCost(grossProfitToday) }}
                </p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.avgResponse') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatDuration(stats.average_duration_ms) }}</p>
                <p class="text-[11px] text-[#93a6c9]">{{ stats.active_users }} {{ t('admin.dashboard.activeUsers') }}</p>
              </div>
              <div>
                <p class="text-[11px] text-[#93a6c9]">{{ t('admin.dashboard.yesterdayTokens') }}</p>
                <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatTokens(yesterdayTokens) }}</p>
              </div>
            </div>
          </div>
        </div>

        <!-- 管理端实时区：实时 TPM/RPM/并发、出入站流量与 p50/p95/p99、模型探测健康、
             滚动使用记录、24 小时用量排行。5 秒轮询，页面隐藏时自动停表。 -->
        <DashboardRealtimePanel v-if="authStore.isAdmin" />

        <!-- 代理商端：邀请链接（快捷操作里的批量生图/分组定价对代理商不开放，故整体替换） -->
        <div v-if="authStore.isAgent" class="card p-3">
          <div class="mb-3 flex items-center justify-between">
            <h2 class="text-sm font-semibold text-[#e9efff] dark:text-white">
              {{ t('admin.dashboard.inviteLinkTitle') }}
            </h2>
          </div>
          <p class="text-xs text-[#93a6c9] dark:text-[#7f93b8]">
            {{ t('admin.dashboard.inviteLinkDesc') }}
          </p>
          <div class="mt-3 flex items-center gap-2">
            <code
              class="min-w-0 flex-1 truncate rounded-md bg-white/5 px-3 py-2 text-sm text-[#c7d5f2] dark:bg-dark-800/50 dark:text-[#6e82a6]"
              :title="agentInviteLink"
            >{{ agentInviteLink || t('common.loading') }}</code>
            <button
              type="button"
              class="shrink-0 rounded-md bg-primary-600 px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
              :disabled="!agentInviteLink"
              @click="copyAgentInviteLink"
            >
              {{ t('admin.dashboard.inviteLinkCopy') }}
            </button>
          </div>
          <div class="mt-2 text-xs text-gray-400 dark:text-gray-500">
            {{ t('admin.dashboard.inviteLinkHint', { code: agentInviteCode || '-' }) }}
          </div>
        </div>

        <!-- Charts Section -->
        <div class="space-y-3">
          <!-- Date Range Filter -->
          <div class="card p-3">
            <div class="flex flex-wrap items-center gap-3">
              <div class="flex items-center gap-2">
                <span class="text-sm font-medium text-gray-700 dark:text-gray-300"
                  >{{ t('admin.dashboard.timeRange') }}:</span
                >
                <DateRangePicker
                  v-model:start-date="startDate"
                  v-model:end-date="endDate"
                  @change="onDateRangeChange"
                />
              </div>
              <button @click="loadDashboardStats" :disabled="chartsLoading" class="btn btn-secondary">
                {{ t('common.refresh') }}
              </button>
              <div class="ml-auto flex items-center gap-2">
                <span class="text-sm font-medium text-gray-700 dark:text-gray-300"
                  >{{ t('admin.dashboard.granularity') }}:</span
                >
                <div class="w-28">
                  <Select
                    v-model="granularity"
                    :options="granularityOptions"
                    @change="loadChartData"
                  />
                </div>
              </div>
            </div>
          </div>


          <!-- Charts Grid -->
          <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
            <ModelDistributionChart
              :model-stats="modelStats"
              :enable-ranking-view="true"
              :ranking-items="rankingItems"
              :ranking-total-actual-cost="rankingTotalActualCost"
              :ranking-total-requests="rankingTotalRequests"
              :ranking-total-tokens="rankingTotalTokens"
              :loading="chartsLoading"
              :ranking-loading="rankingLoading"
              :ranking-error="rankingError"
              :start-date="startDate"
              :end-date="endDate"
              @ranking-click="goToUserUsage"
            />
            <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
          </div>

          <!-- 自「使用记录」页迁入：吞吐峰值趋势（与上方 Token 趋势共用同一份 trend 数据）+ 端点分布 -->
          <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
            <ThroughputPeakTrendChart :trend-data="trendData" :loading="chartsLoading" />
            <EndpointDistributionChart
              v-model:source="endpointDistributionSource"
              v-model:metric="endpointDistributionMetric"
              :endpoint-stats="inboundEndpointStats"
              :upstream-endpoint-stats="upstreamEndpointStats"
              :endpoint-path-stats="endpointPathStats"
              :loading="endpointStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :title="t('usage.endpointDistribution')"
              :start-date="startDate"
              :end-date="endDate"
              :filters="{}"
            />
          </div>

          <!-- 用户消费排名（原「最近使用 Top 12」）：卡内自带周期 tab，
               与顶部日期选择器解耦，独立取数；点击行跳转使用记录并带上对应周期 -->
          <div class="card p-3">
            <div class="mb-3 flex flex-wrap items-center gap-1.5">
              <button
                v-for="tab in rankingPeriodTabs"
                :key="tab.key"
                type="button"
                class="rounded-full px-3 py-1.5 text-xs font-medium transition-colors"
                :class="tabRankingPeriod === tab.key
                  ? 'bg-primary-600 text-white'
                  : 'text-gray-500 hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-700/60 dark:hover:text-gray-200'"
                @click="switchTabRankingPeriod(tab.key)"
              >
                {{ t(tab.label) }}
              </button>
            </div>
            <UserUsageMetricsTable
              :items="tabRankingItems"
              :loading="tabRankingLoading"
              @select-user="goToUserUsageRow"
            />
          </div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useClipboard } from '@/composables/useClipboard'
import { getAgentOverview } from '@/api/agent'
import { getTodayTokensTrend } from '@/api/admin/dashboard'

const { t } = useI18n()
import { adminAPI } from '@/api/admin'
import type {
  DashboardStats,
  TrendDataPoint,
  ModelStat,
  UserSpendingRankingItem,
  EndpointStat
} from '@/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Select from '@/components/common/Select.vue'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import ThroughputPeakTrendChart from '@/components/charts/ThroughputPeakTrendChart.vue'
import EndpointDistributionChart from '@/components/charts/EndpointDistributionChart.vue'
import UserUsageMetricsTable from '@/components/admin/usage/UserUsageMetricsTable.vue'
import DashboardRealtimePanel from '@/components/admin/dashboard/DashboardRealtimePanel.vue'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

const appStore = useAppStore()
const router = useRouter()
const authStore = useAuthStore()
const { copyToClipboard } = useClipboard()
const { refreshBatchImageAccess } = useBatchImageAccess()

/** 代理商视角的邀请链接：本机当前的邀请码（由 /agent/overview 取，与代理商详情页同一字段）。 */
const agentInviteCode = ref('')
const agentInviteLink = computed(() => {
  const code = agentInviteCode.value
  if (!code) return ''
  return `${window.location.origin}/register?agent=${encodeURIComponent(code)}`
})

async function loadAgentInviteCode() {
  try {
    const overview = await getAgentOverview()
    agentInviteCode.value = overview.invite_code || ''
  } catch (error) {
    console.error('Failed to load agent invite code:', error)
  }
}

async function copyAgentInviteLink() {
  if (!agentInviteLink.value) return
  await copyToClipboard(agentInviteLink.value, t('admin.dashboard.inviteLinkCopied'))
}
const stats = ref<DashboardStats | null>(null)
const loading = ref(false)
const chartsLoading = ref(false)
const rankingLoading = ref(false)
const rankingError = ref(false)

// Chart data
const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const rankingItems = ref<UserSpendingRankingItem[]>([])
const rankingTotalActualCost = ref(0)
const rankingTotalRequests = ref(0)
const rankingTotalTokens = ref(0)
let chartLoadSeq = 0
let rankingLoadSeq = 0
const rankingLimit = 12

// 端点分布（自「使用记录」页迁入）：数据来自 usage stats 接口，与趋势图同属图表区。
type DistributionMetric = 'tokens' | 'actual_cost'
type EndpointSource = 'inbound' | 'upstream' | 'path'
const endpointDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionSource = ref<EndpointSource>('inbound')
const inboundEndpointStats = ref<EndpointStat[]>([])
const upstreamEndpointStats = ref<EndpointStat[]>([])
const endpointPathStats = ref<EndpointStat[]>([])
const endpointStatsLoading = ref(false)
let endpointStatsSeq = 0


// Helper function to format date in local timezone
const formatLocalDate = (date: Date): string => {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLocalDate(start),
    end: formatLocalDate(end)
  }
}

// Date range
const granularity = ref<'day' | 'hour'>('hour')
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start)
const endDate = ref(defaultRange.end)

// Granularity options for Select component
const granularityOptions = computed(() => [
  { value: 'day', label: t('admin.dashboard.day') },
  { value: 'hour', label: t('admin.dashboard.hour') }
])

// 原先此处的「用户用量趋势折线图」（isDarkMode / chartColors / lineOptions / userTrendChartData）
// 已按需求替换为按用户的区间聚合表 <UserUsageMetricsTable>；折线图相关代码与 users-trend 请求已一并移除。

// Format helpers
const formatTokens = (value: number | undefined): string => {
  if (value === undefined || value === null) return '0'
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatNumber = (value: number | null | undefined): string => {
  return toFiniteNumber(value).toLocaleString()
}

const formatCost = (value: number | null | undefined): string => {
  const safeValue = toFiniteNumber(value)
  if (safeValue >= 1000) {
    return (safeValue / 1000).toFixed(2) + 'K'
  } else if (safeValue >= 1) {
    return safeValue.toFixed(2)
  } else if (safeValue >= 0.01) {
    return safeValue.toFixed(3)
  }
  return safeValue.toFixed(4)
}

const formatDuration = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

// ==================== 用户消费排名卡：周期 tab（与顶部日期选择器解耦） ====================

type TabRankingPeriod = 'today' | 'yesterday' | '7d' | '30d' | 'all'
const tabRankingPeriod = ref<TabRankingPeriod>('today')
const rankingPeriodTabs: ReadonlyArray<{ key: TabRankingPeriod; label: string }> = [
  { key: 'today', label: 'admin.dashboard.periodToday' },
  { key: 'yesterday', label: 'admin.dashboard.periodYesterday' },
  { key: '7d', label: 'admin.dashboard.period7d' },
  { key: '30d', label: 'admin.dashboard.period30d' },
  { key: 'all', label: 'admin.dashboard.spendingRanking' }
]

const tabRankingItems = ref<UserSpendingRankingItem[]>([])
const tabRankingLoading = ref(false)
const tabRankingError = ref(false)
let tabRankingSeq = 0
const tabRankingLimit = 12

/** 各周期对应的日期区间；「用户消费排名」= 开站以来（起点取极早日期，由 SQL 过滤）。 */
const tabRankingRange = (period: TabRankingPeriod): { start: string; end: string } => {
  const day = (offset: number): string => {
    const d = new Date()
    d.setDate(d.getDate() + offset)
    return formatLocalDate(d)
  }
  switch (period) {
    case 'today':
      return { start: day(0), end: day(0) }
    case 'yesterday':
      return { start: day(-1), end: day(-1) }
    case '7d':
      return { start: day(-6), end: day(0) }
    case '30d':
      return { start: day(-29), end: day(0) }
    case 'all':
      return { start: '2000-01-01', end: day(0) }
  }
}

const loadTabRanking = async () => {
  const currentSeq = ++tabRankingSeq
  tabRankingLoading.value = true
  tabRankingError.value = false
  try {
    const range = tabRankingRange(tabRankingPeriod.value)
    const response = await adminAPI.dashboard.getUserSpendingRanking({
      start_date: range.start,
      end_date: range.end,
      limit: tabRankingLimit
    })
    if (currentSeq !== tabRankingSeq) return
    tabRankingItems.value = response.ranking || []
  } catch (error) {
    if (currentSeq !== tabRankingSeq) return
    console.error('Error loading tab ranking:', error)
    tabRankingItems.value = []
    tabRankingError.value = true
  } finally {
    if (currentSeq === tabRankingSeq) {
      tabRankingLoading.value = false
    }
  }
}

const switchTabRankingPeriod = (period: TabRankingPeriod) => {
  if (tabRankingPeriod.value === period) return
  tabRankingPeriod.value = period
  void loadTabRanking()
}

// 按用户聚合表的行点击：只有 (userId, email)，带上当前 tab 的周期跳转使用记录
const goToUserUsageRow = (userId: number, _email: string) => {
  const range = tabRankingRange(tabRankingPeriod.value)
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: String(userId),
      start_date: range.start,
      end_date: range.end
    }
  })
}

const goToUserUsage = (item: UserSpendingRankingItem) => {
  void router.push({
    path: '/admin/usage',
    query: {
      user_id: String(item.user_id),
      start_date: startDate.value,
      end_date: endDate.value
    }
  })
}

// Date range change handler
const onDateRangeChange = (range: {
  startDate: string
  endDate: string
  preset: string | null
}) => {
  // Auto-select granularity based on date range
  const start = new Date(range.startDate)
  const end = new Date(range.endDate)
  const daysDiff = Math.ceil((end.getTime() - start.getTime()) / (1000 * 60 * 60 * 24))

  // If range is 1 day, use hourly granularity
  if (daysDiff <= 1) {
    granularity.value = 'hour'
  } else {
    granularity.value = 'day'
  }

  loadChartData()
}

// Load data
const loadDashboardSnapshot = async (includeStats: boolean) => {
  const currentSeq = ++chartLoadSeq
  if (includeStats && !stats.value) {
    loading.value = true
  }
  chartsLoading.value = true
  try {
    const response = await adminAPI.dashboard.getSnapshotV2({
      start_date: startDate.value,
      end_date: endDate.value,
      granularity: granularity.value,
      include_stats: includeStats,
      include_trend: true,
      include_model_stats: true,
      include_group_stats: false,
      include_users_trend: false
    })
    if (currentSeq !== chartLoadSeq) return
    if (includeStats && response.stats) {
      stats.value = response.stats
    }
    trendData.value = response.trend || []
    modelStats.value = response.models || []
  } catch (error) {
    if (currentSeq !== chartLoadSeq) return
    appStore.showError(t('admin.dashboard.failedToLoad'))
    console.error('Error loading dashboard snapshot:', error)
  } finally {
    if (currentSeq === chartLoadSeq) {
      loading.value = false
      chartsLoading.value = false
    }
  }
}

const loadUserSpendingRanking = async () => {
  const currentSeq = ++rankingLoadSeq
  rankingLoading.value = true
  rankingError.value = false
  try {
    const response = await adminAPI.dashboard.getUserSpendingRanking({
      start_date: startDate.value,
      end_date: endDate.value,
      limit: rankingLimit
    })
    if (currentSeq !== rankingLoadSeq) return
    rankingItems.value = response.ranking || []
    rankingTotalActualCost.value = response.total_actual_cost || 0
    rankingTotalRequests.value = response.total_requests || 0
    rankingTotalTokens.value = response.total_tokens || 0
  } catch (error) {
    if (currentSeq !== rankingLoadSeq) return
    console.error('Error loading user spending ranking:', error)
    rankingItems.value = []
    rankingTotalActualCost.value = 0
    rankingTotalRequests.value = 0
    rankingTotalTokens.value = 0
    rankingError.value = true
  } finally {
    if (currentSeq === rankingLoadSeq) {
      rankingLoading.value = false
    }
  }
}

// ==================== Hero 大卡片：问候 / 今日 token 曲线 / 颗粒跟随 ====================

const heroCardRef = ref<HTMLElement | null>(null)
const grainRef = ref<HTMLElement | null>(null)
const chartRef = ref<SVGSVGElement | null>(null)
const hoverLineRef = ref<SVGLineElement | null>(null)
const hoverDotRef = ref<SVGCircleElement | null>(null)
const tipRef = ref<HTMLElement | null>(null)

const tokenTrend = ref<number[]>([])
const yesterdayTokens = ref(0)
const updatedAt = ref('')

const chartHover = ref(false)
const hoverLabel = ref('')

const displayName = computed(
  () => authStore.user?.username || authStore.user?.email?.split('@')[0] || ''
)

const greeting = computed(() => {
  const h = new Date().getHours()
  if (h >= 6 && h < 12) return t('admin.dashboard.greetingMorning')
  if (h >= 12 && h < 18) return t('admin.dashboard.greetingAfternoon')
  return t('admin.dashboard.greetingEvening')
})

const tokenDelta = computed(() => {
  if (!stats.value || !yesterdayTokens.value) return null
  return ((stats.value.today_tokens - yesterdayTokens.value) / yesterdayTokens.value) * 100
})

const grossProfitToday = computed(() =>
  stats.value ? stats.value.today_actual_cost - stats.value.today_account_cost : 0
)

// 曲线几何（与模板 viewBox 一致）
const CH_W = 640
const CH_H = 126
const CH_TOP = 8
const CH_BOT = 118
const CH_STEP = (CH_W - 8) / 23

const heroPts = computed(() => {
  const max = Math.max(...tokenTrend.value, 1)
  return tokenTrend.value.map((v, i) => [i * CH_STEP + 4, CH_BOT - (v / max) * (CH_BOT - CH_TOP)])
})

function heroSmooth(p: number[][]): string {
  let d = `M${p[0][0]},${p[0][1]}`
  for (let i = 1; i < p.length; i++) {
    const a = p[i - 1]
    const b = p[i]
    const mx = (a[0] + b[0]) / 2
    d += ` C${mx},${a[1]} ${mx},${b[1]} ${b[0]},${b[1]}`
  }
  return d
}

const linePath = computed(() => (heroPts.value.length ? heroSmooth(heroPts.value) : ''))
const areaPath = computed(() => {
  const p = heroPts.value
  if (!p.length) return ''
  return `${linePath.value} L${p[p.length - 1][0]},${CH_BOT} L${p[0][0]},${CH_BOT} Z`
})

// 曲线「从左到右长出来」：clip 矩形从 0 宽缓出展开到全宽；数据加载/刷新都重放
const DRAW_MS = 1100
const drawClipW = ref(0)
let drawRaf = 0
let drawStart = 0
function drawStep(ts: number): void {
  if (!drawStart) drawStart = ts
  const p = Math.min((ts - drawStart) / DRAW_MS, 1)
  drawClipW.value = CH_W * (1 - Math.pow(1 - p, 3))
  if (p < 1) drawRaf = requestAnimationFrame(drawStep)
}
function runDrawAnim(): void {
  cancelAnimationFrame(drawRaf)
  drawClipW.value = 0
  drawStart = 0
  drawRaf = requestAnimationFrame(drawStep)
}
watch(linePath, (v, ov) => {
  if (v && v !== ov) nextTick(runDrawAnim)
})
onUnmounted(() => cancelAnimationFrame(drawRaf))

function heroCurveYAt(x: number): number {
  const p = heroPts.value
  if (!p.length) return CH_BOT
  if (x <= p[0][0]) return p[0][1]
  if (x >= p[p.length - 1][0]) return p[p.length - 1][1]
  for (let i = 1; i < p.length; i++) {
    if (x <= p[i][0]) {
      const a = p[i - 1]
      const b = p[i]
      const t = (x - a[0]) / (b[0] - a[0])
      return a[1] + (b[1] - a[1]) * t
    }
  }
  return CH_BOT
}

let chartTargetX: number | null = null
let chartCurX: number | null = null
let chartRaf = 0

function chartTick(): void {
  if (chartTargetX === null) {
    chartRaf = 0
    return
  }
  if (chartCurX === null) chartCurX = chartTargetX
  chartCurX += (chartTargetX - chartCurX) * 0.22
  if (Math.abs(chartTargetX - chartCurX) < 0.25) chartCurX = chartTargetX
  const y = heroCurveYAt(chartCurX)
  hoverLineRef.value?.setAttribute('x1', String(chartCurX))
  hoverLineRef.value?.setAttribute('x2', String(chartCurX))
  hoverDotRef.value?.setAttribute('cx', String(chartCurX))
  hoverDotRef.value?.setAttribute('cy', String(y))
  const idx = Math.max(0, Math.min(23, Math.round((chartCurX - 4) / CH_STEP)))
  hoverLabel.value = `${String(idx).padStart(2, '0')}:00 · ${formatTokens(Math.round(tokenTrend.value[idx] ?? 0))}`
  const svg = chartRef.value
  const card = heroCardRef.value
  const tip = tipRef.value
  if (svg && card && tip) {
    const r = svg.getBoundingClientRect()
    const cr = card.getBoundingClientRect()
    const px = r.left + (chartCurX / CH_W) * r.width
    let lx = px - cr.left + 12
    if (lx > cr.width - 130) lx = px - cr.left - 128
    tip.style.left = `${lx}px`
    tip.style.top = `${r.top + (y / CH_H) * r.height - cr.top - 30}px`
  }
  chartRaf = requestAnimationFrame(chartTick)
}

function onChartMousemove(e: MouseEvent): void {
  const svg = chartRef.value
  if (!svg) return
  const r = svg.getBoundingClientRect()
  chartTargetX = ((e.clientX - r.left) / r.width) * CH_W
  chartHover.value = true
  if (!chartRaf) chartRaf = requestAnimationFrame(chartTick)
}

function onChartMouseleave(): void {
  chartTargetX = null
  chartCurX = null
  chartHover.value = false
  if (chartRaf) {
    cancelAnimationFrame(chartRaf)
    chartRaf = 0
  }
}

function onHeroMousemove(e: MouseEvent): void {
  const card = heroCardRef.value
  const grain = grainRef.value
  if (!card || !grain) return
  const r = card.getBoundingClientRect()
  grain.style.setProperty('--mx', `${e.clientX - r.left}px`)
  grain.style.setProperty('--my', `${e.clientY - r.top}px`)
  grain.style.opacity = '1'
}

function onHeroMouseleave(): void {
  if (grainRef.value) grainRef.value.style.opacity = '0'
}

async function loadTodayTrend(): Promise<void> {
  try {
    const d = await getTodayTokensTrend()
    tokenTrend.value = d.hours
    yesterdayTokens.value = d.yesterday_tokens
    const now = new Date()
    updatedAt.value = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
  } catch {
    // 曲线取数失败不阻塞仪表盘其余板块
  }
}

onUnmounted(() => {
  if (chartRaf) cancelAnimationFrame(chartRaf)
})

const loadDashboardStats = async () => {
  await Promise.all([
    loadDashboardSnapshot(true),
    loadUserSpendingRanking(),
    loadEndpointStats(),
    loadTodayTrend(),
    loadTabRanking()
  ])
}

// 端点分布取数（原「使用记录」页看板，按需求迁入仪表盘）
const loadEndpointStats = async () => {
  const seq = ++endpointStatsSeq
  endpointStatsLoading.value = true
  try {
    const s = await adminAPI.usage.getStats({
      start_date: startDate.value,
      end_date: endDate.value,
    })
    if (seq !== endpointStatsSeq) return
    inboundEndpointStats.value = s.endpoints || []
    upstreamEndpointStats.value = s.upstream_endpoints || []
    endpointPathStats.value = s.endpoint_paths || []
  } catch (error) {
    if (seq !== endpointStatsSeq) return
    console.error('Failed to load endpoint stats:', error)
    inboundEndpointStats.value = []
    upstreamEndpointStats.value = []
    endpointPathStats.value = []
  } finally {
    if (seq === endpointStatsSeq) endpointStatsLoading.value = false
  }
}

const loadChartData = async () => {
  await Promise.all([
    loadDashboardSnapshot(false),
    loadUserSpendingRanking(),
    loadEndpointStats()
  ])
}

onMounted(() => {
  void refreshBatchImageAccess()
  loadDashboardStats()
  if (authStore.isAgent) {
    void loadAgentInviteCode()
  }
})
</script>

<style scoped>
/* Hero 大卡片：白→青绿渐变；颗粒层平时隐藏，鼠标周围经径向遮罩浮现（噪点+点阵） */
.dash-hero {
  background:
    linear-gradient(180deg, rgba(6, 10, 28, 0.58) 0%, rgba(6, 10, 28, 0.42) 45%, rgba(4, 7, 20, 0.76) 100%),
    radial-gradient(90% 130% at 80% 12%, rgba(79, 134, 240, 0.20) 0%, transparent 55%),
    radial-gradient(70% 110% at 8% 90%, rgba(70, 194, 212, 0.12) 0%, transparent 60%),
    url('@/assets/img/milkyway.jpg') center 40% / cover no-repeat,
    linear-gradient(165deg, #0a1130 0%, #060a1c 52%, #03050e 100%);
}

.dash-grain {
  opacity: 0;
  transition: opacity 0.25s ease;
  -webkit-mask-image: radial-gradient(circle 140px at var(--mx, 50%) var(--my, 50%), #000 0%, rgba(0, 0, 0, 0.55) 46%, transparent 74%);
  mask-image: radial-gradient(circle 140px at var(--mx, 50%) var(--my, 50%), #000 0%, rgba(0, 0, 0, 0.55) 46%, transparent 74%);
}
</style>
