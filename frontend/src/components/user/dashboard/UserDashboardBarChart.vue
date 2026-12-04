<template>
  <div class="card p-3">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t(titleKey) }}</h3>
        <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
          {{ props.startDate }} ~ {{ props.endDate }} · {{ granularityLabel }} ·
          {{ t('dashboard.chartBuckets', { count: props.trend.length }) }}
          <span v-if="requestTotal > 0"> · {{ t('dashboard.chartCalls', { count: formatNumber(requestTotal) }) }}</span>
        </p>
      </div>
      <div class="flex items-start gap-3 text-right">
        <div>
          <div class="text-[11px] text-gray-400">{{ t('dashboard.chartTotal') }}</div>
          <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ summaryText('total') }}</div>
        </div>
        <div>
          <div class="text-[11px] text-gray-400">{{ t('dashboard.chartAvg') }}</div>
          <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ summaryText('avg') }}</div>
        </div>
        <div>
          <div class="text-[11px] text-gray-400">{{ t('dashboard.chartPeak') }}</div>
          <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ summaryText('peak') }}</div>
        </div>
      </div>
    </div>

    <div class="relative mt-3 h-52">
      <div v-if="props.loading" class="flex h-full items-center justify-center">
        <LoadingSpinner />
      </div>
      <Bar v-else-if="chartData" :data="chartData" :options="chartOptions" />
      <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
        {{ t('dashboard.noDataAvailable') }}
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, BarElement, CategoryScale, LinearScale, Tooltip } from 'chart.js'
import { Bar } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import type { TrendDataPoint } from '@/types'
import { formatCompactNumber, formatCostFixed, formatNumberLocaleString } from '@/utils/format'
import { installChartPerfDefaults } from '@/utils/chart-perf'

ChartJS.register(BarElement, CategoryScale, LinearScale, Tooltip)
installChartPerfDefaults()

type Metric = 'spend' | 'tokens'

const props = defineProps<{
  /** spend = 用户实付（actual_cost）；tokens = 输入+输出+缓存读写 */
  metric: Metric
  trend: TrendDataPoint[]
  startDate: string
  endDate: string
  granularity: string
  loading?: boolean
}>()

const { t } = useI18n()

const titleKey = computed(() => (props.metric === 'spend' ? 'dashboard.spendChart' : 'dashboard.tokensChart'))
const granularityLabel = computed(() =>
  props.granularity === 'hour' ? t('dashboard.hour') : t('dashboard.day')
)

/**
 * 只取用户实付（actual_cost）与 tokens；用户端仪表盘不暴露成本口径，
 * 该约束由 __tests__/userDashboardCostBasis.spec.ts 做源码级守护。
 */
const values = computed<number[]>(() =>
  (props.trend ?? []).map((p) => {
    const v = props.metric === 'spend' ? p.actual_cost : p.total_tokens
    return typeof v === 'number' && Number.isFinite(v) ? v : 0
  })
)

const requestTotal = computed(() =>
  (props.trend ?? []).reduce((sum, p) => sum + (Number.isFinite(p.requests) ? p.requests : 0), 0)
)

/** 空桶给 null（不画柱）：平台流量间歇，0 高柱会把长段空白画得像"图坏了"。 */
const plotted = computed<(number | null)[]>(() => values.value.map((v) => (v > 0 ? v : null)))

const isDarkMode = computed(() => document.documentElement.classList.contains('dark'))
const colors = computed(() => ({
  bar: props.metric === 'spend' ? '#3b82f6' : '#10b981',
  text: isDarkMode.value ? '#9ca3af' : '#6b7280',
  grid: isDarkMode.value ? '#374151' : '#f3f4f6'
}))

const formatMoney = (v: number): string => {
  const abs = Math.abs(v)
  if (abs >= 1000) return `${(v / 1000).toFixed(2)}K`
  if (abs >= 1) return v.toFixed(2)
  if (abs >= 0.01) return v.toFixed(3)
  return formatCostFixed(v, 4)
}

const formatValue = (v: number): string =>
  props.metric === 'spend' ? `¥${formatMoney(v)}` : formatCompactNumber(v)

const formatAxis = (v: number): string => {
  if (props.metric === 'spend') return v === 0 ? '¥0' : v >= 1 ? `¥${Math.round(v)}` : `¥${v.toFixed(2)}`
  return v === 0 ? '0' : formatCompactNumber(v)
}

const formatNumber = (v: number): string => formatNumberLocaleString(v)

const hasData = computed(() => values.value.some((v) => v > 0))

const chartData = computed(() => {
  if (!hasData.value) return null
  const c = colors.value
  return {
    labels: (props.trend ?? []).map((p) => p.date),
    datasets: [
      {
        label: t(titleKey.value),
        data: plotted.value,
        backgroundColor: `${c.bar}cc`,
        hoverBackgroundColor: c.bar,
        borderRadius: 4,
        maxBarThickness: 44,
        minBarLength: 3
      }
    ]
  }
})

const chartOptions = computed(() => {
  const c = colors.value
  return {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { intersect: false, mode: 'index' as const },
    plugins: {
      legend: { display: false },
      tooltip: {
        callbacks: {
          label: (ctx: any) => `${t(titleKey.value)}: ${formatValue(ctx?.parsed?.y ?? 0)}`,
          afterLabel: (ctx: any) => {
            const point = (props.trend ?? [])[ctx?.dataIndex]
            return point ? `${t('dashboard.requests')}: ${formatNumber(point.requests)}` : ''
          }
        }
      }
    },
    scales: {
      x: {
        grid: { display: false },
        ticks: { color: c.text, font: { size: 10 } }
      },
      y: {
        beginAtZero: true,
        grid: { color: c.grid },
        ticks: {
          color: c.text,
          font: { size: 10 },
          callback: (value: string | number) => formatAxis(Number(value))
        }
      }
    }
  }
})

const summaryText = (kind: 'total' | 'avg' | 'peak'): string => {
  const list = values.value
  if (!list.length) return '-'
  const total = list.reduce((a, b) => a + b, 0)
  if (kind === 'total') return formatValue(total)
  if (kind === 'avg') return formatValue(total / list.length)
  return formatValue(Math.max(...list))
}
</script>
