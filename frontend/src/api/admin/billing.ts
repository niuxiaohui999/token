/**
 * Admin 账单查看 API（用户管理 →「更多」→「查看账单」）
 *
 * 权限由后端收敛：admin 看任意用户；代理商仅名下子用户（越权 403）。
 * 响应结构与用户端 /billing/* 完全一致，前端类型直接复用 @/api/billing。
 */

import { apiClient } from '../client'
import type {
  BalanceLedgerItem,
  BillBreakdownItem,
  BillRecord,
  BillStatement,
  BreakdownDimension,
  Paginated
} from '@/api/billing'

interface PeriodQuery {
  period?: string
}

export function getStatement(userId: number, params: PeriodQuery) {
  return apiClient.get<BillStatement>(`/admin/users/${userId}/billing/statement`, { params })
}

export function getLedger(
  userId: number,
  params: PeriodQuery & { page: number; page_size: number; category?: string; keyword?: string }
) {
  return apiClient.get<Paginated<BalanceLedgerItem>>(`/admin/users/${userId}/billing/ledger`, { params })
}

export function getBreakdown(userId: number, params: PeriodQuery & { dimension: BreakdownDimension }) {
  return apiClient.get<{ dimension: BreakdownDimension; items: BillBreakdownItem[] }>(
    `/admin/users/${userId}/billing/breakdown`,
    { params }
  )
}

export function getRunningBills(userId: number, params: PeriodQuery) {
  return apiClient.get<{ items: BillRecord[]; count: number }>(`/admin/users/${userId}/billing/bills`, { params })
}

export const adminUserBillingAPI = {
  getStatement,
  getLedger,
  getBreakdown,
  getRunningBills
}

export default adminUserBillingAPI
