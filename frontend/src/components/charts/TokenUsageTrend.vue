<template>
  <div class="card p-3">
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('admin.dashboard.tokenUsageTrend') }}
      </h3>
      <!-- 极简图例：小圆点 + 中性文字（颜色只出现在图里） -->
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-gray-500 dark:text-gray-400">
        <span v-for="legend in legends" :key="legend.label" class="inline-flex items-center gap-1">
          <span class="inline-block h-1.5 w-1.5 rounded-full" :style="{ background: legend.color }"></span>
          {{ legend.label }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="flex h-40 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div v-else-if="trendData.length > 0 && chartData" class="relative h-40">
      <Line ref="chartRef" :data="chartData" :options="lineOptions" />
      <ChartHoverOverlay
        :chart="chartInstance"
        :format-value="formatHoverValue"
        :format-footer="formatHoverFooter"
      />
    </div>
    <div
      v-else
      class="flex h-40 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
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

/**
 * 悬停完全交给 ChartHoverOverlay（DOM 覆盖层），canvas 不再监听鼠标。
 * 见该组件头部注释：Safari Retina 下 Chart.js 的每帧整块重绘是卡顿根因。
 */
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

/**
 * Hero 同款视觉：青绿细线 + 柔和渐变面积，无坐标轴/网格。
 * 颜色只用于图形本身；图例文字与刻度一律灰阶。
 */
const palette = computed(() =>
  isDarkMode.value
    ? {
        text: '#9ca3af',
        input: '#38bdf8',        // 蓝
        output: '#34d399',       // 绿
        cacheCreation: '#fbbf24',// 琥珀
        cacheRead: '#a78bfa',    // 紫
        hitRate: '#94a3b8',      // 中性灰虚线（%）—— 与量纲无关，弱化处理
        inputFill: 'rgba(56, 189, 248, 0.14)',
        tooltipBg: 'rgba(10, 40, 37, 0.94)'
      }
    : {
        text: '#9ca3af',
        input: '#0ea5e9',        // 蓝
        output: '#10b981',       // 绿
        cacheCreation: '#f59e0b',// 琥珀
        cacheRead: '#8b5cf6',    // 紫
        hitRate: '#64748b',      // 中性灰虚线（%）
        inputFill: 'rgba(14, 165, 233, 0.10)',
        tooltipBg: 'rgba(15, 61, 58, 0.94)'
      }
)

const legends = computed(() => [
  { label: t('dashboard.input'), color: palette.value.input },
  { label: t('dashboard.output'), color: palette.value.output },
  { label: t('usage.cacheCreationTokensLabel'), color: palette.value.cacheCreation },
  { label: t('usage.cacheReadTokensLabel'), color: palette.value.cacheRead },
  { label: t('usage.cacheHitRate'), color: palette.value.hitRate }
])

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  const baseLine = {
    borderWidth: 2,
    // 悬停落点由 DOM 覆盖层绘制，这里不需要 hover 半径——
    // 留着它反而会让 Chart.js 在鼠标移动时改元素状态并触发重绘。
    pointRadius: 0,
    tension: 0.35
  }

  return {
    labels: props.trendData.map((d) => d.date),
    datasets: [
      {
        ...baseLine,
        label: t('dashboard.input'),
        data: props.trendData.map((d) => d.input_tokens),
        borderColor: palette.value.input,
        backgroundColor: palette.value.inputFill,
        fill: true
      },
      {
        ...baseLine,
        label: t('dashboard.output'),
        data: props.trendData.map((d) => d.output_tokens),
        borderColor: palette.value.output,
        backgroundColor: palette.value.output,
        fill: false
      },
      {
        ...baseLine,
        label: t('usage.cacheCreationTokensLabel'),
        data: props.trendData.map((d) => d.cache_creation_tokens),
        borderColor: palette.value.cacheCreation,
        backgroundColor: palette.value.cacheCreation,
        fill: false
      },
      {
        ...baseLine,
        label: t('usage.cacheReadTokensLabel'),
        data: props.trendData.map((d) => d.cache_read_tokens),
        borderColor: palette.value.cacheRead,
        backgroundColor: palette.value.cacheRead,
        fill: false
      },
      {
        ...baseLine,
        label: t('usage.cacheHitRate'),
        data: props.trendData.map((d) => {
          const totalPromptTokens = d.input_tokens + d.cache_read_tokens + d.cache_creation_tokens
          return totalPromptTokens > 0 ? (d.cache_read_tokens / totalPromptTokens) * 100 : 0
        }),
        borderColor: palette.value.hitRate,
        backgroundColor: palette.value.hitRate,
        borderDash: [4, 4],
        fill: false,
        yAxisID: 'yPercent'
      }
    ]
  }
})

const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  animation: { duration: 300 },
  // 不注册任何鼠标事件：悬停期间 canvas 不重绘，竖线与落点由 DOM 覆盖层驱动。
  // 这是 Safari 上「跟手」的关键，不要为了省事把 events 加回来。
  events: [] as never[],
  decimation: lineDecimation,
  plugins: {
    legend: { display: false },
    // 关掉内置 tooltip；底色仍保留给 ChartHoverOverlay 复用，视觉不至于两套
    tooltip: {
      enabled: false,
      backgroundColor: palette.value.tooltipBg,
      titleColor: '#e5e7eb',
      bodyColor: '#f8fafc'
    }
  },
  scales: {
    x: {
      grid: { display: false },
      border: { display: false },
      ticks: {
        color: palette.value.text,
        font: { size: 10 },
        maxTicksLimit: 7,
        maxRotation: 0,
        autoSkip: true
      }
    },
    // Hero 同款：不画 y 轴/网格，量级交给 tooltip
    y: { display: false, beginAtZero: true },
    yPercent: { display: false, min: 0, max: 100 }
  }
}))

/** 悬停数值：百分比轴单独处理，其余走 Token 紧凑格式 */
function formatHoverValue(value: number, datasetIndex: number): string {
  const dataset = chartData.value?.datasets?.[datasetIndex] as { yAxisID?: string } | undefined
  if (dataset?.yAxisID === 'yPercent') return `${value.toFixed(1)}%`
  return formatTokens(value)
}

/** 悬停底部补充：该日的实付 / 标准费用 */
function formatHoverFooter(index: number): string {
  const data = props.trendData[index]
  if (!data) return ''
  return `Actual ¥${formatCost(data.actual_cost)} · Standard ¥${formatCost(data.cost)}`
}

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const formatCost = (value: number): string => {
  if (value >= 1000) {
    return (value / 1000).toFixed(2) + 'K'
  } else if (value >= 1) {
    return value.toFixed(2)
  } else if (value >= 0.01) {
    return value.toFixed(3)
  }
  return value.toFixed(4)
}
</script>
