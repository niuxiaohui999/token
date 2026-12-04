<template>
  <!-- newapi 风格模型卡片:顶部平台色条 + 平台 logo 头像 + 价格统计块 -->
  <!-- 只展示最终实付价:倍率与官方参考价均由服务端折算/收敛,界面不再出现 -->
  <div
    ref="cardRef"
    class="group/card relative flex flex-col overflow-visible rounded-2xl border border-gray-200 bg-white shadow-card transition duration-150 dark:border-dark-700 dark:bg-dark-800/60"
    :class="[cardStateClass, { 'z-50': hovered && overflowing }]"
    :style="accentStyle"
    @mouseenter="onEnter"
    @mouseleave="onLeave"
  >
    <!-- 顶部平台色条(newapi 卡片签名元素) -->
    <span class="absolute inset-x-0 top-0 h-[3px] rounded-t-2xl" :class="accentBarClass" aria-hidden="true"></span>

    <!-- 维护中角标:上游停止调度(账号暂停/限流/过载/临时停调度)时,模型保留在广场
         但整卡灰化,右上角标「维护中」。与免费/折扣贴纸同位置,优先级最高 ——
         维护中的模型不该再挂红色营销贴纸。中文贴纸形态,不走 i18n(同免费角标口径)。 -->
    <span
      v-if="isMaintenance"
      data-testid="plaza-maintenance-badge"
      class="pointer-events-none absolute -right-1.5 -top-1.5 z-10 inline-flex rotate-3 items-center whitespace-nowrap rounded-md border border-gray-400 bg-gray-500 px-2 py-1 text-[12px] font-bold italic text-white shadow-md"
    >
      维护中
    </span>

    <!-- 免费角标:右上角红底白字贴纸,与折扣贴纸同位置同角度、更醒目。
         判据见 isFree:后端明确下发了定价但所有计费字段都是 0(如自建上游未配价),
         此时实际不扣费,直接写「免费!」比让用户自己看 0.00 单价更清楚。
         优先级高于折扣贴纸——免费模型不该再挂「官方价几折」。 -->
    <span
      v-else-if="isFree"
      data-testid="plaza-free-badge"
      class="pointer-events-none absolute -right-1.5 -top-1.5 z-10 inline-flex rotate-3 items-baseline whitespace-nowrap rounded-md border border-red-500 bg-red-600 px-2 py-1 font-bold italic text-white shadow-md shadow-red-600/35"
    >
      <span class="text-[13px] leading-none">免费</span><span class="text-[15px] font-black leading-none">！</span>
    </span>

    <!-- 折扣角标:右上角白底红字斜体贴纸,数字放大加粗突出(A3)。
         数字来自后端下发的 model.discount（= 该模型的销售倍率 × 10 折）,
         未配销售倍率或倍率 ≥1(加价)时后端不下发,角标整体不渲染 —— 不再硬编码。
         文案保持 A3 定稿的中文贴纸形态,不走 i18n。 -->
    <span
      v-else-if="discountLabel"
      data-testid="plaza-discount-badge"
      class="pointer-events-none absolute -right-1.5 -top-1.5 z-10 inline-flex rotate-3 items-baseline gap-px whitespace-nowrap rounded-md border border-red-200 bg-white px-2 py-1 font-bold italic text-red-600 shadow-md shadow-red-500/25 dark:border-red-900 dark:bg-dark-800 dark:text-red-400"
    >
      <span class="text-[11px] leading-none">官方价</span><span class="text-[17px] font-black leading-none tracking-tight">{{ discountLabel }}</span><span class="text-[11px] leading-none">折！</span>
    </span>

    <!-- 头部:厂商彩色 logo + 模型名 -->
    <div class="flex items-center gap-2.5 px-3 pt-3 pb-0">
      <span
        class="plaza-avatar inline-flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-white ring-1 ring-gray-100 dark:ring-dark-700"
        :title="vendorTitle"
      >
        <img
          v-if="vendorLogo"
          :src="vendorLogo"
          :alt="vendorTitle"
          class="h-full w-full object-contain"
          :class="vendorLogoPad"
        />
        <span v-else class="text-xs font-bold" :style="{ color: vendorColor }">API</span>
      </span>
      <span
        class="min-w-0 flex-1 break-all text-base font-bold leading-tight text-gray-900 dark:text-white"
        :title="model.name"
        >{{ model.name }}</span
      >
    </div>

    <!-- 内容区:固定基准高度(deepseek-v4.1-flash 为基准),超出裁剪;hover 时浮层展开 -->
    <div ref="bodyRef" class="relative mt-1.5 overflow-hidden" :class="bodyClipClass">
      <!-- 徽章:平台 / 计费模式 / 阶梯口径 / 分时时段 -->
      <div v-if="badges.length" class="flex flex-wrap gap-1 px-3 pt-1">
        <span
          v-for="b in badges"
          :key="b.key"
          :class="[
            'inline-flex items-center whitespace-nowrap rounded-md px-1.5 py-0.5 text-[10px] font-medium',
            b.cls
          ]"
          :title="b.title"
          >{{ b.text }}</span
        >
      </div>

      <!-- 实付价格 -->
      <div class="mt-1.5 px-3">
      <!-- 视频分档（token 口径）：档位是「输出分辨率 × 是否含视频输入」，与 token 数无关，
           且档位行输入与输出同价——按 token 那样分两列渲染只会把同一个数字写两遍，故收成单列。 -->
      <template v-if="isVideoTierMode">
        <p
          class="text-[10px] font-medium uppercase tracking-wide text-gray-400 dark:text-dark-500"
          :title="t('modelPlaza.table.videoTierHint')"
        >
          {{ t('modelPlaza.table.videoTier') }}
        </p>
        <!-- 档位价做成 mini 表格行:细边框分隔,左档位右单价,一眼对齐 -->
        <div
          class="mt-1.5 overflow-hidden rounded-lg border border-gray-100 dark:border-dark-700/60"
        >
          <div
            v-for="(iv, idx) in tokenTiers"
            :key="idx"
            class="flex items-center justify-between gap-3 whitespace-nowrap bg-gray-50/80 px-2.5 py-1.5 dark:bg-dark-900/50"
            :class="idx > 0 ? 'border-t border-gray-100 dark:border-dark-700/60' : ''"
          >
            <span
              class="font-sans text-xs text-gray-500 dark:text-dark-400"
              :title="t('modelPlaza.table.videoTierHint')"
              >{{ tierLabel(iv) }}</span
            >
            <span class="text-sm text-gray-900 dark:text-gray-50">{{
              perMillionAmount(iv.input_price)
            }}<span class="ml-0.5 text-xs text-gray-500 dark:text-dark-400">{{ unitPerMillion }}</span></span>
          </div>
        </div>
        <!-- 分时时段：档位价与 token 数正交，兜底平价乘时段倍率不是任何一档的真价，
             故逐档取后端下发的「该时段档位价」渲染，不用平价硬算。 -->
        <div v-if="videoTimePeriods.length" class="mt-1.5 space-y-1.5">
          <div
            v-for="(p, idx) in videoTimePeriods"
            :key="idx"
            class="overflow-hidden rounded-lg border border-gray-100 dark:border-dark-700/60"
            :title="timePeriodHint(model)"
          >
            <p class="bg-gray-50/80 px-2.5 py-1 font-mono text-[11px] text-primary-600 dark:bg-dark-900/50 dark:text-primary-400">
              {{ p.window }}
            </p>
            <div class="flex flex-wrap items-center gap-x-3 gap-y-0.5 px-2.5 py-1">
              <span v-for="tier in p.tiers" :key="tier.label" class="whitespace-nowrap text-xs font-normal text-gray-900 dark:text-gray-50">
                <span class="mr-1 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tier.label }}</span>{{ tier.price }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
              </span>
            </div>
          </div>
        </div>
      </template>

      <!-- token 计费:输入 / 输出 / 缓存命中三块一行（无缓存价时两块）,空闲价第二行 -->
      <template v-else-if="isTokenMode">
        <div class="grid gap-2" :class="cacheLines.length ? 'grid-cols-3' : 'grid-cols-2'">
          <div class="min-w-0 rounded-lg bg-gray-50/90 px-2.5 py-2 dark:bg-dark-900/50">
            <p class="text-[10px] font-medium uppercase tracking-wide text-gray-400 dark:text-dark-500">
              {{ t('modelPlaza.table.input') }}
            </p>
            <div class="mt-0.5 text-sm font-normal text-gray-900 dark:text-gray-50">
              <div v-for="(iv, idx) in tokenTiers" :key="'in' + idx" class="leading-5" :title="tierTitle">
                <span v-if="tokenTiers.length" class="mr-1 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span
                >{{ perMillionAmount(iv.input_price) }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
              </div>
              <span v-if="!tokenTiers.length">{{ perMillionAmount(model.pricing?.input_price) }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span></span>
            </div>
          </div>
          <div class="min-w-0 rounded-lg bg-gray-50/90 px-2.5 py-2 dark:bg-dark-900/50">
            <p class="text-[10px] font-medium uppercase tracking-wide text-gray-400 dark:text-dark-500">
              {{ t('modelPlaza.table.output') }}
            </p>
            <div class="mt-0.5 text-sm font-normal text-gray-900 dark:text-gray-50">
              <div v-for="(iv, idx) in tokenTiers" :key="'out' + idx" class="leading-5" :title="tierTitle">
                {{ perMillionAmount(iv.output_price) }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
              </div>
              <span v-if="!tokenTiers.length">{{ perMillionAmount(model.pricing?.output_price) }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span></span>
            </div>
          </div>
          <!-- 缓存命中价(有才展示)：与输入/输出同块排一行；只展示命中价，缓存写入不再展示 -->
          <div v-if="cacheLines.length" class="min-w-0 rounded-lg bg-gray-50/90 px-2.5 py-2 dark:bg-dark-900/50">
            <p class="text-[10px] font-medium uppercase tracking-wide text-gray-400 dark:text-dark-500">
              {{ t('modelPlaza.table.cacheHit') }}
            </p>
            <div class="mt-0.5 text-sm font-normal text-gray-900 dark:text-gray-50">
              <div v-for="(line, idx) in cacheLines" :key="idx" class="leading-5">
                <span
                  v-if="line.tier"
                  class="mr-1 text-[10px] font-normal text-gray-400 dark:text-dark-500"
                  >{{ line.tier }}</span
                >{{ line.value }}<span class="ml-0.5 text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ unitPerMillion }}</span>
              </div>
            </div>
          </div>
        </div>
        <!-- 空闲时段价：第二行，绿色（与实收口径同色系） -->
        <div v-if="timePeriodLines.length" class="mt-1.5 space-y-0.5">
          <div
            v-for="(line, idx) in timePeriodLines"
            :key="idx"
            class="whitespace-nowrap text-[11px] font-normal text-green-600 dark:text-green-400"
            :title="line.title"
          >
            <span class="font-normal">{{ line.window }}</span>
            <span v-for="(e, ei) in line.entries" :key="ei" class="mr-2">
              <span class="font-normal">{{ e.label }}</span> {{ e.amount }}<span class="text-[10px] font-normal">{{ unitPerMillion }}</span>
            </span>
          </div>
        </div>
      </template>

      <!-- 按次 / 按图片计费:单一大字价 -->
      <div v-else class="rounded-lg border border-gray-100 px-2.5 py-2 dark:border-dark-700/60 dark:bg-dark-900/50">
        <div class="text-lg font-normal text-gray-900 dark:text-gray-50">
          <span
            v-for="(iv, idx) in requestTiers"
            :key="idx"
            class="mr-2 inline-flex items-baseline gap-1"
            :title="tierTitle"
          >
            <span class="text-[10px] font-normal text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span
            >{{ perRequestPrice(iv.per_request_price) }}
          </span>
          <template v-if="!requestTiers.length">
            {{ perRequestPrice(model.pricing?.per_request_price) }}
          </template>
          <span class="ml-0.5 text-xs font-normal text-gray-400 dark:text-dark-500">{{ perUnitSuffix }}</span>
        </div>
      </div>
      </div>

      <!-- 折叠指示:内容超出基准高度时显示向下箭头 -->
      <div
        v-if="overflowing && !hovered"
        class="pointer-events-none absolute inset-x-0 bottom-0 flex h-6 items-end justify-center bg-gradient-to-t from-white to-transparent pb-0.5 dark:from-dark-800"
      >
        <svg class="h-3.5 w-3.5 text-gray-400 dark:text-dark-400" viewBox="0 0 20 20" fill="currentColor">
          <path fill-rule="evenodd" d="M5.23 7.21a.75.75 0 011.06.02L10 11.06l3.71-3.83a.75.75 0 111.08 1.04l-4.25 4.39a.75.75 0 01-1.08 0L5.21 8.27a.75.75 0 01.02-1.06z" clip-rule="evenodd" />
        </svg>
      </div>
    </div>

    <!-- hover 展开浮层:绝对定位覆盖页面,不拉伸卡片;底部空间不足时向上整体弹出(含头部) -->
    <div
      v-if="overflowing && hovered"
      :class="popoverClass"
    >
      <!-- 向上弹时浮层是「完整卡片」:头部(logo+名字)在浮层内顶部 -->
      <div v-if="popUp" class="flex items-center gap-2.5 px-3 pt-3 pb-1">
        <span
          class="inline-flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-white ring-1 ring-gray-100 dark:ring-dark-700"
        >
          <img v-if="vendorLogo" :src="vendorLogo" :alt="vendorTitle" class="h-full w-full object-contain" :class="vendorLogoPad" />
          <span v-else class="text-xs font-bold" :style="{ color: vendorColor }">API</span>
        </span>
        <span class="min-w-0 flex-1 break-all text-base font-bold leading-tight text-gray-900 dark:text-white">{{ model.name }}</span>
      </div>
      <div class="max-h-[320px] min-h-[112px] overflow-y-auto px-3 pt-2">
        <!-- 徽章 -->
        <div v-if="badges.length" class="mb-1.5 flex flex-wrap gap-1">
          <span
            v-for="b in badges"
            :key="'ov-' + b.key"
            :class="['inline-flex items-center whitespace-nowrap rounded-md px-1.5 py-0.5 text-[10px] font-medium', b.cls]"
            >{{ b.text }}</span
          >
        </div>
        <!-- 完整价格明细 -->
        <div class="space-y-1.5">
          <template v-if="isVideoTierMode">
            <div v-for="(iv, idx) in tokenTiers" :key="'ovt' + idx" class="flex items-center justify-between text-xs">
              <span class="text-gray-500 dark:text-dark-400">{{ tierLabel(iv) }}</span>
              <span class="text-gray-900 dark:text-gray-50">{{ perMillionAmount(iv.input_price) }}<span class="ml-0.5 text-[10px] text-gray-400">{{ unitPerMillion }}</span></span>
            </div>
          </template>
          <template v-else-if="isTokenMode">
            <div v-for="(iv, idx) in tokenTiers" :key="'ovi' + idx" class="grid grid-cols-3 gap-2 text-xs">
              <span class="text-gray-400">{{ tierLabel(iv) || '—' }}</span>
              <span class="text-gray-900 dark:text-gray-50">入 {{ perMillionAmount(iv.input_price) }}</span>
              <span class="text-gray-900 dark:text-gray-50">出 {{ perMillionAmount(iv.output_price) }}</span>
            </div>
            <div v-for="(line, idx) in cacheLines" :key="'ovc' + idx" class="flex justify-between text-xs">
              <span class="text-gray-400">缓存 {{ line.tier }}</span>
              <span class="text-gray-900 dark:text-gray-50">{{ line.value }}<span class="ml-0.5 text-[10px] text-gray-400">{{ unitPerMillion }}</span></span>
            </div>
          </template>
          <template v-else>
            <div v-for="(iv, idx) in requestTiers" :key="'ovr' + idx" class="flex justify-between text-xs">
              <span class="text-gray-400">{{ tierLabel(iv) }}</span>
              <span class="text-gray-900 dark:text-gray-50">{{ perRequestPrice(iv.per_request_price) }}{{ perUnitSuffix }}</span>
            </div>
          </template>
          <!-- 分时时段 -->
          <div v-for="(line, idx) in timePeriodLines" :key="'ovp' + idx" class="text-[11px] text-green-600 dark:text-green-400">
            <span class="text-gray-400 dark:text-dark-500">{{ line.window }}</span>
            <span v-for="(e, ei) in line.entries" :key="ei" class="ml-2">{{ e.label }} {{ e.amount }}</span>
          </div>
        </div>
      </div>
    </div>

    <div class="mt-auto pt-3"></div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, onUpdated, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatScaled } from '@/utils/pricing'
import {
  platformAccentColor,
  platformAccentBarClass,
} from '@/utils/platformColors'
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
  model: PlazaModel
  /** 所属分组平台;卡片圆点/平台徽章着色。 */
  platform?: string
}>()

const { t } = useI18n()

const PER_MILLION = 1_000_000
const MIN_DECIMALS = 2

const model = computed(() => props.model)

/**
 * 免费模型判定：后端明确下发了定价条目、且所有计费字段都是 0（当前 qwen 自建上游
 * 未配价，单价下发 0，计费也是 0）。
 *
 * 三种情况严格区分，不能混：
 *  - pricing_unavailable：条目没命中/一个价都没配，计费侧 fail-closed 直接拒单，
 *    展示层渲染「-」。这是「暂无定价」，写成免费会误导用户。
 *  - 全部字段为 null：后端没下发价，同上，不算免费。
 *  - 至少一个字段是明确的 0 且其余全为 0/null：确实不扣费 → 免费。
 */
const isFree = computed(() => {
  const p = model.value.pricing
  if (!p || model.value.pricing_unavailable) return false
  const tiered = (p.intervals ?? []).flatMap((iv) => [
    iv.input_price,
    iv.output_price,
    iv.cache_write_price,
    iv.cache_write_1h_price,
    iv.cache_read_price,
    iv.per_request_price,
  ])
  // 分时价也参与判定：基础价 0 但某时段有价，就不是免费。
  const timePrices = (model.value.time_pricing?.periods ?? []).flatMap((tp) => [
    tp.input_price,
    tp.output_price,
    tp.cache_write_price,
    tp.cache_read_price,
    tp.per_request_price,
    ...(tp.intervals ?? []).flatMap((iv) => [
      iv.input_price,
      iv.output_price,
      iv.cache_write_price,
      iv.cache_write_1h_price,
      iv.cache_read_price,
      iv.per_request_price,
    ]),
  ])
  const all: (number | null | undefined)[] = [
    p.input_price,
    p.output_price,
    p.cache_write_price,
    p.cache_write_1h_price,
    p.cache_read_price,
    p.image_input_price,
    p.image_output_price,
    p.per_request_price,
    ...tiered,
    ...timePrices,
  ]
  if (!all.some((v) => v === 0)) return false
  return all.every((v) => v === null || v === undefined || v === 0)
})

/**
 * 折扣角标数字（折）：取后端按模型销售倍率折算好的 model.discount。
 * 未下发（未配销售倍率 / 倍率 ≥1 属加价而非折扣）时返回空串，角标不渲染。
 * 去掉多余小数位：0.7×10 的浮点尾巴会印成 7.000000000000001。
 */
const discountLabel = computed(() => {
  const value = model.value.discount
  if (value === undefined || value === null || !(value > 0)) return ''
  return String(Math.round(value * 100) / 100)
})

/** 维护中:后端标记该模型当前无上游可调度(仅由暂停调度的账号映射)。
 *  整卡灰化去 hover,右上角「维护中」角标;恢复调度后标记消失、卡片复原。 */
const isMaintenance = computed(() => model.value.maintenance === true)

/** 卡片状态类(字面量,供 Tailwind JIT 扫描):
 *  维护中 → 灰度 + 降透明,去掉 hover 抬升(退场但不消失);正常 → 原 hover 交互。 */
const cardStateClass = computed(() =>
  isMaintenance.value
    ? 'opacity-70 grayscale'
    : 'hover:-translate-y-0.5 hover:border-gray-300 hover:shadow-lg dark:hover:border-dark-600 dark:hover:bg-dark-800/80'
)

// ---- 卡片高度折叠（以 deepseek-v4.1-flash 完全显示为基准）----
/** 内容区基准高度(px)：deepseek-v4.1-flash（单档 token 价 + 1 行分时 + 徽章）完全显示所需高度。超出则折叠。 */
const BODY_BASELINE_PX = 112
const bodyRef = ref<HTMLElement | null>(null)
const overflowing = ref(false)
const hovered = ref(false)

function measureOverflow() {
  const el = bodyRef.value
  if (!el) return
  // scrollHeight 返回完整内容高度（不受固定高度裁剪影响）
  overflowing.value = el.scrollHeight > BODY_BASELINE_PX + 2
}
onMounted(() => nextTick(measureOverflow))
onUpdated(() => nextTick(measureOverflow))

/** 浮层方向：默认向下；卡片靠近视口底部（下方空间不足）时向上弹，避免被页面底裁掉。 */
const cardRef = ref<HTMLElement | null>(null)
const popUp = ref(false)
function onEnter() {
  hovered.value = true
  const el = cardRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  const spaceBelow = window.innerHeight - rect.bottom
  popUp.value = spaceBelow < 260
}
function onLeave() {
  hovered.value = false
}

/** 浮层定位类（字面量，供 Tailwind JIT 扫描）。
 *  向下=贴头部下方只展内容；向上=锚定卡片底部整体向上生长(含头部),盖住折叠态整张卡片。 */
const popoverClass = computed(() =>
  popUp.value
    ? 'absolute inset-x-0 bottom-0 z-50 rounded-2xl border border-gray-200 bg-white pb-3 shadow-xl dark:border-dark-600 dark:bg-dark-800'
    : 'absolute inset-x-0 top-[52px] z-50 rounded-b-2xl border border-t-0 border-gray-200 bg-white pb-3 shadow-xl dark:border-dark-600 dark:bg-dark-800'
)

/** 内容区固定基准高度，超出裁剪；未超出的内容顶部对齐、底部留白，保证卡片等高。
 *  注意：类名必须是字面量（Tailwind JIT 扫源码生成），不能用模板字符串拼接。 */
const bodyClipClass = computed(() => 'h-[112px]')

const accent = computed(() => platformAccentColor(props.platform ?? ''))
const accentStyle = computed(() => ({ '--plaza-accent': accent.value }))
const accentBarClass = computed(() => platformAccentBarClass(props.platform ?? ''))

/** 厂商品牌色（彩色图标用）。 */
const vendorColor = computed(() => {
  const colors: Record<string, string> = {
    deepseek: '#4D6BFE',
    zhipu: '#3859FF',
    bytedance: '#325AB4',
    moonshot: '#1ED7A0',
    baidu: '#2932E1',
    alibaba: '#FF6A00',
  }
  return colors[model.value.vendor ?? ''] ?? '#6B7280'
})
const vendorTitle = computed(() => {
  const names: Record<string, string> = {
    deepseek: 'DeepSeek',
    zhipu: '智谱 GLM',
    bytedance: '字节跳动',
    moonshot: '月之暗面',
    baidu: '百度',
    alibaba: '阿里',
  }
  return names[model.value.vendor ?? ''] ?? 'API'
})

/** 厂商官方 logo 资源路径（public/ 下，构建进 dist；位图/矢量皆可）。无对应资源返回空串走兜底。 */
const vendorLogo = computed(() => {
  const logos: Record<string, string> = {
    deepseek: '/deepseek-logo.png',
    zhipu: '/zhipu-logo.png',
    // Kimi（月之暗面）官方黑底 K+蓝点圆角方块；kimi-* 模型由后端 ModelVendor 归为 moonshot
    moonshot: '/moonshot-logo.png',
    // 字节跳动官方「四条竖线」蓝绿四色矢量（保留 24×24 原始画布的内边距，与另两家观感一致）
    bytedance: '/bytedance-logo.svg',
    // 阿里（通义千问）：后端 ModelVendor 把 qwen* 归一为 alibaba，
    // 这里的 alibaba 前缀当前只会命中 Qwen 系列，故用 Qwen 官方站图标而非阿里集团标。
    alibaba: '/qwen-logo.png',
  }
  return logos[model.value.vendor ?? ''] ?? ''
})

/**
 * Qwen 官方站图标是把图形画满整个画布（无内边距），而 deepseek/zhipu/moonshot 等
 * 官方图标自带约 15% 留白。直接铺满会让 Qwen 的图形在 32px 头像里明显大于别家，
 * 故只对 alibaba 补 3px 内边距，让各家图形视觉尺寸一致。
 */
const vendorLogoPad = computed(() => (model.value.vendor === 'alibaba' ? 'p-[3px]' : ''))

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}
const isTokenMode = computed(() => billingMode(model.value) === BILLING_MODE_TOKEN)

/** 单价均为后端折算后的最终实付价,这里只做单位换算,不再乘任何倍率。
 *  金额与单位拆开：单位以「档位标签同款字体」的独立节点渲染（2026-09-15 用户口径）。 */
function perMillionAmount(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, PER_MILLION, MIN_DECIMALS)
}

const unitPerMillion = computed(() => t('modelPlaza.table.unitPerMillion'))

/** 按次/按图片单价(不换算 1M)。 */
function perRequestPrice(value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value, 1, MIN_DECIMALS)
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,按次 → “/ 次”。 */
const perUnitSuffix = computed(() =>
  billingMode(model.value) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perUnitImage')
    : t('modelPlaza.table.perUnitRequest')
)

// ---- 徽章 ----
const badges = computed(() => {
  const m = model.value
  const list: { key: string; text: string; cls: string; title?: string }[] = []
  // 平台徽章已移除：模型的真实供货平台不再下发（后端统一回填分组平台），
  // 广场对客不暴露供货渠道。
  if (billingMode(m) !== BILLING_MODE_TOKEN) {
    list.push({
      key: 'mode',
      text:
        billingMode(m) === BILLING_MODE_IMAGE
          ? t('modelPlaza.table.perImage')
          : t('modelPlaza.table.perRequest'),
      cls: 'bg-gray-100 text-gray-500 dark:bg-dark-700/70 dark:text-dark-300'
    })
  }
  if (m.long_context_basis === 'marginal') {
    list.push({
      key: 'marginal',
      text: t('modelPlaza.table.marginalBadge'),
      cls: 'bg-gray-100 text-gray-500 dark:bg-dark-700/70 dark:text-dark-300',
      title: t('modelPlaza.table.tierHintMarginal')
    })
  }
  // 分时时段徽章已移除（2026-09-16 用户口径）：时段信息由空闲价行自身展示，徽章冗余。
  return list
})

// ---- 阶梯 ----
/** token 模式的阶梯定价(内联进输入/输出/缓存)。展示排序：视频档整体排后、
 * 组内按分辨率序（详见 sortTiersForDisplay），不与普通档穿插。 */
const tokenTiers = computed<PlazaPricingInterval[]>(() =>
  sortTiersForDisplay(model.value.pricing?.intervals ?? [])
)

/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
const requestTiers = computed<PlazaPricingInterval[]>(() =>
  (model.value.pricing?.intervals ?? []).filter((iv) => iv.per_request_price != null)
)

/**
 * 视频档位价（后端标记 video_tier_pricing）：档位是「输出分辨率 × 是否含视频输入」，
 * 与 token 数无关、输入与输出同价，故按单列「档位 → 单价」渲染。
 * 无档位时不进这个形态（回落 token 形态，行为与历史一致）。
 */
const isVideoTierMode = computed(
  () => model.value.video_tier_pricing === true && tokenTiers.value.length > 0
)

/** 档位标签:优先后端 tier_label,否则 ≤上限 / >下限;视频档转「480p+input video」展示形态。 */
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

const tierTitle = computed(() =>
  model.value.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
)

// ---- 缓存命中价 ----
// 卡片只展示「缓存命中」（缓存读取）单价，缓存写入不再展示；仅展示层收敛，
// 计费仍按 cache_write_price / cache_read_price 各自字段取值。
const cacheLines = computed(() => {
  const m = model.value
  const tierRows = tokenTiers.value.filter((iv) => iv.cache_read_price != null)
  if (tierRows.length) {
    return tierRows.map((iv) => ({
      tier: tierLabel(iv),
      value: perMillionAmount(iv.cache_read_price)
    }))
  }
  const flat = perMillionAmount(m.pricing?.cache_read_price)
  return flat === '-' ? [] : [{ tier: '', value: flat }]
})

// ---- 分时时段价行 ----
function timePeriodHint(m: PlazaModel): string {
  const key = m.time_pricing?.weekdays_only
    ? 'modelPlaza.table.timePricingRowHintWeekdays'
    : 'modelPlaza.table.timePricingRowHint'
  return t(key, { timezone: m.time_pricing?.timezone })
}

/** token 形态:直接取后端折算好的「该时段输入/输出单价」。 */
const timePeriodLines = computed(() =>
  isTokenMode.value
    ? (model.value.time_pricing?.periods ?? []).map((p) => ({
        window: formatTimeWindow(p),
        entries: [
          { label: t('modelPlaza.table.input'), amount: perMillionAmount(p.input_price) },
          { label: t('modelPlaza.table.output'), amount: perMillionAmount(p.output_price) },
        ],
        title: timePeriodHint(model.value)
      }))
    : []
)

/**
 * 视频档位形态：档位价与 token 数正交，兜底平价 × 时段倍率不是任何一档的真实价，
 * 故逐档渲染后端下发的「该时段档位价」（period.intervals）。
 */
const videoTimePeriods = computed(() =>
  isVideoTierMode.value
    ? (model.value.time_pricing?.periods ?? []).map((p) => ({
        window: formatTimeWindow(p),
        tiers: (p.intervals ?? []).map((iv) => ({
          label: tierLabel(iv),
          price: perMillionAmount(iv.input_price)
        }))
      }))
    : []
)

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}
</script>

<style scoped>
/* 头像配色统一从 --plaza-accent(平台主色)经 color-mix 派生,
   与 PlazaFilterBar 的 chip 同一套路,新增平台零样式成本。 */
.plaza-avatar {
  background-color: color-mix(in srgb, var(--plaza-accent) 12%, transparent);
  color: color-mix(in srgb, var(--plaza-accent) 80%, black);
}

.dark .plaza-avatar {
  background-color: color-mix(in srgb, var(--plaza-accent) 16%, transparent);
  color: color-mix(in srgb, var(--plaza-accent) 75%, white);
}
</style>
