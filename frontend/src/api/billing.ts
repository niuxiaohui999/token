/**
 * 用户账单 API
 *
 * 对接 /api/v1/billing/*：
 *   - 余额明细账（账户明细账）
 *   - 账期对账单
 *   - 多维拆分账单（模型 / API Key / 分组）
 *   - 服务端生成的 CSV 导出
 *
 * 口径：账期按北京时间切分；金额一律是用户实付（不暴露平台成本账）。
 */

import { apiClient } from './client'

export type LedgerCategory = 'income' | 'expense' | 'consume' | 'frozen'

export interface BalanceLedgerItem {
  id: number
  user_id: number
  kind: string
  kind_label: string
  category: LedgerCategory
  amount: number
  balance_before: number | null
  balance_after: number | null
  frozen_after: number | null
  ref_type: string
  ref_id: string
  ref_no: string
  note: string
  operator_id: number | null
  created_at: string
}

export interface BillCategorySum {
  category: LedgerCategory
  amount: number
  count: number
}

export interface BillKindSum {
  kind: string
  kind_label: string
  category: LedgerCategory
  amount: number
  count: number
}

export interface BillBreakdownItem {
  key: string
  label: string
  requests: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  actual_cost: number
}

export interface BillStatement {
  period_start: string
  period_end: string
  period_label: string
  timezone: string

  opening_balance: number
  income: number
  expense: number
  consume: number
  frozen_net: number
  closing_balance: number
  current_balance: number

  income_count: number
  expense_count: number
  consume_count: number
  frozen_count: number

  requests: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number

  ledger_since: string | null
  /** 消费类流水最早一条的时间；消费流水只能从功能上线时开始记，可能明显晚于 ledger_since */
  consume_ledger_since: string | null
  /** 余额覆盖 && 消费覆盖，前端判断时请优先用下面两个细分字段给出具体原因 */
  coverage_complete: boolean
  balance_coverage_complete: boolean
  consume_coverage_complete: boolean

  by_category: BillCategorySum[]
  by_kind: BillKindSum[]
  by_model: BillBreakdownItem[]
}

export interface Paginated<T> {
  items: T[]
  total: number
  page: number
  page_size: number
  pages: number
}

export interface LedgerQuery {
  page?: number
  page_size?: number
  kind?: string
  category?: string
  period?: string
  start_time?: string
  end_time?: string
  keyword?: string
}

export interface PeriodQuery {
  period?: string
  start_time?: string
  end_time?: string
}

export type BreakdownDimension = 'model' | 'api_key' | 'group' | 'day_model'

export interface BreakdownResponse {
  dimension: string
  start_time: string
  end_time: string
  timezone: string
  items: BillBreakdownItem[]
}

/**
 * 导出接口的查询参数。
 *
 * 不用 `Record<string, unknown>`：TS 的索引签名不会自动满足，
 * 把具名的查询类型传进去会报 TS2345「Index signature is missing」。
 * 这里显式列出可接受的形状，`PeriodQuery & { dimension }` 可被 `PeriodQuery` 接受。
 */
export type BillExportQuery = LedgerQuery | PeriodQuery

export function getBalanceLedger(params: LedgerQuery) {
  return apiClient.get<Paginated<BalanceLedgerItem>>('/billing/ledger', { params })
}

export function getStatement(params: PeriodQuery) {
  return apiClient.get<BillStatement>('/billing/statement', { params })
}

export function getBreakdown(params: PeriodQuery & { dimension: BreakdownDimension }) {
  return apiClient.get<BreakdownResponse>('/billing/breakdown', { params })
}

/** 流水账单行：一个计费周期（北京时间自然日）× 模型的账单，带确定性编号。 */
export interface BillRecord {
  bill_no: string
  day: string
  period_start: string
  period_end: string
  model: string
  requests: number
  input_tokens: number
  output_tokens: number
  cache_creation_tokens: number
  cache_read_tokens: number
  actual_cost: number
  status: 'settled' | 'running'
  status_label: string
}

export interface RunningBillsResponse {
  items: BillRecord[]
  count: number
}

export function getRunningBills(params: PeriodQuery) {
  return apiClient.get<RunningBillsResponse>('/billing/bills', { params })
}

export function exportRunningBills(params: PeriodQuery) {
  return downloadCSV('/billing/bills/export', params, 'running_bills.csv')
}

/** 导出记录：每次导出的归档元数据（产物保留 7 天，可回溯下载）。 */
export interface ExportJob {
  id: number
  kind: string
  kind_label: string
  file_name: string
  file_size: number
  row_count: number
  params: Record<string, string>
  status: string
  created_at: string
  expires_at: string
}

export function listExportJobs(params: { page: number; page_size: number }) {
  return apiClient.get<Paginated<ExportJob>>('/billing/exports', { params })
}

export function downloadExportJob(id: number) {
  return downloadCSV(`/billing/exports/${id}/download`, {}, `export_${id}.csv`)
}

export function deleteExportJob(id: number) {
  return apiClient.delete<{ deleted: boolean }>(`/billing/exports/${id}`)
}

/** 下载服务端生成的 CSV。带鉴权头，因此不能直接用 <a href> 打开。 */
async function downloadCSV(url: string, params: BillExportQuery, fallbackName: string) {
  const res = await apiClient.get<Blob>(url, { params, responseType: 'blob' })

  const disposition = String(
    (res.headers as unknown as Record<string, unknown> | undefined)?.['content-disposition'] ?? ''
  )
  const matched = /filename=([^;]+)/.exec(disposition)
  const filename = (matched?.[1] ?? '').trim().replace(/^"|"$/g, '') || fallbackName

  const blob = res.data instanceof Blob
    ? res.data
    : new Blob([res.data as BlobPart], { type: 'text/csv;charset=utf-8' })

  const objectUrl = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = objectUrl
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(objectUrl)
}

export function exportBalanceLedger(params: LedgerQuery) {
  return downloadCSV('/billing/ledger/export', params, 'account_ledger.csv')
}

export function exportStatement(params: PeriodQuery) {
  return downloadCSV('/billing/statement/export', params, 'statement.csv')
}

export function exportBreakdown(params: PeriodQuery & { dimension: BreakdownDimension }) {
  return downloadCSV('/billing/breakdown/export', params, 'billing_breakdown.csv')
}

export const billingAPI = {
  getBalanceLedger,
  getStatement,
  getBreakdown,
  getRunningBills,
  listExportJobs,
  downloadExportJob,
  deleteExportJob,
  exportBalanceLedger,
  exportStatement,
  exportBreakdown,
  exportRunningBills,
}

export default billingAPI
