<template>
  <AppLayout>
    <div class="space-y-3">
      <!-- 头部：标题 / 账期 / 导出 -->
      <div class="card p-3">
        <div class="flex flex-wrap items-end gap-3">
          <div class="min-w-0 flex-1">
            <h1 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('billing.title') }}</h1>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('billing.description') }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <label for="billing-period" class="text-sm text-gray-500 dark:text-gray-400">
              {{ t('billing.period') }}
            </label>
            <input
              id="billing-period"
              v-model="period"
              type="month"
              class="input w-40"
              :title="t('billing.periodHint')"
              @change="reloadActiveTab"
            />
            <button
              class="btn btn-secondary"
              :disabled="loading"
              :title="t('common.refresh')"
              @click="reloadActiveTab"
            >
              <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button class="btn btn-primary" :disabled="exporting" @click="handleExport">
              <Icon name="download" size="md" />
              <span class="ml-1">{{ exporting ? t('billing.exporting') : t('billing.exportCSV') }}</span>
            </button>
          </div>
        </div>
      </div>

      <!-- 标签页 -->
      <div class="card overflow-hidden">
        <div class="flex flex-wrap gap-1 border-b border-gray-200 p-2 dark:border-dark-700">
          <button
            v-for="tab in tabs"
            :key="tab.value"
            class="rounded-lg px-3 py-1.5 text-sm font-medium transition-colors"
            :class="activeTab === tab.value
              ? 'bg-primary-50 text-primary-700 dark:bg-primary-900/20 dark:text-primary-300'
              : 'text-gray-600 hover:bg-gray-50 dark:text-gray-300 dark:hover:bg-dark-800'"
            @click="switchTab(tab.value)"
          >
            {{ tab.label }}
          </button>
        </div>

        <!-- ── 对账单 ───────────────────────────────────────────── -->
        <div v-if="activeTab === 'statement'" class="space-y-3 p-4">
          <div class="flex items-center justify-between gap-3">
            <p class="text-xs text-gray-400 dark:text-dark-500">{{ t('billing.statement.printHint') }}</p>
            <button class="btn btn-secondary shrink-0" @click="openStatementPrint">
              <Icon name="download" size="md" />
              <span class="ml-1">{{ t('billing.statement.printPdf') }}</span>
            </button>
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard :title="t('billing.balance.opening')" :value="statement?.opening_balance ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.income')" :value="statement?.income ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.expense')" :value="statement?.expense ?? 0" :format-value="formatMoney" />
            <StatCard :title="t('billing.balance.consume')" :value="statement?.consume ?? 0" :format-value="formatMoney" />
          </div>

          <!-- 对账公式卡：把「期初+入账−出账−消费±冻结=期末」明示出来（借鉴百度云费用构成公式） -->
          <div class="rounded-xl border border-gray-200 p-4 dark:border-dark-700">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.formula.title') }}</div>
              <span
                class="inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium"
                :class="periodStatusClass"
              >{{ t(periodStatusLabel) }}</span>
            </div>
            <div class="mt-3 flex flex-wrap items-center gap-x-2 gap-y-2 text-sm">
              <template v-for="(part, idx) in formulaParts" :key="idx">
                <span v-if="part.op" class="text-base font-semibold text-gray-400 dark:text-dark-400">{{ part.op }}</span>
                <div class="rounded-lg bg-gray-50 px-3 py-1.5 text-center dark:bg-dark-800">
                  <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ part.label }}</div>
                  <div class="font-semibold text-gray-900 dark:text-white">
                    {{ part.value }}
                  </div>
                </div>
              </template>
              <span class="text-base font-semibold text-gray-400 dark:text-dark-400">=</span>
              <div class="rounded-lg bg-gray-50 px-3 py-1.5 text-center dark:bg-dark-800">
                <div class="text-[11px] text-gray-500 dark:text-gray-400">{{ t('billing.balance.closing') }}</div>
                <div class="font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.closing_balance ?? 0) }}</div>
              </div>
            </div>
            <p v-if="!formulaBalanced" class="mt-2 text-xs font-medium text-rose-600 dark:text-rose-400">
              {{ t('billing.formula.unbalanced') }}
            </p>
          </div>

          <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <div class="text-sm text-gray-600 dark:text-gray-300">{{ t('billing.balance.equation') }}</div>
              <div class="text-sm text-gray-500 dark:text-gray-400">{{ t('billing.period') }}: {{ statement?.period_label || period }}</div>
            </div>
            <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div>
                <div class="text-xs uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ t('billing.balance.current') }}</div>
                <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.current_balance ?? 0) }}</div>
              </div>
              <div>
                <div class="text-xs uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ t('billing.balance.frozenNet') }}</div>
                <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white" :title="t('billing.balance.frozenNote')">
                  {{ formatMoney(statement?.frozen_net ?? 0) }}
                </div>
              </div>
              <div>
                <div class="text-xs uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ t('billing.statement.requests') }}</div>
                <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatCount(statement?.requests ?? 0) }}</div>
              </div>
            </div>
            <p class="mt-3 text-xs text-gray-400 dark:text-dark-500">{{ t('billing.balance.frozenNote') }}</p>
          </div>

          <!-- 覆盖提示：余额流水与消费流水的覆盖起点是两件事，必须分开说 -->
          <div
            class="rounded-xl border p-3 text-sm"
            :class="statement?.coverage_complete
              ? 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-900/40 dark:bg-emerald-900/10 dark:text-emerald-300'
              : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-900/40 dark:bg-amber-900/10 dark:text-amber-300'"
          >
            <div class="font-medium">{{ t('billing.coverage.title') }}</div>
            <div class="mt-1 text-xs">
              <span v-if="statement?.ledger_since">{{ t('billing.coverage.since', { time: formatDateTimeText(statement?.ledger_since) }) }}</span>
              <span v-else>{{ t('billing.coverage.none') }}</span>
            </div>
            <div class="mt-1 text-xs">
              <span v-if="statement?.consume_ledger_since">{{ t('billing.coverage.consumeSince', { time: formatDateTimeText(statement?.consume_ledger_since) }) }}</span>
              <span v-else>{{ t('billing.coverage.consumeNone') }}</span>
            </div>
            <div v-if="statement?.coverage_complete" class="mt-1 text-xs">{{ t('billing.coverage.complete') }}</div>
            <template v-else>
              <div class="mt-2 text-xs font-medium">{{ t('billing.coverage.incomplete') }}</div>
              <ul class="mt-1 list-disc pl-4 text-xs">
                <li v-if="statement && !statement.balance_coverage_complete">{{ t('billing.coverage.balanceGap') }}</li>
                <li v-if="statement && !statement.consume_coverage_complete">{{ t('billing.coverage.consumeGap') }}</li>
              </ul>
            </template>
          </div>

          <!-- 按类型汇总 -->
          <div>
            <h2 class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.statement.byKind') }}</h2>
            <DataTable :columns="kindColumns" :data="statement?.by_kind ?? []" :loading="loading">
              <template #cell-amount="{ row }">
                <span :class="amountClass(row.amount)">{{ formatMoney(row.amount) }}</span>
              </template>
            </DataTable>
          </div>

          <!-- 按模型消费 -->
          <div>
            <h2 class="mb-2 text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.statement.byModel') }}</h2>
            <DataTable :columns="modelColumns" :data="statement?.by_model ?? []" :loading="loading">
              <template #cell-actual_cost="{ row }">
                <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
              </template>
            </DataTable>
          </div>

          <div class="rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
            <div class="text-xs uppercase tracking-wider text-gray-500 dark:text-dark-400">{{ t('billing.statement.tokens') }}</div>
            <div class="mt-2 grid grid-cols-2 gap-3 sm:grid-cols-5">
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.statement.requests') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatCount(statement?.requests ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.inputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.input_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.outputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.output_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheCreationTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.cache_creation_tokens ?? 0) }}</div></div>
              <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheReadTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(statement?.cache_read_tokens ?? 0) }}</div></div>
            </div>
          </div>
        </div>

        <!-- ── 流水账单 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'bills'" class="space-y-3 p-4">
          <p class="text-xs text-gray-400 dark:text-dark-500">{{ t('billing.bills.hint') }}</p>

          <DataTable :columns="billsColumns" :data="billRecords" :loading="loading">
            <template #cell-bill_no="{ row }">
              <span class="font-mono text-xs text-gray-700 dark:text-gray-300">{{ row.bill_no }}</span>
            </template>
            <template #cell-period="{ row }">
              <span class="text-xs text-gray-600 dark:text-gray-300">{{ row.day }} 00:00 ~ 23:59</span>
            </template>
            <template #cell-actual_cost="{ row }">
              <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
            </template>
            <template #cell-status_label="{ row }">
              <span
                class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium"
                :class="row.status === 'running'
                  ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/20 dark:text-blue-300'
                  : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300'"
              >
                <span class="h-1.5 w-1.5 rounded-full" :class="row.status === 'running' ? 'bg-blue-500' : 'bg-emerald-500'" />
                {{ row.status_label }}
              </span>
            </template>
            <template #cell-actions="{ row }">
              <button
                class="text-sm font-medium text-primary-600 hover:underline dark:text-primary-400"
                @click="billDetail = row"
              >{{ t('billing.bills.view') }}</button>
            </template>
          </DataTable>
        </div>

        <!-- ── 账户明细 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'ledger'" class="space-y-3 p-4">
          <!-- 本账期汇总（借鉴百度云收支明细表头汇总卡）：随顶部账期联动 -->
          <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.ledger.summary.income') }}</div>
              <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.income ?? 0) }}</div>
            </div>
            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.ledger.summary.expense') }}</div>
              <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.expense ?? 0) }}</div>
            </div>
            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.ledger.summary.consume') }}</div>
              <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.consume ?? 0) }}</div>
            </div>
            <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
              <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.ledger.summary.closing') }}</div>
              <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-white">{{ formatMoney(statement?.closing_balance ?? 0) }}</div>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="ledgerCategory" :options="categoryOptions" class="w-40" @change="reloadLedger" />
            <input
              v-model="ledgerKeyword"
              class="input w-56"
              type="search"
              :placeholder="t('billing.ledger.keywordPlaceholder')"
              @keyup.enter="reloadLedger"
            />
            <button class="btn btn-secondary" @click="reloadLedger">{{ t('common.search') }}</button>
          </div>

          <DataTable :columns="ledgerColumns" :data="ledgerItems" :loading="loading">
            <template #cell-amount="{ row }">
              <span :class="amountClass(row.amount)">{{ formatSignedMoney(row.amount) }}</span>
            </template>
            <template #cell-category="{ row }">
              <span class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
                {{ t('billing.categories.' + row.category, row.category) }}
              </span>
            </template>
            <template #cell-balance_after="{ row }">
              <span class="text-sm text-gray-700 dark:text-gray-300">{{ row.balance_after === null ? '—' : formatMoney(row.balance_after) }}</span>
            </template>
            <template #cell-created_at="{ row }">
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatDateTimeText(row.created_at) }}</span>
            </template>
          </DataTable>

          <Pagination
            v-if="ledgerPagination.total > 0"
            :page="ledgerPagination.page"
            :total="ledgerPagination.total"
            :page-size="ledgerPagination.page_size"
            @update:page="handleLedgerPageChange"
            @update:pageSize="handleLedgerPageSizeChange"
          />
        </div>

        <!-- ── 消费拆分 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'consume'" class="space-y-3 p-4">
          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="dimension" :options="dimensionOptions" class="w-44" @change="loadBreakdown" />
            <span class="text-xs text-gray-400 dark:text-dark-500">{{ t('billing.periodHint') }}</span>
          </div>

          <!-- 逐日账单（day_model）：按日期分组，组内按模型列用量与金额（对标计费项账单） -->
          <template v-if="dimension === 'day_model'">
            <div v-if="!loading && breakdownItems.length === 0" class="rounded-xl bg-gray-50 p-8 text-center text-sm text-gray-500 dark:bg-dark-800 dark:text-gray-400">
              {{ t('common.noData') }}
            </div>
            <div v-for="group in dailyGroupedBreakdown" :key="group.day" class="overflow-hidden rounded-xl border border-gray-200 dark:border-dark-700">
              <div class="flex flex-wrap items-center justify-between gap-2 bg-gray-50 px-3 py-2 dark:bg-dark-800">
                <div class="flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white">
                  <Icon name="calendar" size="sm" class="text-gray-400" />
                  {{ group.day }}
                </div>
                <div class="flex items-center gap-3 text-xs text-gray-500 dark:text-gray-400">
                  <span>{{ t('billing.breakdown.requests') }}: {{ formatCount(group.requests) }}</span>
                  <span>{{ t('billing.breakdown.actualCost') }}: <span class="font-semibold text-gray-900 dark:text-white">{{ formatMoney(group.cost) }}</span></span>
                </div>
              </div>
              <DataTable :columns="dailyModelColumns" :data="group.models">
                <template #cell-actual_cost="{ row }">
                  <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
                </template>
                <template #cell-input_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.input_tokens) }}</span></template>
                <template #cell-output_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.output_tokens) }}</span></template>
                <template #cell-cache_creation_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.cache_creation_tokens) }}</span></template>
                <template #cell-cache_read_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.cache_read_tokens) }}</span></template>
                <template #cell-requests="{ row }"><span class="text-sm">{{ formatCount(row.requests) }}</span></template>
              </DataTable>
            </div>
          </template>

          <DataTable v-else :columns="breakdownColumns" :data="breakdownItems" :loading="loading">
            <template #cell-actual_cost="{ row }">
              <span class="font-medium text-gray-900 dark:text-white">{{ formatMoney(row.actual_cost) }}</span>
            </template>
            <template #cell-input_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.input_tokens) }}</span></template>
            <template #cell-output_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.output_tokens) }}</span></template>
            <template #cell-cache_creation_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.cache_creation_tokens) }}</span></template>
            <template #cell-cache_read_tokens="{ row }"><span class="text-sm">{{ formatTokensK(row.cache_read_tokens) }}</span></template>
            <template #cell-requests="{ row }"><span class="text-sm">{{ formatCount(row.requests) }}</span></template>
          </DataTable>
        </div>

        <!-- ── 消费趋势 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'trend'" class="space-y-3 p-4">
          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="trendDimension" :options="trendDimensionOptions" class="w-32" @change="loadTrend" />
            <Select v-model="trendMetric" :options="trendMetricOptions" class="w-36" @change="loadTrend" />
            <Select v-model="trendGranularity" :options="trendGranularityOptions" class="w-32" @change="loadTrend" />
            <span class="text-xs text-gray-400 dark:text-dark-500">{{ trendRangeLabel }}</span>
          </div>

          <div class="card p-3">
            <div class="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h3 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('billing.trend.title') }}</h3>
                <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">{{ trendRangeLabel }} · {{ t('billing.trend.buckets', { count: trendPoints.length }) }}</p>
              </div>
              <div class="flex items-start gap-3 text-right">
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('dashboard.chartTotal') }}</div>
                  <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ trendSummary.total }}</div>
                </div>
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('dashboard.chartAvg') }}</div>
                  <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ trendSummary.avg }}</div>
                </div>
                <div>
                  <div class="text-[11px] text-gray-400">{{ t('dashboard.chartPeak') }}</div>
                  <div class="text-sm font-semibold text-gray-900 dark:text-white">{{ trendSummary.peak }}</div>
                </div>
              </div>
            </div>
            <div class="relative mt-3 h-52">
              <div v-if="trendLoading" class="flex h-full items-center justify-center"><LoadingSpinner /></div>
              <Bar v-else-if="trendChartData" :data="trendChartData" :options="trendChartOptions" />
              <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">
                {{ t('common.noData') }}
              </div>
            </div>
            <p class="mt-2 text-xs text-gray-400 dark:text-dark-500">
              {{ trendDimension === 'key' ? t('billing.trend.byKeyNote', { count: trendKeyLimit }) : t('billing.trend.note') }}
            </p>
          </div>
        </div>

        <!-- ── 导出记录 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'exports'" class="space-y-3 p-4">
          <p class="text-xs text-gray-400 dark:text-dark-500">{{ t('billing.exports.hint') }}</p>

          <DataTable :columns="exportsColumns" :data="exportJobs" :loading="loading">
            <template #cell-created_at="{ row }">
              <span class="text-xs text-gray-600 dark:text-gray-300">{{ formatDateTimeText(row.created_at) }}</span>
            </template>
            <template #cell-kind_label="{ row }">
              <span class="inline-flex items-center rounded-md bg-gray-100 px-2 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-200">
                {{ row.kind_label }}
              </span>
              <span v-if="row.params && row.params.period" class="ml-2 text-xs text-gray-400 dark:text-dark-500">{{ row.params.period }}</span>
              <span v-if="row.params && row.params.dimension" class="ml-1 text-xs text-gray-400 dark:text-dark-500">/ {{ row.params.dimension }}</span>
            </template>
            <template #cell-file_name="{ row }">
              <span class="font-mono text-xs text-gray-700 dark:text-gray-300">{{ row.file_name }}</span>
            </template>
            <template #cell-file_size="{ row }">
              <span class="text-sm">{{ formatFileSize(row.file_size) }}</span>
            </template>
            <template #cell-row_count="{ row }">
              <span class="text-sm">{{ formatCount(row.row_count) }}</span>
            </template>
            <template #cell-expires_at="{ row }">
              <span class="text-xs text-gray-500 dark:text-gray-400">{{ formatExpiry(row.expires_at) }}</span>
            </template>
            <template #cell-actions="{ row }">
              <div class="flex items-center gap-2">
                <button
                  class="inline-flex items-center gap-1 text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
                  @click="downloadExport(row)"
                >
                  <Icon name="download" size="sm" />
                  <span>{{ t('billing.exports.download') }}</span>
                </button>
                <button
                  class="inline-flex items-center gap-1 text-xs font-medium text-rose-600 hover:underline dark:text-rose-400"
                  @click="exportDeleteTarget = row"
                >
                  <Icon name="trash" size="sm" />
                  <span>{{ t('common.delete') }}</span>
                </button>
              </div>
            </template>
          </DataTable>

          <Pagination
            v-if="exportPagination.total > 0"
            :page="exportPagination.page"
            :total="exportPagination.total"
            :page-size="exportPagination.page_size"
            @update:page="handleExportPageChange"
            @update:pageSize="handleExportPageSizeChange"
          />
        </div>

        <!-- ── 充值记录 ─────────────────────────────────────────── -->
        <div v-if="activeTab === 'recharge'" class="space-y-3 p-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <span class="text-sm text-gray-500 dark:text-gray-400">{{ t('billing.recharge.hint') }}</span>
            <div class="flex items-center gap-2">
              <Select v-model="orderFilter" :options="statusFilters" class="w-40" @change="reloadOrders" />
              <button class="btn btn-primary" @click="router.push('/purchase')">{{ t('billing.recharge.goRecharge') }}</button>
            </div>
          </div>

          <OrderTable :orders="orders" :loading="loading">
            <template #actions="{ row }">
              <div class="flex items-center gap-2">
                <button
                  v-if="row.status === 'PENDING'"
                  class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-yellow-600 hover:bg-yellow-50 dark:text-yellow-400 dark:hover:bg-yellow-900/20"
                  @click="cancelTargetId = row.id"
                >
                  <Icon name="x" size="sm" />
                  <span>{{ t('payment.orders.cancel') }}</span>
                </button>
                <button
                  v-if="canRequestRefund(row)"
                  class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20"
                  @click="openRefundDialog(row)"
                >
                  <Icon name="dollar" size="sm" />
                  <span>{{ t('payment.orders.requestRefund') }}</span>
                </button>
              </div>
            </template>
          </OrderTable>

          <Pagination
            v-if="orderPagination.total > 0"
            :page="orderPagination.page"
            :total="orderPagination.total"
            :page-size="orderPagination.page_size"
            @update:page="handleOrderPageChange"
            @update:pageSize="handleOrderPageSizeChange"
          />
        </div>
      </div>
    </div>

    <!-- 取消订单 -->
    <BaseDialog :show="!!cancelTargetId" :title="t('payment.orders.cancel')" width="narrow" @close="cancelTargetId = null">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('payment.confirmCancel') }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="cancelTargetId = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" :disabled="actionLoading" @click="confirmCancel">
            {{ actionLoading ? t('common.processing') : t('payment.orders.cancel') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- 删除导出记录 -->
    <BaseDialog :show="!!exportDeleteTarget" :title="t('billing.exports.deleteTitle')" width="narrow" @close="exportDeleteTarget = null">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('billing.exports.deleteConfirm', { name: exportDeleteTarget?.file_name ?? '' }) }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="exportDeleteTarget = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" :disabled="actionLoading" @click="confirmDeleteExport">
            {{ actionLoading ? t('common.processing') : t('common.delete') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- 流水账单详情 -->
    <BaseDialog :show="!!billDetail" :title="t('billing.bills.detailTitle')" @close="billDetail = null">
      <div v-if="billDetail" class="space-y-3">
        <div class="space-y-2 rounded-xl bg-gray-50 p-3 text-sm dark:bg-dark-800">
          <div class="flex justify-between gap-3">
            <span class="text-gray-500 dark:text-gray-400">{{ t('billing.bills.billNo') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">{{ billDetail.bill_no }}</span>
          </div>
          <div class="flex justify-between gap-3">
            <span class="text-gray-500 dark:text-gray-400">{{ t('billing.bills.period') }}</span>
            <span class="text-gray-900 dark:text-white">{{ billDetail.day }} 00:00 ~ 23:59（北京时间）</span>
          </div>
          <div class="flex justify-between gap-3">
            <span class="text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.model') }}</span>
            <span class="text-gray-900 dark:text-white">{{ billDetail.model }}</span>
          </div>
          <div class="flex justify-between gap-3">
            <span class="text-gray-500 dark:text-gray-400">{{ t('billing.bills.status') }}</span>
            <span class="text-gray-900 dark:text-white">{{ billDetail.status_label }}</span>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-3 text-sm sm:grid-cols-5">
          <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.statement.requests') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatCount(billDetail.requests) }}</div></div>
          <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.inputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(billDetail.input_tokens) }}</div></div>
          <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.outputTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(billDetail.output_tokens) }}</div></div>
          <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheCreationTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(billDetail.cache_creation_tokens) }}</div></div>
          <div><div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.cacheReadTokens') }}</div><div class="font-medium text-gray-900 dark:text-white">{{ formatTokensK(billDetail.cache_read_tokens) }}</div></div>
        </div>
        <div class="text-right">
          <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('billing.breakdown.actualCost') }}</div>
          <div class="text-xl font-semibold text-gray-900 dark:text-white">{{ formatMoney(billDetail.actual_cost) }}</div>
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end">
          <button class="btn btn-secondary" @click="billDetail = null">{{ t('common.close') }}</button>
        </div>
      </template>
    </BaseDialog>

    <!-- 退款申请 -->
    <BaseDialog :show="!!refundTarget" :title="t('payment.orders.requestRefund')" @close="refundTarget = null">
      <div v-if="refundTarget" class="space-y-3">
        <div class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
          <div class="flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">#{{ refundTarget.id }}</span>
          </div>
          <div class="mt-2 flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</span>
            <span class="text-gray-900 dark:text-white">¥{{ refundTarget.amount.toFixed(2) }}</span>
          </div>
        </div>
        <div>
          <label class="input-label">{{ t('payment.refundReason') }}</label>
          <textarea v-model="refundReason" rows="3" class="input mt-1 w-full" :placeholder="t('payment.refundReasonPlaceholder')" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="refundTarget = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="actionLoading || !refundReason.trim()" @click="confirmRefund">
            {{ actionLoading ? t('common.processing') : t('payment.orders.requestRefund') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores'
import { billingAPI } from '@/api/billing'
import type { BalanceLedgerItem, BillBreakdownItem, BillRecord, BillStatement, BreakdownDimension, ExportJob } from '@/api/billing'
import { usageAPI } from '@/api/usage'
import type { ApiKeyTrendPoint } from '@/api/usage'
import type { TrendDataPoint } from '@/types'
import { paymentAPI } from '@/api/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import { formatCurrency, formatDateTime, formatTokensK, formatNumberLocaleString, formatCompactNumber } from '@/utils/format'
import type { PaymentOrder } from '@/types/payment'
import type { Column } from '@/components/common/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import StatCard from '@/components/common/StatCard.vue'
import DataTable from '@/components/common/DataTable.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderTable from '@/components/payment/OrderTable.vue'
import { Chart as ChartJS, BarElement, CategoryScale, LinearScale, Tooltip, Legend } from 'chart.js'
import { Bar } from 'vue-chartjs'

ChartJS.register(BarElement, CategoryScale, LinearScale, Tooltip, Legend)

type TabValue = 'statement' | 'bills' | 'ledger' | 'consume' | 'trend' | 'exports' | 'recharge'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const activeTab = ref<TabValue>('statement')
const loading = ref(false)
const exporting = ref(false)

/** 账期：YYYY-MM，按北京时间自然月切分（产品 2026-10-14 定口径）。 */
const period = ref(currentMonth())

const statement = ref<BillStatement | null>(null)
const breakdownItems = ref<BillBreakdownItem[]>([])
const dimension = ref<BreakdownDimension>('model')

// 流水账单（借鉴百度云：每行 = 计费周期 × 模型的账单，带确定性编号）
const billRecords = ref<BillRecord[]>([])
const billDetail = ref<BillRecord | null>(null)

// 导出记录（每次导出归档，7 天保留期）
const exportJobs = ref<ExportJob[]>([])
const exportPagination = reactive({ page: 1, page_size: 20, total: 0 })
const exportDeleteTarget = ref<ExportJob | null>(null)

const ledgerItems = ref<BalanceLedgerItem[]>([])
const ledgerCategory = ref('')
const ledgerKeyword = ref('')
const ledgerPagination = reactive({ page: 1, page_size: 20, total: 0 })

const orders = ref<PaymentOrder[]>([])
const orderFilter = ref('')
const orderPagination = reactive({ page: 1, page_size: 20, total: 0 })
const cancelTargetId = ref<number | null>(null)
const refundTarget = ref<PaymentOrder | null>(null)
const refundReason = ref('')
const actionLoading = ref(false)
const refundEligibleProviders = ref<Set<string>>(new Set())

const tabs = computed(() => [
  { value: 'statement' as TabValue, label: t('billing.tabs.statement') },
  { value: 'bills' as TabValue, label: t('billing.tabs.bills') },
  { value: 'ledger' as TabValue, label: t('billing.tabs.ledger') },
  { value: 'consume' as TabValue, label: t('billing.tabs.consume') },
  { value: 'trend' as TabValue, label: t('billing.tabs.trend') },
  { value: 'exports' as TabValue, label: t('billing.tabs.exports') },
  { value: 'recharge' as TabValue, label: t('billing.tabs.recharge') },
])

const categoryOptions = computed(() => [
  { value: '', label: t('billing.ledger.allCategories') },
  { value: 'income', label: t('billing.categories.income') },
  { value: 'expense', label: t('billing.categories.expense') },
  { value: 'consume', label: t('billing.categories.consume') },
  { value: 'frozen', label: t('billing.categories.frozen') },
])

const dimensionOptions = computed(() => [
  { value: 'model', label: t('billing.breakdown.model') },
  { value: 'api_key', label: t('billing.breakdown.apiKey') },
  { value: 'group', label: t('billing.breakdown.group') },
  { value: 'day_model', label: t('billing.breakdown.dayModel') },
])

// ── 对账公式卡（借鉴百度云费用构成公式：把等式明示出来） ────────────────────
const formulaParts = computed(() => [
  { op: '', label: t('billing.balance.opening'), value: formatMoney(statement.value?.opening_balance ?? 0), accent: false },
  { op: '+', label: t('billing.balance.income'), value: formatMoney(statement.value?.income ?? 0), accent: true },
  { op: '−', label: t('billing.balance.expense'), value: formatMoney(statement.value?.expense ?? 0), accent: false },
  { op: '−', label: t('billing.balance.consume'), value: formatMoney(statement.value?.consume ?? 0), accent: false },
  { op: statement.value && statement.value.frozen_net < 0 ? '−' : '+', label: t('billing.balance.frozenNet'), value: formatMoney(Math.abs(statement.value?.frozen_net ?? 0)), accent: false },
])

const formulaBalanced = computed(() => {
  const s = statement.value
  if (!s) return true
  const lhs = s.opening_balance + s.income - s.expense - s.consume + s.frozen_net
  return Math.abs(lhs - s.closing_balance) < 1e-6
})

// 账期状态章：当前月=实时更新中；已结束且覆盖完整=已出账；覆盖不全=仅供参考
const periodStatus = computed<'live' | 'final' | 'partial' | null>(() => {
  const s = statement.value
  if (!s) return null
  if (s.period_label === period.value && s.period_label === currentMonth()) return 'live'
  if (!s.coverage_complete) return 'partial'
  return 'final'
})
const periodStatusLabel = computed(() => `billing.statement.status.${periodStatus.value ?? 'live'}`)
const periodStatusClass = computed(() => {
  switch (periodStatus.value) {
    case 'live': return 'bg-blue-50 text-blue-700 dark:bg-blue-900/20 dark:text-blue-300'
    case 'partial': return 'bg-amber-50 text-amber-700 dark:bg-amber-900/20 dark:text-amber-300'
    default: return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/20 dark:text-emerald-300'
  }
})

// ── 逐日账单（day_model）：按日期分组，组内子表 ────────────────────────────
const dailyGroupedBreakdown = computed(() => {
  const groups: { day: string; requests: number; cost: number; models: BillBreakdownItem[] }[] = []
  const byDay = new Map<string, { day: string; requests: number; cost: number; models: BillBreakdownItem[] }>()
  for (const item of breakdownItems.value) {
    // day_model 行的 Key=日期、Label=模型名（后端契约）
    const day = item.key || item.label
    let g = byDay.get(day)
    if (!g) {
      g = { day, requests: 0, cost: 0, models: [] }
      byDay.set(day, g)
      groups.push(g)
    }
    g.requests += Number(item.requests) || 0
    g.cost += Number(item.actual_cost) || 0
    g.models.push(item)
  }
  return groups
})

const dailyModelColumns = computed<Column[]>(() => [
  { key: 'label', label: t('billing.breakdown.model') },
  { key: 'requests', label: t('billing.breakdown.requests'), formatter: () => '' },
  { key: 'input_tokens', label: t('billing.breakdown.inputTokens'), formatter: () => '' },
  { key: 'output_tokens', label: t('billing.breakdown.outputTokens'), formatter: () => '' },
  { key: 'cache_creation_tokens', label: t('billing.breakdown.cacheCreationTokens'), formatter: () => '' },
  { key: 'cache_read_tokens', label: t('billing.breakdown.cacheReadTokens'), formatter: () => '' },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
])

// ── 消费趋势（借鉴百度云消费趋势：维度/粒度/指标切换 + 汇总/日均/峰值） ─────────
// 维度：总计（一根柱）／按 Key（堆叠柱，看各 key 花在哪儿）
const trendDimension = ref<'total' | 'key'>('total')
const trendMetric = ref<'spend' | 'tokens'>('spend')
const trendGranularity = ref<'day' | 'month'>('day')
const trendLoading = ref(false)
const trendRaw = ref<TrendDataPoint[]>([])
const trendKeyRaw = ref<ApiKeyTrendPoint[]>([])
/** 后端按实付金额取 top N，其余合并为 api_key_id=0 的「其他 Key」桶。 */
const trendKeyLimit = 8

const trendDimensionOptions = computed(() => [
  { value: 'total', label: t('billing.trend.dimensionTotal') },
  { value: 'key', label: t('billing.trend.dimensionKey') },
])
const trendMetricOptions = computed(() => [
  { value: 'spend', label: t('billing.trend.metricSpend') },
  { value: 'tokens', label: t('billing.trend.metricTokens') },
])
const trendGranularityOptions = computed(() => [
  { value: 'day', label: t('billing.trend.byDay') },
  { value: 'month', label: t('billing.trend.byMonth') },
])

/** 趋势查询区间：日视图=当前账期整月；月视图=近 12 个自然月（含当前账期所在月）。
 *
 * end_date 必须给「月末最后一天」而不是下月 1 号：后端 parseUserUsageFilters 对
 * end_date 做的是 +1 天开区间（含当天）。传下月 1 号会多算一天空数据，
 * 日视图日均被 32 除、导出多一行空日期。
 */
function trendQueryRange(): { startDate: string; endDate: string } {
  const [y, m] = period.value.split('-').map(Number)
  const fmt = (d: Date) => d.toISOString().slice(0, 10)
  const monthStart = new Date(Date.UTC(y, m - 1, 1))
  const monthEnd = new Date(Date.UTC(y, m, 0)) // day=0 回退到本月最后一天
  if (trendGranularity.value === 'day') {
    return { startDate: fmt(monthStart), endDate: fmt(monthEnd) }
  }
  const now = new Date()
  const start = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth() - 11, 1))
  return { startDate: fmt(start), endDate: fmt(monthEnd) }
}

async function loadTrend() {
  trendLoading.value = true
  try {
    const { startDate, endDate } = trendQueryRange()
    const [totalRes, keyRes] = await Promise.all([
      usageAPI.getDashboardTrend({ start_date: startDate, end_date: endDate, granularity: 'day' }),
      trendDimension.value === 'key'
        ? usageAPI.getDashboardApiKeysTrend({ start_date: startDate, end_date: endDate, granularity: 'day', limit: trendKeyLimit })
        : Promise.resolve(null),
    ])
    trendRaw.value = totalRes.trend || []
    trendKeyRaw.value = keyRes?.trend || []
  } catch (err: unknown) {
    showError(err)
  } finally {
    trendLoading.value = false
  }
}

/** 日视图取 MM-DD，月视图归并到 YYYY-MM（两个数据源共用同一分桶口径）。 */
function trendBucket(date: string): string {
  return trendGranularity.value === 'month' ? date.slice(0, 7) : date.slice(5)
}

interface TrendPoint { label: string; value: number; requests: number }
const trendPoints = computed<TrendPoint[]>(() => {
  const metric = trendMetric.value
  if (trendGranularity.value === 'day') {
    return trendRaw.value.map(p => ({
      label: p.date.slice(5),
      value: metric === 'spend' ? (p.actual_cost ?? 0) : (p.total_tokens ?? 0),
      requests: p.requests ?? 0,
    }))
  }
  // 月视图：按 YYYY-MM 归并
  const byMonth = new Map<string, TrendPoint>()
  for (const p of trendRaw.value) {
    const month = p.date.slice(0, 7)
    let g = byMonth.get(month)
    if (!g) {
      g = { label: month, value: 0, requests: 0 }
      byMonth.set(month, g)
    }
    g.value += metric === 'spend' ? (p.actual_cost ?? 0) : (p.total_tokens ?? 0)
    g.requests += p.requests ?? 0
  }
  return [...byMonth.values()].sort((a, b) => a.label.localeCompare(b.label))
})

interface KeySeries {
  keyId: number
  name: string
  total: number
  values: Map<string, number>
}

const keyLabels = computed<string[]>(() => {
  const set = new Set<string>()
  for (const p of trendKeyRaw.value) set.add(trendBucket(p.date))
  return [...set].sort()
})

/** 每个 key 一条堆叠段；「其他 Key」（api_key_id=0）永远排最后。 */
const keySeries = computed<KeySeries[]>(() => {
  const metric = trendMetric.value
  const map = new Map<number, KeySeries>()
  for (const p of trendKeyRaw.value) {
    const label = trendBucket(p.date)
    const value = metric === 'spend' ? (p.actual_cost ?? 0) : (p.tokens ?? 0)
    let item = map.get(p.api_key_id)
    if (!item) {
      const name =
        p.api_key_id === 0
          ? t('billing.trend.otherKeys')
          : p.key_name || `Key #${p.api_key_id}`
      item = { keyId: p.api_key_id, name, total: 0, values: new Map() }
      map.set(p.api_key_id, item)
    }
    item.total += value
    item.values.set(label, (item.values.get(label) ?? 0) + value)
  }
  return [...map.values()].sort((a, b) => {
    if (a.keyId === 0) return 1
    if (b.keyId === 0) return -1
    return b.total - a.total
  })
})

/** 堆叠段配色：前 8 色与图表主色系一致，「其他」固定中性灰。 */
const TREND_KEY_COLORS = [
  '#3b82f6', '#10b981', '#f59e0b', '#8b5cf6',
  '#ef4444', '#06b6d4', '#84cc16', '#ec4899',
]

const trendFormatted = (v: number): string =>
  trendMetric.value === 'spend' ? formatMoney(v) : formatCompactNumber(v)

const trendSummary = computed(() => {
  const pts = trendPoints.value
  const total = pts.reduce((s, p) => s + p.value, 0)
  const peak = pts.reduce((m, p) => Math.max(m, p.value), 0)
  const avg = pts.length > 0 ? total / pts.length : 0
  return {
    total: trendFormatted(total),
    avg: trendFormatted(avg),
    peak: trendFormatted(peak),
  }
})

const trendRangeLabel = computed(() => {
  if (trendPoints.value.length === 0) return ''
  return `${trendPoints.value[0].label} ~ ${trendPoints.value[trendPoints.value.length - 1].label}`
})

/** 空桶给 null 不画柱：与仪表盘柱状图同一约定，避免长段零值看起来像"图坏了"。 */
const trendChartData = computed(() => {
  if (trendDimension.value === 'key') {
    // x 轴沿用「总计」的连续日期序列（后端 FillTrendGaps 补空日），
    // 否则按 Key 的数据只覆盖有消费的日子，柱子会挨在一起导致时间轴失真。
    const labels = trendPoints.value.length
      ? trendPoints.value.map(p => p.label)
      : keyLabels.value
    const series = keySeries.value
    if (!labels.length || !series.some(s => s.total > 0)) return null
    return {
      labels,
      datasets: series.map((s, i) => {
        const color = s.keyId === 0 ? '#94a3b8' : TREND_KEY_COLORS[i % TREND_KEY_COLORS.length]
        return {
          label: s.name,
          data: labels.map(l => {
            const v = s.values.get(l) ?? 0
            return v > 0 ? v : null
          }),
          backgroundColor: `${color}cc`,
          hoverBackgroundColor: color,
          stack: 'trend',
          borderRadius: 2,
          maxBarThickness: 44,
          minBarLength: 2,
        }
      }),
    }
  }

  const pts = trendPoints.value
  if (!pts.some(p => p.value > 0)) return null
  const bar = trendMetric.value === 'spend' ? '#3b82f6' : '#10b981'
  return {
    labels: pts.map(p => p.label),
    datasets: [{
      label: trendMetric.value === 'spend' ? t('billing.trend.metricSpend') : t('billing.trend.metricTokens'),
      data: pts.map(p => (p.value > 0 ? p.value : null)),
      backgroundColor: `${bar}cc`,
      hoverBackgroundColor: bar,
      borderRadius: 4,
      maxBarThickness: 44,
      minBarLength: 3,
    }],
  }
})

const trendChartOptions = computed(() => {
  const isDark = document.documentElement.classList.contains('dark')
  return {
    responsive: true,
    maintainAspectRatio: false,
    interaction: { intersect: false, mode: 'index' as const },
    plugins: {
      // 按 Key 模式必须有图例，否则堆叠段颜色无从对应；总计模式沿用极简无图例
      legend: {
        display: trendDimension.value === 'key',
        position: 'bottom' as const,
        labels: {
          boxWidth: 8,
          boxHeight: 8,
          usePointStyle: true,
          padding: 10,
          color: isDark ? '#9ca3af' : '#6b7280',
          font: { size: 11 },
        },
      },
      tooltip: {
        backgroundColor: isDark ? '#1f2937' : '#ffffff',
        titleColor: isDark ? '#f3f4f6' : '#111827',
        bodyColor: isDark ? '#d1d5db' : '#374151',
        footerColor: isDark ? '#99f6e4' : '#0f766e',
        callbacks: {
          label: (ctx: { dataset: { label?: string }; parsed: { y: number | null } }) => {
            const v = ctx.parsed.y
            if (v === null || v === undefined) return ''
            return `${ctx.dataset.label ?? ''}: ${trendFormatted(v)}`
          },
          footer: (items: Array<{ parsed: { y: number | null } }>) => {
            if (trendDimension.value !== 'key' || items.length === 0) return ''
            const total = items.reduce((s, it) => s + (Number(it.parsed.y) || 0), 0)
            return `${t('billing.trend.stackTotal')}: ${trendFormatted(total)}`
          },
        },
      },
    },
    scales: {
      x: {
        stacked: trendDimension.value === 'key',
        ticks: { color: isDark ? '#9ca3af' : '#6b7280', maxRotation: 0, autoSkipPadding: 12 },
        grid: { display: false },
      },
      y: {
        stacked: trendDimension.value === 'key',
        beginAtZero: true,
        ticks: {
          color: isDark ? '#9ca3af' : '#6b7280',
          callback: (v: string | number) => {
            const n = Number(v)
            if (trendMetric.value !== 'spend') return formatCompactNumber(n)
            if (n === 0) return '¥0'
            return n >= 1 ? `¥${Math.round(n)}` : `¥${n.toFixed(2)}`
          },
        },
        grid: { color: isDark ? '#374151' : '#f3f4f6' },
      },
    },
  }
})

// ── 趋势导出（前端生成 CSV） ─────────────────────────────────────────────
// 趋势是「图上的派生视图」，没有像对账单那样的账期行，所以不走服务端归档：
// 直接把当前维度/粒度下的数据摊平成 CSV，导出内容与屏幕上的图严格一致。
// 按 Key 维度例外——页面只画 top 8 + 「其他」，导出改为重新拉全量（接口上限 50），
// 且不合并「其他」桶，否则导出文件里看不出钱具体花在哪个 key。

function csvCell(value: string | number): string {
  const s = String(value)
  return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

function downloadCsv(filename: string, header: string[], rows: Array<Array<string | number>>) {
  const content = [header, ...rows].map(r => r.map(csvCell).join(',')).join('\r\n')
  // BOM 不能省：Excel 双击打开无 BOM 的 UTF-8 CSV 会把中文 Key 名显示成乱码
  const blob = new Blob([`\uFEFF${content}`], { type: 'text/csv;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

/** 金额导出为 8 位小数纯数字，与服务端四个导出的 formatAmount 口径一致，可直接参与 Excel 计算。 */
const csvAmount = (v: number | undefined): string => (v || 0).toFixed(8)

async function exportTrendCsv(): Promise<boolean> {
  const bucketOf = (date: string) => (trendGranularity.value === 'month' ? date.slice(0, 7) : date)
  const headerBase = [t('billing.trend.colPeriod'), t('billing.trend.colCost'), t('billing.trend.colRequests'), t('billing.trend.colTokens')]

  if (trendDimension.value === 'total') {
    const acc = new Map<string, { cost: number; requests: number; tokens: number }>()
    for (const p of trendRaw.value) {
      const b = bucketOf(p.date)
      const cur = acc.get(b) ?? { cost: 0, requests: 0, tokens: 0 }
      cur.cost += p.actual_cost ?? 0
      cur.requests += p.requests ?? 0
      cur.tokens += p.total_tokens ?? 0
      acc.set(b, cur)
    }
    const rows = [...acc.entries()]
      .sort((a, b) => a[0].localeCompare(b[0]))
      .map(([b, v]) => [b, csvAmount(v.cost), v.requests, v.tokens])
    if (rows.length === 0) {
      appStore.showWarning(t('billing.emptyExport'))
      return false
    }
    downloadCsv(`billing_trend_${period.value}_${trendGranularity.value}.csv`, headerBase, rows)
    return true
  }

  const { startDate, endDate } = trendQueryRange()
  const res = await usageAPI.getDashboardApiKeysTrend({
    start_date: startDate,
    end_date: endDate,
    granularity: 'day',
    limit: 50,
  })
  const acc = new Map<string, { bucket: string; keyId: number; name: string; cost: number; requests: number; tokens: number }>()
  for (const p of res.trend || []) {
    const b = bucketOf(p.date)
    const id = `${b}|${p.api_key_id}`
    const cur = acc.get(id) ?? {
      bucket: b,
      keyId: p.api_key_id,
      name: p.key_name || `Key #${p.api_key_id}`,
      cost: 0,
      requests: 0,
      tokens: 0,
    }
    cur.cost += p.actual_cost ?? 0
    cur.requests += p.requests ?? 0
    cur.tokens += p.tokens ?? 0
    acc.set(id, cur)
  }
  const rows = [...acc.values()]
    .filter(r => r.cost > 0 || r.requests > 0)
    .sort((a, b) => a.bucket.localeCompare(b.bucket) || b.cost - a.cost)
    .map(r => [r.bucket, r.name, r.keyId, csvAmount(r.cost), r.requests, r.tokens])
  if (rows.length === 0) {
    appStore.showWarning(t('billing.emptyExport'))
    return false
  }
  downloadCsv(`billing_trend_${period.value}_by_key_${trendGranularity.value}.csv`,
    [t('billing.trend.colPeriod'), t('billing.trend.colKeyName'), t('billing.trend.colKeyId'), t('billing.trend.colCost'), t('billing.trend.colRequests'), t('billing.trend.colTokens')],
    rows)
  return true
}

const statusFilters = computed(() => [
  { value: '', label: t('common.all') },
  { value: 'PENDING', label: t('payment.status.pending') },
  { value: 'COMPLETED', label: t('payment.status.completed') },
  { value: 'FAILED', label: t('payment.status.failed') },
  { value: 'REFUNDED', label: t('payment.status.refunded') },
])

const kindColumns = computed<Column[]>(() => [
  { key: 'kind_label', label: t('billing.ledger.kind') },
  { key: 'category', label: t('billing.ledger.category') },
  { key: 'count', label: t('billing.statement.count') },
  { key: 'amount', label: t('billing.statement.amount'), formatter: () => '' },
])

const modelColumns = computed<Column[]>(() => [
  { key: 'label', label: t('billing.breakdown.name') },
  { key: 'requests', label: t('billing.statement.requests') },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
])

const ledgerColumns = computed<Column[]>(() => [
  { key: 'created_at', label: t('billing.ledger.time'), formatter: () => '' },
  { key: 'kind_label', label: t('billing.ledger.kind') },
  { key: 'category', label: t('billing.ledger.category'), formatter: () => '' },
  { key: 'amount', label: t('billing.ledger.amount'), formatter: () => '' },
  { key: 'balance_after', label: t('billing.ledger.balanceAfter'), formatter: () => '' },
  { key: 'ref_no', label: t('billing.ledger.refNo') },
  { key: 'note', label: t('billing.ledger.note') },
])

const billsColumns = computed<Column[]>(() => [
  { key: 'bill_no', label: t('billing.bills.billNo') },
  { key: 'period', label: t('billing.bills.period'), formatter: () => '' },
  { key: 'model', label: t('billing.breakdown.model') },
  { key: 'requests', label: t('billing.breakdown.requests'), formatter: () => '' },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
  { key: 'status_label', label: t('billing.bills.status'), formatter: () => '' },
  { key: 'actions', label: t('billing.bills.actions'), formatter: () => '' },
])

const exportsColumns = computed<Column[]>(() => [
  { key: 'created_at', label: t('billing.exports.time'), formatter: () => '' },
  { key: 'kind_label', label: t('billing.exports.kind'), formatter: () => '' },
  { key: 'file_name', label: t('billing.exports.fileName'), formatter: () => '' },
  { key: 'file_size', label: t('billing.exports.fileSize'), formatter: () => '' },
  { key: 'row_count', label: t('billing.exports.rows'), formatter: () => '' },
  { key: 'expires_at', label: t('billing.exports.expiresAt'), formatter: () => '' },
  { key: 'actions', label: t('billing.exports.actions'), formatter: () => '' },
])

const breakdownColumns = computed<Column[]>(() => [
  { key: 'label', label: t('billing.breakdown.name') },
  { key: 'requests', label: t('billing.breakdown.requests'), formatter: () => '' },
  { key: 'input_tokens', label: t('billing.breakdown.inputTokens'), formatter: () => '' },
  { key: 'output_tokens', label: t('billing.breakdown.outputTokens'), formatter: () => '' },
  { key: 'cache_creation_tokens', label: t('billing.breakdown.cacheCreationTokens'), formatter: () => '' },
  { key: 'cache_read_tokens', label: t('billing.breakdown.cacheReadTokens'), formatter: () => '' },
  { key: 'actual_cost', label: t('billing.breakdown.actualCost'), formatter: () => '' },
])

function currentMonth(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

/**
 * 金额展示。参数放宽到 number | string，既能直接喂给 StatCard 的 formatValue，
 * 也能承接表格里可能以字符串形式出现的金额。
 */
function formatMoney(value: number | string | null | undefined): string {
  const amount = typeof value === 'string' ? Number(value) : (value ?? 0)
  return formatCurrency(Number.isFinite(amount) ? amount : 0, 'CNY')
}

/** 余额变动带符号展示：入账 +，出账/消费 −。 */
function formatSignedMoney(value: number): string {
  const formatted = formatMoney(Math.abs(value))
  return value >= 0 ? `+${formatted}` : `-${formatted}`
}

function amountClass(_value: number): string {
  // 金额文字统一灰阶（正负由 +/- 符号表达，不用颜色）
  return 'font-medium text-gray-900 dark:text-gray-100'
}

function formatCount(value: number): string {
  return formatNumberLocaleString(value)
}

function formatDateTimeText(value: string | null | undefined): string {
  if (!value) return '—'
  return formatDateTime(value) || '—'
}

function showError(err: unknown) {
  appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('billing.loadFailed')))
}

// ── 数据加载 ────────────────────────────────────────────────────────────

async function loadStatement() {
  loading.value = true
  try {
    const res = await billingAPI.getStatement({ period: period.value })
    statement.value = res.data
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadLedger() {
  loading.value = true
  try {
    const res = await billingAPI.getBalanceLedger({
      period: period.value,
      page: ledgerPagination.page,
      page_size: ledgerPagination.page_size,
      category: ledgerCategory.value || undefined,
      keyword: ledgerKeyword.value.trim() || undefined,
    })
    ledgerItems.value = res.data.items || []
    ledgerPagination.total = res.data.total || 0
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadBreakdown() {
  loading.value = true
  try {
    const res = await billingAPI.getBreakdown({ period: period.value, dimension: dimension.value })
    breakdownItems.value = res.data.items || []
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadRunningBills() {
  loading.value = true
  try {
    const res = await billingAPI.getRunningBills({ period: period.value })
    billRecords.value = res.data.items || []
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

async function loadExportJobs() {
  loading.value = true
  try {
    const res = await billingAPI.listExportJobs({ page: exportPagination.page, page_size: exportPagination.page_size })
    exportJobs.value = res.data.items || []
    exportPagination.total = res.data.total || 0
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

function handleExportPageChange(page: number) {
  exportPagination.page = page
  loadExportJobs()
}

function handleExportPageSizeChange(size: number) {
  exportPagination.page_size = size
  exportPagination.page = 1
  loadExportJobs()
}

/** 回溯下载一条导出记录（走 blob，带鉴权头）。 */
async function downloadExport(job: ExportJob) {
  try {
    await billingAPI.downloadExportJob(job.id)
  } catch (err: unknown) {
    appStore.showError(t('billing.exports.downloadFailed'))
  }
}

async function confirmDeleteExport() {
  if (!exportDeleteTarget.value) return
  actionLoading.value = true
  try {
    await billingAPI.deleteExportJob(exportDeleteTarget.value.id)
    appStore.showSuccess(t('common.success'))
    exportDeleteTarget.value = null
    await loadExportJobs()
  } catch (err: unknown) {
    showError(err)
  } finally {
    actionLoading.value = false
  }
}

/** 打开对账单打印版（浏览器「另存为 PDF」，中文渲染零依赖）。 */
function openStatementPrint() {
  window.open(`/bills/statement-print?period=${encodeURIComponent(period.value)}`, '_blank')
}

function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '—'
  if (bytes >= 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${bytes} B`
}

/** 过期时间展示为「剩余 N 天」（不足一天显示「今天过期」）。 */
function formatExpiry(value: string | null | undefined): string {
  if (!value) return '—'
  const expires = new Date(value).getTime()
  if (!Number.isFinite(expires)) return '—'
  const days = Math.ceil((expires - Date.now()) / (24 * 3600 * 1000))
  if (days <= 0) return t('billing.exports.expiringToday')
  return t('billing.exports.daysLeft', { days })
}

async function loadOrders() {
  loading.value = true
  try {
    const res = await paymentAPI.getMyOrders({
      page: orderPagination.page,
      page_size: orderPagination.page_size,
      status: orderFilter.value || undefined,
    })
    orders.value = res.data.items || []
    orderPagination.total = res.data.total || 0
  } catch (err: unknown) {
    showError(err)
  } finally {
    loading.value = false
  }
}

function reloadActiveTab() {
  switch (activeTab.value) {
    case 'statement':
      loadStatement()
      break
    case 'bills':
      loadRunningBills()
      break
    case 'ledger':
      reloadLedger()
      break
    case 'consume':
      loadBreakdown()
      break
    case 'trend':
      loadTrend()
      break
    case 'exports':
      loadExportJobs()
      break
    case 'recharge':
      reloadOrders()
      break
  }
}

function switchTab(tab: TabValue) {
  activeTab.value = tab
  reloadActiveTab()
}

function reloadLedger() {
  ledgerPagination.page = 1
  loadLedger()
}

function reloadOrders() {
  orderPagination.page = 1
  loadOrders()
}

function handleLedgerPageChange(page: number) {
  ledgerPagination.page = page
  loadLedger()
}

function handleLedgerPageSizeChange(size: number) {
  ledgerPagination.page_size = size
  ledgerPagination.page = 1
  loadLedger()
}

function handleOrderPageChange(page: number) {
  orderPagination.page = page
  loadOrders()
}

function handleOrderPageSizeChange(size: number) {
  orderPagination.page_size = size
  orderPagination.page = 1
  loadOrders()
}

// ── 导出（服务端生成 CSV） ───────────────────────────────────────────────

function hasExportData(): boolean {
  switch (activeTab.value) {
    case 'statement':
      return !!statement.value
    case 'bills':
      return billRecords.value.length > 0
    case 'ledger':
      return ledgerPagination.total > 0
    case 'consume':
      return breakdownItems.value.length > 0
    case 'trend':
      // 趋势页没有"账期行"，能不能导出看当前维度下有没有数
      return trendDimension.value === 'key'
        ? trendKeyRaw.value.length > 0
        : trendRaw.value.some(p => (p.requests ?? 0) > 0 || (p.actual_cost ?? 0) > 0)
    default:
      return false
  }
}
async function handleExport() {
  if (!hasExportData()) {
    appStore.showWarning(t('billing.emptyExport'))
    return
  }
  exporting.value = true
  appStore.showInfo(t('billing.exporting'))
  try {
    switch (activeTab.value) {
      case 'statement':
        await billingAPI.exportStatement({ period: period.value })
        break
      case 'bills':
        await billingAPI.exportRunningBills({ period: period.value })
        break
      case 'ledger':
        await billingAPI.exportBalanceLedger({
          period: period.value,
          category: ledgerCategory.value || undefined,
          keyword: ledgerKeyword.value.trim() || undefined,
        })
        break
      case 'consume':
        await billingAPI.exportBreakdown({ period: period.value, dimension: dimension.value })
        break
      case 'trend':
        if (!(await exportTrendCsv())) return
        break
      default:
        return
    }
    appStore.showSuccess(t('billing.exportDone'))
  } catch (err: unknown) {
    appStore.showError(t('billing.exportFailed'))
  } finally {
    exporting.value = false
  }
}

// ── 充值订单操作 ────────────────────────────────────────────────────────

async function confirmCancel() {
  if (!cancelTargetId.value) return
  actionLoading.value = true
  try {
    await paymentAPI.cancelOrder(cancelTargetId.value)
    appStore.showSuccess(t('common.success'))
    cancelTargetId.value = null
    await loadOrders()
  } catch (err: unknown) {
    showError(err)
  } finally {
    actionLoading.value = false
  }
}

function openRefundDialog(order: PaymentOrder) {
  refundTarget.value = order
  refundReason.value = ''
}

async function confirmRefund() {
  if (!refundTarget.value || !refundReason.value.trim()) return
  actionLoading.value = true
  try {
    await paymentAPI.requestRefund(refundTarget.value.id, { reason: refundReason.value.trim() })
    appStore.showSuccess(t('common.success'))
    refundTarget.value = null
    refundReason.value = ''
    await loadOrders()
  } catch (err: unknown) {
    showError(err)
  } finally {
    actionLoading.value = false
  }
}

function canRequestRefund(order: PaymentOrder): boolean {
  if (order.status !== 'COMPLETED') return false
  if (!order.provider_instance_id) return false
  return refundEligibleProviders.value.has(order.provider_instance_id)
}

async function loadRefundEligibility() {
  try {
    const res = await paymentAPI.getRefundEligibleProviders()
    refundEligibleProviders.value = new Set(res.data.provider_instance_ids || [])
  } catch {
    /* 忽略：默认隐藏退款入口 */
  }
}

onMounted(() => {
  loadStatement()
  loadRefundEligibility()
})
</script>
