<template>
  <div class="space-y-3">
    <!-- 一级:类型（文本/视频），仅数据中存在视频模型时显示 -->
    <div v-if="hasVideo" class="flex items-start gap-2">
      <span class="w-10 shrink-0 pt-2 text-xs font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500">
        {{ t('modelPlaza.filters.modalityLabel') }}
      </span>
      <div class="flex flex-wrap items-center gap-2">
        <button
          v-for="opt in (['all', 'text', 'video'] as const)"
          :key="`modality-${opt}`"
          type="button"
          class="rounded-lg px-3 py-1.5 text-sm font-medium transition"
          :class="chipClass(modality === opt)"
          @click="$emit('update:modality', opt)"
        >
          {{ opt === 'all' ? t('modelPlaza.filters.all') : opt === 'text' ? t('modelPlaza.filters.modalityText') : t('modelPlaza.filters.modalityVideo') }}
        </button>
      </div>
    </div>

    <!-- 二级:厂商 -->
    <div v-if="vendors.length > 0" class="flex items-start gap-2">
      <span class="w-10 shrink-0 pt-2 text-xs font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500">
        {{ t('modelPlaza.filters.vendorLabel') }}
      </span>
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-sm font-medium transition"
          :class="chipClass(vendor === 'all')"
          @click="$emit('update:vendor', 'all')"
        >
          {{ t('modelPlaza.filters.all') }}
        </button>
        <button
          v-for="v in vendors"
          :key="`vendor-${v}`"
          type="button"
          class="rounded-lg px-3 py-1.5 text-sm font-medium transition"
          :class="chipClass(vendor === v)"
          @click="$emit('update:vendor', v)"
        >
          {{ vendorLabel(v) }}
        </button>
      </div>
    </div>

    <!-- 三级:模型名搜索(纯前端过滤) -->
    <div class="flex flex-wrap items-start gap-2">
      <span class="w-10 shrink-0 pt-2 text-xs font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500">
        {{ t('modelPlaza.filters.modelLabel') }}
      </span>
      <div class="relative w-full sm:w-72">
        <Icon
          name="search"
          size="sm"
          class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-500"
        />
        <input
          :value="search"
          type="text"
          :placeholder="t('modelPlaza.filters.searchPlaceholder')"
          class="input rounded-lg py-1.5 pl-9 pr-9"
          @input="$emit('update:search', ($event.target as HTMLInputElement).value)"
        />
        <button
          v-if="search"
          type="button"
          class="absolute right-2.5 top-1/2 -translate-y-1/2 text-gray-400 transition-colors hover:text-gray-600 dark:text-dark-500 dark:hover:text-gray-300"
          @click="$emit('update:search', '')"
        >
          <Icon name="x" size="xs" class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  /** 数据中出现的厂商列表（已按优先级排序）。 */
  vendors: string[]
  /** 模态筛选：全部 / 文本 / 视频。 */
  modality: 'all' | 'text' | 'video'
  /** 当前选中的厂商。 */
  vendor: string
  /** 数据中是否存在视频模型（决定是否渲染「类型」筛选行）。 */
  hasVideo: boolean
  /** 模型名搜索词(纯前端过滤)。 */
  search: string
}>()

defineEmits<{
  'update:modality': [value: 'all' | 'text' | 'video']
  'update:vendor': [value: string]
  'update:search': [value: string]
}>()

const { t } = useI18n()

/** 厂商 slug → 显示名（走 i18n）。 */
function vendorLabel(v: string): string {
  const key = `modelPlaza.filters.vendor_${v}`
  const label = t(key)
  // 如果 i18n 没有该 key（返回 key 本身），回落显示 slug
  return label === key ? v : label
}

function chipClass(active: boolean): string {
  return active
    ? 'bg-gradient-to-r from-primary-500 to-primary-600 text-white shadow-sm shadow-primary-500/30'
    : 'bg-white text-gray-600 ring-1 ring-inset ring-gray-200 enabled:hover:bg-gray-50 enabled:hover:text-gray-900 enabled:hover:ring-gray-300 dark:bg-dark-800/60 dark:text-dark-300 dark:ring-dark-700 dark:enabled:hover:bg-dark-800 dark:enabled:hover:text-white'
}
</script>
