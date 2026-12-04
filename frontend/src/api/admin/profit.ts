/**
 * Admin Profit Dashboard API
 * 成本 / 销售 / 利润率聚合（时间、模型、上游账号维度）
 */

import { apiClient } from '../client'

export interface ProfitOverview {
  total_requests: number
  cost_standard: number
  account_cost: number
  actual_cost: number
  profit: number
  margin_percent: number
}

export interface ProfitDailyPoint {
  date: string
  total_requests: number
  account_cost: number
  actual_cost: number
  profit: number
  margin_percent: number
}

export interface ProfitModelRow {
  model: string
  total_requests: number
  account_cost: number
  actual_cost: number
  profit: number
  margin_percent: number
}

export interface ProfitAccountRow {
  account_id: number
  account_name: string
  total_requests: number
  account_cost: number
  actual_cost: number
  profit: number
  margin_percent: number
}

export interface ProfitStatsResponse {
  overview: ProfitOverview
  daily: ProfitDailyPoint[]
  by_model: ProfitModelRow[]
  by_account: ProfitAccountRow[]
  start_date: string
  end_date: string
}

export interface ProfitStatsParams {
  start_date?: string
  end_date?: string
  timezone?: string
  limit?: number
}

/**
 * Get profit dashboard stats
 * GET /admin/profit/stats
 */
export async function getProfitStats(params: ProfitStatsParams = {}): Promise<ProfitStatsResponse> {
  const { data } = await apiClient.get<ProfitStatsResponse>('/admin/profit/stats', { params })
  return data
}

const profitAPI = {
  getProfitStats
}

export default profitAPI
