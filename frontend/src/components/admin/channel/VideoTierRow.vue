<template>
  <div class="flex items-end gap-2 rounded border p-2"
       :class="isEmpty ? 'border-red-400 bg-red-50 dark:border-red-500 dark:bg-red-950/20' : 'border-gray-200 bg-white dark:border-dark-500 dark:bg-dark-700'">
    <div class="w-32 flex-shrink-0">
      <label class="text-xs text-gray-400">{{ t('admin.channels.form.resolution') }}</label>
      <Select
        :modelValue="resolution"
        @update:modelValue="onResolutionChange($event as string)"
        :options="resolutionOptions"
        :placeholder="t('admin.channels.form.resolution')"
        class="mt-0.5"
      />
    </div>
    <div class="w-28 flex-shrink-0">
      <label class="text-xs text-gray-400">{{ t('admin.channels.form.videoInput') }}</label>
      <Select
        :modelValue="videoInputValue"
        @update:modelValue="onVideoInputChange($event as string)"
        :options="videoInputOptions"
        class="mt-0.5"
      />
    </div>
    <div class="min-w-0 flex-1">
      <label class="text-xs text-gray-400">
        {{ t('admin.channels.form.videoTierUnitPrice') }}
        <span v-if="isEmpty" class="text-red-500">*</span>
        <span class="text-gray-300">¥/MTokens</span>
      </label>
      <input
        :value="priceValue"
        @input="onPriceInput"
        type="number" step="any" min="0"
        class="input mt-0.5 text-xs"
        :placeholder="t('admin.channels.form.pricePlaceholder')"
      />
    </div>
    <button type="button" @click="emit('remove')" class="mb-1 flex-shrink-0 rounded p-1 text-gray-400 hover:text-red-500">
      <Icon name="x" size="sm" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import type { IntervalFormEntry } from './types'
import {
  VIDEO_TIER_RESOLUTIONS,
  composeVideoTierLabel,
  parseVideoTierLabel,
} from './videoTierLabel'

const { t } = useI18n()

const props = defineProps<{
  interval: IntervalFormEntry
  /** 其它档位行已占用的标签：用于禁用重叠选项，避免造出后端永远取不到的死行。 */
  usedLabels?: string[]
}>()

const emit = defineEmits<{
  update: [interval: IntervalFormEntry]
  remove: []
}>()

const parts = computed(() => parseVideoTierLabel(props.interval.tier_label))
const resolution = computed(() => parts.value?.resolution ?? '')
const videoInputValue = computed(() => (parts.value?.videoInput ? 'yes' : 'no'))
const videoInput = computed(() => parts.value?.videoInput ?? false)

const used = computed(() => new Set(props.usedLabels ?? []))

const resolutionOptions = computed(() =>
  VIDEO_TIER_RESOLUTIONS.map((item) => ({
    value: item,
    label: item,
    disabled: used.value.has(composeVideoTierLabel(item, videoInput.value)),
  })),
)

const videoInputOptions = computed(() => [
  {
    value: 'no',
    label: t('admin.channels.form.videoInputNo'),
    disabled: !!resolution.value && used.value.has(composeVideoTierLabel(resolution.value, false)),
  },
  {
    value: 'yes',
    label: t('admin.channels.form.videoInputYes'),
    disabled: !!resolution.value && used.value.has(composeVideoTierLabel(resolution.value, true)),
  },
])

/** 单一成本单价：优先取输入侧，回落到输出侧。 */
const priceValue = computed(
  () => props.interval.input_price ?? props.interval.output_price ?? '',
)

const isEmpty = computed(() => {
  const value = priceValue.value
  return value === null || value === undefined || value === ''
})

function emitLabel(nextResolution: string, nextVideoInput: boolean) {
  if (!nextResolution) return
  emit('update', {
    ...props.interval,
    tier_label: composeVideoTierLabel(nextResolution, nextVideoInput),
    // 档位行由 tier_label 精确匹配取价，min/max 不参与任何计算，保持占位值。
    min_tokens: 0,
    max_tokens: null,
  })
}

function onResolutionChange(value: string) {
  emitLabel(value, videoInput.value)
}

function onVideoInputChange(value: string) {
  emitLabel(resolution.value || VIDEO_TIER_RESOLUTIONS[0], value === 'yes')
}

function onPriceInput(event: Event) {
  const raw = (event.target as HTMLInputElement).value
  const value = raw === '' ? null : raw
  // 一个档位只有一个成本单价：输入/输出同价写入，避免输出侧悄悄回落到基础价。
  emit('update', { ...props.interval, input_price: value, output_price: value })
}
</script>
