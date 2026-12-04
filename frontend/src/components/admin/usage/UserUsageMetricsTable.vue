<template>
  <!-- 管理端仪表盘「最近使用」区块：按用户的全区间聚合表（替换原用户用量趋势折线图） -->
  <div>
    <div v-if="loading" class="py-12 text-center">
      <LoadingSpinner />
    </div>

    <div
      v-else-if="items.length === 0"
      class="py-10 text-center text-sm text-gray-400 dark:text-dark-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>

    <div v-else class="overflow-x-auto">
      <table class="w-full min-w-max divide-y divide-gray-200 dark:divide-dark-700">
        <thead class="bg-gray-50 dark:bg-dark-800">
          <tr>
            <th class="w-14 px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">#</th>
            <th class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsUser') }}
            </th>
            <th class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsRequests') }}
            </th>
            <th class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsTokens') }}
            </th>
            <th class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsPeakRpm') }}
            </th>
            <th class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsPeakTpm') }}
            </th>
            <th class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-dark-400">
              {{ t('admin.dashboard.userMetricsCost') }}
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-200 bg-white dark:divide-dark-700 dark:bg-dark-900">
          <tr
            v-for="(item, index) in items"
            :key="item.user_id"
            class="cursor-pointer transition-colors hover:bg-gray-50 dark:hover:bg-dark-700/40"
            :title="t('admin.dashboard.userMetricsHint')"
            @click="$emit('select-user', item.user_id, item.email)"
          >
            <td class="px-3 py-2">
              <span
                v-if="index < 3"
                class="inline-flex h-6 w-6 items-center justify-center rounded-full text-xs font-semibold"
                :class="RANK_BADGE_CLASSES[index]"
              >{{ index + 1 }}</span>
              <span v-else class="inline-block w-6 text-center text-sm tabular-nums text-gray-400">{{ index + 1 }}</span>
            </td>
            <td class="max-w-[260px] truncate px-3 py-2 text-xs font-medium text-gray-700 dark:text-gray-200" :title="item.username || item.email">
              {{ item.username || item.email || `User #${item.user_id}` }}
              <span class="ml-1 font-normal text-gray-400 dark:text-gray-500">#{{ item.user_id }}</span>
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-500 dark:text-dark-400">
              {{ item.requests.toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium tabular-nums text-gray-900 dark:text-gray-100">
              {{ fmtTokens(item.tokens) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-500 dark:text-dark-400">
              {{ (item.peak_rpm ?? 0).toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-500 dark:text-dark-400">
              {{ (item.peak_tpm ?? 0).toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs font-medium tabular-nums text-green-600 dark:text-green-400">
              ¥{{ fmtCost(item.actual_cost) }}
            </td>
          </tr>

          <!-- 合计 / 峰值：请求数、tokens、费用求和；两列峰值取最大值（峰值不可相加） -->
          <tr class="bg-gray-50 font-medium dark:bg-dark-800">
            <td colspan="2" class="px-3 py-2 text-xs text-gray-700 dark:text-gray-200">
              {{ t('admin.dashboard.userMetricsTotal') }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-900 dark:text-gray-100">
              {{ totals.requests.toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-900 dark:text-gray-100">
              {{ fmtTokens(totals.tokens) }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-900 dark:text-gray-100">
              {{ totals.peakRpm.toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-gray-900 dark:text-gray-100">
              {{ totals.peakTpm.toLocaleString() }}
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-right text-xs tabular-nums text-green-600 dark:text-green-400">
              ¥{{ fmtCost(totals.actualCost) }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatCompactNumber, formatCostFixed } from '@/utils/format'
import type { UserSpendingRankingItem } from '@/types'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'

const props = defineProps<{
  items: UserSpendingRankingItem[]
  loading: boolean
}>()

defineEmits<{ (e: 'select-user', userId: number, email: string): void }>()

const { t } = useI18n()

// 前三名金/银/铜徽章（与用量页用户排行保持一致）
const RANK_BADGE_CLASSES = [
  'bg-amber-100 text-amber-700 dark:bg-amber-500/20 dark:text-amber-400',
  'bg-gray-200 text-gray-600 dark:bg-gray-500/20 dark:text-gray-300',
  'bg-orange-100 text-orange-700 dark:bg-orange-500/20 dark:text-orange-400'
]

const fmtTokens = (v: number) => formatCompactNumber(v)
const fmtCost = (v: number) => formatCostFixed(v, 4)

// 合计行由「当前显示的这些行」自算，保证行内可加；峰值取最大而非求和
const totals = computed(() => ({
  requests: props.items.reduce((sum, i) => sum + (i.requests ?? 0), 0),
  tokens: props.items.reduce((sum, i) => sum + (i.tokens ?? 0), 0),
  actualCost: props.items.reduce((sum, i) => sum + (i.actual_cost ?? 0), 0),
  peakRpm: props.items.reduce((max, i) => Math.max(max, i.peak_rpm ?? 0), 0),
  peakTpm: props.items.reduce((max, i) => Math.max(max, i.peak_tpm ?? 0), 0)
}))
</script>
