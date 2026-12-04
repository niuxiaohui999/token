<template>
  <div class="space-y-3">
    <!-- 第一行：实时吞吐与流量 / 模型探测 -->
    <div class="grid grid-cols-1 gap-3 xl:grid-cols-3">
      <!-- 实时吞吐与流量：原来拆成两张卡，各自只有三四行读数，并排摆着显空，
           合并后一屏能同时看吞吐、带宽、连接与分位 -->
      <div class="card flex flex-col p-3 xl:col-span-2">
        <div class="mb-2 flex min-h-6 items-center justify-between">
          <h3 class="text-[13px] font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.realtime.throughputTraffic') }}</h3>
          <span class="flex items-center gap-1.5 text-[10px] text-gray-400 dark:text-gray-500">
            <span class="inline-block h-1.5 w-1.5 rounded-full" :class="paused ? 'bg-gray-400' : 'animate-pulse bg-emerald-500'"></span>
            {{ paused ? t('admin.dashboard.realtime.paused') : t('admin.dashboard.realtime.live') }}
            <span v-if="metrics" class="ml-1">{{ t('admin.dashboard.realtime.samples', { n: metrics.sample_size }) }}</span>
          </span>
        </div>

        <div class="grid grid-cols-3 gap-2">
          <div>
            <div class="flex items-baseline gap-1">
              <span class="text-[10px] text-gray-500 dark:text-gray-400">TPM</span>
              <span class="text-[9px] text-gray-400 dark:text-gray-500">{{ t('admin.dashboard.realtime.last60s') }}</span>
            </div>
            <div class="text-xl font-semibold leading-tight tabular-nums text-gray-900 dark:text-white">{{ compact(metrics?.tpm) }}</div>
          </div>
          <div>
            <div class="text-[10px] text-gray-500 dark:text-gray-400">RPM</div>
            <div class="text-xl font-semibold leading-tight tabular-nums text-gray-900 dark:text-gray-100">{{ compact(metrics?.rpm) }}</div>
          </div>
          <div>
            <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.realtime.concurrency') }}</div>
            <div class="text-xl font-semibold leading-tight tabular-nums text-gray-900 dark:text-gray-100">{{ compact(metrics?.in_flight) }}</div>
          </div>
        </div>

        <div class="mt-2 grid grid-cols-3 gap-2 border-t border-gray-100 pt-2 dark:border-dark-700/50">
          <div class="rounded-md border border-gray-100 px-2 py-1 dark:border-dark-700/50">
            <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.realtime.bytesIn') }}</div>
            <div class="whitespace-nowrap text-[13px] font-semibold leading-tight tabular-nums text-gray-900 dark:text-gray-100">{{ perSec(metrics?.bytes_in_per_sec) }}</div>
          </div>
          <div class="rounded-md border border-gray-100 px-2 py-1 dark:border-dark-700/50">
            <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.realtime.bytesOut') }}</div>
            <div class="whitespace-nowrap text-[13px] font-semibold leading-tight tabular-nums text-gray-900 dark:text-gray-100">{{ perSec(metrics?.bytes_out_per_sec) }}</div>
          </div>
          <div class="rounded-md border border-gray-100 px-2 py-1 dark:border-dark-700/50">
            <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.realtime.connections') }}</div>
            <div class="whitespace-nowrap text-[13px] font-semibold leading-tight tabular-nums text-gray-900 dark:text-gray-100">{{ compact(metrics?.connections) }}</div>
          </div>
        </div>

        <div class="mt-2 flex items-end justify-between gap-2">
          <div class="grid flex-1 grid-cols-3 gap-2" :title="t('admin.dashboard.realtime.ttftHint')">
            <div v-for="p in latencyCells" :key="p.label" class="text-left">
              <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ p.label }}</div>
              <div class="whitespace-nowrap text-base font-semibold leading-tight tabular-nums" :class="p.warn ? 'text-amber-600 dark:text-amber-400' : 'text-gray-900 dark:text-gray-100'">
                {{ p.value }}
              </div>
            </div>
          </div>
          <div class="shrink-0 text-right">
            <div class="text-[10px] text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.realtime.errorRate') }}</div>
            <div class="whitespace-nowrap text-[13px] font-semibold leading-tight tabular-nums" :class="(metrics?.error_rate ?? 0) > 0.05 ? 'text-red-600 dark:text-red-400' : 'text-gray-900 dark:text-gray-100'">
              {{ ((metrics?.error_rate ?? 0) * 100).toFixed(2) }}%
            </div>
          </div>
        </div>

        <div class="mt-auto pt-2">
          <svg viewBox="0 0 200 44" preserveAspectRatio="none" class="block h-8 w-full">
            <path :d="tpmArea" fill="url(#rtTpmGrad)"></path>
            <path :d="tpmLine" fill="none" stroke="#4f86f0" stroke-width="1.6" stroke-linejoin="round" vector-effect="non-scaling-stroke"></path>
            <defs>
              <linearGradient id="rtTpmGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" stop-color="#4f86f0" stop-opacity="0.32"></stop>
                <stop offset="1" stop-color="#4f86f0" stop-opacity="0"></stop>
              </linearGradient>
            </defs>
          </svg>
          <div class="flex justify-between text-[10px] leading-tight text-gray-400 dark:text-gray-500">
            <span>{{ t('admin.dashboard.realtime.windowRequests', { n: compact(metrics?.window_requests) }) }}</span>
            <span>-5min · {{ t('admin.dashboard.realtime.now') }}</span>
            <span>{{ t('admin.dashboard.realtime.windowTokens', { n: compact(metrics?.window_tokens) }) }}</span>
          </div>
        </div>
      </div>

      <!-- 模型探测 -->
      <div class="card flex flex-col p-3">
        <div class="mb-2 flex min-h-6 flex-wrap items-center justify-between gap-2">
          <h3 class="text-[13px] font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.probe.title') }}</h3>
          <button
            type="button"
            class="rounded-md border border-gray-200 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 transition-colors hover:bg-gray-50 disabled:opacity-50 dark:border-dark-700 dark:text-gray-300 dark:hover:bg-dark-800"
            :disabled="probeRunning"
            @click="probeNow"
          >
            {{ probeRunning ? t('admin.dashboard.probe.running') : t('admin.dashboard.probe.runNow') }}
          </button>
        </div>

        <div class="grid grid-cols-3 gap-1.5 text-center">
          <div class="rounded-md bg-emerald-50 py-1.5 dark:bg-emerald-500/10">
            <div class="text-base font-semibold leading-tight tabular-nums text-emerald-700 dark:text-emerald-400">{{ probe?.healthy ?? 0 }}</div>
            <div class="text-[10px] leading-tight text-emerald-700/80 dark:text-emerald-400/80">{{ t('admin.dashboard.probe.healthy') }}</div>
          </div>
          <div class="rounded-md bg-red-50 py-1.5 dark:bg-red-500/10">
            <div class="text-base font-semibold leading-tight tabular-nums text-red-700 dark:text-red-400">{{ probe?.offline ?? 0 }}</div>
            <div class="text-[10px] leading-tight text-red-700/80 dark:text-red-400/80">{{ t('admin.dashboard.probe.offline') }}</div>
          </div>
          <div class="rounded-md bg-gray-50 py-1.5 dark:bg-dark-800">
            <div class="text-base font-semibold leading-tight tabular-nums text-gray-600 dark:text-gray-300">{{ probe?.unprobed ?? 0 }}</div>
            <div class="text-[10px] leading-tight text-gray-500 dark:text-gray-400">{{ t('admin.dashboard.probe.unprobed') }}</div>
          </div>
        </div>

        <div class="mt-2 min-h-[7.5rem] flex-1 space-y-0.5 overflow-y-auto pr-1">
          <div v-if="!probeModels.length" class="py-3 text-center text-[11px] text-gray-400 dark:text-gray-500">
            {{ t('admin.dashboard.probe.empty') }}
          </div>
          <div
            v-for="m in probeModels"
            :key="m.model"
            class="flex items-center justify-between gap-2 rounded px-1 py-0.5 text-[11px] leading-tight hover:bg-gray-50 dark:hover:bg-dark-800"
          >
            <span class="flex min-w-0 items-center gap-1.5">
              <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="dotClass(m)"></span>
              <span class="truncate text-gray-700 dark:text-gray-200" :title="m.model">{{ m.model }}</span>
            </span>
            <span class="shrink-0 tabular-nums" :class="statusTextClass(m)">
              {{ statusLabel(m) }}
            </span>
          </div>
        </div>

        <div class="mt-auto flex items-center justify-between border-t border-gray-100 pt-1.5 text-[10px] text-gray-400 dark:border-dark-700/50 dark:text-gray-500">
          <span>{{ t('admin.dashboard.probe.every', { n: probe?.config?.attempts ?? 3, m: probe?.config?.interval_minutes ?? 10 }) }} · {{ t('admin.dashboard.probe.alertAfter', { n: probe?.config?.offline_rounds ?? 2 }) }}</span>
          <span>{{ probeUpdated }}</span>
        </div>
      </div>
    </div>

    <!-- 第二行：滚动使用记录 / 24h 用量排行 -->
    <div class="grid grid-cols-1 gap-3 xl:grid-cols-3">
      <div class="card flex flex-col p-3 xl:col-span-2">
        <div class="mb-2 flex min-h-6 flex-wrap items-center justify-between gap-2">
          <h3 class="text-[13px] font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.realtime.recentUsage') }}</h3>
          <div class="flex items-center gap-2">
            <span class="text-[10px] text-gray-400 dark:text-gray-500">{{ updatedAtLabel }}</span>
            <button
              type="button"
              class="rounded-md border border-gray-200 px-1.5 py-0.5 text-[10px] text-gray-600 transition-colors hover:bg-gray-50 dark:border-dark-700 dark:text-gray-300 dark:hover:bg-dark-800"
              @click="paused = !paused"
            >
              {{ paused ? t('admin.dashboard.realtime.resume') : t('admin.dashboard.realtime.pause') }}
            </button>
          </div>
        </div>

        <div class="flex-1 overflow-x-auto">
          <table class="w-full min-w-[620px] table-fixed text-[11px]">
            <colgroup>
              <col class="w-[11%]" />
              <col class="w-[22%]" />
              <col class="w-[25%]" />
              <col class="w-[15%]" />
              <col class="w-[9%]" />
              <col class="w-[8%]" />
              <col class="w-[10%]" />
            </colgroup>
            <thead>
              <tr class="text-gray-500 dark:text-gray-400">
                <th class="py-1 pr-2 text-left font-medium">{{ t('admin.dashboard.realtime.colTime') }}</th>
                <th class="px-2 py-1 text-left font-medium">{{ t('admin.dashboard.realtime.colUser') }}</th>
                <th class="px-2 py-1 text-left font-medium">{{ t('admin.dashboard.realtime.colModel') }}</th>
                <th class="px-2 py-1 text-left font-medium">{{ t('admin.dashboard.realtime.colAccount') }}</th>
                <th class="px-2 py-1 text-right font-medium">{{ t('admin.dashboard.realtime.colTokens') }}</th>
                <th class="px-2 py-1 text-right font-medium">{{ t('admin.dashboard.realtime.colDuration') }}</th>
                <th class="py-1 pl-2 text-right font-medium">{{ t('admin.dashboard.realtime.colCost') }}</th>
              </tr>
            </thead>
            <TransitionGroup tag="tbody" name="rt-row">
              <tr v-for="row in recentRows" :key="row.id" class="border-t border-gray-100 dark:border-dark-700/50">
                <td class="py-1 pr-2 tabular-nums text-gray-500 dark:text-gray-400">{{ hms(row.created_at) }}</td>
                <td class="max-w-[9rem] truncate px-2 py-1 text-gray-700 dark:text-gray-200" :title="row.username || row.email">
                  {{ row.username || row.email || '-' }}
                </td>
                <td class="max-w-[11rem] truncate px-2 py-1 text-gray-700 dark:text-gray-200" :title="modelLabel(row)">
                  {{ modelLabel(row) }}
                </td>
                <td class="max-w-[8rem] truncate px-2 py-1 text-gray-500 dark:text-gray-400" :title="row.account_name">
                  {{ row.account_name || '-' }}
                </td>
                <td class="px-2 py-1 text-right whitespace-nowrap tabular-nums text-gray-700 dark:text-gray-200">{{ compact(row.tokens) }}</td>
                <td class="px-2 py-1 text-right whitespace-nowrap tabular-nums text-gray-500 dark:text-gray-400">{{ duration(row.duration_ms) }}</td>
                <td class="py-1 pl-2 text-right whitespace-nowrap tabular-nums text-gray-700 dark:text-gray-200">¥{{ money(row.actual_cost) }}</td>
              </tr>
            </TransitionGroup>
          </table>
          <div v-if="!recentRows.length" class="flex h-full items-center justify-center py-3 text-center text-[11px] text-gray-400 dark:text-gray-500">
            {{ t('admin.dashboard.realtime.noRecent') }}
          </div>
        </div>
      </div>

      <div class="card flex flex-col p-3">
        <div class="mb-2 flex min-h-6 items-center justify-between">
          <h3 class="text-[13px] font-semibold text-gray-900 dark:text-white">{{ t('admin.dashboard.realtime.ranking24h') }}</h3>
          <span v-if="ranking" class="text-[10px] text-gray-400 dark:text-gray-500">
            {{ t('admin.dashboard.realtime.rankingTotal', { cost: money(ranking.total_actual_cost), n: compact(ranking.total_requests) }) }}
          </span>
        </div>

        <div v-if="rankingRows.length" class="flex-1 space-y-1.5">
          <div v-for="(u, i) in rankingRows" :key="u.user_id" class="flex items-center gap-2 text-[11px] leading-tight">
            <span class="w-4 shrink-0 text-right tabular-nums text-gray-400 dark:text-gray-500">{{ i + 1 }}</span>
            <div class="min-w-0 flex-1">
              <div class="flex items-baseline justify-between gap-2">
                <button
                  type="button"
                  class="truncate text-left text-gray-700 hover:underline dark:text-gray-200"
                  :title="u.username || u.email"
                  @click="goToUser(u.user_id, u.email)"
                >
                  {{ u.username || u.email || '-' }}
                </button>
                <span class="shrink-0 tabular-nums text-gray-900 dark:text-gray-100">¥{{ money(u.actual_cost) }}</span>
              </div>
              <div class="mt-0.5 h-1 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700/60">
                <div class="h-full rounded-full bg-[#4f86f0]" :style="{ width: rankWidth(u.actual_cost) }"></div>
              </div>
              <div class="flex justify-between text-[10px] leading-tight text-gray-400 dark:text-gray-500">
                <span>{{ t('admin.dashboard.realtime.colRequests') }} {{ compact(u.requests) }}</span>
                <span>{{ t('admin.dashboard.realtime.colTokens') }} {{ compact(u.tokens) }}</span>
              </div>
            </div>
          </div>
        </div>
        <div v-else class="flex flex-1 items-center justify-center py-3 text-center text-[11px] text-gray-400 dark:text-gray-500">
          {{ t('admin.dashboard.realtime.noRanking') }}
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import {
  getModelProbeOverview,
  getRealtimeOverview,
  runModelProbeNow,
  type ModelProbeOverview,
  type ModelProbeStatus,
  type RecentUsageRow,
  type RealtimeMetrics
} from '@/api/admin/realtime'
import type { UserSpendingRankingItem, UserSpendingRankingResponse } from '@/types'

const { t } = useI18n()
const router = useRouter()

/** 轮询间隔：5 秒足够「像实时」，又不会让仪表盘自己变成热点。 */
const OVERVIEW_INTERVAL = 5000
/** 探测状态由后台每 10 分钟刷新一次，前端没必要同频。 */
const PROBE_INTERVAL = 20000
/** 滚动窗口只留 5 条：再多就要滚动，实时扫视的价值反而下降。 */
const MAX_ROWS = 5

const metrics = ref<RealtimeMetrics | null>(null)
const recentUsage = ref<RecentUsageRow[]>([])
const ranking = ref<UserSpendingRankingResponse | null>(null)
const probe = ref<ModelProbeOverview | null>(null)
const paused = ref(false)
const probeRunning = ref(false)
const updatedAt = ref<Date | null>(null)

let overviewTimer: number | undefined
let probeTimer: number | undefined

const recentRows = computed(() => recentUsage.value.slice(0, MAX_ROWS))

const probeModels = computed<ModelProbeStatus[]>(() => {
  const rows = probe.value?.models ?? []
  // 离线排最前，其次未探测，最后健康：一眼看到问题。
  const weight = (m: ModelProbeStatus) => (m.probed ? (m.healthy ? 2 : 0) : 1)
  return [...rows].sort((a, b) => weight(a) - weight(b) || a.model.localeCompare(b.model))
})

const rankingRows = computed<UserSpendingRankingItem[]>(() => ranking.value?.ranking ?? [])

const maxRankCost = computed(() => {
  const values = rankingRows.value.map((r) => r.actual_cost)
  return values.length ? Math.max(...values) : 0
})

function rankWidth(cost: number): string {
  if (!maxRankCost.value) return '0%'
  return `${Math.max(2, (cost / maxRankCost.value) * 100).toFixed(1)}%`
}

/** 序列 → SVG path。空序列给空串，避免画出 NaN。 */
function seriesPath(values: number[], height: number): string {
  if (!values.length) return ''
  const max = Math.max(...values, 1)
  const step = values.length > 1 ? 200 / (values.length - 1) : 200
  return values
    .map((v, i) => {
      const x = i * step
      const y = height - (v / max) * height
      return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')
}

const tpmLine = computed(() => seriesPath((metrics.value?.series ?? []).map((p) => p.tpm), 40))
const tpmArea = computed(() => {
  const line = tpmLine.value
  return line ? `${line} L200,44 L0,44 Z` : ''
})

const latencyCells = computed(() => {
  const m = metrics.value
  // 用首 token 时延（TTFT）而不是整条请求的耗时：流式请求的 Duration 会被
  // 整个输出过程拉长到几十秒，p99 常年几十秒既不说明模型慢，也没法用来告警。
  // 阈值按 TTFT 的经验区间定：p95 超过 2s、p99 超过 5s 才算异常。
  return [
    { label: 'TTFT P50', value: ms(m?.ttft_p50_ms), warn: false },
    { label: 'TTFT P95', value: ms(m?.ttft_p95_ms), warn: (m?.ttft_p95_ms ?? 0) > 2000 },
    { label: 'TTFT P99', value: ms(m?.ttft_p99_ms), warn: (m?.ttft_p99_ms ?? 0) > 5000 }
  ]
})

const updatedAtLabel = computed(() => {
  if (!updatedAt.value) return ''
  return updatedAt.value.toLocaleTimeString('zh-CN', { hour12: false })
})

const probeUpdated = computed(() => {
  const at = probe.value?.updated_at
  if (!at) return ''
  return new Date(at).toLocaleTimeString('zh-CN', { hour12: false })
})

function compact(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (!Number.isFinite(n)) return '0'
  if (Math.abs(n) >= 1e9) return `${(n / 1e9).toFixed(2)}B`
  if (Math.abs(n) >= 1e6) return `${(n / 1e6).toFixed(2)}M`
  if (Math.abs(n) >= 1e4) return `${(n / 1e3).toFixed(1)}K`
  return Math.round(n).toLocaleString('zh-CN')
}

function money(value: number | null | undefined): string {
  return Number(value ?? 0).toFixed(4)
}

function perSec(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (n >= 1024 * 1024) return `${(n / 1024 / 1024).toFixed(2)} MB/s`
  if (n >= 1024) return `${(n / 1024).toFixed(1)} KB/s`
  return `${n.toFixed(0)} B/s`
}

function ms(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (n >= 1000) return `${(n / 1000).toFixed(2)}s`
  return `${Math.round(n)}ms`
}

function duration(value: number | null | undefined): string {
  const n = Number(value ?? 0)
  if (!n) return '-'
  return n >= 1000 ? `${(n / 1000).toFixed(1)}s` : `${n}ms`
}

function hms(value: string): string {
  if (!value) return '-'
  return new Date(value).toLocaleTimeString('zh-CN', { hour12: false })
}

/** 对外模型与上游模型一致时不画箭头，避免「glm-x -> glm-x」。 */
function modelLabel(row: RecentUsageRow): string {
  if (!row.upstream_model || row.upstream_model === row.model) return row.model || '-'
  return `${row.model} → ${row.upstream_model}`
}

function dotClass(m: ModelProbeStatus): string {
  if (!m.probed) return 'bg-gray-300 dark:bg-dark-600'
  return m.healthy ? 'bg-emerald-500' : 'bg-red-500'
}

function statusTextClass(m: ModelProbeStatus): string {
  if (!m.probed) return 'text-gray-400 dark:text-gray-500'
  return m.healthy ? 'text-gray-500 dark:text-gray-400' : 'text-red-600 dark:text-red-400'
}

function statusLabel(m: ModelProbeStatus): string {
  if (!m.probed) return t('admin.dashboard.probe.skipped')
  if (!m.healthy) return t('admin.dashboard.probe.down')
  return m.last_latency_ms ? `${m.last_latency_ms}ms` : t('admin.dashboard.probe.up')
}

function goToUser(userId: number, email: string): void {
  router.push({ name: 'AdminUserUsage', params: { userId: String(userId) }, query: { email } }).catch(() => {
    // 路由不存在时静默：仪表盘不该因为跳转失败弹错。
  })
}

async function loadOverview(): Promise<void> {
  if (paused.value) return
  try {
    const data = await getRealtimeOverview({ window: 300, hours: 24, limit: MAX_ROWS })
    metrics.value = data.metrics
    recentUsage.value = data.recent_usage ?? []
    ranking.value = data.user_ranking ?? null
    updatedAt.value = new Date()
  } catch {
    // 单次失败不弹错：下一次轮询大概率恢复，弹窗只会打扰人。
  }
}

async function loadProbe(): Promise<void> {
  try {
    probe.value = await getModelProbeOverview()
  } catch {
    // 同上：探测状态读不到就保持上一次的值。
  }
}

async function probeNow(): Promise<void> {
  if (probeRunning.value) return
  probeRunning.value = true
  try {
    const res = await runModelProbeNow()
    if (res.overview) probe.value = res.overview
    else await loadProbe()
  } catch {
    // 失败由下一次轮询纠正。
  } finally {
    probeRunning.value = false
  }
}

/** 页面隐藏时停掉轮询：后台标签页不该持续打数据库。 */
function onVisibilityChange(): void {
  if (document.hidden) {
    stopTimers()
  } else {
    void loadOverview()
    void loadProbe()
    startTimers()
  }
}

function startTimers(): void {
  stopTimers()
  overviewTimer = window.setInterval(loadOverview, OVERVIEW_INTERVAL)
  probeTimer = window.setInterval(loadProbe, PROBE_INTERVAL)
}

function stopTimers(): void {
  if (overviewTimer) window.clearInterval(overviewTimer)
  if (probeTimer) window.clearInterval(probeTimer)
  overviewTimer = undefined
  probeTimer = undefined
}

onMounted(() => {
  void loadOverview()
  void loadProbe()
  startTimers()
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onUnmounted(() => {
  stopTimers()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})
</script>

<style scoped>
.rt-row-enter-active,
.rt-row-leave-active {
  transition: opacity 0.25s ease, transform 0.25s ease;
}
.rt-row-enter-from {
  opacity: 0;
  transform: translateY(-4px);
}
.rt-row-leave-to {
  opacity: 0;
}
/* 离场行不占位，否则表格会先空出高度再塌陷，看起来像抖动。 */
.rt-row-leave-active {
  position: absolute;
}
</style>
