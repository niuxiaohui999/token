<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="card p-3">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('agent.pricing.hint') }}</span>
          <!-- 代理商倍率由管理员在「代理商管理」里设，代理商只读 -->
          <span class="rounded bg-amber-50 px-1.5 py-0.5 text-xs text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
            {{ t('agent.pricing.agentMultiplierShort', { m: formatMult(agentMultiplier) }) }}
          </span>
          <button
            type="button"
            class="ml-auto rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
            :disabled="saving"
            @click="saveAll"
          >
            {{ t('agent.pricing.save') }}
          </button>
        </div>
      </div>

      <LoadingSpinner v-if="loading" class="py-12" />
      <EmptyState v-else-if="rows.length === 0" :title="t('agent.pricing.noEntries')" class="py-10" />

      <div v-else class="card overflow-x-auto">
        <table class="w-full text-sm">
          <thead>
            <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
              <th class="px-4 py-2 font-medium">{{ t('agent.pricing.modelsCol') }}</th>
              <th class="px-4 py-2 text-right font-medium">{{ t('agent.pricing.stdPrice') }}</th>
              <th class="px-4 py-2 text-right font-medium">{{ t('agent.pricing.saleMultiplier') }}</th>
              <th class="px-4 py-2 text-right font-medium">{{ t('agent.pricing.salePrice') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in rows"
              :key="r.key"
              class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
            >
              <td class="max-w-[260px] px-4 py-2 text-xs text-gray-800 dark:text-gray-200">
                <span class="block truncate" :title="(r.entry.models ?? []).join(', ')">{{ (r.entry.models ?? []).join(', ') }}</span>
              </td>
              <!-- 标准价（= 代理商成本价）：定价管理的标准价 × 条目成本倍率 × 代理商倍率（管理员配置，只读） -->
              <td class="px-4 py-2 text-right tabular-nums font-medium text-gray-800 dark:text-gray-200">
                ¥{{ standardPrice(r.entry, 'input_price') }} / ¥{{ standardPrice(r.entry, 'output_price') }}
              </td>
              <td class="px-4 py-2 text-right">
                <input
                  v-model="saleDraft[r.key]"
                  type="number"
                  step="0.05"
                  min="0"
                  class="w-24 rounded-md border border-gray-200 px-2 py-1 text-right text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                />
              </td>
              <!-- 销售价 = 标准价 × 销售倍率（你的用户实付 / 模型广场展示价） -->
              <td class="px-4 py-2 text-right tabular-nums font-medium text-gray-900 dark:text-gray-100">
                ¥{{ salePrice(r.entry, r.key, 'input_price') }} / ¥{{ salePrice(r.entry, r.key, 'output_price') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import { useAppStore } from '@/stores/app'
import { perTokenToMTok } from '@/components/admin/channel/types'
import {
  getAgentGroups,
  updateAgentGroupModelPricing,
  type AgentGroupRef,
  type AgentModelPricingEntry,
} from '@/api/agent'

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const saving = ref(false)
const groups = ref<AgentGroupRef[]>([])

/**
 * 平铺的逐模型行：**不按分组分区**，一个模型一行。
 *
 * 分组只作为定位条目的内部坐标（保存时必须回到它归属的那个分组），界面上不再呈现。
 * 计费与写库口径完全不变：仍是分组的 `model_pricing[].agent_sale_multiplier`。
 */
const rows = computed(() =>
  groups.value.flatMap((g) =>
    (g.model_pricing ?? []).map((entry, idx) => ({
      key: `${g.group_id}:${idx}`,
      groupId: g.group_id,
      entry,
    })),
  ),
)

/** 逐行销售倍率草稿（行键 → 字符串，便于输入框编辑） */
const saleDraft = reactive<Record<string, string>>({})

const formatMult = (v: number) => `×${Number(v).toFixed(2)}`

/**
 * 单价基准（¥/MTok）：库里存的是 per-token，管理端「定价管理」按 ¥/MTok 展示，
 * 本页与它同一口径，否则同一个模型两页显示两个数（差 1e6 倍）。
 */
const toMTok = (price: number | null | undefined) => perTokenToMTok(price ?? null)

/** 条目成本倍率（管理端配的），未配置按 1 计 —— 与计费侧同一判据 */
const entryCostMultiplier = (e: AgentModelPricingEntry) =>
  e.cost_multiplier != null && e.cost_multiplier > 0 ? e.cost_multiplier : 1

/** 代理商倍率（管理员设的，对同一代理商是一个值），未配置按 1 计 */
const agentMultiplier = computed(() => {
  for (const g of groups.value) {
    if (g.agent_cost_multiplier != null && g.agent_cost_multiplier > 0) return g.agent_cost_multiplier
  }
  return 1
})

/** 标准价（= 代理商成本价）= 定价管理的标准价 × 条目成本倍率 × 代理商倍率（¥/MTok，只读） */
const standardPrice = (e: AgentModelPricingEntry, field: 'input_price' | 'output_price') => {
  const base = toMTok(e[field])
  if (base == null) return '-'
  return (base * entryCostMultiplier(e) * agentMultiplier.value).toFixed(4)
}

/** 销售价 = 标准价 × 代理商销售倍率（¥/MTok）；留空时按 1 计（= 标准价） */
const salePrice = (e: AgentModelPricingEntry, key: string, field: 'input_price' | 'output_price') => {
  const base = toMTok(e[field])
  if (base == null) return '-'
  // 🔴 v-model 绑 type="number" 时值可能被 Vue 转成 number，必须 String() 后再 trim
  const raw = String(saleDraft[key] ?? '').trim()
  const m = raw === '' ? 1 : Number(raw)
  const factor = entryCostMultiplier(e) * agentMultiplier.value
  if (!Number.isFinite(m)) return (base * factor).toFixed(4)
  return (base * factor * m).toFixed(4)
}

const fillDrafts = (list: AgentGroupRef[]) => {
  for (const key of Object.keys(saleDraft)) delete saleDraft[key]
  for (const g of list) {
    ;(g.model_pricing ?? []).forEach((e, idx) => {
      // 2026-10-10 拆分：本页填的是**代理商销售倍率**（agent_sale_multiplier），
      // 与管理员配的平台销售倍率（sale_multiplier）各走各的链、互不影响。
      const own = e.agent_sale_multiplier != null ? e.agent_sale_multiplier : e.sale_multiplier
      saleDraft[`${g.group_id}:${idx}`] = own != null ? String(own) : ''
    })
  }
}

const load = async () => {
  loading.value = true
  try {
    groups.value = await getAgentGroups()
    fillDrafts(groups.value)
  } catch (error) {
    console.error('Failed to load agent groups:', error)
    appStore.showError(t('agent.loadFailed'))
  } finally {
    loading.value = false
  }
}

/**
 * 保存：仍按**分组**逐个提交（接口不变）；只提交代理商销售倍率
 * （agent_sale_multiplier），标准价/成本倍率/平台销售倍率一律不动。
 * 界面上是一次「保存」，底下是每个有定价行的分组各发一次请求。
 */
const saveAll = async () => {
  saving.value = true
  try {
    for (const g of groups.value) {
      const entries = g.model_pricing ?? []
      if (entries.length === 0) continue
      const overrides = entries.map((e, idx) => {
        const raw = String(saleDraft[`${g.group_id}:${idx}`] ?? '').trim()
        const n = Number(raw)
        return {
          models: e.models ?? [],
          agent_sale_multiplier: raw !== '' && Number.isFinite(n) ? n : null,
        }
      })
      await updateAgentGroupModelPricing(g.group_id, overrides)
    }
    groups.value = await getAgentGroups()
    fillDrafts(groups.value)
    appStore.showSuccess(t('agent.pricing.saved'))
  } catch (error) {
    console.error('Failed to update pricing:', error)
    appStore.showError(t('agent.pricing.saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>
