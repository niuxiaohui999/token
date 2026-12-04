<template>
  <AppLayout>
    <div class="mx-auto max-w-5xl">
      <!-- Page Header -->
      <div class="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0">
          <h1 class="text-2xl font-bold tracking-tight text-gray-900 dark:text-white sm:text-3xl">
            {{ pageTitle }}
          </h1>
          <p class="mt-1.5 text-sm text-gray-500 dark:text-dark-400">
            {{ pageDescription }}
          </p>
        </div>
        <a
          v-if="isApiDocsUrlMode"
          :href="apiDocs.trim()"
          target="_blank"
          rel="noopener noreferrer"
          class="btn btn-secondary shrink-0"
        >
          <Icon name="book" size="md" class="mr-2" />
          {{ t('apiDocs.openInNewTab') }}
        </a>
      </div>

      <!-- URL 模式：api_docs 配成 http(s) 链接时整页内嵌 iframe（与首页内容同口径） -->
      <iframe
        v-if="isApiDocsUrlMode"
        :src="apiDocs.trim()"
        class="h-[calc(100vh-15rem)] min-h-[480px] w-full rounded-xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900"
        allowfullscreen
      ></iframe>

      <!-- HTML/Markdown 模式：api_docs 为正文时直接渲染（仅管理端可写，XSS 风险已接受） -->
      <div
        v-else-if="hasApiDocs"
        class="api-docs-content rounded-xl border border-gray-200 bg-white px-5 py-6 shadow-sm sm:px-8 sm:py-8 dark:border-dark-700 dark:bg-dark-900"
        v-html="sanitizedApiDocs"
      ></div>

      <!-- 空态：管理端尚未配置接口文档 -->
      <div
        v-else
        class="flex flex-col items-center justify-center gap-3 rounded-xl border border-dashed border-gray-300 bg-white px-6 py-20 text-center dark:border-dark-700 dark:bg-dark-900"
      >
        <Icon name="book" size="lg" class="text-gray-300 dark:text-dark-600" />
        <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('apiDocs.emptyTitle') }}
        </p>
        <p class="text-xs text-gray-500 dark:text-dark-400">
          {{ t('apiDocs.emptyHint') }}
        </p>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeHtml } from '@/utils/sanitize'
import { useAppStore } from '@/stores/app'
import {
  API_DOCS_AGENT_PAGE_PREFIX,
  API_DOCS_PAGE_TEXT,
  API_DOCS_PAGE_VIDEO,
  filterApiDocsForPage,
  isApiDocsUrl,
  parseApiDocsAgents,
} from '@/utils/apiDocs'

// 页面 key 由路由映射进来（/api-docs/text、/api-docs/video、/api-docs/agent/:slug）。
// 用 props 而不是 useRoute：组件不依赖路由实例，独立挂载也能渲染。
const props = withDefaults(defineProps<{ pageKey?: string }>(), {
  pageKey: API_DOCS_PAGE_TEXT,
})

const { t } = useI18n()
const appStore = useAppStore()

const apiDocs = computed(() => appStore.cachedPublicSettings?.api_docs || '')

// 同一份 api_docs 按页分块：文本对话 / 视频生成 / 各「接入 Agent」页。
// 未标记的旧文档会原样返回（全文显示），见 utils/apiDocs.ts 的约定。
const visibleApiDocs = computed(() => filterApiDocsForPage(apiDocs.value, props.pageKey))
const sanitizedApiDocs = computed(() => sanitizeHtml(visibleApiDocs.value))
const hasApiDocs = computed(() => visibleApiDocs.value.trim().length > 0)

// 与首页 home_content 同口径：仅 http(s) 才当 URL 走 iframe，其余按 HTML 渲染。
// URL 模式下分块不生效 —— 所有页面都是同一个外链 iframe。
const isApiDocsUrlMode = computed(() => isApiDocsUrl(apiDocs.value))

const agentSlug = computed(() =>
  props.pageKey.startsWith(API_DOCS_AGENT_PAGE_PREFIX)
    ? props.pageKey.slice(API_DOCS_AGENT_PAGE_PREFIX.length)
    : '',
)

const pageAgent = computed(() => {
  if (!agentSlug.value) return null
  return parseApiDocsAgents(apiDocs.value).find((agent) => agent.slug === agentSlug.value) || null
})

const pageTitle = computed(() => {
  if (agentSlug.value) {
    const name = pageAgent.value?.title || agentSlug.value
    return `${t('apiDocs.pageAgentTitle')} · ${name}`
  }
  if (props.pageKey === API_DOCS_PAGE_VIDEO) return t('apiDocs.pageVideoTitle')
  return t('apiDocs.pageTextTitle')
})

const pageDescription = computed(() => {
  if (agentSlug.value) return t('apiDocs.pageAgentDesc')
  if (props.pageKey === API_DOCS_PAGE_VIDEO) return t('apiDocs.pageVideoDesc')
  return t('apiDocs.pageTextDesc')
})

onMounted(() => {
  // 直链进入本页时公开设置可能尚未加载（__APP_CONFIG__ 注入缺失场景）时兜底拉一次。
  if (!appStore.publicSettingsLoaded) {
    void appStore.fetchPublicSettings()
  }
})
</script>

<style scoped>
/* 管理端写入的富文本排版基线，避免裸标签默认样式过于拥挤 */
.api-docs-content :deep(h1) {
  margin: 1.25rem 0 0.75rem;
  font-size: 1.5rem;
  line-height: 2rem;
  font-weight: 700;
}

.api-docs-content :deep(h2) {
  margin: 1.25rem 0 0.625rem;
  font-size: 1.25rem;
  line-height: 1.75rem;
  font-weight: 600;
}

.api-docs-content :deep(h3) {
  margin: 1rem 0 0.5rem;
  font-size: 1.0625rem;
  line-height: 1.5rem;
  font-weight: 600;
}

/* 「接入 Agent」页把工具手册的 ## 降为 h3、### 降为 h4（见 DEVLOG「进行中」条目），
   所以这里必须补一层 h4 样式，否则手册的四级标题会退化成正文大小 */
.api-docs-content :deep(h4) {
  margin: 0.875rem 0 0.375rem;
  font-size: 1rem;
  line-height: 1.375rem;
  font-weight: 600;
}

.api-docs-content :deep(p) {
  margin: 0.625rem 0;
  line-height: 1.75;
}

.api-docs-content :deep(ul),
.api-docs-content :deep(ol) {
  margin: 0.625rem 0;
  padding-left: 1.5rem;
  line-height: 1.75;
}

.api-docs-content :deep(ul) {
  list-style: disc;
}

.api-docs-content :deep(ol) {
  list-style: decimal;
}

.api-docs-content :deep(a) {
  color: var(--color-primary-600, #2563eb);
  text-decoration: underline;
}

.api-docs-content :deep(code) {
  border-radius: 0.25rem;
  background-color: rgb(243 244 246);
  padding: 0.125rem 0.375rem;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.875em;
}

.api-docs-content :deep(pre) {
  margin: 0.75rem 0;
  overflow-x: auto;
  border-radius: 0.5rem;
  border: 1px solid rgb(229 231 235);
  background-color: rgb(255 255 255);
  padding: 1rem;
  color: rgb(31 41 55);
}

.api-docs-content :deep(pre code) {
  background-color: transparent;
  padding: 0;
  color: inherit;
}

.api-docs-content :deep(table) {
  margin: 0.75rem 0;
  width: 100%;
  border-collapse: collapse;
}

.api-docs-content :deep(th),
.api-docs-content :deep(td) {
  border: 1px solid rgb(229 231 235);
  padding: 0.5rem 0.75rem;
  text-align: left;
}

.api-docs-content :deep(blockquote) {
  margin: 0.75rem 0;
  border-left: 4px solid rgb(209 213 219);
  padding-left: 0.875rem;
  color: rgb(75 85 99);
}

:global(.dark) .api-docs-content :deep(code) {
  background-color: rgb(31 41 55);
}

:global(.dark) .api-docs-content :deep(th),
:global(.dark) .api-docs-content :deep(td) {
  border-color: rgb(55 65 81);
}

:global(.dark) .api-docs-content :deep(blockquote) {
  border-left-color: rgb(55 65 81);
  color: rgb(156 163 175);
}
</style>
