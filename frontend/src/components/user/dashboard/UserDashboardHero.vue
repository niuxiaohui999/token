<template>
  <div
    ref="heroCardRef"
    class="u-dash-hero relative overflow-hidden rounded-2xl p-4"
    @mousemove="onHeroMousemove"
    @mouseleave="onHeroMouseleave"
  >
    <!--
      装饰层分三层，全部是「一次性画完，之后只做合成」：
      1) u-dash-dots  静态点阵（CSS repeating gradient，画一次）
      2) u-dash-grain 静态噪点（挂载时用 canvas 生成一张 96×96 图块后平铺，画一次）
      3) u-dash-glow  跟随鼠标的光斑（纯 radial-gradient，只改 transform）
      之前用 feTurbulence 滤镜 + 径向 mask 做「手电筒」：只要 mask 或滤镜参数/
      位置一变，Safari 就得把整块滤镜区域重新栅格化，Retina 上直接掉帧。
      现在这条路径上没有任何滤镜、没有 mask、没有 SVG，光斑只是平移一张位图贴图。
    -->
    <div class="u-dash-dots" aria-hidden="true"></div>
    <div ref="grainRef" class="u-dash-grain" aria-hidden="true"></div>
    <div ref="glowRef" class="u-dash-glow" aria-hidden="true"></div>
    <div v-if="perfOn" class="u-dash-fps">FPS {{ fps }}</div>

    <div class="relative">
      <div class="flex items-start justify-between gap-3">
        <div>
          <p class="text-[32px] font-medium leading-tight text-[#e9efff]">{{ greeting }}，{{ displayName }}</p>
          <div class="mt-2.5 flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
            <span class="text-xs text-[#b9c8ea]">{{ t('dashboard.balance') }}</span>
            <span class="text-[21px] font-medium text-[#e9efff]">¥{{ formatBalance(balance) }}</span>
            <span class="text-xs">
              <span class="text-[#93a6c9]">{{ t('dashboard.todayCost') }} </span>
              <span class="text-[#c7d5f2]">¥{{ formatCost(props.stats?.today_actual_cost ?? 0) }}</span>
            </span>
            <span class="text-xs">
              <span class="text-[#93a6c9]">{{ t('dashboard.todayTokens') }} </span>
              <span class="text-[#e9efff]">{{ formatTokens(props.stats?.today_tokens ?? 0) }}</span>
              <span v-if="tokenDelta !== null" class="ml-1" :class="tokenDelta >= 0 ? 'text-[#e9efff]' : 'text-red-600'">
                {{ tokenDelta >= 0 ? '↑' : '↓' }} {{ Math.abs(tokenDelta).toFixed(1) }}% {{ t('dashboard.vsYesterday') }}
              </span>
            </span>
          </div>
        </div>
        <div class="flex-shrink-0 text-right text-[11px] leading-relaxed text-[#b9c8ea]">
          {{ t('dashboard.updatedAt') }} {{ updatedAt }}<br />
          RPM {{ formatTokens(props.stats?.rpm ?? 0) }} · TPM {{ formatTokens(props.stats?.tpm ?? 0) }}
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
            <linearGradient id="uDashAreaG" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0" stop-color="#4f86f0" stop-opacity="0.3"></stop>
              <stop offset="1" stop-color="#4f86f0" stop-opacity="0"></stop>
            </linearGradient>
          </defs>
          <clipPath id="uDashDrawClip"><rect x="0" y="-2" :width="drawClipW" height="130"></rect></clipPath>
          <g clip-path="url(#uDashDrawClip)">
            <path :d="areaPath" fill="url(#uDashAreaG)"></path>
            <path :d="linePath" fill="none" stroke="#6a94f4" stroke-width="2" stroke-linecap="round" vector-effect="non-scaling-stroke"></path>
          </g>
        </svg>
        <!--
          竖线/落点/气泡常驻 DOM，显隐只改 opacity：
          原来用 v-show，hover 开始那一刻要 display:none→block，触发整棵组件的
          重渲染 + 样式重算 + 布局，正好卡在「刚开始移动」的头几帧；
          这就是「末程流畅、刚开始卡」的来源。现在进出只改透明度，不碰布局。
        -->
        <div ref="hoverLineRef" class="u-dash-hline" style="opacity: 0"></div>
        <div ref="hoverDotRef" class="u-dash-hdot" style="opacity: 0"></div>
        <div
          ref="tipRef"
          class="pointer-events-none absolute left-0 top-0 z-10 whitespace-nowrap rounded-md border border-white/10 bg-[#0b1130] px-2 py-0.5 text-[11px] text-[#e9efff]"
          style="opacity: 0; will-change: transform, opacity"
        ></div>
      </div>
      <div class="mt-0.5 flex justify-between text-[10px] text-[#8fa2c9]">
        <span>00:00</span><span>04:00</span><span>08:00</span><span>12:00</span><span>16:00</span><span>20:00</span><span>23:00</span>
      </div>

      <div class="-mx-5 mt-3.5 border-t border-white/10"></div>
      <div class="mt-3 grid grid-cols-2 gap-x-4 gap-y-3 md:grid-cols-4">
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.balance') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">¥{{ formatBalance(balance) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('common.available') }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.apiKeys') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatNumber(stats?.total_api_keys ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ stats?.active_api_keys ?? 0 }} {{ t('common.active') }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.todayRequests') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatNumber(stats?.today_requests ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('common.total') }} {{ formatNumber(stats?.total_requests ?? 0) }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.todayCost') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#c7d5f2]">¥{{ formatCost(stats?.today_actual_cost ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('common.total') }} ¥{{ formatCost(stats?.total_actual_cost ?? 0) }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.todayTokens') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatTokens(stats?.today_tokens ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('dashboard.input') }} {{ formatTokens(stats?.today_input_tokens ?? 0) }} · {{ t('dashboard.output') }} {{ formatTokens(stats?.today_output_tokens ?? 0) }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.totalTokens') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatTokens(stats?.total_tokens ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('dashboard.input') }} {{ formatTokens(stats?.total_input_tokens ?? 0) }} · {{ t('dashboard.output') }} {{ formatTokens(stats?.total_output_tokens ?? 0) }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">{{ t('dashboard.avgResponse') }}</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatDuration(stats?.average_duration_ms ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">{{ t('dashboard.yesterdayTokens') }} {{ formatTokens(yesterdayTokens) }}</p>
        </div>
        <div>
          <p class="text-[11px] text-[#b9c8ea]">TPM</p>
          <p class="mt-0.5 text-[15px] font-medium text-[#e9efff]">{{ formatTokens(stats?.tpm ?? 0) }}</p>
          <p class="text-[11px] text-[#93a6c9]">RPM {{ formatTokens(stats?.rpm ?? 0) }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { getTodayTokensTrend, type UserDashboardStats } from '@/api/usage'

const props = defineProps<{
  stats: UserDashboardStats | null
  balance: number
}>()

const { t } = useI18n()
const authStore = useAuthStore()

/*
 * 排查开关（只在 URL 上显式带上时才生效，正常访问无影响）：
 *   ?fx=0    完全关闭鼠标跟随（光斑 + 竖线/落点），用来做对照实验
 *   ?perf=1  右上角显示实时 FPS，用来确认到底是不是掉帧
 */
const search = typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : new URLSearchParams()
const noFx = search.get('fx') === '0'
const perfOn = search.get('perf') === '1'

const heroCardRef = ref<HTMLElement | null>(null)
const grainRef = ref<HTMLElement | null>(null)
const glowRef = ref<HTMLElement | null>(null)
const chartRef = ref<SVGSVGElement | null>(null)
const hoverLineRef = ref<HTMLElement | null>(null)
const hoverDotRef = ref<HTMLElement | null>(null)
const tipRef = ref<HTMLElement | null>(null)

const tokenTrend = ref<number[]>([])
const yesterdayTokens = ref(0)
const updatedAt = ref('')
const fps = ref(0)

const displayName = computed(
  () => authStore.user?.username || authStore.user?.email?.split('@')[0] || ''
)

const greeting = computed(() => {
  const h = new Date().getHours()
  if (h >= 6 && h < 12) return t('dashboard.greetingMorning')
  if (h >= 12 && h < 18) return t('dashboard.greetingAfternoon')
  return t('dashboard.greetingEvening')
})

const tokenDelta = computed(() => {
  const today = props.stats?.today_tokens ?? 0
  if (!yesterdayTokens.value) return null
  return ((today - yesterdayTokens.value) / yesterdayTokens.value) * 100
})

const formatBalance = (v: number | null | undefined): string =>
  (v ?? 0).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

const formatNumber = (v: number | null | undefined): string => (v ?? 0).toLocaleString()

const formatCost = (v: number | null | undefined): string => {
  const n = v ?? 0
  return n >= 1000 ? n.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) : n.toFixed(n >= 1 ? 2 : 4)
}

const formatTokens = (v: number | null | undefined): string => {
  const n = v ?? 0
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(2)}B`
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(2)}K`
  return String(Math.round(n))
}

const formatDuration = (ms: number | null | undefined): string => {
  const m = ms ?? 0
  if (m >= 60_000) return `${(m / 60_000).toFixed(1)}min`
  if (m >= 1000) return `${(m / 1000).toFixed(2)}s`
  return `${Math.round(m)}ms`
}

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
let chartIdx = -1
let chartRaf = 0
let chartDirty = false
let hoverShown = false

/**
 * 矩形只在挂载后、窗口尺寸变化、滚动停止时量。
 * 绝不在 mousemove / mouseenter 里量 —— getBoundingClientRect 是强制布局回读，
 * 而「鼠标一进来就量」正好发生在用户开始移动的第一帧，这就是开头卡顿的来源之一。
 */
let heroRect: DOMRect | null = null
let chartRect: DOMRect | null = null

function measure(): void {
  heroRect = heroCardRef.value?.getBoundingClientRect() ?? null
  chartRect = chartRef.value?.getBoundingClientRect() ?? null
}

/** 显示/隐藏跟随元素：只动 opacity，不碰 display，不触发重排，也不走 Vue 重渲染 */
const HLINE_OPACITY = '0.4'
function setHoverVisible(on: boolean): void {
  const line = hoverLineRef.value
  const dot = hoverDotRef.value
  const tip = tipRef.value
  if (line) line.style.opacity = on ? HLINE_OPACITY : '0'
  if (dot) dot.style.opacity = on ? '1' : '0'
  if (tip) tip.style.opacity = on ? '1' : '0'
}

function chartTick(): void {
  chartRaf = 0
  if (chartTargetX === null || !chartDirty) return
  chartDirty = false

  // 直接跟手，不做缓动：原来的 0.22 插值在起步和变向时会「追」一段距离，
  // 视觉上就是「刚开始卡、追上以后才顺」。
  const x = chartTargetX
  const w = chartRect?.width || CH_W
  const h = chartRect?.height || CH_H
  const y = heroCurveYAt(x)
  const px = (x / CH_W) * w
  const py = (y / CH_H) * h

  // 只移动，不改属性：竖线与落点是 HTML 层，transform 由合成器处理
  if (hoverLineRef.value) hoverLineRef.value.style.transform = `translate3d(${px}px, 0, 0)`
  if (hoverDotRef.value) hoverDotRef.value.style.transform = `translate3d(${px}px, ${py}px, 0)`

  const idx = Math.max(0, Math.min(23, Math.round((x - 4) / CH_STEP)))
  const tip = tipRef.value
  if (tip) {
    // 文本直接写 DOM，不走响应式：避免每跨一个小时触发一次组件重渲染
    if (idx !== chartIdx) {
      chartIdx = idx
      tip.textContent = `${String(idx).padStart(2, '0')}:00 · ${formatTokens(Math.round(tokenTrend.value[idx] ?? 0))}`
    }
    const lx = px + 12 > w - 130 ? px - 128 : px + 12
    const ly = Math.max(0, py - 30)
    tip.style.transform = `translate3d(${lx}px, ${ly}px, 0)`
  }
}

function onChartMousemove(e: MouseEvent): void {
  if (noFx || !chartRect || !chartRect.width) return
  if (!hoverShown) {
    hoverShown = true
    setHoverVisible(true)
  }
  chartTargetX = ((e.clientX - chartRect.left) / chartRect.width) * CH_W
  chartDirty = true
  if (!chartRaf) chartRaf = requestAnimationFrame(chartTick)
}

function onChartMouseleave(): void {
  chartTargetX = null
  chartDirty = false
  chartIdx = -1
  hoverShown = false
  setHoverVisible(false)
  if (chartRaf) {
    cancelAnimationFrame(chartRaf)
    chartRaf = 0
  }
}

/**
 * 光斑跟随：mousemove 只记坐标，每帧最多写一次 transform。
 * 原来每个 mousemove 事件都直接写 style，120Hz 触控板上等于每秒写 120 次样式，
 * 每一次都要走一遍样式重算 → 合成层提交，指针就跟不上了。
 */
let pendingX = 0
let pendingY = 0
let heroRaf = 0
let heroHovering = false

function heroTick(): void {
  heroRaf = 0
  const glow = glowRef.value
  if (!glow || !heroRect) return
  glow.style.transform = `translate3d(${pendingX - heroRect.left}px, ${pendingY - heroRect.top}px, 0)`
  if (glow.style.opacity !== '1') glow.style.opacity = '1'
}

function onHeroMousemove(e: MouseEvent): void {
  if (noFx || !heroRect) return
  heroHovering = true
  pendingX = e.clientX
  pendingY = e.clientY
  if (!heroRaf) heroRaf = requestAnimationFrame(heroTick)
}

function onHeroMouseleave(): void {
  heroHovering = false
  if (heroRaf) {
    cancelAnimationFrame(heroRaf)
    heroRaf = 0
  }
  if (glowRef.value) glowRef.value.style.opacity = '0'
}

/**
 * 静态噪点：挂载时在离屏 canvas 上生成一张 96×96 的随机灰度图，转成 data URL 平铺。
 * 生成一次、绘制一次，之后永远是位图，浏览器不会再去算任何东西。
 * （原来的 feTurbulence 是每次位移动画都要重算的 SVG 滤镜，这是最大的开销来源。）
 */
function paintNoise(): void {
  const grain = grainRef.value
  if (!grain || grain.style.backgroundImage) return
  const S = 96
  const c = document.createElement('canvas')
  c.width = S
  c.height = S
  const ctx = c.getContext('2d')
  if (!ctx) return
  const img = ctx.createImageData(S, S)
  const d = img.data
  for (let i = 0; i < d.length; i += 4) {
    const v = 110 + Math.random() * 135
    d[i] = v
    d[i + 1] = v
    d[i + 2] = v
    d[i + 3] = 255
  }
  ctx.putImageData(img, 0, 0)
  grain.style.backgroundImage = `url(${c.toDataURL('image/png')})`
}

/**
 * 预热：挂载后立刻把三个跟随层以极低透明度画一遍。
 * 第一次 hover 时浏览器就不必再临时新建合成层 + 首次栅格化 ——
 * 那一下正好落在「刚开始移动」的头几帧上，这就是开头卡、末程顺的直接原因。
 */
function prewarm(): void {
  const glow = glowRef.value
  const line = hoverLineRef.value
  const dot = hoverDotRef.value
  const tip = tipRef.value
  if (glow) {
    glow.style.transform = 'translate3d(48px, 48px, 0)'
    glow.style.opacity = '0.01'
  }
  if (line) line.style.opacity = '0.01'
  if (dot) dot.style.opacity = '0.01'
  if (tip) tip.style.opacity = '0.01'
  requestAnimationFrame(() => {
    requestAnimationFrame(() => {
      // 若这两帧内用户已经开始移动，就别把刚点亮的东西按回去
      if (!heroHovering && glow) glow.style.opacity = '0'
      if (!hoverShown) {
        if (line) line.style.opacity = '0'
        if (dot) dot.style.opacity = '0'
        if (tip) tip.style.opacity = '0'
      }
    })
  })
}

/**
 * 滚动/改窗口尺寸后矩形会失效，但绝不能在滚动帧里量（布局回读）。
 * 滚动停止 120ms 后再量一次，量完的坐标供后续移动直接使用。
 */
let scrollTimer = 0
function onScroll(): void {
  window.clearTimeout(scrollTimer)
  scrollTimer = window.setTimeout(() => {
    heroRect = null
    chartRect = null
    measure()
  }, 120)
}

let resizeRaf = 0
function onResize(): void {
  if (resizeRaf) return
  resizeRaf = requestAnimationFrame(() => {
    resizeRaf = 0
    measure()
  })
}

onMounted(async () => {
  paintNoise()
  // 等首次布局稳定后再量，量完顺手把跟随层预热好
  nextTick(() => requestAnimationFrame(() => {
    measure()
    prewarm()
  }))
  window.addEventListener('scroll', onScroll, { passive: true })
  window.addEventListener('resize', onResize)
  if (perfOn) fpsRaf = requestAnimationFrame(fpsStep)
  try {
    const d = await getTodayTokensTrend()
    tokenTrend.value = d.hours
    yesterdayTokens.value = d.yesterday_tokens
    const now = new Date()
    updatedAt.value = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`
  } catch {
    // 曲线取数失败不阻塞仪表盘其余板块
  }
})

onUnmounted(() => {
  window.removeEventListener('scroll', onScroll)
  window.removeEventListener('resize', onResize)
  window.clearTimeout(scrollTimer)
  cancelAnimationFrame(drawRaf)
  if (chartRaf) cancelAnimationFrame(chartRaf)
  if (heroRaf) cancelAnimationFrame(heroRaf)
  if (resizeRaf) cancelAnimationFrame(resizeRaf)
  if (fpsRaf) cancelAnimationFrame(fpsRaf)
})

let fpsRaf = 0
let fpsFrames = 0
let fpsLast = 0
function fpsStep(ts: number): void {
  if (!fpsLast) fpsLast = ts
  fpsFrames++
  if (ts - fpsLast >= 500) {
    fps.value = Math.round((fpsFrames * 1000) / (ts - fpsLast))
    fpsFrames = 0
    fpsLast = ts
  }
  fpsRaf = requestAnimationFrame(fpsStep)
}
</script>

<style scoped>
/* 用户端 Hero：与管理端同款白→青绿渐变 */
.u-dash-hero {
  background:
    linear-gradient(180deg, rgba(6, 10, 28, 0.58) 0%, rgba(6, 10, 28, 0.42) 45%, rgba(4, 7, 20, 0.76) 100%),
    radial-gradient(90% 130% at 80% 12%, rgba(79, 134, 240, 0.20) 0%, transparent 55%),
    radial-gradient(70% 110% at 8% 90%, rgba(70, 194, 212, 0.12) 0%, transparent 60%),
    url('@/assets/img/milkyway.jpg') center 40% / cover no-repeat,
    linear-gradient(165deg, #0a1130 0%, #060a1c 52%, #03050e 100%);
}

/* 静态点阵：CSS 平铺渐变，画一次就不再动 */
.u-dash-dots {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background-image: radial-gradient(circle 1.15px, rgba(106, 148, 244, 0.16) 99%, transparent 100%);
  background-size: 20px 20px;
  background-position: 1px 1px;
}

/* 静态噪点：挂载时由 canvas 生成的位图平铺，永不重绘 */
.u-dash-grain {
  position: absolute;
  inset: 0;
  pointer-events: none;
  opacity: 0.05;
  background-repeat: repeat;
  background-size: 96px 96px;
}

/*
 * 跟随鼠标的光斑：一张纯 radial-gradient 的贴图，只平移 transform。
 * 没有 mask、没有 filter、没有 SVG —— 合成器直接把这张贴图挪个位置，
 * 不需要重新栅格化任何东西，这是 Retina 上能跟手的前提。
 */
.u-dash-glow {
  position: absolute;
  top: 0;
  left: 0;
  width: 360px;
  height: 360px;
  margin: -180px 0 0 -180px;
  border-radius: 9999px;
  opacity: 0;
  /* 不做 opacity 过渡：淡入那段正是「刚开始卡」的时间窗，
     而且过渡会让浏览器逐帧重新合成这张渐变贴图。直接开、直接关，最省。 */
  pointer-events: none;
  will-change: transform;
  background: radial-gradient(
    circle closest-side,
    rgba(150, 185, 255, 0.18) 0%,
    rgba(106, 148, 244, 0.11) 38%,
    rgba(79, 134, 240, 0.035) 66%,
    rgba(79, 134, 240, 0) 100%
  );
}

/* 竖线：原来是 SVG <line>，每帧 setAttribute 会让整块 SVG 重绘 */
.u-dash-hline {
  position: absolute;
  top: 6px;
  bottom: 8px;
  left: 0;
  width: 1px;
  opacity: 0.4;
  pointer-events: none;
  will-change: transform;
  background-image: repeating-linear-gradient(to bottom, #8fb3ff 0 3px, transparent 3px 6px);
}

/* 落点：同上，改成 HTML 圆点，用 margin 让 transform 定位到圆心 */
.u-dash-hdot {
  position: absolute;
  top: 0;
  left: 0;
  width: 7px;
  height: 7px;
  margin: -3.5px 0 0 -3.5px;
  box-sizing: border-box;
  border-radius: 9999px;
  background: #6a94f4;
  border: 1.5px solid #fff;
  pointer-events: none;
  will-change: transform;
}

.u-dash-fps {
  position: fixed;
  top: 8px;
  right: 8px;
  z-index: 9999;
  padding: 2px 6px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.7);
  color: #7ef0a0;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  pointer-events: none;
}
</style>
