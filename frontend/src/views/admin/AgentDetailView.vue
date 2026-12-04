<template>
  <AppLayout>
    <div class="space-y-3">
      <!-- 面包屑：代理商管理 > 代理商详情（点「代理商管理」返回列表） -->
      <nav class="flex items-center gap-1.5 text-sm">
        <RouterLink :to="{ name: 'AdminAgents' }" class="text-primary-600 hover:underline dark:text-primary-400">
          {{ t('admin.agents.title') }}
        </RouterLink>
        <span class="text-gray-300 dark:text-dark-500">/</span>
        <span class="text-gray-700 dark:text-gray-300">{{ t('admin.agents.detail.title') }}</span>
      </nav>

      <div class="card">
        <!-- 头部 -->
        <div class="flex items-start gap-3 border-b border-gray-100 px-3 py-2 dark:border-dark-700/50">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-primary-100 dark:bg-primary-900/30">
            <span class="text-base font-semibold text-primary-700 dark:text-primary-300">
              {{ (detail?.agent.email || '?').charAt(0).toUpperCase() }}
            </span>
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">
              {{ detail?.agent.email || t('common.loading') }}
            </div>
            <div class="mt-0.5 flex items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
              <span v-if="detail?.agent.username">{{ detail.agent.username }}</span>
              <StatusBadge v-if="detail" :status="detail.agent.status" :label="statusLabel(detail.agent.status)" />
            </div>
          </div>
        </div>

        <!-- 标签页 -->
        <div class="flex gap-1 border-b border-gray-100 px-3 dark:border-dark-700/50">
          <button
            v-for="tab in tabs"
            :key="tab.key"
            type="button"
            class="-mb-px border-b-2 px-3 py-2 text-sm transition-colors"
            :class="activeTab === tab.key
              ? 'border-primary-500 font-medium text-primary-600 dark:text-primary-400'
              : 'border-transparent text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="activeTab = tab.key"
          >
            {{ tab.label }}
          </button>
        </div>

        <!-- 内容 -->
        <div class="px-3 py-2">
          <LoadingSpinner v-if="loading" class="py-16" />
          <EmptyState v-else-if="!detail" :title="t('admin.agents.loadFailed')" class="py-16" />

          <template v-else>
            <!-- ① 概览：数据视图（规模与配置 / 经营数据 / 近 30 天趋势），不再是一段纯文字说明 -->
            <div v-if="activeTab === 'overview'" class="space-y-3">
              <div>
                <div class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.scaleSection') }}</div>
                <div class="mt-2 grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <div v-for="c in overviewCards" :key="c.key" class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ c.label }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">{{ c.value }}</div>
                  </div>
                </div>
              </div>

              <div>
                <div class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.businessSection') }}</div>
                <div class="mt-2 grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <div v-for="c in analyticsCards" :key="c.key" class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ c.label }}</div>
                    <div class="mt-1 text-lg font-semibold" :class="c.tone">{{ c.value }}</div>
                  </div>
                </div>
              </div>

              <div>
                <div class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.trendTitle') }}</div>
                <div class="mt-2 rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                  <div v-if="analyticsTrend.length === 0" class="py-8 text-center text-xs text-gray-400 dark:text-gray-500">
                    {{ t('admin.agents.detail.trendEmpty') }}
                  </div>
                  <div v-else class="h-44">
                    <Line :data="trendChartData" :options="trendOptions" />
                  </div>
                </div>
              </div>

              <div class="rounded-lg border border-gray-100 p-3 text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
                  <span>{{ t('admin.agents.detail.agentCode') }}：<code class="text-gray-700 dark:text-gray-300">{{ analyticsStats?.agent_code || '-' }}</code></span>
                  <span>{{ t('admin.agents.detail.inviteCode') }}：<code class="text-gray-700 dark:text-gray-300">{{ detail.agent.invite_code || '-' }}</code></span>
                  <span>{{ t('admin.agents.columns.created') }}：{{ formatDate(detail.agent.created_at) }}</span>
                </div>
                <!-- 撤销代理商（危险操作）：紧随标识信息，仅此处提供入口 -->
                <div class="mt-3 border-t border-gray-100 pt-3 dark:border-dark-700/50">
                  <button
                    type="button"
                    class="rounded-md border border-red-200 px-3 py-1.5 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 disabled:opacity-50 dark:border-red-500/30 dark:text-red-400 dark:hover:bg-red-500/10"
                    :disabled="revoking"
                    @click="revokeOpen = true"
                  >
                    {{ t('admin.agents.detail.revokeAgent') }}
                  </button>
                  <div class="mt-1.5 text-gray-400 dark:text-gray-500">{{ t('admin.agents.detail.revokeHint') }}</div>
                </div>
              </div>
            </div>

            <!-- ② 可售模型（平铺按模型勾选；分组只是内部结算口径，不再展示） -->
            <div v-else-if="activeTab === 'groups'" class="space-y-3">
              <div>
                <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.models') }}</div>
                <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.modelsHint') }}</div>
                <EmptyState v-if="modelPool.models.length === 0" :title="t('admin.agents.detail.noGroups')" class="py-3" />
                <template v-else>
                  <div class="mt-3 flex flex-wrap items-center gap-3">
                    <label class="flex items-center gap-1.5 text-xs text-gray-600 dark:text-gray-300">
                      <input
                        type="checkbox"
                        :checked="allModelsSelected"
                        @change="toggleAllModels"
                      />
                      {{ t('admin.agents.detail.selectAll') }}
                    </label>
                    <span class="text-xs text-gray-400">
                      {{ t('admin.agents.detail.selectedCount', { n: selectedModels.size, total: modelPool.models.length }) }}
                    </span>
                    <button
                      type="button"
                      class="ml-auto rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
                      :disabled="savingModels"
                      @click="saveModels"
                    >
                      {{ t('admin.agents.detail.save') }}
                    </button>
                  </div>
                  <div class="mt-2 grid max-h-96 grid-cols-2 gap-1 overflow-y-auto rounded border border-gray-100 p-2 dark:border-dark-700/50">
                    <label
                      v-for="m in modelPool.models"
                      :key="m"
                      class="flex items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-gray-50 dark:hover:bg-dark-700"
                    >
                      <input
                        type="checkbox"
                        :checked="selectedModels.has(m)"
                        @change="toggleModel(m)"
                      />
                      <span class="truncate text-gray-700 dark:text-gray-300" :title="m">{{ m }}</span>
                      <span class="ml-auto shrink-0 rounded bg-gray-100 px-1 py-0.5 text-[10px] text-gray-500 dark:bg-dark-700 dark:text-gray-400">
                        {{ modelPool.platformOf(m) }}
                      </span>
                    </label>
                  </div>
                  <div class="mt-2 text-xs text-gray-400 dark:text-gray-500">{{ t('admin.agents.detail.modelsSaveHint') }}</div>
                </template>
              </div>
            </div>

            <!-- ③ 定价与倍率 -->
            <div v-else-if="activeTab === 'pricing'" class="space-y-3">
              <div>
                <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.agentMultiplier') }}</div>
                <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.agentMultiplierHint') }}</div>
                <div class="mt-2 flex flex-wrap items-center gap-3">
                  <input
                    v-model="multiplierDraft"
                    type="number"
                    step="0.05"
                    min="0"
                    class="w-28 rounded-md border border-gray-200 px-2 py-1 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                  />
                  <span class="text-xs text-gray-400">{{ t('admin.agents.detail.agentMultiplierExample') }}</span>
                  <button
                    type="button"
                    class="ml-auto rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
                    :disabled="savingMultiplier"
                    @click="saveAgentMultiplier"
                  >
                    {{ t('admin.agents.detail.save') }}
                  </button>
                </div>
              </div>

              <div>
                <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.priceChain') }}</div>
                <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.priceChainHint') }}</div>
                <EmptyState v-if="pricingRows.length === 0" :title="t('admin.agents.detail.noGroups')" class="py-3" />
                <div v-else class="mt-2 overflow-x-auto">
                  <table class="w-full text-xs">
                    <thead>
                      <tr class="text-right text-gray-500 dark:text-gray-400">
                        <th class="px-3 py-1.5 text-left font-medium">{{ t('agent.pricing.modelsCol') }}</th>
                        <th class="px-3 py-1.5 font-medium">{{ t('agent.pricing.stdPrice') }}</th>
                        <th class="px-3 py-1.5 font-medium">{{ t('admin.agents.detail.agentCostPrice') }}</th>
                        <th class="px-3 py-1.5 font-medium">{{ t('admin.agents.detail.agentSalePrice') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="r in pricingRows"
                        :key="r.key"
                        class="border-t border-gray-50 text-right tabular-nums text-gray-600 last:border-0 dark:border-dark-700/30 dark:text-gray-300"
                      >
                        <td class="max-w-[220px] px-3 py-1.5 text-left">
                          <span class="block truncate" :title="(r.entry.models ?? []).join(', ')">{{ (r.entry.models ?? []).join(', ') }}</span>
                        </td>
                        <!-- 标准价（¥/MTok，管理端成本倍率不含在内 —— 管理端成本价 = 标准价 × 成本倍率） -->
                        <td class="px-3 py-1.5 text-gray-600 dark:text-gray-300">
                          ¥{{ stdPrice(r.entry, 'input_price') }} / ¥{{ stdPrice(r.entry, 'output_price') }}
                        </td>
                        <!-- 代理商成本价 = 标准价 × 条目成本倍率 × 代理商倍率（改代理商倍率时实时联动） -->
                        <td class="px-3 py-1.5 font-medium text-gray-800 dark:text-gray-200">
                          ¥{{ agentCostPrice(r.entry, 'input_price') }} / ¥{{ agentCostPrice(r.entry, 'output_price') }}
                        </td>
                        <!-- 代理商销售价 = 代理商成本价 × 代理商的销售倍率（条目级 agent_sale_multiplier，只读展示） -->
                        <td class="px-3 py-1.5 font-medium text-gray-900 dark:text-gray-100">
                          ¥{{ agentSalePrice(r.entry, 'input_price') }} / ¥{{ agentSalePrice(r.entry, 'output_price') }}
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </div>

            <!-- ④ 名下用户 -->
            <div v-else-if="activeTab === 'users'" class="space-y-3">
              <div>
                <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.assign') }}</div>
                <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.assignHint') }}</div>
                <input
                  v-model="assignKeyword"
                  type="text"
                  :placeholder="t('admin.agents.detail.assignPlaceholder')"
                  class="mt-2 w-full rounded-md border border-gray-200 px-3 py-2 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                  @input="onAssignInput"
                />
                <div v-if="assignResults.length > 0" class="mt-2 max-h-48 overflow-y-auto rounded border border-gray-100 dark:border-dark-700/50">
                  <button
                    v-for="u in assignResults"
                    :key="u.user_id"
                    type="button"
                    class="flex w-full items-center gap-2 border-b border-gray-50 px-3 py-2 text-left text-sm last:border-0 hover:bg-gray-50 dark:border-dark-700/30 dark:hover:bg-dark-700"
                    @click="doAssign(u)"
                  >
                    <span class="text-gray-900 dark:text-gray-100">{{ u.email }}</span>
                    <span class="ml-auto text-xs text-gray-400">{{ t('admin.agents.detail.assign') }}</span>
                  </button>
                </div>
              </div>

              <div>
                <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.subUsers') }}</div>
                <EmptyState v-if="detail.sub_users.length === 0" :title="t('admin.agents.detail.noSubUsers')" class="py-3" />
                <div v-else class="mt-2 overflow-x-auto">
                  <table class="w-full text-xs">
                    <thead>
                      <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.columns.email') }}</th>
                        <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.balance') }}</th>
                        <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.actions') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="u in detail.sub_users"
                        :key="u.user_id"
                        class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                      >
                        <td class="px-3 py-2">
                          <div class="text-gray-900 dark:text-gray-100">{{ u.email }}</div>
                          <div v-if="u.username" class="text-xs text-gray-500 dark:text-gray-400">{{ u.username }}</div>
                        </td>
                        <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">¥{{ money(u.balance) }}</td>
                        <td class="px-3 py-2 text-right">
                          <button
                            type="button"
                            class="rounded px-2 py-1 text-xs text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:text-gray-400 dark:hover:bg-dark-700"
                            @click="doUnassign(u.user_id)"
                          >
                            {{ t('admin.agents.detail.unassign') }}
                          </button>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </div>
            <!-- ⑤ 账单汇总（代理商本人 + 名下子用户） -->
            <div v-else-if="activeTab === 'billing'" class="space-y-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.billing.title') }}</div>
                  <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.hint') }}</div>
                </div>
                <input
                  v-model="billingPeriod"
                  type="month"
                  class="rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                  :title="t('billing.periodHint')"
                  @change="loadBillingSummary"
                />
              </div>

              <LoadingSpinner v-if="billingLoading" class="py-10" />

              <template v-else-if="billingSummary">
                <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
                  <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.userCount') }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">{{ billingSummary.user_count }}</div>
                  </div>
                  <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.totalConsume') }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">¥{{ money(billingSummary.total_consume) }}</div>
                  </div>
                  <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.ledgerIncome') }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">¥{{ money(billingSummary.ledger_income) }}</div>
                  </div>
                  <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.ledgerExpense') }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">¥{{ money(billingSummary.ledger_expense) }}</div>
                  </div>
                  <div class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.billing.totalBalance') }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">¥{{ money(billingSummary.total_balance) }}</div>
                  </div>
                </div>

                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.billing.byUser') }}</div>
                  <div class="mt-2 overflow-x-auto">
                    <table class="w-full text-xs">
                      <thead>
                        <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                          <th class="px-3 py-2 font-medium">{{ t('admin.agents.columns.email') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.consume') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.requests') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.tokens') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.balance') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.actions') }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr
                          v-for="u in billingSummary.users"
                          :key="u.user_id"
                          class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                        >
                          <td class="px-3 py-2">
                            <div class="flex items-center gap-2">
                              <span class="text-gray-900 dark:text-gray-100">{{ u.email }}</span>
                              <span
                                v-if="u.is_agent"
                                class="rounded bg-primary-50 px-1.5 py-0.5 text-[10px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                              >{{ t('admin.agents.detail.billing.agentSelf') }}</span>
                            </div>
                            <div v-if="u.username" class="text-xs text-gray-500 dark:text-gray-400">{{ u.username }}</div>
                          </td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ money(u.consume) }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ u.requests.toLocaleString() }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ fmtTokens(u.tokens) }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">¥{{ money(u.balance) }}</td>
                          <td class="px-3 py-2 text-right">
                            <button
                              type="button"
                              class="rounded px-2 py-1 text-xs text-primary-600 transition-colors hover:bg-primary-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                              @click="openUserBills(u)"
                            >
                              {{ t('admin.users.viewBills') }}
                            </button>
                          </td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>

                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.billing.byModel') }}</div>
                  <EmptyState v-if="billingSummary.by_model.length === 0" :title="t('admin.agents.detail.billing.noModelData')" class="py-3" />
                  <div v-else class="mt-2 overflow-x-auto">
                    <table class="w-full text-xs">
                      <thead>
                        <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                          <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.billing.model') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.requests') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.tokens') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.billing.consume') }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr
                          v-for="m in billingSummary.by_model"
                          :key="m.model"
                          class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                        >
                          <td class="px-3 py-2 text-gray-900 dark:text-gray-100">{{ m.model }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ m.requests.toLocaleString() }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-600 dark:text-gray-300">{{ fmtTokens(m.tokens) }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ money(m.consume) }}</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>
              </template>

              <EmptyState v-else :title="t('admin.agents.loadFailed')" class="py-10" />
            </div>

            <!-- ⑦ 出款审批（代理商出款申请：批准 → 线下打款 → 标记已打款） -->
            <div v-else-if="activeTab === 'withdrawals'" class="space-y-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.withdrawals.title') }}</div>
                  <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.withdrawals.hint') }}</div>
                </div>
                <select
                  v-model="wdStatus"
                  class="rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                  @change="onWithdrawalFilter"
                >
                  <option value="">{{ t('admin.agents.detail.withdrawals.statusAll') }}</option>
                  <option value="pending">{{ t('agent.wallet.withdrawals.statusPending') }}</option>
                  <option value="approved">{{ t('agent.wallet.withdrawals.statusApproved') }}</option>
                  <option value="paid">{{ t('agent.wallet.withdrawals.statusPaid') }}</option>
                  <option value="rejected">{{ t('agent.wallet.withdrawals.statusRejected') }}</option>
                </select>
              </div>

              <LoadingSpinner v-if="wdLoading" class="py-10" />
              <EmptyState v-else-if="wdRows.length === 0" :title="t('admin.agents.detail.withdrawals.empty')" class="py-8" />
              <div v-else>
                <div class="overflow-x-auto">
                  <table class="w-full text-xs">
                    <thead>
                      <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.withdrawals.agent') }}</th>
                        <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.detail.withdrawals.amount') }}</th>
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.withdrawals.note') }}</th>
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.withdrawals.status') }}</th>
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.withdrawals.appliedAt') }}</th>
                        <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.withdrawals.approver') }}</th>
                        <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.actions') }}</th>
                      </tr>
                    </thead>
                    <tbody>
                      <tr
                        v-for="w in wdRows"
                        :key="w.id"
                        class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                      >
                        <td class="px-3 py-2 text-gray-900 dark:text-gray-100">{{ w.agent_email || w.agent_name || `#${w.agent_id}` }}</td>
                        <td class="px-3 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ money(w.amount) }}</td>
                        <td class="px-3 py-2 text-gray-500 dark:text-gray-400">{{ w.note || '-' }}</td>
                        <td class="px-3 py-2">
                          <span :class="wdStatusClass(w.status)">{{ wdStatusLabel(w.status) }}</span>
                        </td>
                        <td class="px-3 py-2 text-gray-500 dark:text-gray-400">{{ formatDate(w.applied_at || w.created_at) }}</td>
                        <td class="px-3 py-2 text-gray-500 dark:text-gray-400">{{ w.applied_name || '-' }}</td>
                        <td class="px-3 py-2 text-right">
                          <button
                            v-if="w.status === 'pending'"
                            type="button"
                            class="mr-1 rounded px-2 py-1 text-xs text-emerald-600 transition-colors hover:bg-emerald-50 disabled:opacity-50 dark:text-emerald-400 dark:hover:bg-emerald-900/20"
                            :disabled="wdBusyId === w.id"
                            @click="doApprove(w)"
                          >
                            {{ wdBusyId === w.id ? t('admin.agents.detail.withdrawals.processing') : t('admin.agents.detail.withdrawals.approve') }}
                          </button>
                          <button
                            v-if="w.status === 'pending'"
                            type="button"
                            class="rounded px-2 py-1 text-xs text-rose-600 transition-colors hover:bg-rose-50 disabled:opacity-50 dark:text-rose-400 dark:hover:bg-rose-900/20"
                            :disabled="wdBusyId === w.id"
                            @click="doReject(w)"
                          >
                            {{ t('admin.agents.detail.withdrawals.reject') }}
                          </button>
                          <button
                            v-else-if="w.status === 'approved'"
                            type="button"
                            class="rounded px-2 py-1 text-xs text-primary-600 transition-colors hover:bg-primary-50 disabled:opacity-50 dark:text-primary-400 dark:hover:bg-primary-900/20"
                            :disabled="wdBusyId === w.id"
                            @click="doPay(w)"
                          >
                            {{ wdBusyId === w.id ? t('admin.agents.detail.withdrawals.processing') : t('admin.agents.detail.withdrawals.pay') }}
                          </button>
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <div v-if="wdTotal > wdPageSize" class="mt-3">
                  <Pagination :page="wdPage" :page-size="wdPageSize" :total="wdTotal" @update:page="onWdPage" @update:pageSize="onWdPageSize" />
                </div>
              </div>
            </div>

            <!-- ⑧ 结算单（与代理商门户「结算单」同口径） -->
            <div v-else-if="activeTab === 'settlement'" class="space-y-3">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.settlement.title') }}</div>
                  <div class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.settlement.hint') }}</div>
                </div>
                <div class="flex items-center gap-2">
                  <input
                    v-model="settleMonth"
                    type="month"
                    class="rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                    :title="t('admin.agents.detail.settlement.month')"
                    @change="loadSettlement"
                  />
                  <button
                    type="button"
                    class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
                    :disabled="settleDownloading"
                    @click="doSettleDownload"
                  >
                    {{ t('admin.agents.detail.settlement.download') }}
                  </button>
                </div>
              </div>

              <LoadingSpinner v-if="settleLoading" class="py-10" />

              <template v-else-if="settlement">
                <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
                  <div v-for="c in settlementCards" :key="c.key" class="rounded-lg border border-gray-100 p-3 dark:border-dark-700/50">
                    <div class="text-xs text-gray-500 dark:text-gray-400">{{ c.label }}</div>
                    <div class="mt-1 text-lg font-semibold text-gray-900 dark:text-gray-100">{{ c.value }}</div>
                  </div>
                </div>

                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('agent.wallet.settlement.detailTitle') }}</div>
                  <EmptyState v-if="settlement.rows.length === 0" :title="t('agent.wallet.settlement.empty')" class="py-3" />
                  <div v-else class="mt-2 overflow-x-auto">
                    <table class="w-full text-xs">
                      <thead>
                        <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                          <th class="px-3 py-2 font-medium">{{ t('agent.wallet.settlement.kind') }}</th>
                          <th class="px-3 py-2 font-medium">{{ t('agent.wallet.settlement.time') }}</th>
                          <th class="px-3 py-2 font-medium">{{ t('agent.wallet.settlement.party') }}</th>
                          <th class="px-3 py-2 text-right font-medium">{{ t('agent.wallet.settlement.amount') }}</th>
                          <th class="px-3 py-2 font-medium">{{ t('agent.wallet.settlement.note') }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        <tr
                          v-for="(row, idx) in settlement.rows"
                          :key="`${row.kind}:${row.time}:${idx}`"
                          class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                        >
                          <td class="px-3 py-2">
                            <span :class="settleKindClass(row.kind)">{{ settleKindLabel(row.kind) }}</span>
                          </td>
                          <td class="px-3 py-2 text-gray-500 dark:text-gray-400">{{ settleKindTime(row.time) }}</td>
                          <td class="px-3 py-2 text-gray-600 dark:text-gray-300">{{ row.party || '-' }}</td>
                          <td class="px-3 py-2 text-right tabular-nums text-gray-900 dark:text-gray-100">¥{{ money(row.amount) }}</td>
                          <td class="px-3 py-2 text-gray-500 dark:text-gray-400">{{ row.note || '-' }}</td>
                        </tr>
                      </tbody>
                    </table>
                  </div>
                </div>
              </template>

              <EmptyState v-else :title="t('admin.agents.loadFailed')" class="py-10" />
            </div>

            <!-- ⑥ 接入令牌（下游系统 server-to-server 凭证） -->
            <div v-else-if="activeTab === 'tokens'" class="space-y-3">
              <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <div class="text-sm font-medium text-gray-800 dark:text-gray-200">{{ t('admin.agents.detail.tokens.title') }}</div>
                  <div class="mt-1 max-w-2xl text-xs text-gray-500 dark:text-gray-400">{{ t('admin.agents.detail.tokens.hint') }}</div>
                </div>
                <div class="flex shrink-0 items-center gap-2">
                  <input
                    v-model="tokenNameDraft"
                    type="text"
                    class="w-48 rounded-md border border-gray-200 px-3 py-1.5 text-sm dark:border-dark-600 dark:bg-dark-700 dark:text-gray-100"
                    :placeholder="t('admin.agents.detail.tokens.namePlaceholder')"
                    maxlength="64"
                  />
                  <button
                    type="button"
                    class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white transition-colors hover:bg-primary-700 disabled:opacity-50"
                    :disabled="creatingToken"
                    @click="doCreateToken"
                  >
                    {{ creatingToken ? t('common.processing') : t('admin.agents.detail.tokens.create') }}
                  </button>
                </div>
              </div>

              <LoadingSpinner v-if="tokensLoading" class="py-8" />
              <EmptyState v-else-if="tokens.length === 0" :title="t('admin.agents.detail.tokens.empty')" class="py-8" />
              <div v-else class="overflow-x-auto">
                <table class="w-full text-xs">
                  <thead>
                    <tr class="border-b border-gray-100 text-left text-xs text-gray-500 dark:border-dark-700/50 dark:text-gray-400">
                      <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.tokens.name') }}</th>
                      <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.tokens.prefix') }}</th>
                      <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.tokens.lastUsed') }}</th>
                      <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.tokens.createdAt') }}</th>
                      <th class="px-3 py-2 font-medium">{{ t('admin.agents.detail.tokens.status') }}</th>
                      <th class="px-3 py-2 text-right font-medium">{{ t('admin.agents.columns.actions') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="tk in tokens"
                      :key="tk.id"
                      class="border-b border-gray-50 last:border-0 dark:border-dark-700/30"
                    >
                      <td class="px-3 py-2 text-gray-900 dark:text-gray-100">{{ tk.name || '—' }}</td>
                      <td class="px-3 py-2 font-mono text-xs text-gray-600 dark:text-gray-300">{{ tk.token_prefix }}…</td>
                      <td class="px-3 py-2 text-xs text-gray-500 dark:text-gray-400">{{ tk.last_used_at ? formatDate(tk.last_used_at) : t('admin.agents.detail.tokens.never') }}</td>
                      <td class="px-3 py-2 text-xs text-gray-500 dark:text-gray-400">{{ formatDate(tk.created_at) }}</td>
                      <td class="px-3 py-2">
                        <span
                          class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                          :class="tk.status === 'active'
                            ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                            : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
                        >
                          {{ tk.status === 'active' ? t('admin.agents.detail.tokens.active') : t('admin.agents.detail.tokens.revoked') }}
                        </span>
                      </td>
                      <td class="px-3 py-2 text-right">
                        <button
                          v-if="tk.status === 'active'"
                          type="button"
                          class="rounded px-2 py-1 text-xs text-rose-600 transition-colors hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-900/20"
                          @click="revokeTokenTarget = tk"
                        >
                          {{ t('admin.agents.detail.tokens.revoke') }}
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </template>
        </div>
      </div>

      <ConfirmDialog
        :show="revokeOpen"
        :title="t('admin.agents.demote.title')"
        :message="t('admin.agents.demote.message')"
        :confirm-text="t('admin.agents.demote.confirm')"
        :danger="true"
        @confirm="doRevoke"
        @cancel="revokeOpen = false"
      />

      <!-- 接入令牌明文：仅此一次展示，关闭后不可再查看 -->
      <div v-if="createdTokenPlain" class="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
        <div class="w-full max-w-lg rounded-xl bg-white p-3 shadow-xl dark:bg-dark-800">
          <div class="text-sm font-semibold text-gray-900 dark:text-gray-100">{{ t('admin.agents.detail.tokens.plainTitle') }}</div>
          <div class="mt-2 rounded-md border border-amber-200 bg-amber-50 p-2 text-xs text-amber-800 dark:border-amber-900/40 dark:bg-amber-900/20 dark:text-amber-300">
            {{ t('admin.agents.detail.tokens.plainWarning') }}
          </div>
          <div class="mt-3 break-all rounded-md bg-gray-50 p-3 font-mono text-xs text-gray-800 dark:bg-dark-700 dark:text-gray-200">{{ createdTokenPlain }}</div>
          <div class="mt-3 flex justify-end gap-2">
            <button
              type="button"
              class="rounded-md border border-gray-200 px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:text-gray-200 dark:hover:bg-dark-700"
              @click="copyCreatedToken"
            >
              {{ t('admin.agents.detail.tokens.copy') }}
            </button>
            <button
              type="button"
              class="rounded-md bg-primary-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-primary-700"
              @click="createdTokenPlain = ''"
            >
              {{ t('admin.agents.detail.tokens.plainDone') }}
            </button>
          </div>
        </div>
      </div>

      <ConfirmDialog
        :show="!!revokeTokenTarget"
        :title="t('admin.agents.detail.tokens.revoke')"
        :message="t('admin.agents.detail.tokens.revokeConfirm', { name: revokeTokenTarget?.name || revokeTokenTarget?.token_prefix || '' })"
        :confirm-text="t('admin.agents.detail.tokens.revoke')"
        :danger="true"
        @confirm="doRevokeToken"
        @cancel="revokeTokenTarget = null"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import Pagination from '@/components/common/Pagination.vue'
import StatusBadge from '@/components/common/StatusBadge.vue'
import { useAppStore } from '@/stores/app'
import { perTokenToMTok } from '@/components/admin/channel/types'
import {
  assignUserAgent,
  approveAgentWithdrawal,
  demoteAgent,
  downloadAdminAgentSettlementCSV,
  getAgentDetail,
  getAgentAnalyticsDetail,
  getAgentBillingSummary,
  getAdminAgentSettlement,
  listAdminAgentWithdrawals,
  createAgentToken,
  listAgentTokens,
  markAgentWithdrawalPaid,
  rejectAgentWithdrawal,
  revokeAgentToken,
  setAgentCostMultiplier,
  setAgentGroupAllowlist,
  setAgentGroups,
  searchAgentUsers,
  type AgentAnalyticsRow,
  type AgentAPIToken,
  type AgentBillingSummary,
  type AgentDetail,
  type AgentGroupRef,
  type AgentModelPricingEntry,
  type AgentSettlement,
  type AgentTrendPoint,
  type AgentUserRef,
  type AgentWithdrawal,
} from '@/api/agent'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  Tooltip,
  Legend,
  Filler,
} from 'chart.js'
import { Line } from 'vue-chartjs'

// 与 DashboardView / ProfitView 同一套注册（chart.js 的 register 幂等，重复注册无副作用）。
ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, BarElement, Tooltip, Legend, Filler)

/** 详情页：agentId 来自路由参数 /admin/agents/:id（不再是从抽屉传入的 prop）。 */
const route = useRoute()
const router = useRouter()
const agentId = computed(() => {
  const raw = Number(route.params.id)
  return Number.isFinite(raw) && raw > 0 ? raw : null
})

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const detail = ref<AgentDetail | null>(null)
const activeTab = ref<'overview' | 'groups' | 'pricing' | 'users' | 'billing' | 'tokens' | 'withdrawals' | 'settlement'>('overview')

const multiplierDraft = ref('')
const savingMultiplier = ref(false)
/** 平铺可售模型的勾选状态（模型名集合；分组是内部口径，见 modelPool） */
const selectedModels = ref<Set<string>>(new Set())
const savingModels = ref(false)
const assignKeyword = ref('')
const assignResults = ref<AgentUserRef[]>([])
/** 撤销代理商：确认框开关 + 提交中（成功后回列表页） */
const revokeOpen = ref(false)
const revoking = ref(false)

/**
 * 概览页的经营数据（近 30 天，与「管理端仪表盘 / 利润看板」同源口径）。
 * 与详情分开请求：经营数据取不到时概览仍要能显示规模与配置，不整页失败。
 */
const analyticsStats = ref<AgentAnalyticsRow | null>(null)
const analyticsTrend = ref<AgentTrendPoint[]>([])

// 账单汇总（代理商本人 + 名下子用户；账期按北京时间自然月）
const billingPeriod = ref(currentMonthStr())
const billingSummary = ref<AgentBillingSummary | null>(null)
const billingLoading = ref(false)

function currentMonthStr(): string {
  const now = new Date()
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`
}

/** 千分位 token 展示：>=1M 显示 M，>=1K 显示 K */
function fmtTokens(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0'
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`
  return String(n)
}

async function loadBillingSummary() {
  const id = agentId.value
  if (id === null) return
  billingLoading.value = true
  try {
    billingSummary.value = await getAgentBillingSummary(id, { period: billingPeriod.value })
  } catch (error) {
    billingSummary.value = null
    appStore.showError(t('admin.agents.loadFailed'))
  } finally {
    billingLoading.value = false
  }
}

/** 从汇总行跳到该用户的「查看账单」页（管理端账单中心） */
function openUserBills(u: { user_id: number; email: string }) {
  void router.push({ name: 'AdminUserBills', params: { id: u.user_id }, query: { email: u.email } })
}

// 接入令牌（下游系统 S2S 凭证；明文仅生成时展示一次）
const tokens = ref<AgentAPIToken[]>([])
const tokensLoading = ref(false)
const tokenNameDraft = ref('')
const creatingToken = ref(false)
const createdTokenPlain = ref('')
const revokeTokenTarget = ref<AgentAPIToken | null>(null)

async function loadTokens() {
  const id = agentId.value
  if (id === null) return
  tokensLoading.value = true
  try {
    tokens.value = await listAgentTokens(id)
  } catch (error) {
    tokens.value = []
    appStore.showError(t('admin.agents.loadFailed'))
  } finally {
    tokensLoading.value = false
  }
}

async function doCreateToken() {
  const id = agentId.value
  if (id === null) return
  creatingToken.value = true
  try {
    const created = await createAgentToken(id, tokenNameDraft.value.trim())
    createdTokenPlain.value = created.token
    tokenNameDraft.value = ''
    await loadTokens()
  } catch (error) {
    appStore.showError(t('admin.agents.actionFailed'))
  } finally {
    creatingToken.value = false
  }
}

async function doRevokeToken() {
  const id = agentId.value
  if (id === null || !revokeTokenTarget.value) return
  try {
    await revokeAgentToken(id, revokeTokenTarget.value.id)
    revokeTokenTarget.value = null
    await loadTokens()
    appStore.showSuccess(t('admin.agents.detail.tokens.revoked'))
  } catch (error) {
    appStore.showError(t('admin.agents.actionFailed'))
  }
}

function copyCreatedToken() {
  navigator.clipboard?.writeText(createdTokenPlain.value).then(
    () => appStore.showSuccess(t('admin.agents.detail.tokens.copied')),
    () => appStore.showError(t('admin.agents.actionFailed')),
  )
}

// ── 出款审批 ──
const wdStatus = ref('')
const wdRows = ref<AgentWithdrawal[]>([])
const wdTotal = ref(0)
const wdPage = ref(1)
const wdPageSize = ref(20)
const wdLoading = ref(false)
/** 行内操作中（同一条只允许一个动作在飞） */
const wdBusyId = ref<number | null>(null)

const wdStatusClass = (s: string) => {
  const base = 'rounded px-1.5 py-0.5 text-[10px] font-medium'
  if (s === 'pending') return `${base} bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300`
  if (s === 'approved') return `${base} bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300`
  if (s === 'paid') return `${base} bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300`
  if (s === 'rejected') return `${base} bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300`
  return `${base} bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400`
}
const wdStatusLabel = (s: string) => {
  const map: Record<string, string> = {
    pending: 'agent.wallet.withdrawals.statusPending',
    approved: 'agent.wallet.withdrawals.statusApproved',
    rejected: 'agent.wallet.withdrawals.statusRejected',
    paid: 'agent.wallet.withdrawals.statusPaid',
  }
  const key = map[s]
  return key ? t(key) : s
}

async function loadWithdrawals() {
  wdLoading.value = true
  try {
    const resp = await listAdminAgentWithdrawals({
      page: wdPage.value,
      page_size: wdPageSize.value,
      agent_id: agentId.value ?? undefined,
      ...(wdStatus.value ? { status: wdStatus.value } : {}),
    })
    wdRows.value = resp.items ?? []
    wdTotal.value = resp.total ?? 0
  } catch (error) {
    wdRows.value = []
    appStore.showError(t('admin.agents.loadFailed'))
  } finally {
    wdLoading.value = false
  }
}

function onWithdrawalFilter() {
  wdPage.value = 1
  void loadWithdrawals()
}
const onWdPage = (p: number) => { wdPage.value = p; void loadWithdrawals() }
const onWdPageSize = (s: number) => { wdPageSize.value = s; wdPage.value = 1; void loadWithdrawals() }

async function doApprove(w: AgentWithdrawal) {
  wdBusyId.value = w.id
  try {
    await approveAgentWithdrawal(w.id)
    appStore.showSuccess(t('admin.agents.detail.withdrawals.approved'))
    await loadWithdrawals()
  } catch (error) {
    // 报错原样回显（409 状态冲突等后端 message）
    appStore.showError((error as { message?: string } | null)?.message || t('admin.agents.actionFailed'))
  } finally {
    wdBusyId.value = null
  }
}

async function doReject(w: AgentWithdrawal) {
  const reason = window.prompt(t('admin.agents.detail.withdrawals.rejectPrompt'))
  if (reason === null) return // 取消
  wdBusyId.value = w.id
  try {
    await rejectAgentWithdrawal(w.id, reason.trim())
    appStore.showSuccess(t('admin.agents.detail.withdrawals.rejected'))
    await loadWithdrawals()
  } catch (error) {
    appStore.showError((error as { message?: string } | null)?.message || t('admin.agents.actionFailed'))
  } finally {
    wdBusyId.value = null
  }
}

async function doPay(w: AgentWithdrawal) {
  const note = window.prompt(t('admin.agents.detail.withdrawals.payPrompt'))
  if (note === null) return // 取消
  wdBusyId.value = w.id
  try {
    await markAgentWithdrawalPaid(w.id, note.trim())
    appStore.showSuccess(t('admin.agents.detail.withdrawals.paid'))
    await loadWithdrawals()
  } catch (error) {
    appStore.showError((error as { message?: string } | null)?.message || t('admin.agents.actionFailed'))
  } finally {
    wdBusyId.value = null
  }
}

// ── 结算单（与代理商门户同口径；汇总/明细文案复用 agent.wallet.settlement.*） ──
const settleMonth = ref(currentMonthStr())
const settlement = ref<AgentSettlement | null>(null)
const settleLoading = ref(false)
const settleDownloading = ref(false)

const settleKindLabel = (kind: string) => {
  const key = `agent.wallet.kinds.${kind}`
  const label = t(key)
  return label === key ? kind : label
}
const settleKindClass = (kind: string) => {
  const base = 'rounded px-1.5 py-0.5 text-[10px] font-medium'
  if (kind === 'allocate' || kind === 'withdrawal' || kind === 'withdrawal_pending') {
    return `${base} bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300`
  }
  if (kind === 'reclaim') return `${base} bg-sky-50 text-sky-700 dark:bg-sky-900/30 dark:text-sky-300`
  return `${base} bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300`
}
const settleKindTime = (s: string) => (s ? new Date(s).toLocaleString() : '-')

const settlementCards = computed(() => {
  const s = settlement.value?.summary
  const fmt = (v: number | undefined) => `¥${(v ?? 0).toFixed(2)}`
  return [
    { key: 'selfRecharge', label: t('agent.wallet.settlement.summary.selfRecharge'), value: fmt(s?.self_recharge) },
    { key: 'subUserRecharge', label: t('agent.wallet.settlement.summary.subUserRecharge'), value: fmt(s?.sub_user_recharge) },
    { key: 'allocated', label: t('agent.wallet.settlement.summary.allocated'), value: fmt(s?.allocated) },
    { key: 'reclaimed', label: t('agent.wallet.settlement.summary.reclaimed'), value: fmt(s?.reclaimed) },
    { key: 'withdrawalsPaid', label: t('agent.wallet.settlement.summary.withdrawalsPaid'), value: fmt(s?.withdrawals_paid) },
    { key: 'subUserConsumeActual', label: t('agent.wallet.settlement.summary.subUserConsumeActual'), value: fmt(s?.sub_user_consume_actual) },
    { key: 'subUserConsumeCost', label: t('agent.wallet.settlement.summary.subUserConsumeCost'), value: fmt(s?.sub_user_consume_cost) },
    { key: 'subUserCount', label: t('agent.wallet.settlement.summary.subUserCount'), value: String(s?.sub_user_count ?? 0) },
    { key: 'currentBalance', label: t('agent.wallet.settlement.summary.currentBalance'), value: fmt(s?.current_balance) },
    { key: 'currentAllocatable', label: t('agent.wallet.settlement.summary.currentAllocatable'), value: fmt(s?.current_allocatable) },
  ]
})

async function loadSettlement() {
  const id = agentId.value
  if (id === null || !settleMonth.value) return
  settleLoading.value = true
  try {
    settlement.value = await getAdminAgentSettlement(id, settleMonth.value)
  } catch (error) {
    settlement.value = null
    appStore.showError(t('agent.wallet.settlement.loadFailed'))
  } finally {
    settleLoading.value = false
  }
}

async function doSettleDownload() {
  const id = agentId.value
  if (id === null || !settleMonth.value) return
  settleDownloading.value = true
  try {
    await downloadAdminAgentSettlementCSV(id, settleMonth.value)
  } catch (error) {
    const message = (error as { message?: string } | null)?.message
    appStore.showError(message || t('admin.agents.detail.settlement.downloadFailed'))
  } finally {
    settleDownloading.value = false
  }
}

const tabs = computed(() => [
  { key: 'overview' as const, label: t('admin.agents.detail.tabs.overview') },
  { key: 'groups' as const, label: t('admin.agents.detail.tabs.groups') },
  { key: 'pricing' as const, label: t('admin.agents.detail.tabs.pricing') },
  { key: 'users' as const, label: t('admin.agents.detail.tabs.users') },
  { key: 'billing' as const, label: t('admin.agents.detail.tabs.billing') },
  { key: 'withdrawals' as const, label: t('admin.agents.detail.tabs.withdrawals') },
  { key: 'settlement' as const, label: t('admin.agents.detail.tabs.settlement') },
  { key: 'tokens' as const, label: t('admin.agents.detail.tabs.tokens') },
])

const money = (v: number | null | undefined) => (v == null ? '-' : Number(v).toFixed(2))
const formatDate = (s: string | undefined) => (s ? new Date(s).toLocaleDateString() : '-')
/** 账号状态文案（StatusBadge 需要 status + label 两个属性） */
const statusLabel = (s: string) => {
  if (s === 'active') return t('admin.agents.toolbar.statusActive')
  if (s === 'disabled') return t('admin.agents.toolbar.statusDisabled')
  return s
}
/**
 * 扁平的逐模型定价行：**不按分组分区**，一个模型一行。
 * 分组只作为定位条目的内部坐标（后端价目仍挂在分组上，计费口径不变）。
 */
const pricingRows = computed(() =>
  (detail.value?.groups ?? []).flatMap((g) =>
    (g.model_pricing ?? []).map((entry, idx) => ({ key: `${g.group_id}:${idx}`, entry })),
  ),
)
/** 单价基准（¥/MTok）：库里存 per-token，与代理商「定价管理」页 / 管理端定价管理同一口径 */
const toMTok = (v: number | null | undefined) => perTokenToMTok(v ?? null)
/** 条目成本倍率（管理端配的），未配置按 1 计 */
const entryMult = (e: AgentModelPricingEntry) =>
  e.cost_multiplier != null && e.cost_multiplier > 0 ? Number(e.cost_multiplier) : 1
const saleMult = (e: AgentModelPricingEntry) => {
  // 2026-10-10 拆分：对客售价只跟**代理商销售倍率**（agent_sale_multiplier）走；
  // 未配置回落平台销售倍率（兼容拆分前存量数据）。
  if (e.agent_sale_multiplier != null && e.agent_sale_multiplier > 0) return Number(e.agent_sale_multiplier)
  if (e.sale_multiplier != null && e.sale_multiplier > 0) return Number(e.sale_multiplier)
  return 1
}
/** 代理商倍率（本页草稿优先，未填按 1 计）。
 *  🔴 v-model 绑 type="number" 输入框时值会被 Vue 转成 number（不是 string），
 *  必须先 String() 再 trim，否则一打字就 TypeError 崩掉整个应用。 */
const agentMult = computed(() => {
  const raw = String(multiplierDraft.value ?? '').trim()
  if (raw === '') return 1
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 ? n : 1
})
/** 标准价 = 库里标准价（¥/MTok），不含任何倍率 —— 管理端成本价/代理商成本价由后面两列各自推导。
 *  改代理商倍率时本列不动。 */
const stdPrice = (e: AgentModelPricingEntry, field: 'input_price' | 'output_price') => {
  const base = toMTok(e[field])
  if (base == null) return '-'
  return base.toFixed(4)
}
/** 代理商成本价 = 标准价 × 条目成本倍率 × 代理商倍率（¥/MTok；改代理商倍率时实时联动） */
const agentCostPrice = (e: AgentModelPricingEntry, field: 'input_price' | 'output_price') => {
  const base = toMTok(e[field])
  if (base == null) return '-'
  return (base * entryMult(e) * agentMult.value).toFixed(4)
}
/** 代理商销售价 = 代理商成本价 × 代理商的销售倍率（¥/MTok，只读展示） */
const agentSalePrice = (e: AgentModelPricingEntry, field: 'input_price' | 'output_price') => {
  const base = toMTok(e[field])
  if (base == null) return '-'
  return (base * entryMult(e) * agentMult.value * saleMult(e)).toFixed(4)
}

/** 规模与配置（tokens / 销售额挪到下方「经营数据」，避免同口径重复两遍） */
const overviewCards = computed(() => {
  const a = detail.value?.agent
  return [
    { key: 'subUsers', label: t('admin.agents.columns.subUsers'), value: String(a?.sub_user_count ?? 0) },
    { key: 'groups', label: t('admin.agents.columns.groups'), value: String(a?.group_count ?? 0) },
    { key: 'multiplier', label: t('admin.agents.detail.agentMultiplier'), value: a?.agent_cost_multiplier != null ? `×${Number(a.agent_cost_multiplier).toFixed(2)}` : '-' },
    { key: 'balance', label: t('admin.agents.columns.balance'), value: `¥${money(a?.balance)}` },
  ]
})

/**
 * 经营数据卡（近 30 天）。
 * 🔴 口径与代理商端利润看板、管理端利润看板逐字一致：revenue = Σ actual_cost（子用户实付）、
 * cost = Σ total_cost（平台成本），profit = revenue − cost ⇒ 三处数字可互相对账。
 */
const analyticsCards = computed(() => {
  const s = analyticsStats.value
  const fmtMoney = (v: number | undefined) => `¥${(v ?? 0).toFixed(2)}`
  const pct = (v: number | undefined) => `${((v ?? 0) * 100).toFixed(1)}%`
  const normal = 'text-gray-900 dark:text-gray-100'
  const negative = 'text-rose-600 dark:text-rose-400'
  return [
    { key: 'requests', label: t('admin.agents.analytics.requests'), value: (s?.request_count ?? 0).toLocaleString(), tone: normal },
    { key: 'tokens', label: t('admin.agents.analytics.tokens'), value: (s?.tokens ?? 0).toLocaleString(), tone: normal },
    { key: 'activeUsers', label: t('admin.agents.analytics.activeUsers'), value: String(s?.active_users ?? 0), tone: normal },
    { key: 'revenue', label: t('admin.agents.analytics.revenue'), value: fmtMoney(s?.revenue), tone: normal },
    { key: 'cost', label: t('admin.agents.analytics.cost'), value: fmtMoney(s?.cost), tone: normal },
    { key: 'profit', label: t('admin.agents.analytics.profit'), value: fmtMoney(s?.profit), tone: (s?.profit ?? 0) < 0 ? negative : normal },
    { key: 'margin', label: t('admin.agents.analytics.margin'), value: pct(s?.margin), tone: (s?.margin ?? 0) < 0 ? negative : normal },
  ]
})

/** 近 30 天趋势：左轴收入（¥）、右轴 tokens —— 两个量纲差三个数量级，必须分轴。 */
const trendChartData = computed(() => ({
  labels: analyticsTrend.value.map((p) => p.date.slice(5)),
  datasets: [
    {
      label: t('admin.agents.analytics.revenue'),
      data: analyticsTrend.value.map((p) => p.revenue),
      borderColor: 'rgb(59, 130, 246)',
      backgroundColor: 'rgba(59, 130, 246, 0.15)',
      yAxisID: 'y',
      tension: 0.3,
      fill: true,
    },
    {
      label: t('admin.agents.analytics.tokens'),
      data: analyticsTrend.value.map((p) => p.tokens),
      borderColor: 'rgb(16, 185, 129)',
      backgroundColor: 'rgba(16, 185, 129, 0.15)',
      yAxisID: 'y1',
      tension: 0.3,
      fill: false,
    },
  ],
}))

const trendOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { mode: 'index' as const, intersect: false },
  plugins: {
    legend: { position: 'bottom' as const, labels: { boxWidth: 12, font: { size: 11 } } },
  },
  scales: {
    y: { position: 'left' as const, beginAtZero: true },
    y1: {
      position: 'right' as const,
      beginAtZero: true,
      grid: { drawOnChartArea: false },
    },
  },
}))

const load = async (id: number) => {
  loading.value = true
  try {
    // 详情 + 经营数据并行取。经营数据（近 30 天）失败**不阻断详情** —— 概览仍要能展示规模与配置。
    const [d, analytics] = await Promise.all([
      getAgentDetail(id),
      getAgentAnalyticsDetail(id).catch(() => null),
    ])
    detail.value = d
    analyticsStats.value = analytics?.stats ?? null
    analyticsTrend.value = analytics?.trend ?? []
    multiplierDraft.value = d.agent.agent_cost_multiplier != null ? String(d.agent.agent_cost_multiplier) : ''
    // 平铺勾选态 = 当前**实际可售**集（只看已有分组）。白名单启用时取「白名单 ∩ 已定价模型」——
    // 分组编辑表单会把平台目录默认全选进白名单（可能含未定价模型），那些模型无法计费、不算可售，
    // 否则就会出现「徽章 13 个、可勾 6 个」的对不上。未启用白名单 = 该组全部已定价模型。
    // 🔴 候选分组（未指派）只进池子供勾选，绝不预选 —— 否则打开抽屉直接点保存会把全部分组授权出去。
    const sellable = new Set<string>()
    for (const g of d.groups) {
      const priced = new Set(g.candidate_models ?? [])
      const allow = g.allowlist_enabled
        ? (g.allowed_models ?? []).filter((m) => priced.has(m))
        : [...priced]
      allow.forEach((m) => sellable.add(m))
    }
    selectedModels.value = sellable
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.loadFailed'))
    detail.value = null
  } finally {
    loading.value = false
  }
}

/**
 * 撤销代理商：后端事务内解绑其可售分组、名下用户回归平台直属，角色降回普通用户
 * （代理商资产与数据随之清空）。成功后回列表页——该用户已不是代理商，详情页无意义。
 */
const doRevoke = async () => {
  const id = agentId.value
  revokeOpen.value = false
  if (id === null || revoking.value) return
  revoking.value = true
  try {
    await demoteAgent(id)
    appStore.showSuccess(t('admin.agents.demote.done'))
    void router.push({ name: 'AdminAgents' })
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  } finally {
    revoking.value = false
  }
}

watch(activeTab, (tab) => {
  if (tab === 'billing' && !billingSummary.value && !billingLoading.value) {
    void loadBillingSummary()
  }
  if (tab === 'withdrawals' && !wdLoading.value) {
    void loadWithdrawals()
  }
  if (tab === 'settlement' && !settlement.value && !settleLoading.value) {
    void loadSettlement()
  }
  if (tab === 'tokens' && !tokensLoading.value) {
    void loadTokens()
  }
})

watch(
  agentId,
  (id) => {
    if (id === null) {
      detail.value = null
      return
    }
    activeTab.value = 'overview'
    billingSummary.value = null
    billingPeriod.value = currentMonthStr()
    tokens.value = []
    wdStatus.value = ''
    wdRows.value = []
    wdPage.value = 1
    settlement.value = null
    settleMonth.value = currentMonthStr()
    assignKeyword.value = ''
    assignResults.value = []
    void load(id)
  },
  { immediate: true },
)

/**
 * 平铺可售模型池：候选分组（可指派的）∪ 已有分组，按模型名去重。
 * 分组只是内部结算口径 —— 每个模型记录它所在的全部分组，保存时按分组还原成
 * 「指派（SetAgentGroups）+ 逐分组白名单（SetAgentGroupAllowlist）」两个既有调用。
 */
const modelPool = computed(() => {
  const groupsById = new Map<number, AgentGroupRef>()
  const modelsOf = new Map<string, { groups: number[]; platform: string }>()
  for (const g of [...(detail.value?.group_candidates ?? []), ...(detail.value?.groups ?? [])]) {
    if (groupsById.has(g.group_id)) continue
    groupsById.set(g.group_id, g)
    for (const m of g.candidate_models ?? []) {
      const rec = modelsOf.get(m)
      if (rec) {
        if (!rec.groups.includes(g.group_id)) rec.groups.push(g.group_id)
      } else {
        modelsOf.set(m, { groups: [g.group_id], platform: g.platform || '-' })
      }
    }
  }
  const models = [...modelsOf.keys()].sort((a, b) => a.localeCompare(b))
  return {
    models,
    groupsOf: (m: string) => modelsOf.get(m)?.groups ?? [],
    platformOf: (m: string) => modelsOf.get(m)?.platform ?? '-',
    groupById: groupsById,
  }
})

const allModelsSelected = computed(
  () => modelPool.value.models.length > 0 && modelPool.value.models.every((m) => selectedModels.value.has(m)),
)

const toggleModel = (m: string) => {
  const next = new Set(selectedModels.value)
  if (next.has(m)) next.delete(m)
  else next.add(m)
  selectedModels.value = next
}

const toggleAllModels = () => {
  selectedModels.value = allModelsSelected.value
    ? new Set<string>()
    : new Set(modelPool.value.models)
}

/**
 * 保存平铺勾选：按模型名还原到分组 ——
 * ① 勾了模型的分组指派给代理商（SetAgentGroups，其余自动解绑）；
 * ② 逐分组写白名单（SetAgentGroupAllowlist，SQL 守卫 owner_agent_id 保证只能写自己的分组）；
 * ③ 某分组全部模型都被勾选 ⇒ 写空白名单（= 不启用，分组后续新增模型自动可售）。
 */
const saveModels = async () => {
  const d = detail.value
  if (!d) return
  savingModels.value = true
  try {
    const pool = modelPool.value
    const byGroup = new Map<number, string[]>()
    for (const m of selectedModels.value) {
      for (const gid of pool.groupsOf(m)) {
        const arr = byGroup.get(gid) ?? []
        arr.push(m)
        byGroup.set(gid, arr)
      }
    }
    await setAgentGroups(d.agent.user_id, [...byGroup.keys()])
    for (const [gid, models] of byGroup) {
      const candidates = pool.groupById.get(gid)?.candidate_models ?? []
      const full = candidates.length > 0 && candidates.every((m) => models.includes(m))
      await setAgentGroupAllowlist(d.agent.user_id, gid, full ? [] : models)
    }
    await load(d.agent.user_id)
    appStore.showSuccess(t('admin.agents.detail.saved'))
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  } finally {
    savingModels.value = false
  }
}

const saveAgentMultiplier = async () => {
  const d = detail.value
  if (!d) return
  const raw = String(multiplierDraft.value ?? '').trim()
  let value: number | null = null
  if (raw !== '') {
    const n = Number(raw)
    if (!Number.isFinite(n) || n < 0) {
      appStore.showError(t('admin.agents.detail.agentMultiplierInvalid'))
      return
    }
    value = n
  }
  savingMultiplier.value = true
  try {
    const resp = await setAgentCostMultiplier(d.agent.user_id, value)
    if (resp.agent) d.agent = resp.agent
    appStore.showSuccess(t('admin.agents.detail.saved'))
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  } finally {
    savingMultiplier.value = false
  }
}

const onAssignInput = async () => {
  if (!assignKeyword.value.trim()) {
    assignResults.value = []
    return
  }
  try {
    assignResults.value = await searchAgentUsers(assignKeyword.value, 'unassigned')
  } catch (error) {
    console.error(error)
    assignResults.value = []
  }
}

const doAssign = async (u: AgentUserRef) => {
  const d = detail.value
  if (!d) return
  try {
    await assignUserAgent(u.user_id, d.agent.user_id)
    assignKeyword.value = ''
    assignResults.value = []
    await load(d.agent.user_id)
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  }
}

const doUnassign = async (userId: number) => {
  const d = detail.value
  if (!d) return
  try {
    await assignUserAgent(userId, null)
    await load(d.agent.user_id)
  } catch (error) {
    console.error(error)
    appStore.showError(t('admin.agents.actionFailed'))
  }
}
</script>
