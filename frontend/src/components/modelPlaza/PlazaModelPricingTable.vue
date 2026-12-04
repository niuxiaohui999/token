<template>
  <div class="plaza-pricing-table overflow-x-auto" :style="accentStyle">
    <table class="w-full min-w-[640px] table-auto border-collapse text-xs tabular-nums">
      <colgroup>
        <col class="w-[35%]" />
        <col class="w-[22%]" />
        <col class="w-[22%]" />
        <col class="w-[21%]" />
      </colgroup>
      <thead>
        <tr
          class="border-b border-gray-200 text-xs font-semibold uppercase tracking-wider text-gray-500 dark:border-dark-700 dark:text-dark-400"
        >
          <th class="border-r border-gray-100 py-2.5 pl-5 pr-4 text-left align-middle dark:border-dark-700/60">
            {{ t('modelPlaza.table.model') }}
          </th>
          <th class="pz-bg px-3 py-2.5 text-left font-medium">{{ t('modelPlaza.table.input') }}</th>
          <th class="pz-bg px-3 py-2.5 text-left font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="pz-bg px-3 py-2.5 text-left font-medium">{{ t('modelPlaza.table.cache') }}</th>
        </tr>
        <tr>
          <th
            colspan="3"
            class="pz-bg pb-2 text-center text-[11px] font-normal normal-case text-gray-400 dark:text-dark-500"
          >
            {{ t('modelPlaza.table.paidPrice') }}
            <span class="ml-1">{{ t('modelPlaza.table.unitPerMillion') }}</span>
          </th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="{ model: m, period, key } in rows"
          :key="key"
          class="border-b border-gray-100 transition-colors last:border-b-0 hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/50"
        >
          <!-- 模型名 + 非 token 计费模式徽章;分时时段行额外标注时段 -->
          <td class="border-r border-gray-100 py-2.5 pl-5 pr-4 align-middle dark:border-dark-700/60">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
              <!-- 时段徽章紧跟模型名,其余徽章排在后面,空间不足时先换行的是它们 -->
              <span
                v-if="period"
                class="inline-flex items-center whitespace-nowrap rounded-md bg-gray-100 px-1 py-0.5 font-mono text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="timePricingRowHint(m)"
              >
                <span v-if="m.time_pricing?.weekdays_only" class="mr-1 font-sans">{{
                  t('modelPlaza.table.timePricingWeekdays')
                }}</span>
                {{ formatTimeWindow(period) }}
              </span>
              <!-- 平台徽章已移除：真实供货平台不下发（后端统一回填分组平台），广场不暴露供货渠道 -->
              <span
                v-if="billingMode(m) !== BILLING_MODE_TOKEN"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
              >
                {{ billingModeLabel(m) }}
              </span>
              <span
                v-if="m.long_context_basis === 'marginal'"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="t('modelPlaza.table.tierHintMarginal')"
              >
                {{ t('modelPlaza.table.marginalBadge') }}
              </span>
            </div>
          </td>

          <!-- 缺价：判据与计费 fail-closed 同源（pricing_unavailable）。展示「-」而不是探针 0 —— 0.00 会被误读成免费 -->
          <template v-if="m.pricing_unavailable">
            <td colspan="3" class="pz-cell px-3 py-2.5 align-middle">
              <span
                class="inline-flex items-center rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="t('modelPlaza.table.pricingUnavailableHint')"
              >
                {{ t('modelPlaza.table.pricingUnavailable') }}
              </span>
            </td>
          </template>

          <!-- 视频分档:档位是「输出分辨率 × 是否含视频输入」,与 token 数无关且档位行输入输出同价;
               按 token 那样分输入/输出/缓存三列会把同一个数字写三遍,整块合成一列档位表。
               时段行取该时段自己的档位价（period.intervals）。 -->
          <template v-else-if="isVideoTierMode(m)">
            <td colspan="3" class="pz-cell px-3 py-2.5 align-middle">
              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  v-for="(iv, idx) in intervalsFor(m, period)"
                  :key="idx"
                  class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-800 dark:bg-dark-700/60 dark:text-gray-200"
                  :title="t('modelPlaza.table.videoTierHint')"
                >
                  <span class="font-sans text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span>
                  {{ perMillionAmount(iv.input_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                </span>
              </div>
            </td>
          </template>

          <!-- token 计费:输入 / 输出 / 缓存(写/读),有阶梯时每档一行;档位标签只放输入列,其余列按行对齐 -->
          <template v-else-if="billingMode(m) === BILLING_MODE_TOKEN">
            <td class="pz-cell px-3 py-2.5 align-middle font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="intervalsFor(m, period).length">
                <div
                  v-for="(iv, idx) in intervalsFor(m, period)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                >
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500" :title="tierHint(m)">{{ tierLabel(iv) }}</span>
                  {{ perMillionAmount(iv.input_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                </div>
              </template>
              <template v-else>{{ perMillionAmount(inputPriceOf(m, period)) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span></template>
            </td>
            <td class="pz-cell px-3 py-2.5 align-middle font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="intervalsFor(m, period).length">
                <div
                  v-for="(iv, idx) in intervalsFor(m, period)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                  :title="tierHint(m)"
                >
                  {{ perMillionAmount(iv.output_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                </div>
              </template>
              <template v-else>{{ perMillionAmount(outputPriceOf(m, period)) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span></template>
            </td>
            <td class="pz-cell px-3 py-2.5 align-middle">
              <template v-if="hasTierCachePricing(intervalsFor(m, period))">
                <div
                  v-for="(iv, idx) in intervalsFor(m, period)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5 text-gray-800 dark:text-gray-200"
                  :title="tierHint(m)"
                >
                  <template v-if="iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_read_price != null">
                    <span class="font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                    {{ perMillionAmount(iv.cache_write_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                    <template v-if="iv.cache_write_1h_price != null"
                      ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span>{{ perMillionAmount(iv.cache_write_1h_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                      }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                    >
                    <span class="ml-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                    {{ perMillionAmount(iv.cache_read_price) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                  </template>
                  <span v-else class="text-gray-400 dark:text-dark-500">-</span>
                </div>
              </template>
              <div
                v-else-if="hasCachePricing(m, period)"
                class="space-y-0.5 text-xs text-gray-800 dark:text-gray-200"
              >
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWrite') }}</span>
                  {{ perMillionAmount(cacheWritePriceOf(m, period)) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                  }}<template v-if="cacheWrite1hPriceOf(m, period) != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span>{{ perMillionAmount(cacheWrite1hPriceOf(m, period)) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                    }}<span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                  >
                </div>
                <div>
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheRead') }}</span>
                  {{ perMillionAmount(cacheReadPriceOf(m, period)) }}<span class="ml-0.5 font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
                </div>
              </div>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </td>
          </template>

          <!-- 按次 / 按图片计费:实付区整体合并,阶梯芯片或单一按次价 -->
          <template v-else>
            <td colspan="3" class="pz-cell px-3 py-2.5 align-middle">
              <div
                v-if="requestIntervals(m, period).length"
                class="flex flex-wrap items-center gap-1.5"
              >
                <span
                  v-for="(iv, idx) in requestIntervals(m, period)"
                  :key="idx"
                  class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 text-xs text-gray-800 dark:bg-dark-700/60 dark:text-gray-200"
                >
                  <span class="font-sans text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span>
                  {{ perRequestPrice(iv.per_request_price)
                  }}<span class="font-sans text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                </span>
              </div>
              <template v-else-if="requestPriceOf(m, period) != null">
                <span class="font-semibold text-gray-900 dark:text-gray-50">
                  {{ perRequestPrice(requestPriceOf(m, period)) }}
                </span>
                <span class="ml-1 text-xs text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
              </template>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </td>
          </template>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatScaled } from '@/utils/pricing'
import { platformAccentColor } from '@/utils/platformColors'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_IMAGE,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaPricingInterval, PlazaTimePricingPeriod } from '@/api/modelPlaza'
import {
  displayVideoTierLabel,
  isVideoTierLabel,
  sortTiersForDisplay
} from '@/components/admin/channel/videoTierLabel'

const props = defineProps<{
  models: PlazaModel[]
  /** 分组平台;实付分区底色随平台着色,未知平台回退品牌青。 */
  platform?: string
}>()

const { t } = useI18n()

/** 实付分区只从平台拿一个主色,浅底/标题/下划线全部由 scoped CSS 用 color-mix 派生。 */
const accentStyle = computed(() => ({ '--plaza-accent': platformAccentColor(props.platform ?? '') }))

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的实付按张/按次价与 token 量纲不同,混排无意义;
 * 2. 组内按实付输出价从高到低,无价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    const pa = a.pricing?.output_price ?? null
    const pb = b.pricing?.output_price ?? null
    if (pa != null && pb != null && pa !== pb) return pb - pa
    if (pa != null && pb == null) return -1
    if (pa == null && pb != null) return 1
    return b.name.localeCompare(a.name)
  })
})

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}

/**
 * 视频档位价（后端标记 video_tier_pricing）：档位标签是「输出分辨率 × 是否含视频输入」，
 * 与 token 数无关，且档位行的输入价与输出价同值 —— 三列渲染只会把同一个数字写三遍。
 * 无档位时不进这个形态（回落 token 形态，行为与历史一致）。
 */
function isVideoTierMode(m: PlazaModel): boolean {
  return m.video_tier_pricing === true && (m.pricing?.intervals?.length ?? 0) > 0
}

function billingModeLabel(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perImage')
    : t('modelPlaza.table.perRequest')
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2

/** 表格行:每个模型一行标准价;配置了分时计费的模型再按时段各加一行。 */
interface PlazaRow {
  model: PlazaModel
  period: PlazaTimePricingPeriod | null
  key: string
}

const rows = computed<PlazaRow[]>(() =>
  sortedModels.value.flatMap((m) => {
    const base: PlazaRow = { model: m, period: null, key: `${m.platform}:${m.name}` }
    const periodRows = timePeriods(m).map<PlazaRow>((p, idx) => ({
      model: m,
      period: p,
      key: `${m.platform}:${m.name}:${idx}`
    }))
    return [base, ...periodRows]
  })
)

/**
 * 单价均为后端折算后的最终实付价，这里只做单位换算（不乘任何倍率）。
 * 时段行取该时段自己的价：后端已把时段倍率折算进去，逐项下发。
 */
function perMillionAmount(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, PER_MILLION, MIN_DECIMALS)
}

/** 单位后缀独立渲染，字体与档位标签一致（2026-09-15 用户口径）。 */
const unitPerMillion = computed(() => t('modelPlaza.table.unitPerMillion'))

function inputPriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? (period.input_price ?? null) : (m.pricing?.input_price ?? null)
}
function outputPriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? (period.output_price ?? null) : (m.pricing?.output_price ?? null)
}
function cacheWritePriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? (period.cache_write_price ?? null) : (m.pricing?.cache_write_price ?? null)
}
function cacheWrite1hPriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? null : (m.pricing?.cache_write_1h_price ?? null)
}
function cacheReadPriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? (period.cache_read_price ?? null) : (m.pricing?.cache_read_price ?? null)
}
function requestPriceOf(m: PlazaModel, period: PlazaTimePricingPeriod | null): number | null {
  return period ? (period.per_request_price ?? null) : (m.pricing?.per_request_price ?? null)
}

/** 按次 / 按图片单价(不换算 1M)。 */
function perRequestPrice(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, 1, MIN_DECIMALS)
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,按次 → “/ 次”。 */
function perUnitSuffix(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perUnitImage')
    : t('modelPlaza.table.perUnitRequest')
}

function hasCachePricing(m: PlazaModel, period: PlazaTimePricingPeriod | null): boolean {
  return (
    cacheWritePriceOf(m, period) != null ||
    cacheWrite1hPriceOf(m, period) != null ||
    cacheReadPriceOf(m, period) != null
  )
}

/** 分时时段(后端只给出倍率 ≠ 1 的时段,已升序)。 */
function timePeriods(m: PlazaModel): PlazaTimePricingPeriod[] {
  return m.time_pricing?.periods ?? []
}

/**
 * 时段行 tooltip:仅工作日生效的配置换用带周末回落说明的文案。
 * 峰值窗口与倍率已不对外披露（价格里已含），故不再追加高峰说明。
 */
function timePricingRowHint(m: PlazaModel): string {
  const key = m.time_pricing?.weekdays_only
    ? 'modelPlaza.table.timePricingRowHintWeekdays'
    : 'modelPlaza.table.timePricingRowHint'
  return t(key, { timezone: m.time_pricing?.timezone })
}

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}

/**
 * 该行的档位定价：时段行取该时段的档位价（后端逐档折算后下发），标准行取模型档位。
 * 时段行缺档位时不回落标准档位——那会把标准价冒充成时段价。
 * 展示排序：视频档整体排后、组内按分辨率序，不与普通档穿插。
 */
function intervalsFor(m: PlazaModel, period: PlazaTimePricingPeriod | null): PlazaPricingInterval[] {
  if (period) return sortTiersForDisplay(period.intervals ?? [])
  return sortTiersForDisplay(m.pricing?.intervals ?? [])
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取两行。 */
function hasTierCachePricing(intervals: PlazaPricingInterval[]): boolean {
  return intervals.some(
    (iv) =>
      iv.cache_write_price != null ||
      iv.cache_write_1h_price != null ||
      iv.cache_read_price != null
  )
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}

/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel, period: PlazaTimePricingPeriod | null): PlazaPricingInterval[] {
  return intervalsFor(m, period).filter((iv) => iv.per_request_price != null)
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: PlazaPricingInterval): string {
  if (iv.tier_label && isVideoTierLabel(iv.tier_label)) {
    return displayVideoTierLabel(iv.tier_label)
  }
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}
</script>

<style scoped>
/* 实付分区配色统一从 --plaza-accent(平台主色)派生,新增平台无需扩展样式 */
.plaza-pricing-table {
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 7%, transparent);
}

.dark .plaza-pricing-table {
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 6%, transparent);
}

.pz-bg,
.pz-cell {
  background-color: var(--pz-bg);
}

.pz-cell {
  transition: background-color 150ms cubic-bezier(0.4, 0, 0.2, 1);
}

tbody tr:hover .pz-cell {
  background-color: color-mix(in srgb, var(--plaza-accent) 13%, transparent);
}
</style>
