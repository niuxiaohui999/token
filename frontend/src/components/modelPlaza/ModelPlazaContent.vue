<template>
  <div class="space-y-3">
    <!-- 页头(独立形态下展示标题;后台形态 AppHeader 已有页面标题) -->
    <div v-if="!embedded" class="flex flex-wrap items-end justify-between gap-3">
      <div>
        <h1 class="text-lg font-bold tracking-tight text-gray-900 dark:text-white sm:text-3xl">{{ t('modelPlaza.title') }}</h1>
        <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">{{ t('modelPlaza.description') }}</p>
      </div>
      <!-- 统计徽章:有数据才显示,给页面一个「规模感」锚点 -->
      <div v-if="totalCount > 0" class="flex items-center gap-2">
        <span
          class="inline-flex items-center gap-1.5 rounded-full bg-primary-50 px-3 py-1 text-xs font-medium text-primary-700 dark:bg-primary-500/10 dark:text-primary-300"
        >
          <Icon name="grid" size="xs" class="h-3.5 w-3.5" />
          {{ t('modelPlaza.stats.models', { count: totalCount }) }}
        </span>
        <span
          class="inline-flex items-center gap-1.5 rounded-full bg-gray-100 px-3 py-1 text-xs font-medium text-gray-600 dark:bg-dark-700/70 dark:text-dark-300"
        >
          {{ t('modelPlaza.stats.groups', { count: filteredGroups.length }) }}
        </span>
      </div>
    </div>

    <!-- 全局价格说明(管理员配置,Markdown) -->
    <div
      v-if="descriptionHtml"
      class="plaza-description rounded-2xl border border-gray-100 bg-white px-3 py-2 text-sm shadow-card dark:border-dark-700/50 dark:bg-dark-800/50"
      v-html="descriptionHtml"
    ></div>

    <!-- 未登录提示 -->
    <p
      v-if="!isAuthenticated"
      class="flex items-center gap-1.5 text-xs text-gray-400 dark:text-dark-500"
    >
      <Icon name="infoCircle" size="xs" class="h-3.5 w-3.5" />
      {{ t('modelPlaza.anonymousHint') }}
    </p>

    <!-- 加载/错误/空 -->
    <div v-if="loading" class="flex min-h-[240px] items-center justify-center">
      <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-600/25 border-t-primary-600 dark:border-primary-400/25 dark:border-t-primary-400"></div>
    </div>
    <div
      v-else-if="error"
      class="rounded-2xl border border-red-200 bg-red-50 px-3 py-8 text-center text-sm text-red-600 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
    >
      {{ t('modelPlaza.loadFailed') }}
    </div>
    <template v-else>
      <!-- 筛选区:类型 → 厂商 → 模型名搜索 -->
      <PlazaFilterBar
        :vendors="vendorOptions"
        :modality="selectedModality"
        :vendor="selectedVendor"
        :search="searchQuery"
        :has-video="hasVideoModels"
        @update:modality="selectedModality = $event"
        @update:vendor="selectedVendor = $event"
        @update:search="searchQuery = $event"
      />

      <!-- 分组分节的模型清单 -->
      <div v-if="filteredGroups.length > 0" class="space-y-3">
        <PlazaGroupSection v-for="g in filteredGroups" :key="g.id" :group="g" />
      </div>
      <div
        v-else
        class="rounded-2xl border border-dashed border-gray-300 px-3 py-12 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-dark-400"
      >
        {{ searchActive ? t('modelPlaza.noSearchResult') : t('modelPlaza.empty') }}
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import PlazaFilterBar from './PlazaFilterBar.vue'
import PlazaGroupSection from './PlazaGroupSection.vue'
import type { ModelPlazaResponse } from '@/api/modelPlaza'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  response: ModelPlazaResponse | null
  loading: boolean
  error?: boolean
  /** 后台内嵌形态(AppLayout 内):隐藏页头。 */
  embedded?: boolean
}>()

const { t } = useI18n()
const authStore = useAuthStore()
const isAuthenticated = computed(() => authStore.isAuthenticated)

const selectedVendor = ref<string>('all')
const selectedModality = ref<'all' | 'text' | 'video'>('all')
const searchQuery = ref('')

const searchActive = computed(() => searchQuery.value.trim() !== '')

/** 全部模型数(不过滤),用于页头统计徽章。 */
const totalCount = computed(() =>
  (props.response?.groups ?? []).reduce((sum, g) => sum + g.models.length, 0)
)

const descriptionHtml = computed(() => {
  const md = props.response?.description?.trim()
  if (!md) return ''
  return DOMPurify.sanitize(marked.parse(md) as string)
})

/** 数据中出现的厂商列表（去重排序），用于厂商 chip 行。 */
const vendorOptions = computed(() => {
  const set = new Set<string>()
  for (const g of props.response?.groups ?? []) {
    for (const m of g.models) {
      if (m.vendor) set.add(m.vendor)
    }
  }
  // 固定顺序：deepseek → bytedance → zhipu → moonshot → 其余按字母
  const priority = ['deepseek', 'bytedance', 'zhipu', 'moonshot']
  const rest = [...set].filter((v) => !priority.includes(v)).sort()
  return [...priority.filter((v) => set.has(v)), ...rest]
})

/** 数据中是否存在视频模型（决定是否显示「类型」筛选行）。 */
const hasVideoModels = computed(() =>
  (props.response?.groups ?? []).some((g) => g.models.some((m) => m.is_video))
)

const filteredGroups = computed(() => {
  let groups = props.response?.groups ?? []
  // 厂商 × 模态交叉筛选：在模型级过滤，整组无命中则隐藏。
  const wantVideo = selectedModality.value === 'video'
  const filterModality = selectedModality.value !== 'all'
  const filterVendor = selectedVendor.value !== 'all'
  if (filterModality || filterVendor) {
    groups = groups
      .map((g) => ({
        ...g,
        models: g.models.filter((m) => {
          if (filterModality && !!m.is_video !== wantVideo) return false
          if (filterVendor && m.vendor !== selectedVendor.value) return false
          return true
        })
      }))
      .filter((g) => g.models.length > 0)
  }
  // 模型名搜索:分组内只留命中的模型,整组无命中则隐藏该分组。
  const q = searchQuery.value.trim().toLowerCase()
  if (q) {
    groups = groups
      .map((g) => ({ ...g, models: g.models.filter((m) => m.name.toLowerCase().includes(q)) }))
      .filter((g) => g.models.length > 0)
  }
  // 倍率已不再下发(服务端折算进单价),这里按名称稳定排序即可。
  return [...groups].sort((a, b) => a.name.localeCompare(b.name))
})
</script>

<style scoped>
.plaza-description {
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.plaza-description :deep(h1),
.plaza-description :deep(h2),
.plaza-description :deep(h3) {
  @apply mb-2 mt-3 font-semibold text-gray-900 first:mt-0 dark:text-white;
}

.plaza-description :deep(p) {
  @apply mb-2 text-gray-700 last:mb-0 dark:text-dark-200;
}

.plaza-description :deep(a) {
  @apply text-primary-600 underline underline-offset-4 hover:text-primary-700 dark:text-primary-300;
}

.plaza-description :deep(ul) {
  @apply mb-2 list-disc pl-5;
}

.plaza-description :deep(ol) {
  @apply mb-2 list-decimal pl-5;
}

.plaza-description :deep(li) {
  @apply mb-0.5 text-gray-700 dark:text-dark-200;
}

.plaza-description :deep(code) {
  @apply rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs dark:bg-dark-800;
}

.plaza-description :deep(blockquote) {
  @apply my-2 border-l-4 border-gray-300 pl-3 text-gray-600 dark:border-dark-600 dark:text-dark-300;
}
</style>
