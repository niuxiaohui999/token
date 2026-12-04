<template>
  <div class="card p-3">
    <div class="mb-3 flex flex-wrap items-start justify-between gap-3">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('admin.dashboard.throughputPeakTrend') }}
        </h3>
        <p class="mt-1 text-xs text-gray-400 dark:text-gray-500">
          {{ t('admin.dashboard.throughputPeakHint') }}
        </p>
      </div>
      <div class="flex items-center gap-3 text-[11px] text-gray-500 dark:text-gray-400">
        <span class="inline-flex items-center gap-1">
          <span class="inline-block h-1.5 w-1.5 rounded-full" :style="{ background: colors.peakTpm }"></span>
          {{ t('admin.dashboard.peakTpm') }}
        </span>
        <span class="inline-flex items-center gap-1">
          <span class="inline-block h-1.5 w-1.5 rounded-full" :style="{ background: colors.peakRpm }"></span>
          {{ t('admin.dashboard.peakRpm') }}
        </span>
        <span class="inline-flex items-center gap-1">
          <span class="inline-block h-1.5 w-1.5 rounded-full" :style="{ background: colors.peakConcurrency }"></span>
          {{ t('admin.dashboard.peakConcurrency') }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="flex h-44 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div v-else-if="hasPeakData && chartData" class="relative h-44">
      <Line ref="chartRef" :data="chartData" :options="lineOptions" />
      <ChartHoverOverlay
        :chart="chartInstance"
        :format-value="formatHoverValue"
        :format-footer="formatHoverFooter"
      />
    </div>
    <div
      v-else
      class="flex h-44 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watchPostEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Chart } from 'chart.js'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  Tooltip,
  Filler
} from 'chart.js'
import { Line } from 'vue-chartjs'
import ChartHoverOverlay from '@/components/charts/ChartHoverOverlay.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import type { TrendDataPoint } from '@/types'
import { installChartPerfDefaults, lineDecimation } from '@/utils/chart-perf'

ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, Tooltip, Filler)
installChartPerfDefaults()

const { t } = useI18n()

// 悬停走 DOM 覆盖层，canvas 不监听鼠标（原因见 ChartHoverOverlay 组件注释）
const chartRef = ref<{ chart?: Chart | null } | null>(null)
const chartInstance = shallowRef<Chart | null>(null)
watchPostEffect(() => {
  chartInstance.value = chartRef.value?.chart ?? null
})

const props = defineProps<{
  trendData: TrendDataPoint[]
  loading?: boolean
}>()

const isDarkMode = computed(() => {
  return document.documentElement.classList.contains('dark')
})

// Hero 同款配色：青绿主色 + 中性灰，无网格/坐标轴，量级交给 tooltip
const colors = computed(() =>
  isDarkMode.value
    ? {
        text: '#9ca3af',
        peakTpm: '#38bdf8',       // 蓝（主序列，带渐变）
        peakRpm: '#34d399',       // 绿
        peakConcurrency: '#fbbf24',// 琥珀虚线
        tpmFill: 'rgba(56, 189, 248, 0.14)',
        tooltipBg: 'rgba(10, 40, 37, 0.94)'
      }
    : {
        text: '#9ca3af',
        peakTpm: '#0ea5e9',       // 蓝
        peakRpm: '#10b981',       // 绿
        peakConcurrency: '#f59e0b',// 琥珀虚线
        tpmFill: 'rgba(14, 165, 233, 0.10)',
        tooltipBg: 'rgba(15, 61, 58, 0.94)'
      }
)

// 后端在趋势点上增量下发了 peak_rpm / peak_tpm / peak_concurrency（omitempty）。
// 老数据或后端未启用时三者都缺省为 0 → 判「无峰值数据」并给空态，避免画一条贴地的假平线。
const hasPeakData = computed(() =>
  (props.trendData || []).some(
    (d) => (d.peak_rpm ?? 0) > 0 || (d.peak_tpm ?? 0) > 0 || (d.peak_concurrency ?? 0) > 0
  )
)

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  const baseLine = {
    borderWidth: 2,
    // 悬停落点由 DOM 覆盖层绘制，不设 hover 半径（见 ChartHoverOverlay）
    pointRadius: 0,
    tension: 0.35
  }

  return {
    labels: props.trendData.map((d) => d.date),
    datasets: [
      {
        ...baseLine,
        label: t('admin.dashboard.peakTpm'),
        data: props.trendData.map((d) => d.peak_tpm ?? 0),
        borderColor: colors.value.peakTpm,
        backgroundColor: colors.value.tpmFill,
        yAxisID: 'yTokens',
        fill: true
      },
      {
        ...baseLine,
        label: t('admin.dashboard.peakRpm'),
        data: props.trendData.map((d) => d.peak_rpm ?? 0),
        borderColor: colors.value.peakRpm,
        backgroundColor: colors.value.peakRpm,
        yAxisID: 'yRate',
        fill: false
      },
      {
        ...baseLine,
        label: t('admin.dashboard.peakConcurrency'),
        data: props.trendData.map((d) => d.peak_concurrency ?? 0),
        borderColor: colors.value.peakConcurrency,
        backgroundColor: colors.value.peakConcurrency,
        borderDash: [4, 4],
        yAxisID: 'yRate',
        fill: false
      }
    ]
  }
})

const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  animation: { duration: 300 },
  // 悬停交给 DOM 覆盖层：canvas 不监听鼠标 → 移动时零重绘
  events: [] as never[],
  decimation: lineDecimation,
  plugins: {
    legend: { display: false }, // 用卡片右上角的极简图例，避免和标题区重复
    tooltip: {
      enabled: false,
      // 底色留着给 ChartHoverOverlay 复用，避免两套视觉
      backgroundColor: colors.value.tooltipBg,
      titleColor: '#e5e7eb',
      bodyColor: '#f8fafc'
    }
  },
  scales: {
    x: {
      grid: { display: false },
      border: { display: false },
      ticks: {
        color: colors.value.text,
        font: { size: 10 },
        maxTicksLimit: 7,
        maxRotation: 0,
        autoSkip: true
      }
    },
    yTokens: { display: false, beginAtZero: true },
    yRate: { display: false, beginAtZero: true }
  }
}))

/** 悬停数值：Token 轴走紧凑格式（K/M/B），比率轴保留千分位整数 */
function formatHoverValue(value: number, datasetIndex: number): string {
  const dataset = chartData.value?.datasets?.[datasetIndex] as { yAxisID?: string } | undefined
  if (dataset?.yAxisID === 'yTokens') return formatTokens(value)
  return value.toLocaleString()
}

/** 悬停底部补充：该日的请求数与总 Token */
function formatHoverFooter(index: number): string {
  const point = props.trendData[index]
  if (!point) return ''
  return `${t('admin.dashboard.requestsShort')}: ${point.requests.toLocaleString()} | ${t('admin.dashboard.tokensShort')}: ${formatTokens(point.total_tokens)}`
}

function formatTokens(value: number): string {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}
</script>
