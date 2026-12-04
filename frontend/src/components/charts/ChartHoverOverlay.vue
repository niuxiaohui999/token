<template>
  <!--
    DOM 层悬停层：替代 Chart.js 内置的 hover / tooltip。

    为什么要有这个组件：Chart.js 的悬停是「整块 canvas 重绘」——
    鼠标每移动一像素，都要清屏、重画所有曲线与填充、重画所有刻度文字、
    再画 tooltip。MacBook 是 2x Retina，Safari 的 Canvas2D 在 Retina 下
    做整块重绘与文字栅格化的成本远高于 Chrome 的 Skia，于是就出现
    「竖线和线上的点跟不上鼠标」。

    这里把悬停彻底搬出 canvas：图表设 events: [] 不再监听鼠标，
    由本组件接管事件，只移动几个绝对定位的 div（transform，走合成层）。
    代价是 hover 时 canvas 一帧都不重绘，收益是 Safari 上完全跟手。
  -->
  <div
    class="absolute inset-0"
    :style="{ cursor: hover ? 'crosshair' : 'default' }"
    @mousemove="onMove"
    @mouseleave="onLeave"
  >
    <template v-if="hover">
      <!-- 竖线（用户说的「手电筒」） -->
      <div
        class="pointer-events-none absolute left-0 w-px"
        :style="{
          top: `${hover.ruleTop}px`,
          height: `${hover.ruleHeight}px`,
          background: ruleColor,
          transform: `translate3d(${hover.x}px, 0, 0)`,
          willChange: 'transform',
        }"
      />

      <!-- 各序列在当列的落点 -->
      <div
        v-for="p in hover.points"
        :key="p.key"
        class="pointer-events-none absolute left-0 top-0 rounded-full"
        :style="{
          width: '7px',
          height: '7px',
          background: p.color,
          boxShadow: `0 0 0 2px ${ringColor}`,
          transform: `translate3d(${p.x - 3.5}px, ${p.y - 3.5}px, 0)`,
          willChange: 'transform',
        }"
      />

      <!-- tooltip：内容与尺寸都在 JS 里算好，避免读 DOM 触发布局回读 -->
      <div
        class="pointer-events-none absolute left-0 top-0 z-10 rounded-lg border border-white/10 shadow-lg"
        :style="{
          width: `${tipWidth}px`,
          background: tooltipBg,
          padding: '10px',
          transform: `translate3d(${hover.tipX}px, ${hover.tipY}px, 0)`,
          willChange: 'transform',
        }"
      >
        <div class="mb-1 text-[11px] font-medium leading-4 text-white/60">{{ hover.title }}</div>
        <div
          v-for="row in hover.rows"
          :key="row.key"
          class="flex items-center gap-1.5 text-[11px] leading-5 text-white"
        >
          <span class="inline-block h-1.5 w-1.5 shrink-0 rounded-full" :style="{ background: row.color }" />
          <span class="truncate text-white/60">{{ row.label }}</span>
          <span class="ml-auto shrink-0 pl-2 font-medium tabular-nums">{{ row.value }}</span>
        </div>
        <div v-if="hover.footer" class="mt-1 border-t border-white/10 pt-1 text-[10px] leading-4 text-white/50">
          {{ hover.footer }}
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef } from 'vue'
import type { Chart } from 'chart.js'

interface Props {
  /** vue-chartjs 暴露的 Chart 实例；未挂载时为 null */
  chart?: Chart | null
  /** 数值格式化，按 dataset 分别处理（金额 / Token / 百分比） */
  formatValue?: (value: number, datasetIndex: number) => string
  /** tooltip 底部补充行，返回空串则不渲染 */
  formatFooter?: (index: number) => string
  /** 竖线颜色 */
  ruleColor?: string
}

const props = withDefaults(defineProps<Props>(), {
  chart: null,
  formatValue: undefined,
  formatFooter: undefined,
  ruleColor: 'rgba(148, 163, 184, 0.45)',
})

interface PointMarker {
  key: string
  x: number
  y: number
  color: string
}

interface Row {
  key: string
  label: string
  value: string
  color: string
}

interface HoverState {
  x: number
  ruleTop: number
  ruleHeight: number
  tipX: number
  tipY: number
  title: string
  rows: Row[]
  footer: string
  points: PointMarker[]
}

const hover = shallowRef<HoverState | null>(null)

const tipWidth = 176

const isDark = computed(() => document.documentElement.classList.contains('dark'))
const ringColor = computed(() => (isDark.value ? 'rgba(17, 24, 39, 0.85)' : 'rgba(255, 255, 255, 0.95)'))
const tooltipBg = computed(() => {
  // 复用图表 options 里的 tooltip 底色，保证与原有视觉一致
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const configured = (props.chart?.options?.plugins?.tooltip as any)?.backgroundColor
  return typeof configured === 'string' && configured ? configured : 'rgba(15, 61, 58, 0.94)'
})

let rafId = 0
let pending: MouseEvent | null = null

function onMove(event: MouseEvent) {
  pending = event
  if (rafId) return
  rafId = requestAnimationFrame(flush)
}

function flush() {
  rafId = 0
  const event = pending
  pending = null
  if (event) apply(event)
}

function onLeave() {
  if (rafId) {
    cancelAnimationFrame(rafId)
    rafId = 0
  }
  pending = null
  hover.value = null
}

function apply(event: MouseEvent) {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const chart = props.chart as any
  const area = chart?.chartArea
  const xScale = chart?.scales?.x
  const labels = chart?.data?.labels
  if (!area || !xScale || !labels?.length) return

  const rect: DOMRect = chart.canvas.getBoundingClientRect()
  const mouseX = event.clientX - rect.left
  const mouseY = event.clientY - rect.top

  // 吸附到最近的一列。鼠标越过左/右边界时保留首/末列，
  // 与原 Chart.js 的 intersect:false 行为一致。
  let index = Math.round(Number(xScale.getValueForPixel(mouseX)))
  if (!Number.isFinite(index)) return
  index = Math.max(0, Math.min(labels.length - 1, index))

  const x = Number(xScale.getPixelForValue(index))
  const points: PointMarker[] = []
  const rows: Row[] = []

  const datasets = chart.data.datasets || []
  for (let i = 0; i < datasets.length; i += 1) {
    const dataset = datasets[i]
    const raw = dataset?.data?.[index]
    const value = typeof raw === 'number' ? raw : Number(raw)
    if (!Number.isFinite(value)) continue

    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    const scale: any = chart.scales?.[dataset.yAxisID || 'y']
    if (!scale) continue
    const y = Number(scale.getPixelForValue(value))
    if (!Number.isFinite(y)) continue

    const color = typeof dataset.borderColor === 'string' ? dataset.borderColor : '#94a3b8'
    points.push({
      key: `p${i}`,
      x,
      y: Math.max(area.top, Math.min(area.bottom, y)),
      color,
    })
    rows.push({
      key: `r${i}`,
      label: String(dataset.label ?? ''),
      value: props.formatValue ? props.formatValue(value, i) : String(value),
      color,
    })
  }

  if (!rows.length) {
    hover.value = null
    return
  }

  const footer = props.formatFooter ? props.formatFooter(index) : ''
  const rowsHeight = rows.length * 20
  const tipHeight = 34 + rowsHeight + (footer ? 22 : 0)

  // 靠右时翻到左侧，避免 tooltip 被容器裁掉
  let tipX = x + 14
  if (tipX + tipWidth > area.right) tipX = x - 14 - tipWidth
  tipX = Math.max(0, Math.min(tipX, rect.width - tipWidth))

  let tipY = mouseY - tipHeight / 2
  tipY = Math.max(area.top, Math.min(tipY, area.bottom - tipHeight))

  hover.value = {
    x,
    ruleTop: area.top,
    ruleHeight: area.bottom - area.top,
    tipX,
    tipY,
    title: String(labels[index] ?? ''),
    rows,
    footer,
    points,
  }
}

onBeforeUnmount(() => {
  if (rafId) cancelAnimationFrame(rafId)
})
</script>
