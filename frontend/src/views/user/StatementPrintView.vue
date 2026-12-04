<template>
  <div class="min-h-screen bg-white px-6 py-8 text-gray-900">
    <div v-if="loading" class="flex h-64 items-center justify-center text-sm text-gray-500">加载中…</div>

    <div v-else-if="!statement" class="flex h-64 flex-col items-center justify-center gap-3 text-sm text-gray-500">
      <span>对账单加载失败</span>
      <button class="rounded border border-gray-300 px-3 py-1.5 text-xs" @click="load">重试</button>
    </div>

    <div v-else class="mx-auto max-w-3xl">
      <!-- 抬头 -->
      <div class="flex items-start justify-between border-b-2 border-gray-900 pb-4">
        <div>
          <h1 class="text-2xl font-bold tracking-wide">对账单</h1>
          <p class="mt-1 text-sm text-gray-600">
            账期 {{ statement.period_label }}（{{ statement.timezone }}）
          </p>
        </div>
        <div class="text-right text-xs text-gray-500">
          <div class="text-sm font-medium text-gray-900">{{ siteName }}</div>
          <div class="mt-1">生成时间：{{ generatedAt }}</div>
          <div class="mt-0.5">账户：{{ email }}</div>
        </div>
      </div>

      <!-- 对账公式 -->
      <section class="mt-4">
        <h2 class="text-sm font-semibold text-gray-900">对账公式</h2>
        <div class="mt-2 flex flex-wrap items-center gap-x-2 gap-y-1 rounded border border-gray-300 px-3 py-2 text-sm">
          <span>期初 <b>{{ money(statement.opening_balance) }}</b></span>
          <span class="text-gray-400">+</span>
          <span>入账 <b>{{ money(statement.income) }}</b></span>
          <span class="text-gray-400">−</span>
          <span>出账 <b>{{ money(statement.expense) }}</b></span>
          <span class="text-gray-400">−</span>
          <span>消费 <b>{{ money(statement.consume) }}</b></span>
          <span class="text-gray-400">{{ statement.frozen_net < 0 ? '−' : '+' }}</span>
          <span>冻结净额 <b>{{ money(Math.abs(statement.frozen_net)) }}</b></span>
          <span class="text-gray-400">=</span>
          <span>期末 <b>{{ money(statement.closing_balance) }}</b></span>
        </div>
      </section>

      <!-- 汇总 -->
      <section class="mt-4">
        <h2 class="text-sm font-semibold text-gray-900">账期汇总</h2>
        <table class="mt-2 w-full border-collapse text-xs">
          <tbody>
            <tr v-for="row in summaryRows" :key="row.label" class="border-b border-gray-200">
              <td class="w-1/2 py-1.5 text-gray-600">{{ row.label }}</td>
              <td class="py-1.5 text-right font-medium tabular-nums">{{ row.value }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- 按类型 -->
      <section v-if="statement.by_kind.length > 0" class="mt-4">
        <h2 class="text-sm font-semibold text-gray-900">按类型汇总</h2>
        <table class="mt-2 w-full border-collapse text-xs">
          <thead>
            <tr class="border-b border-gray-300 text-left text-xs text-gray-500">
              <th class="py-1.5 font-medium">类型</th>
              <th class="py-1.5 font-medium">账务大类</th>
              <th class="py-1.5 text-right font-medium">笔数</th>
              <th class="py-1.5 text-right font-medium">金额</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in statement.by_kind" :key="item.kind" class="border-b border-gray-200">
              <td class="py-1.5">{{ item.kind_label }}</td>
              <td class="py-1.5">{{ t('billing.categories.' + item.category, item.category) }}</td>
              <td class="py-1.5 text-right tabular-nums">{{ formatNumberLocaleString(item.count) }}</td>
              <td class="py-1.5 text-right tabular-nums">{{ money(item.amount) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- 按模型 -->
      <section v-if="statement.by_model.length > 0" class="mt-4">
        <h2 class="text-sm font-semibold text-gray-900">按模型消费</h2>
        <table class="mt-2 w-full border-collapse text-xs">
          <thead>
            <tr class="border-b border-gray-300 text-left text-xs text-gray-500">
              <th class="py-1.5 font-medium">模型</th>
              <th class="py-1.5 text-right font-medium">请求数</th>
              <th class="py-1.5 text-right font-medium">实付金额</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in statement.by_model" :key="item.label" class="border-b border-gray-200">
              <td class="py-1.5">{{ item.label }}</td>
              <td class="py-1.5 text-right tabular-nums">{{ formatNumberLocaleString(item.requests) }}</td>
              <td class="py-1.5 text-right tabular-nums">{{ money(item.actual_cost) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <!-- 脚注 -->
      <div class="mt-8 border-t border-gray-200 pt-3 text-xs text-gray-400">
        <p>{{ coverageNote }}</p>
        <p class="mt-1">金额口径：用户实付（USD）。账期按北京时间自然月切分。</p>
      </div>
    </div>

    <!-- 打印按钮（不打印自身） -->
    <div class="fixed right-6 top-6 flex gap-2 print:hidden">
      <button class="rounded bg-gray-900 px-3 py-1.5 text-xs font-medium text-white" @click="doPrint">打印 / 另存为 PDF</button>
      <button class="rounded border border-gray-300 px-3 py-1.5 text-xs" @click="close">关闭</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { billingAPI } from '@/api/billing'
import type { BillStatement } from '@/api/billing'
import { useAppStore, useAuthStore } from '@/stores'
import { formatCurrency, formatNumberLocaleString, formatDateTime } from '@/utils/format'

const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const statement = ref<BillStatement | null>(null)
const loading = ref(true)
const generatedAt = ref('')
const email = ref('')

const siteName = computed(() => appStore.siteName || 'SmartToken Foundry')

function money(v: number | null | undefined): string {
  return formatCurrency(Number(v ?? 0), 'CNY')
}

const summaryRows = computed(() => {
  const s = statement.value
  if (!s) return []
  return [
    { label: '期初余额', value: money(s.opening_balance) },
    { label: '本期入账', value: money(s.income) },
    { label: '本期出账', value: money(s.expense) },
    { label: '本期消费', value: money(s.consume) },
    { label: '期末余额', value: money(s.closing_balance) },
    { label: '当前余额', value: money(s.current_balance) },
    { label: '请求数', value: formatNumberLocaleString(s.requests) },
    { label: '输入 Token', value: formatNumberLocaleString(s.input_tokens) },
    { label: '输出 Token', value: formatNumberLocaleString(s.output_tokens) },
    { label: '缓存写 Token', value: formatNumberLocaleString(s.cache_creation_tokens) },
    { label: '缓存读 Token', value: formatNumberLocaleString(s.cache_read_tokens) },
  ]
})

const coverageNote = computed(() => {
  const s = statement.value
  if (!s) return ''
  return s.coverage_complete
    ? '本账期数据覆盖完整。'
    : '提示：本账期消费流水或余额流水覆盖不完整（历史消费流水自账单功能上线起记录），以上金额仅供参考。'
})

async function load() {
  loading.value = true
  const period = String(route.query.period || '')
  try {
    const res = await billingAPI.getStatement(period ? { period } : {})
    statement.value = res.data
    document.title = `对账单_${statement.value.period_label}`
  } catch {
    statement.value = null
  } finally {
    loading.value = false
  }
}

function doPrint() {
  window.print()
}

function close() {
  window.close()
}

onMounted(async () => {
  generatedAt.value = formatDateTime(new Date().toISOString()) || ''
  email.value = authStore.user?.email || ''
  await load()
  if (statement.value) {
    // 等布局稳定后唤起打印窗口（用户可另存为 PDF）
    setTimeout(() => window.print(), 400)
  }
})
</script>

<style>
@media print {
  @page {
    margin: 16mm;
  }
  body {
    background: #fff !important;
  }
}
</style>
