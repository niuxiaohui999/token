<template>
  <div class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-800">
    <!-- Collapsed summary header (clickable) -->
    <div
      class="flex cursor-pointer select-none items-center gap-2"
      @click="collapsed = !collapsed"
    >
      <Icon
        :name="collapsed ? 'chevronRight' : 'chevronDown'"
        size="sm"
        :stroke-width="2"
        class="flex-shrink-0 text-gray-400 transition-transform duration-200"
      />

      <!-- Summary: model tags + billing badge -->
      <div v-if="collapsed" class="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
        <!-- Compact model tags (show first 3) -->
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-1">
          <span
            v-for="(m, i) in entry.models.slice(0, 3)"
            :key="i"
            class="inline-flex shrink-0 rounded px-1.5 py-0.5 text-xs"
            :class="getPlatformTagClass(props.platform || '')"
          >
            {{ m }}
          </span>
          <span
            v-if="entry.models.length > 3"
            class="whitespace-nowrap text-xs text-gray-400"
          >
            +{{ entry.models.length - 3 }}
          </span>
          <span
            v-if="entry.models.length === 0"
            class="text-xs italic text-gray-400"
          >
            {{ t('admin.channels.form.noModels') }}
          </span>
        </div>

        <!-- Billing mode badge -->
        <span
          class="flex-shrink-0 rounded-full bg-primary-100 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
        >
          {{ typeBadgeLabel }}
        </span>
      </div>

      <!-- Expanded: show the label "Pricing Entry" or similar -->
      <div v-else class="flex-1 text-xs font-medium text-gray-500 dark:text-gray-400">
        {{ t('admin.channels.form.pricingEntry') }}
      </div>

      <!-- Remove button (always visible, stop propagation) -->
      <button
        type="button"
        @click.stop="emit('remove')"
        class="flex-shrink-0 rounded p-1 text-gray-400 hover:text-red-500"
      >
        <Icon name="trash" size="sm" />
      </button>
    </div>

    <!-- Expandable content with transition -->
    <div
      class="collapsible-content"
      :class="{ 'collapsible-content--collapsed': collapsed }"
    >
      <div class="collapsible-inner">
        <!-- Header: Models + Billing Mode -->
        <div class="mt-3 flex items-start gap-2">
          <div class="flex-1">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.models') }} <span class="text-red-500">*</span>
            </label>
            <ModelTagInput
              :models="entry.models"
              :platform="props.platform"
              @update:models="onModelsUpdate($event)"
              :placeholder="t('admin.channels.form.modelsPlaceholder')"
              class="mt-1"
            />
          </div>
          <div v-if="modalityToggle && entry.billing_mode === 'token'" class="w-44">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.modalityLabel') }}
            </label>
            <!-- 文本 / 生图·视频 二选一：两种各自沿用平台已有的渲染逻辑，计费恒为 token -->
            <div class="mt-1 flex overflow-hidden rounded-md border border-gray-200 text-xs dark:border-dark-600">
              <button
                type="button"
                class="flex-1 px-2 py-1.5 transition-colors"
                :class="modality === 'text'
                  ? 'bg-primary-600 text-white'
                  : 'bg-white text-gray-600 hover:bg-gray-50 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'"
                data-testid="modality-text"
                @click="setModality('text')"
              >
                {{ t('admin.channels.form.modalityText') }}
              </button>
              <button
                type="button"
                class="flex-1 px-2 py-1.5 transition-colors"
                :class="modality === 'media'
                  ? 'bg-primary-600 text-white'
                  : 'bg-white text-gray-600 hover:bg-gray-50 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'"
                data-testid="modality-media"
                @click="setModality('media')"
              >
                {{ t('admin.channels.form.modalityMedia') }}
              </button>
            </div>
          </div>
          <div v-else class="w-40">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.billingMode') }}
            </label>
            <Select
              :modelValue="entry.billing_mode"
              @update:modelValue="emit('update', {
                ...entry,
                billing_mode: $event as BillingMode,
                intervals: [],
                time_pricing: { ...entry.time_pricing, periods: [] },
              })"
              :options="billingModeOptions"
              class="mt-1"
            />
          </div>
        </div>

        <!-- 三个倍率（条目级）：上面价格字段填的是**标准价**，成本价与销售价都由它推出来——
             成本价 = 标准价 × 成本倍率，销售价 = 标准价 × 销售倍率，
             空闲时段实付 = 销售价 × 空闲倍率（空闲倍率写在下面每个时段的 multiplier 上）。 -->
        <div
          class="mt-3 max-w-2xl"
          :class="enableIdlePricing ? 'grid grid-cols-1 gap-2 sm:grid-cols-3' : 'grid grid-cols-1 gap-2 sm:grid-cols-2'"
        >
          <div v-if="enableCostMultiplier">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.costMultiplier') }}
            </label>
            <input
              :value="entry.cost_multiplier"
              data-testid="cost-multiplier"
              @input="emitField('cost_multiplier', ($event.target as HTMLInputElement).value)"
              type="number" step="any" min="0" class="input mt-0.5 text-sm"
              :placeholder="t('admin.channels.form.multiplierPlaceholder')" />
          </div>
          <div>
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.saleMultiplier') }}
            </label>
            <input
              :value="entry.sale_multiplier"
              @input="emitField('sale_multiplier', ($event.target as HTMLInputElement).value)"
              type="number" step="any" min="0" class="input mt-0.5 text-sm"
              :placeholder="t('admin.channels.form.multiplierPlaceholder')" />
          </div>
          <!-- 空闲倍率：作用在销售倍率之后（空闲时段实付 = 标准价 × 销售倍率 × 空闲倍率）。
               整卡唯一值，写进下面每个空闲时段的 multiplier。 -->
          <div v-if="enableIdlePricing">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.idleMultiplier') }}
            </label>
            <input
              :value="idleMultiplier"
              data-testid="idle-multiplier"
              @input="emitIdleMultiplier(($event.target as HTMLInputElement).value)"
              type="number" step="any" min="0" class="input mt-0.5 text-sm"
              :placeholder="t('admin.channels.form.multiplierPlaceholder')" />
          </div>
        </div>
        <!-- 由标准价与倍率当场算出成本价/销售价，省得运营者自己乘；纯展示，不参与提交。
             token 模式才有 ¥/MTok 口径，其余计费模式（按次/图片/视频）不展示。 -->
        <p
          v-if="derivedPricePreview"
          data-testid="derived-price-preview"
          class="mt-1 text-[11px] leading-4 text-gray-400 dark:text-gray-500"
        >
          {{ t('admin.channels.form.derivedCostPrice') }} ¥{{ derivedPricePreview.cost }} ·
          {{ t('admin.channels.form.derivedSalePrice') }} ¥{{ derivedPricePreview.sale }}
          <span class="ml-1">{{ t('admin.channels.form.derivedPriceSuffix') }}</span>
        </p>

        <!-- Token mode -->
        <div v-if="entry.billing_mode === 'token'">
          <!-- Default prices (fallback when no interval matches).
               视频分档定价卡片（分组「按 token 计费」）里每个分辨率档位各自给标准单价，
               这个「未命中区间时使用」的兜底标准价不适用，整块隐藏。 -->
          <label v-if="!isVideoTierCard || modalityToggle" class="mt-3 block text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.channels.form.defaultPrices') }}
            <span class="ml-1 font-normal text-gray-400">¥/MTok</span>
          </label>
          <div v-if="!isVideoTierCard || modalityToggle" class="pricing-default-grid mt-1 grid gap-2">
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.inputPrice') }}</label>
              <input :value="entry.input_price" @input="emitField('input_price', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0" class="input mt-0.5 text-sm" :placeholder="t('admin.channels.form.pricePlaceholder')" />
            </div>
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.outputPrice') }}</label>
              <input :value="entry.output_price" @input="emitField('output_price', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0" class="input mt-0.5 text-sm" :placeholder="t('admin.channels.form.pricePlaceholder')" />
            </div>
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.cacheReadPrice') }}</label>
              <input :value="entry.cache_read_price" @input="emitField('cache_read_price', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0" class="input mt-0.5 text-sm" :placeholder="t('admin.channels.form.pricePlaceholder')" />
            </div>
          </div>

          <div v-if="enableTierMultipliers" class="mt-3 grid max-w-2xl grid-cols-1 gap-2 sm:grid-cols-3">
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.fastMultiplier') }}</label>
              <input :value="entry.fast_multiplier" @input="emitField('fast_multiplier', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0.000001" class="input mt-0.5 text-sm" :placeholder="t('admin.channels.form.multiplierPlaceholder')" />
            </div>
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.flexMultiplier') }}</label>
              <input :value="entry.flex_multiplier" @input="emitField('flex_multiplier', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0.000001" class="input mt-0.5 text-sm" :placeholder="t('admin.channels.form.multiplierPlaceholder')" />
            </div>
            <div>
              <label class="text-xs text-gray-400">{{ t('admin.channels.form.maxReasoningEffortMultiplier') }}</label>
              <input :value="entry.max_reasoning_effort_multiplier" @input="emitField('max_reasoning_effort_multiplier', ($event.target as HTMLInputElement).value)"
                type="number" step="any" min="0.000001" class="input mt-0.5 text-sm" :placeholder="maxReasoningEffortMultiplierPlaceholder" />
            </div>
          </div>

          <!-- Channel token intervals; the group long-context toggle controls whether tiers apply. -->
          <div v-if="!hideTokenIntervals" class="mt-3">
            <div class="flex items-center justify-between">
              <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
                {{ isVideoTierCard ? t('admin.channels.form.videoTierPricing') : t('admin.channels.form.intervals') }}
                <span class="ml-1 font-normal text-gray-400">
                  {{ isVideoTierCard ? t('admin.channels.form.videoTierPricingHint') : '(min, max]' }}
                </span>
              </label>
              <div class="flex items-center gap-3">
                <button v-if="enableIdlePricing" type="button" @click="addIdlePeriod" class="text-xs text-primary-600 hover:text-primary-700" data-testid="add-idle-time">
                  + {{ t('admin.channels.form.addIdleTime') }}
                </button>
                <button v-if="!modalityToggle || isVideoTierCard" type="button" @click="addVideoTier" class="text-xs text-primary-600 hover:text-primary-700">
                  + {{ t('admin.channels.form.addVideoTier') }}
                </button>
                <button v-if="!isVideoTierCard && !hideAddIntervalButton" type="button" @click="addInterval" class="text-xs text-primary-600 hover:text-primary-700">
                  + {{ t('admin.channels.form.addInterval') }}
                </button>
              </div>
            </div>
            <div v-if="entry.intervals && entry.intervals.length > 0" class="mt-2 space-y-2">
              <template v-if="isVideoTierCard">
                <VideoTierRow
                  v-for="(iv, idx) in entry.intervals"
                  :key="idx"
                  :interval="iv"
                  :used-labels="otherVideoTierLabels(idx)"
                  @update="updateInterval(idx, $event)"
                  @remove="removeInterval(idx)"
                />
              </template>
              <template v-else>
                <IntervalRow
                  v-for="(iv, idx) in entry.intervals"
                  :key="idx"
                  :interval="iv"
                  :mode="entry.billing_mode"
                  :enable-multipliers="enableTierMultipliers"
                  @update="updateInterval(idx, $event)"
                  @remove="removeInterval(idx)"
                />
              </template>
            </div>
            <!-- 视频分档定价卡片隐藏了兜底标准价，此时空档位列表等于该模型无任何定价，
                 所以必须给出空态提示，不能像 token 区间那样留白。 -->
            <div v-else-if="isVideoTierCard" class="mt-2 rounded border border-dashed border-gray-300 p-3 text-center text-xs text-gray-400 dark:border-dark-500">
              {{ t('admin.channels.form.noVideoTiersYet') }}
            </div>
          </div>

          <IdleTimePricingSection
            v-if="enableIdlePricing && entry.time_pricing.periods.length > 0"
            :model-value="entry.time_pricing"
            @update:model-value="emit('update', { ...entry, time_pricing: $event })"
          />

          <TimePricingSection
            v-if="enableTimePricing"
            :model-value="entry.time_pricing"
            @update:model-value="emit('update', { ...entry, time_pricing: $event })"
          />
        </div>

        <!-- Per-request mode -->
        <div v-else-if="entry.billing_mode === 'per_request'">
          <!-- Default per-request price -->
          <label class="mt-3 block text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ t('admin.channels.form.defaultPerRequestPrice') }}
            <span class="ml-1 font-normal text-gray-400">¥</span>
          </label>
          <div class="mt-1 w-48">
            <input :value="entry.per_request_price" @input="emitField('per_request_price', ($event.target as HTMLInputElement).value)"
              type="number" step="any" min="0" class="input text-sm" :placeholder="t('admin.channels.form.pricePlaceholder')" />
          </div>

          <!-- Tiers -->
          <div class="mt-3 flex items-center justify-between">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ t('admin.channels.form.requestTiers') }}
            </label>
            <button type="button" @click="addInterval" class="text-xs text-primary-600 hover:text-primary-700">
              + {{ t('admin.channels.form.addTier') }}
            </button>
          </div>
          <div v-if="entry.intervals && entry.intervals.length > 0" class="mt-2 space-y-2">
            <IntervalRow
              v-for="(iv, idx) in entry.intervals"
              :key="idx"
              :interval="iv"
              :mode="entry.billing_mode"
              @update="updateInterval(idx, $event)"
              @remove="removeInterval(idx)"
            />
          </div>
          <div v-else class="mt-2 rounded border border-dashed border-gray-300 p-3 text-center text-xs text-gray-400 dark:border-dark-500">
            {{ t('admin.channels.form.noTiersYet') }}
          </div>
        </div>

        <!-- Image/video mode -->
        <div v-else-if="entry.billing_mode === 'image' || entry.billing_mode === 'video'">
          <!-- Default image price (per-request, same as per_request mode) -->
          <label class="mt-3 block text-xs font-medium text-gray-500 dark:text-gray-400">
            {{ entry.billing_mode === 'video' ? t('admin.channels.form.defaultVideoPrice') : t('admin.channels.form.defaultImagePrice') }}
            <span class="ml-1 font-normal text-gray-400">¥</span>
          </label>
          <div class="mt-1 w-48">
            <input :value="entry.per_request_price" @input="emitField('per_request_price', ($event.target as HTMLInputElement).value)"
              type="number" step="any" min="0" class="input text-sm" :placeholder="t('admin.channels.form.pricePlaceholder')" />
          </div>

          <!-- Image tiers -->
          <div class="mt-3 flex items-center justify-between">
            <label class="text-xs font-medium text-gray-500 dark:text-gray-400">
              {{ entry.billing_mode === 'video' ? t('admin.channels.form.videoTiers') : t('admin.channels.form.imageTiers') }}
            </label>
            <button type="button" @click="addMediaTier" class="text-xs text-primary-600 hover:text-primary-700">
              + {{ t('admin.channels.form.addTier') }}
            </button>
          </div>
          <div v-if="entry.intervals && entry.intervals.length > 0" class="mt-2 space-y-2">
            <IntervalRow
              v-for="(iv, idx) in entry.intervals"
              :key="idx"
              :interval="iv"
              :mode="entry.billing_mode"
              @update="updateInterval(idx, $event)"
              @remove="removeInterval(idx)"
            />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import IntervalRow from './IntervalRow.vue'
import VideoTierRow from './VideoTierRow.vue'
import { isVideoTierLabel, composeVideoTierLabel, VIDEO_TIER_RESOLUTIONS } from './videoTierLabel'
import ModelTagInput from './ModelTagInput.vue'
import TimePricingSection from './TimePricingSection.vue'
import IdleTimePricingSection from './IdleTimePricingSection.vue'
import type { PricingFormEntry, IntervalFormEntry } from './types'
import {
  perTokenToMTok,
  toNullableNumber,
  getPlatformTagClass,
  applyIdleMultiplierToPeriods,
  idleMultiplierFromTimePricing,
} from './types'
import type { BillingMode } from '@/api/admin/channels'
import channelsAPI from '@/api/admin/channels'

const { t } = useI18n()

const props = withDefaults(defineProps<{
  entry: PricingFormEntry
  platform?: string
  hideTokenIntervals?: boolean
  /**
   * 只暴露视频档位入口，用于分组「按 token 计费」卡片：分组不承载上下文阶梯，
   * 档位行才是「同一模型按输出分辨率 × 输入是否含视频收不同 token 单价」的配置处。
   */
  videoTiersOnly?: boolean
  /**
   * 隐藏「+ 添加区间」入口，用于分组卡。
   *
   * 分组层的 token 区间只留档位行（后端 `GroupVideoTierIntervals` 把非档位行全部丢弃），
   * 上下文区间在分组定价里**永远不生效** —— 提交时前端 `selectGroupTokenModeIntervals`
   * 也会把它们过滤掉。留着按钮等于让运营者「填了保存后不见」。已存在的行仍照常渲染可改，
   * 只是不再鼓励新增。渠道卡不传此 prop，入口保持。
   */
  hideAddIntervalButton?: boolean
  enableTimePricing?: boolean
  /**
   * 暴露「空闲倍率 + 空闲时段」配置（分组卡）。与 enableTimePricing（渠道卡的每段各自
   * 填倍率的通用分时）互斥使用：这里倍率是卡片级单值，时段只描述时间窗。
   */
  enableIdlePricing?: boolean
  enableTierMultipliers?: boolean
  /**
   * 暴露「成本倍率」输入（分组卡）。
   *
   * 渠道卡不传：渠道定价落在**独立表** `channel_model_pricing`（每价格一列），
   * 该表既没有 `cost_multiplier` 也没有 `sale_multiplier` 列 —— 填了会在写库时被
   * 静默丢弃（销售倍率在渠道层一直如此，属既有缺陷）。与其让运营者填一个不生效的
   * 数，不如在这里不给入口；等渠道表补列后再打开。
   */
  enableCostMultiplier?: boolean
  /**
   * 分组卡专用：把「计费方式」下拉换成**文本 / 生图·视频**二选一（模态切换）。
   *
   * 两种模态各自沿用平台已有的渲染逻辑：文本 = 标准价（¥/MTok 输入/输出/缓存读取）+ 倍率；
   * 生图/视频 = 分辨率档位行（± 含视频）——且**不再隐藏标准价块**（运营者两处都能填）。
   * 计费恒为 token（与存量视频分组数据一致），模态本身是前端合成字段（见 PricingFormEntry.modality），
   * 已保存条目按档位行自动推导，不用新字段落库。
   */
  modalityToggle?: boolean
}>(), {
  hideTokenIntervals: false,
  videoTiersOnly: false,
  hideAddIntervalButton: false,
  enableTimePricing: false,
  enableIdlePricing: false,
  enableTierMultipliers: false,
  enableCostMultiplier: false,
  modalityToggle: false,
})

const emit = defineEmits<{
  update: [entry: PricingFormEntry]
  remove: []
}>()

// Collapse state: entries with existing models default to collapsed
const collapsed = ref(props.entry.models.length > 0)

const billingModeOptions = computed(() => [
  { value: 'token', label: t('admin.channels.billingMode.token') },
  { value: 'per_request', label: t('admin.channels.billingMode.perRequest') },
  { value: 'image', label: t('admin.channels.billingMode.image') },
  { value: 'video', label: t('admin.channels.billingMode.video') }
])

const billingModeLabel = computed(() => {
  const opt = billingModeOptions.value.find(o => o.value === props.entry.billing_mode)
  return opt ? opt.label : props.entry.billing_mode
})

/**
 * 条目档位行里是否已有视频档位（480p/720p/… ± 含视频）。
 * 已保存条目的模态由它推导 —— 与后端 GroupVideoTierIntervals「分组只保留档位行」的口径一致。
 */
const hasVideoTierRows = (e: PricingFormEntry) =>
  (e.intervals || []).some((iv) => isVideoTierLabel((iv.tier_label || '').trim()))

/**
 * 本卡的模态：分组卡（modalityToggle）二选一 —— 显式字段优先，否则按档位行推导；
 * 渠道卡不受影响，维持旧的按平台/计费方式渲染。
 */
const modality = computed<'text' | 'media'>(() => {
  if (!props.modalityToggle) return props.videoTiersOnly ? 'media' : 'text'
  if (props.entry.modality === 'media' || props.entry.modality === 'text') return props.entry.modality
  return hasVideoTierRows(props.entry) ? 'media' : 'text'
})

/** 是否按「生图/视频」逻辑渲染（分辨率档位卡） */
const isVideoTierCard = computed(() =>
  props.modalityToggle ? modality.value === 'media' : props.videoTiersOnly,
)

/** 折叠摘要上的徽标：分组卡显示模态（文本 / 生图·视频），渠道卡维持计费方式 */
const typeBadgeLabel = computed(() =>
  props.modalityToggle
    ? (modality.value === 'media'
        ? t('admin.channels.form.modalityMedia')
        : t('admin.channels.form.modalityText'))
    : billingModeLabel.value,
)

/**
 * 切换模态。切回「文本」时**剔除视频档位行**——否则档位行随保存写回、
 * 重开后又会被推导成生图/视频，选择无法保持；已有价格的档位先弹确认，避免误切丢价。
 */
function setModality(next: 'text' | 'media') {
  if (modality.value === next) return
  if (next === 'text') {
    const videoRows = (props.entry.intervals || []).filter((iv) => isVideoTierLabel((iv.tier_label || '').trim()))
    const priced = videoRows.some((iv) =>
      [iv.input_price, iv.output_price, iv.cache_read_price, iv.per_request_price].some(
        (v) => v !== null && v !== undefined && String(v).trim() !== '',
      ),
    )
    if (priced && !window.confirm(t('admin.channels.form.modalitySwitchDropTiers'))) return
    emit('update', {
      ...props.entry,
      modality: 'text',
      intervals: (props.entry.intervals || []).filter((iv) => !isVideoTierLabel((iv.tier_label || '').trim())),
    })
    return
  }
  emit('update', { ...props.entry, modality: 'media' })
}

const maxReasoningEffortMultiplierPlaceholder = computed(() =>
  props.entry.models.some(model => /fable(?:-5-1|-5\.1|5\.1|51)(?!\d)/i.test(model))
    ? t('admin.channels.form.fable51DefaultMaxReasoningMultiplier')
    : t('admin.channels.form.multiplierPlaceholder')
)

function emitField(field: keyof PricingFormEntry, value: string) {
  emit('update', { ...props.entry, [field]: value === '' ? null : value })
}

/**
 * 空闲倍率显示值：优先取显式字段，回退从时段反推（老数据 / 外部构造的 entry 可能只有
 * time_pricing 而没有 idle_multiplier）。
 */
const idleMultiplier = computed(() => {
  const explicit = props.entry.idle_multiplier
  if (explicit !== undefined && explicit !== null && String(explicit).trim() !== '') {
    return explicit
  }
  return idleMultiplierFromTimePricing(props.entry.time_pricing)
})

/**
 * 由标准价与倍率当场算出成本价 / 销售价（¥/MTok，只看输入侧），返回 null 表示不展示。
 *
 * 只在 token 模式、且填了标准输入价、且至少配了一个倍率时给值 —— 没配的倍率不推算
 * （销售倍率留空时真实生效值来自分组倍率，卡片这边不知道，猜一个数反而是误导）。
 */
const derivedPricePreview = computed(() => {
  // 渠道卡没有成本倍率入口（那侧表结构存不下），推算式也一并收起，
  // 免得摆出一行「成本价 ¥—」让人以为漏填了。
  if (!props.enableCostMultiplier) return null
  if (props.entry.billing_mode !== 'token') return null
  const standard = toNullableNumber(props.entry.input_price)
  if (standard === null) return null
  const costRate = toNullableNumber(props.entry.cost_multiplier)
  const saleRate = toNullableNumber(props.entry.sale_multiplier)
  if (costRate === null && saleRate === null) return null
  const round = (v: number) => String(Math.round(v * 1e6) / 1e6)
  return {
    cost: costRate === null ? '—' : round(standard * costRate),
    sale: saleRate === null ? '—' : round(standard * saleRate),
  }
})

/** 改空闲倍率要同步改写每个时段的 multiplier：后端只认 periods[].multiplier。 */
function emitIdleMultiplier(value: string) {
  emit('update', {
    ...props.entry,
    idle_multiplier: value === '' ? null : value,
    time_pricing: applyIdleMultiplierToPeriods(props.entry.time_pricing, value),
  })
}

/** 「+ 空闲时间」：只加时间窗，倍率沿用当前空闲倍率（未填则给 '1.00'，避免造出非法行）。 */
function addIdlePeriod() {
  const current = idleMultiplier.value
  const multiplier =
    current === undefined || current === null || String(current).trim() === ''
      ? '1.00'
      : String(current)
  const timePricing = props.entry.time_pricing
  emit('update', {
    ...props.entry,
    idle_multiplier: props.entry.idle_multiplier ?? multiplier,
    time_pricing: {
      ...timePricing,
      periods: [...timePricing.periods, { start_time: '', end_time: '', multiplier }],
    },
  })
}

function addInterval() {
  const intervals = [...(props.entry.intervals || [])]
  intervals.push({
    min_tokens: 0, max_tokens: null, tier_label: '',
    input_price: null, output_price: null, cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null, per_request_price: null,
    input_multiplier: null, output_multiplier: null,
    cache_write_multiplier: null, cache_read_multiplier: null,
    sort_order: intervals.length
  })
  emit('update', { ...props.entry, intervals })
}

// token 模式下的视频档位：同一模型按「输出分辨率 × 输入是否含视频」收不同 token 单价
// （对齐上游豆包 Seedance 2.0 口径），用户侧仍只调一个模型名。
// 表单用两个下拉填写（VideoTierRow），落库仍是后端认识的一维标签。
// 未填 tier_label 的区间仍按上下文区间计费，两者共用一个 intervals 数组、互不干扰。
const VIDEO_TIER_LABELS = [
  ...VIDEO_TIER_RESOLUTIONS.map((resolution) => composeVideoTierLabel(resolution, false)),
  ...VIDEO_TIER_RESOLUTIONS.map((resolution) => composeVideoTierLabel(resolution, true)),
]

function addVideoTier() {
  const intervals = [...(props.entry.intervals || [])]
  const used = new Set(intervals.map(iv => (iv.tier_label || '').trim()))
  const nextLabel = VIDEO_TIER_LABELS.find(label => !used.has(label)) || ''
  intervals.push({
    min_tokens: 0, max_tokens: null, tier_label: nextLabel,
    input_price: null, output_price: null, cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null, per_request_price: null,
    input_multiplier: null, output_multiplier: null,
    cache_write_multiplier: null, cache_read_multiplier: null,
    sort_order: intervals.length
  })
  emit('update', { ...props.entry, intervals })
}

function addMediaTier() {
  const intervals = [...(props.entry.intervals || [])]
  // video 档位补 4k：豆包 Seedance 2.0 系列确有 4k 输出档且单价独立，后端
  // LookupVideoBillingResolution 已认这一档，前端不给入口就配不出来。
  const labels = props.entry.billing_mode === 'video'
    ? ['480p', '720p', '1080p', '4k']
    : ['1K', '2K', '4K', 'HD']
  intervals.push({
    min_tokens: 0, max_tokens: null, tier_label: labels[intervals.length] || '',
    input_price: null, output_price: null, cache_write_price: null,
    cache_write_1h_price: null,
    cache_read_price: null, per_request_price: null,
    input_multiplier: null, output_multiplier: null,
    cache_write_multiplier: null, cache_read_multiplier: null,
    sort_order: intervals.length
  })
  emit('update', { ...props.entry, intervals })
}

function updateInterval(idx: number, updated: IntervalFormEntry) {
  const intervals = [...(props.entry.intervals || [])]
  intervals[idx] = updated
  emit('update', { ...props.entry, intervals })
}

function removeInterval(idx: number) {
  const intervals = [...(props.entry.intervals || [])]
  intervals.splice(idx, 1)
  emit('update', { ...props.entry, intervals })
}

/**
 * 其它档位行已占用的档位标签（小写归一）。
 *
 * 后端 GetIntervalPricingByTier 命中第一个标签相等的行，后写的重复行取不到价、
 * 等于白配一个价。下拉里禁用这些组合，从源头避免造出死行。
 */
function otherVideoTierLabels(idx: number): string[] {
  return (props.entry.intervals || [])
    .filter((_, i) => i !== idx)
    .map(iv => (iv.tier_label || '').trim().toLowerCase())
    .filter(label => isVideoTierLabel(label))
}

async function onModelsUpdate(newModels: string[]) {
  const oldModels = props.entry.models
  emit('update', { ...props.entry, models: newModels })

  // 只在新增模型且当前无价格时自动填充
  const addedModels = newModels.filter(m => !oldModels.includes(m))
  if (addedModels.length === 0) return

  // 检查是否所有价格字段都为空
  const e = props.entry
  const hasPrice = e.input_price != null || e.output_price != null ||
                   e.cache_write_price != null || e.cache_write_1h_price != null || e.cache_read_price != null
  if (hasPrice) return

  // 查询第一个新增模型的默认价格
  try {
    const result = await channelsAPI.getModelDefaultPricing(addedModels[0])
    if (result.found) {
      emit('update', {
        ...props.entry,
        models: newModels,
        input_price: perTokenToMTok(result.input_price ?? null),
        output_price: perTokenToMTok(result.output_price ?? null),
        cache_read_price: perTokenToMTok(result.cache_read_price ?? null),
        max_reasoning_effort_multiplier: result.max_reasoning_effort_multiplier ?? null,
      })
    }
  } catch {
    // 查询失败不影响用户操作
  }
}
</script>

<style scoped>
.pricing-default-grid {
  grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr));
}

.collapsible-content {
  display: grid;
  grid-template-rows: 1fr;
  transition: grid-template-rows 0.25s ease;
}

.collapsible-content--collapsed {
  grid-template-rows: 0fr;
}

.collapsible-inner {
  overflow: hidden;
}
</style>
