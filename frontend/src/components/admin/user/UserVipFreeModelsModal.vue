<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.vipFreeModels.title')"
    width="wide"
    @close="$emit('close')"
  >
    <div v-if="user" class="space-y-3">
      <p class="text-sm text-gray-600 dark:text-gray-400">
        {{ t('admin.users.vipFreeModels.subtitle', { email: user.email }) }}
      </p>

      <div
        class="rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs leading-relaxed text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-200"
      >
        {{ t('admin.users.vipFreeModels.grantNotice') }}
      </div>

      <div v-if="loading" class="py-10 text-center text-gray-500">{{ t('common.loading') }}</div>
      <template v-else>
        <!-- 全部模型免单：等价于清单里单独一条 *，覆盖以后新上架的模型 -->
        <label
          class="flex cursor-pointer items-start gap-2 rounded-lg border px-3 py-2"
          :class="allFree
            ? 'border-amber-300 bg-amber-50 dark:border-amber-500/40 dark:bg-amber-500/10'
            : 'border-gray-200 dark:border-dark-700'"
        >
          <input
            v-model="allFree"
            type="checkbox"
            class="mt-0.5 h-4 w-4 rounded border-gray-300 text-amber-600 focus:ring-amber-500"
          />
          <span class="text-xs leading-relaxed">
            <span class="font-medium text-gray-900 dark:text-white">
              {{ t('admin.users.vipFreeModels.allFreeLabel') }}
            </span>
            <span class="ml-1 text-gray-500 dark:text-gray-400">
              {{ t('admin.users.vipFreeModels.allFreeHint') }}
            </span>
          </span>
        </label>

        <template v-if="!allFree">
          <!-- 搜索 + 批量操作 -->
          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model="keyword"
              type="text"
              class="input h-9 flex-1 min-w-[12rem] text-sm"
              :placeholder="t('admin.users.vipFreeModels.searchPlaceholder')"
              spellcheck="false"
            />
            <button
              type="button"
              class="text-xs text-primary-600 hover:underline disabled:opacity-40 dark:text-primary-400"
              :disabled="visibleModels.length === 0"
              @click="selectVisible"
            >
              {{ t('admin.users.vipFreeModels.selectAllVisible') }}
            </button>
            <button
              type="button"
              class="text-xs text-gray-500 hover:underline disabled:opacity-40 dark:text-gray-400"
              :disabled="selectedSet.size === 0"
              @click="clearAll"
            >
              {{ t('admin.users.vipFreeModels.clearAll') }}
            </button>
            <span class="ml-auto text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.users.vipFreeModels.selectedCount', { count: selectedSet.size }) }}
            </span>
          </div>

          <!-- 模型勾选列表 -->
          <div
            v-if="visibleModels.length > 0"
            class="max-h-72 overflow-y-auto rounded-lg border border-gray-200 dark:border-dark-700"
          >
            <ul class="divide-y divide-gray-100 dark:divide-dark-700">
              <li
                v-for="m in visibleModels"
                :key="m"
                class="flex cursor-pointer items-center gap-2.5 px-3 py-1.5 hover:bg-gray-50 dark:hover:bg-dark-800"
                @click="toggle(m)"
              >
                <input
                  type="checkbox"
                  :checked="selectedSet.has(m)"
                  class="h-4 w-4 shrink-0 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                  @click.stop="toggle(m)"
                />
                <span class="truncate font-mono text-sm text-gray-900 dark:text-white">{{ m }}</span>
                <span
                  v-if="staleSet.has(m)"
                  class="ml-auto shrink-0 rounded bg-amber-100 px-1.5 py-0.5 text-[11px] text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
                >
                  {{ t('admin.users.vipFreeModels.staleBadge') }}
                </span>
              </li>
            </ul>
          </div>
          <div
            v-else
            class="rounded-lg border border-dashed border-gray-300 px-3 py-6 text-center text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400"
          >
            {{ keyword
              ? t('admin.users.vipFreeModels.noMatch')
              : t('admin.users.vipFreeModels.emptyCandidates') }}
          </div>

          <!-- 已选模型（可单个移除） -->
          <div v-if="selectedModels.length > 0" class="flex flex-wrap gap-1.5">
            <button
              v-for="m in selectedModels"
              :key="m"
              type="button"
              class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-1.5 py-0.5 font-mono text-xs text-gray-700 hover:bg-red-50 hover:text-red-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-red-500/15 dark:hover:text-red-300"
              :title="t('admin.users.vipFreeModels.removeHint')"
              @click="toggle(m)"
            >
              {{ m }}
              <span aria-hidden="true">×</span>
            </button>
          </div>

          <!-- 兜底：清单取不到或需要前缀通配时展开 -->
          <details class="text-xs">
            <summary class="cursor-pointer text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200">
              {{ t('admin.users.vipFreeModels.advancedToggle') }}
            </summary>
            <div class="mt-2">
              <textarea
                v-model="manualDraft"
                rows="3"
                class="input font-mono text-sm"
                :placeholder="t('admin.users.vipFreeModels.placeholder')"
                spellcheck="false"
              ></textarea>
              <p class="mt-1 text-gray-500 dark:text-gray-400">
                {{ t('admin.users.vipFreeModels.editorHint') }}
              </p>
            </div>
          </details>
        </template>

        <p
          v-if="containsWildcardAll"
          class="text-xs font-medium text-red-600 dark:text-red-400"
        >
          {{ t('admin.users.vipFreeModels.wildcardAllWarning') }}
        </p>
      </template>
    </div>
    <template #footer>
      <div class="flex items-center justify-between gap-3">
        <span class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.users.vipFreeModels.finalCount', { count: finalModels.length }) }}
        </span>
        <div class="flex gap-3">
          <button type="button" class="btn btn-secondary" @click="$emit('close')">
            {{ t('admin.users.vipFreeModels.cancel') }}
          </button>
          <button
            type="button"
            class="btn btn-primary"
            :disabled="submitting || loading"
            @click="onSave"
          >
            {{ submitting ? t('admin.users.vipFreeModels.saving') : t('admin.users.vipFreeModels.save') }}
          </button>
        </div>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminUser } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ show: boolean; user: AdminUser | null }>()
const emit = defineEmits(['close', 'success'])

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const submitting = ref(false)

/** 平台在架模型名（后端聚合渠道定价 / 分组定价 / 分组白名单 / 聚合路由） */
const candidates = ref<string[]>([])
/** 已勾选的模型（小写，与后端存储口径一致） */
const selected = ref<string[]>([])
/** 全部模型免单开关（保存为单独的 `*`） */
const allFree = ref(false)
/** 搜索关键字 */
const keyword = ref('')
/** 高级区手动补充的原始文本（保留前缀通配能力） */
const manualDraft = ref('')

const normalize = (raw: string) => raw.trim().toLowerCase()

/** 手动区解析：空白 / 逗号 / 分号都算分隔符 */
const manualModels = computed<string[]>(() => {
  const seen = new Set<string>()
  for (const raw of manualDraft.value.split(/[\s,，;；]+/)) {
    const name = normalize(raw)
    if (name && !seen.has(name)) seen.add(name)
  }
  return [...seen]
})

const selectedSet = computed(() => new Set(selected.value))

/** 已配置但不在在架清单里的模型（渠道改名/下架后仍要能看见，否则一保存就静默丢失） */
const staleModels = computed<string[]>(() => {
  const known = new Set(candidates.value)
  return selected.value.filter((m) => !known.has(m))
})
const staleSet = computed(() => new Set(staleModels.value))

/** 列表展示口径：失效项置顶（带角标），其后是在架模型 */
const displayModels = computed<string[]>(() => [...staleModels.value, ...candidates.value])

const visibleModels = computed<string[]>(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return displayModels.value
  return displayModels.value.filter((m) => m.includes(kw))
})

const selectedModels = computed(() => [...selected.value].sort())

/** 最终提交清单：全部免单 -> `*`；否则勾选 + 手动补充 */
const finalModels = computed<string[]>(() => {
  if (allFree.value) return ['*']
  const seen = new Set<string>()
  for (const m of [...selected.value, ...manualModels.value]) {
    if (m && !seen.has(m)) seen.add(m)
  }
  return [...seen]
})

/** 清单里出现单独的 `*`（来自手动补充）时的告警 */
const containsWildcardAll = computed(() => !allFree.value && manualModels.value.includes('*'))

function toggle(model: string) {
  const next = new Set(selected.value)
  if (next.has(model)) next.delete(model)
  else next.add(model)
  selected.value = [...next]
}

/** 全选「当前筛选结果」，避免误把几百个模型一次性勾上时无法预期 */
function selectVisible() {
  const next = new Set(selected.value)
  for (const m of visibleModels.value) next.add(m)
  selected.value = [...next]
}

function clearAll() {
  selected.value = []
}

async function load() {
  if (!props.user) return
  loading.value = true
  keyword.value = ''
  manualDraft.value = ''
  try {
    const data = await adminAPI.users.getVipFreeModels(props.user.id)
    const configured = (data.models || []).map(normalize).filter(Boolean)
    // 单独的 `*` 用开关表达，不塞进勾选列表
    allFree.value = configured.includes('*')
    selected.value = allFree.value ? [] : configured
    candidates.value = (data.available_models || []).map(normalize).filter(Boolean)
    if (!allFree.value && configured.length === 0) selected.value = []
  } catch (e: any) {
    appStore.showError(e?.response?.data?.message || t('admin.users.vipFreeModels.loadFailed'))
    allFree.value = false
    selected.value = []
    candidates.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => props.show,
  (s) => {
    if (s && props.user) load()
  }
)

async function onSave() {
  if (!props.user) return
  submitting.value = true
  try {
    await adminAPI.users.updateVipFreeModels(props.user.id, finalModels.value)
    appStore.showSuccess(t('admin.users.vipFreeModels.updateSuccess'))
    emit('success')
    emit('close')
  } catch (e: any) {
    appStore.showError(e?.response?.data?.message || t('admin.users.vipFreeModels.updateFailed'))
  } finally {
    submitting.value = false
  }
}
</script>
