/**
 * 代理商（一级多租户）API。
 * - 管理端：/admin/agents/*（仅管理员，代理商进不来）
 * - 代理商自助：/agent/*（仅 role=agent）
 */
import axios, { AxiosError, AxiosResponse } from 'axios'
import { apiClient } from './client'
import { getAPIBaseURL } from './url'
import type { PaginatedResponse } from '@/types'

export interface AgentSummary {
  user_id: number
  email: string
  username: string
  status: string
  balance: number
  invite_code: string
  sub_user_count: number
  group_count: number
  tokens: number
  /** 销售额 = 子用户区间内实付之和（actual_cost，计费落库真值） */
  sales_amount: number
  created_at: string
  /** 代理商倍率（管理员设，迁移 246）：代理商成本价 = 管理端成本价 × 本倍率 */
  agent_cost_multiplier: number | null
}

export interface AgentSubUser {
  user_id: number
  email: string
  username: string
  status: string
  balance: number
  tokens: number
  cost: number
  created_at: string
}

/**
 * 逐模型定价条目 —— 与管理员侧定价管理同构（service.ChannelModelPricing）。
 * 成本价 = 标准价 × cost_multiplier；销售价 = 标准价 × sale_multiplier。
 * 计费落地：total_cost = 成本价费用、actual_cost = 销售价费用 ⇒ 毛利 = 两列相减。
 */
export interface AgentModelPricingEntry {
  id?: number
  models: string[]
  billing_mode?: string
  input_price?: number | null
  output_price?: number | null
  cost_multiplier?: number | null
  sale_multiplier?: number | null
  /** 代理商销售倍率（2026-10-10 拆分）：代理商在「定价管理」页设，只驱动对客售价；null = 未配置 */
  agent_sale_multiplier?: number | null
  // 其余字段（区间价/视频档位价/按次价等）原样透传，不在此展开
  [key: string]: unknown
}

export interface AgentGroupRef {
  group_id: number
  name: string
  platform: string
  status: string
  owner_agent_id: number | null
  /** 分组级销售倍率（逐模型条目未配置时的回落值），代理商可改 */
  sale_multiplier: number | null
  model_count: number
  /** 该分组是否启用了模型级白名单 */
  allowlist_enabled: boolean
  /** 白名单内的模型（未启用时为空 = 全部可售） */
  allowed_models: string[]
  /** 该分组可勾选的模型全集（= model_pricing[].models 并集） */
  candidate_models: string[]
  /** 该分组当前的逐模型定价条目（标准价/成本倍率由管理员配置，代理商只读；销售倍率可改） */
  model_pricing: AgentModelPricingEntry[]
  /** 代理商倍率（管理员在代理商管理里设，代理商只读）；null = 未配置（按 1 计） */
  agent_cost_multiplier: number | null
}

export interface AgentUsageRow {
  id: number
  created_at: string
  user_id: number
  user_email: string
  model: string
  requested_model: string
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  total_tokens: number
  total_cost: number
  actual_cost: number
  duration_ms: number
}

export interface AgentProfitGroup {
  group_id: number
  group_name: string
  revenue: number
  cost: number
  profit: number
  tokens: number
  request_count: number
}

export interface AgentProfit {
  revenue: number
  cost: number
  profit: number
  margin: number
  tokens: number
  request_count: number
  cost_known: boolean
  groups: AgentProfitGroup[]
}

export interface AgentTrendPoint {
  date: string
  tokens: number
  revenue: number
  request_count: number
}

export interface AgentModelStatRow {
  model: string
  tokens: number
  revenue: number
  request_count: number
}

export interface AgentDashboardData {
  overview: AgentOverview
  trend: AgentTrendPoint[]
  models: AgentModelStatRow[]
}

export interface AgentOrderRow {
  id: number
  created_at: string
  user_id: number
  user_email: string
  amount: number
  pay_amount: number
  status: string
  payment_type: string
  out_trade_no: string
}

export interface AgentUserRef {
  user_id: number
  email: string
  username: string
  role: string
  status: string
}

export interface AgentOverview {
  agent_id: number
  email: string
  invite_code: string
  sub_user_count: number
  group_count: number
  tokens: number
  sales_amount: number
  request_count: number
}

export interface AgentListParams {
  page?: number
  page_size?: number
  keyword?: string
  start_time?: string
  end_time?: string
  /** 账号状态：active / disabled（空 = 不限） */
  status?: string
  /** 是否已设代理商倍率：1 = 已设，0 = 未设（不传 = 不限） */
  multiplier_set?: 0 | 1
  /** 排序列（白名单：id/email/created_at/balance/agent_cost_multiplier/sub_user_count/group_count/tokens/sales_amount） */
  sort?: string
  order?: 'asc' | 'desc'
}

/** 批量操作动作（与后端 repository.AgentBatch* 一一对应） */
export type AgentBatchAction = 'cost_multiplier' | 'status' | 'demote'

export interface AgentBatchPayload {
  user_ids: number[]
  action: AgentBatchAction
  /** action=cost_multiplier 时使用；null / 省略 = 清除（按 1 计） */
  cost_multiplier?: number | null
  /** action=status 时使用 */
  status?: 'active' | 'disabled'
}

/** 管理员：批量操作代理商（设倍率 / 启停 / 降级）。返回实际生效条数。 */
export async function batchAgents(payload: AgentBatchPayload): Promise<{ affected: number }> {
  const { data } = await apiClient.post<{ affected: number }>('/admin/agents/batch', payload)
  return data
}

export interface AgentDetail {
  agent: AgentSummary
  groups: AgentGroupRef[]
  group_candidates: AgentGroupRef[]
  sub_users: AgentSubUser[]
}

/** 管理员：代理商列表 */
export async function listAgents(params: AgentListParams = {}): Promise<PaginatedResponse<AgentSummary>> {
  const { data } = await apiClient.get<PaginatedResponse<AgentSummary>>('/admin/agents', { params })
  return data
}

/** 管理员：代理商详情 */
export async function getAgentDetail(id: number, params: AgentListParams = {}): Promise<AgentDetail> {
  const { data } = await apiClient.get<AgentDetail>(`/admin/agents/${id}`, { params })
  return data
}

/** 管理员：检索可指派/可提升的用户 */
export async function searchAgentUsers(keyword: string, scope: 'all' | 'unassigned' = 'all'): Promise<AgentUserRef[]> {
  const { data } = await apiClient.get<AgentUserRef[]>('/admin/agents/candidates', { params: { keyword, scope } })
  return data
}

/** 管理员：把既有用户提升为代理商 */
export async function promoteAgent(userId: number): Promise<{ user_id: number; invite_code: string }> {
  const { data } = await apiClient.post<{ user_id: number; invite_code: string }>('/admin/agents', { user_id: userId })
  return data
}

/** 管理员：取消代理商身份 */
export async function demoteAgent(id: number): Promise<void> {
  await apiClient.delete(`/admin/agents/${id}`)
}

/**
 * 管理员：设置代理商的白名单分组（**只做归属，不设任何倍率** —— 定价归代理商）。
 */
export async function setAgentGroups(id: number, groupIds: number[]): Promise<{ groups: AgentGroupRef[] }> {
  const { data } = await apiClient.put<{ groups: AgentGroupRef[] }>(`/admin/agents/${id}/groups`, {
    group_ids: groupIds,
  })
  return data
}

/**
 * 管理员：设置某分组的**模型级白名单**（精确到模型）。
 * 写入该分组的 model_allowlist，由既有网关中间件在请求时拦截（model_not_allowed）。
 */
export async function setAgentGroupAllowlist(
  id: number,
  groupId: number,
  models: string[],
): Promise<{ groups: AgentGroupRef[] }> {
  const { data } = await apiClient.put<{ groups: AgentGroupRef[] }>(`/admin/agents/${id}/group-allowlist`, {
    group_id: groupId,
    models,
  })
  return data
}

/**
 * 管理员：设置**代理商倍率**（迁移 246，按代理商一个值）。
 *
 * 口径：代理商成本价 = 管理端成本价（标准价 × 条目成本倍率）× 本倍率；
 * 用户实付 / 模型广场价 = 代理商成本价 × 代理商的销售倍率。
 * 传 null 或 <= 0 = 清除配置（按 1 计）。
 */
export async function setAgentCostMultiplier(
  id: number,
  multiplier: number | null,
): Promise<{ agent: AgentSummary }> {
  const { data } = await apiClient.put<{ agent: AgentSummary }>(`/admin/agents/${id}/cost-multiplier`, {
    agent_cost_multiplier: multiplier,
  })
  return data
}

/** 管理员：设置某个用户的归属代理商（agentId 为 null 表示回到平台直属） */
export async function assignUserAgent(userId: number, agentId: number | null): Promise<void> {
  await apiClient.put('/admin/agents/assign', { user_id: userId, agent_id: agentId })
}

/** 代理商：我的概览 */
export async function getAgentOverview(): Promise<AgentOverview> {
  const { data } = await apiClient.get<AgentOverview>('/agent/overview')
  return data
}

/** 代理商：我的子用户 */
export async function getAgentSubUsers(): Promise<AgentSubUser[]> {
  const { data } = await apiClient.get<AgentSubUser[]>('/agent/users')
  return data
}

/** 代理商：我的可售模型（白名单分组） */
export async function getAgentGroups(): Promise<AgentGroupRef[]> {
  const { data } = await apiClient.get<AgentGroupRef[]>('/agent/groups')
  return data
}

/** 任意登录用户：按邀请码归因到自己所属的代理商（一次性写入） */
export async function attachToAgent(code: string): Promise<{ agent_id: number; attached: boolean }> {
  const { data } = await apiClient.post<{ agent_id: number; attached: boolean }>('/agent/attach', { code })
  return data
}

/** 代理商：仪表盘（概览 + 按天趋势 + 模型分布） */
export async function getAgentDashboard(): Promise<AgentDashboardData> {
  const { data } = await apiClient.get<AgentDashboardData>('/agent/dashboard')
  return data
}

/** 代理商：利润看板 */
export async function getAgentProfit(): Promise<AgentProfit> {
  const { data } = await apiClient.get<AgentProfit>('/agent/profit')
  return data
}

/**
 * 代理商：设置**自己**分组的逐模型**代理商销售倍率**。
 *
 * 🔴 只提交 agent_sale_multiplier（2026-10-10 拆分）：标准价（= 代理商的成本，管理员配置）、
 * 平台销售倍率（sale_multiplier）与其余字段一律由服务端以库里现值为准（服务端合并写入），
 * 前端多塞任何字段都会被忽略。
 */
export async function updateAgentGroupModelPricing(
  groupId: number,
  overrides: { models: string[]; agent_sale_multiplier: number | null }[],
): Promise<{ groups: AgentGroupRef[] }> {
  const { data } = await apiClient.put<{ groups: AgentGroupRef[] }>('/agent/group-pricing', {
    group_id: groupId,
    overrides,
  })
  return data
}

/** 代理商：使用记录（其子用户的请求明细） */
export async function getAgentUsage(params: { page?: number; page_size?: number } = {}): Promise<PaginatedResponse<AgentUsageRow>> {
  const { data } = await apiClient.get<PaginatedResponse<AgentUsageRow>>('/agent/usage', { params })
  return data
}

/** 代理商：订单管理（其子用户在平台侧的订单） */
export async function getAgentOrders(params: { page?: number; page_size?: number } = {}): Promise<PaginatedResponse<AgentOrderRow>> {
  const { data } = await apiClient.get<PaginatedResponse<AgentOrderRow>>('/agent/orders', { params })
  return data
}

/** 代理商钱包流水一行（kind 见 AgentWalletKind* 四种）。 */
export interface AgentWalletLedgerRow {
  id: number
  /** self_recharge | user_recharge | allocate | reclaim */
  kind: string
  amount: number
  allocatable_after: number
  user_id: number
  user_email: string
  note: string
  created_at: string
}

/**
 * 代理商钱包汇总（迁移 247）。
 *
 * 口径：余额 = ①自己充值 + ②名下用户充值；**只有 ① 的未分配部分（allocatable_balance）
 * 可以给名下用户充值**，那是唯一限额依据。
 */
export interface AgentWallet {
  balance: number
  allocatable_balance: number
  self_recharge_total: number
  user_recharge_total: number
  allocated_total: number
  ledger_items: AgentWalletLedgerRow[]
  ledger_total: number
  ledger_page: number
  ledger_page_size: number
}

/** 代理商：钱包（余额构成 + 可分配余额 + 流水分页） */
export async function getAgentWallet(params: { page?: number; page_size?: number } = {}): Promise<AgentWallet> {
  const { data } = await apiClient.get<AgentWallet>('/agent/wallet', { params })
  return data
}

// ---------------------------------------------------------------------------
// 管理端 · 代理商维度分析（0.2.108）
//
// 口径与代理商端利润看板逐字一致：revenue = Σ usage_logs.actual_cost（子用户实付）、
// cost = Σ usage_logs.total_cost（平台成本）、profit = revenue − cost；平台直客不计入。
// ---------------------------------------------------------------------------

/** 单个代理商在区间内的经营指标。 */
export interface AgentAnalyticsRow {
  agent_id: number
  /** 代理商编号（如 DL01），未发号为 "" */
  agent_code: string
  email: string
  username: string
  /** 名下子用户总数（含零用量） */
  sub_user_count: number
  /** 区间内有过调用的子用户数 */
  active_users: number
  request_count: number
  tokens: number
  /** 用户实付（Σ actual_cost） */
  revenue: number
  /** 平台成本（Σ total_cost） */
  cost: number
  profit: number
  /** 毛利率 = profit / revenue（revenue 为 0 时是 0） */
  margin: number
}

/** 全部代理商的经营汇总 + 逐代理商明细。 */
export interface AgentAnalytics {
  agent_count: number
  sub_user_count: number
  active_users: number
  request_count: number
  tokens: number
  revenue: number
  cost: number
  profit: number
  margin: number
  /** 按收入降序（零收入的按 id 顺序排在后面） */
  agents: AgentAnalyticsRow[]
}

/**
 * 管理员：代理商维度分析（汇总 + 逐代理商明细）。
 * 供「管理端仪表盘 · 代理商及旗下用户」与「利润看板 · 代理商利润细节」共用。
 */
export async function getAgentAnalytics(
  params: { start_time?: string; end_time?: string } = {},
): Promise<AgentAnalytics> {
  const { data } = await apiClient.get<AgentAnalytics>('/admin/agents/analytics', { params })
  return data
}

/**
 * 管理员：单个代理商的经营指标 + 按天趋势（代理商详情页概览）。
 * stats 与 getAgentAnalytics 的明细行**同源**（后端从同一份聚合里取那一行），故三处数字可对账。
 */
export async function getAgentAnalyticsDetail(
  id: number,
  params: { start_time?: string; end_time?: string } = {},
): Promise<{ stats: AgentAnalyticsRow; trend: AgentTrendPoint[] }> {
  const { data } = await apiClient.get<{ stats: AgentAnalyticsRow; trend: AgentTrendPoint[] }>(
    `/admin/agents/${id}/analytics`,
    { params },
  )
  return data
}

// ── 代理商账单汇总（管理员：代理商详情 →「账单汇总」） ──────────────────────

export interface TenantBillingUserRow {
  user_id: number
  email: string
  username: string
  role: string
  status: string
  is_agent: boolean
  balance: number
  consume: number
  tokens: number
  requests: number
}

export interface TenantBillingModelRow {
  model: string
  tokens: number
  requests: number
  consume: number
}

export interface AgentBillingSummary {
  period_label: string
  timezone: string
  users: TenantBillingUserRow[]
  by_model: TenantBillingModelRow[]
  user_count: number
  total_balance: number
  total_consume: number
  total_tokens: number
  total_requests: number
  ledger_income: number
  ledger_expense: number
  ledger_consume: number
  ledger_frozen_net: number
}

/** 管理员：代理商租户（本人 + 名下子用户）账单汇总，账期按北京时间自然月。 */
export async function getAgentBillingSummary(
  id: number,
  params: { period?: string } = {},
): Promise<AgentBillingSummary> {
  const { data } = await apiClient.get<AgentBillingSummary>(`/admin/agents/${id}/billing/summary`, { params })
  return data
}

// ── 代理商接入令牌 + 下游 S2S 开号（管理员在代理商详情维护令牌） ──────────────

export interface AgentAPIToken {
  id: number
  agent_user_id: number
  name: string
  token_prefix: string
  status: 'active' | 'revoked'
  last_used_at: string | null
  created_at: string
  revoked_at: string | null
}

/** 生成接入令牌（明文仅在本次响应返回一次，务必立刻交付客户） */
export async function createAgentToken(
  agentId: number,
  name = '',
): Promise<{ id: number; name: string; token: string; token_prefix: string; created_at: string }> {
  const { data } = await apiClient.post(`/admin/agents/${agentId}/tokens`, { name })
  return data
}

export async function listAgentTokens(agentId: number): Promise<AgentAPIToken[]> {
  const { data } = await apiClient.get<{ items: AgentAPIToken[] }>(`/admin/agents/${agentId}/tokens`)
  return data.items ?? []
}

export async function revokeAgentToken(agentId: number, tokenId: number): Promise<void> {
  await apiClient.delete(`/admin/agents/${agentId}/tokens/${tokenId}`)
}

// ── 出款审批 + 月度结算（0.6.76） ─────────────────────────────────────────

/** 代理商出款申请（状态机：pending → approved → paid / rejected）。 */
export interface AgentWithdrawal {
  id: number
  agent_id: number
  agent_email?: string
  agent_name?: string
  amount: number
  note: string
  status: 'pending' | 'approved' | 'rejected' | 'paid'
  applied_by?: number
  applied_name?: string
  applied_at?: string
  reject_reason?: string
  paid_at?: string
  paid_note?: string
  created_at: string
}

/** 月度结算汇总（门户与管理端同口径）。 */
export interface AgentSettlementSummary {
  month: string
  self_recharge: number
  sub_user_recharge: number
  allocated: number
  reclaimed: number
  withdrawals_paid: number
  sub_user_consume_actual: number
  sub_user_consume_cost: number
  sub_user_count: number
  current_balance: number
  current_allocatable: number
  self_recharge_total: number
  user_recharge_total: number
}

/** 结算明细一行（kind 取值同钱包流水 + withdrawal_pending）。 */
export interface AgentSettlementRow {
  kind: string
  time: string
  party: string
  amount: number
  note: string
}

export interface AgentSettlement {
  summary: AgentSettlementSummary
  rows: AgentSettlementRow[]
}

/** 代理商：提交出款申请（金额 > 0；余额不足等错误 message 由后端原样返回） */
export async function requestAgentWithdrawal(payload: { amount: number; note?: string }): Promise<AgentWithdrawal> {
  const { data } = await apiClient.post<AgentWithdrawal>('/agent/wallet/withdrawals', payload)
  return data
}

/** 代理商：出款记录（status 空 = 不限） */
export async function getAgentWithdrawals(
  params: { page?: number; page_size?: number; status?: string } = {},
): Promise<PaginatedResponse<AgentWithdrawal>> {
  const { data } = await apiClient.get<PaginatedResponse<AgentWithdrawal>>('/agent/wallet/withdrawals', { params })
  return data
}

/** 代理商：月度结算单（month = YYYY-MM） */
export async function getAgentSettlement(month: string): Promise<AgentSettlement> {
  const { data } = await apiClient.get<AgentSettlement>('/agent/settlement', { params: { month } })
  return data
}

/** 管理员：出款审批列表（status 空 = 不限；agent_id 传了则只看该代理商，详情页用） */
export async function listAdminAgentWithdrawals(
  params: { page?: number; page_size?: number; status?: string; agent_id?: number } = {},
): Promise<PaginatedResponse<AgentWithdrawal>> {
  const { data } = await apiClient.get<PaginatedResponse<AgentWithdrawal>>('/admin/agents/withdrawals', { params })
  return data
}

/** 管理员：批准出款申请 */
export async function approveAgentWithdrawal(id: number): Promise<AgentWithdrawal> {
  const { data } = await apiClient.post<AgentWithdrawal>(`/admin/agents/withdrawals/${id}/approve`)
  return data
}

/** 管理员：驳回出款申请（reason 可空） */
export async function rejectAgentWithdrawal(id: number, reason = ''): Promise<AgentWithdrawal> {
  const { data } = await apiClient.post<AgentWithdrawal>(`/admin/agents/withdrawals/${id}/reject`, { reason })
  return data
}

/** 管理员：标记已打款（paid_note 可空） */
export async function markAgentWithdrawalPaid(id: number, paidNote = ''): Promise<AgentWithdrawal> {
  const { data } = await apiClient.post<AgentWithdrawal>(`/admin/agents/withdrawals/${id}/pay`, { paid_note: paidNote })
  return data
}

/** 管理员：单个代理商月度结算单 */
export async function getAdminAgentSettlement(agentId: number, month: string): Promise<AgentSettlement> {
  const { data } = await apiClient.get<AgentSettlement>(`/admin/agents/${agentId}/settlement`, { params: { month } })
  return data
}

// ---------------------------------------------------------------------------
// 结算单 CSV 下载。
//
// 🔴 不能走 apiClient：其响应拦截器只解 { code, message, data } JSON 信封，
// 而 export 返回 application/octet-stream 二进制。这里独立发请求（token 同样
// 取 localStorage 的 auth_token），blob + <a download> 触发下载，文件名优先
// 取 Content-Disposition 里的 filename，取不到回落 agent_settlement_YYYY-MM.csv。
// ---------------------------------------------------------------------------

async function downloadSettlementCSV(url: string, month: string): Promise<void> {
  const token = localStorage.getItem('auth_token')
  let resp: AxiosResponse<Blob>
  try {
    resp = await axios.get<Blob>(url, {
      baseURL: getAPIBaseURL(),
      params: { month },
      headers: token ? { Authorization: `Bearer ${token}` } : undefined,
      responseType: 'blob',
      timeout: 30000,
      withCredentials: true,
    })
  } catch (error) {
    // 失败时后端仍会回 { code, message } JSON 信封（body 是 blob），尽量取出原始 message
    const data = (error as AxiosError<Blob>)?.response?.data
    if (data instanceof Blob && data.type.includes('application/json')) {
      const text = await data.text().catch(() => '')
      const j = JSON.parse(text || '{}') as { message?: string }
      if (j.message) throw { message: j.message }
    }
    throw { message: (error as Error)?.message || 'Download failed' }
  }

  const blob = resp.data
  // 2xx 但内容是 JSON 信封的兜底
  if (blob.type && blob.type.includes('application/json')) {
    const text = await blob.text()
    let message = 'Unknown error'
    try {
      message = JSON.parse(text).message || message
    } catch {
      // ignore parse failure
    }
    throw { message }
  }

  const disposition = String(resp.headers['content-disposition'] || '')
  const match = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(disposition)
  const filename = match?.[1] ? decodeURIComponent(match[1].trim()) : `agent_settlement_${month}.csv`

  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(objectUrl)
}

/** 代理商：下载自己的结算单 CSV */
export async function downloadAgentSettlementCSV(month: string): Promise<void> {
  await downloadSettlementCSV('/agent/settlement/export', month)
}

/** 管理员：下载指定代理商的结算单 CSV */
export async function downloadAdminAgentSettlementCSV(agentId: number, month: string): Promise<void> {
  await downloadSettlementCSV(`/admin/agents/${agentId}/settlement/export`, month)
}
