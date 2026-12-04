/**
 * Admin Model Context Windows API endpoints（0.6.73，迁移 261）
 *
 * 模型上下文窗口登记：登记后网关 ChatCompletions 热路径对该模型做预检——
 * 输入单独超窗口快速 400；输入 + max_tokens 超窗口自动钳制 max_tokens 放行。
 */

import { apiClient } from '../client'

export interface ModelContextWindow {
  model: string
  context_window: number
  /** 输出 token 硬上限；null = 不限制 */
  max_output_tokens: number | null
  updated_at: string
}

export interface UpsertModelContextWindowRequest {
  model: string
  context_window: number
  max_output_tokens?: number | null
}

export async function list(): Promise<{ items: ModelContextWindow[] }> {
  const { data } = await apiClient.get<{ items: ModelContextWindow[] }>('/admin/model-context-windows')
  return data
}

export async function upsert(request: UpsertModelContextWindowRequest): Promise<{ model: string }> {
  const { data } = await apiClient.put<{ model: string }>('/admin/model-context-windows', request)
  return data
}

export async function remove(model: string): Promise<{ model: string }> {
  const { data } = await apiClient.delete<{ model: string }>(`/admin/model-context-windows/${encodeURIComponent(model)}`)
  return data
}

const modelContextWindowAPI = {
  list,
  upsert,
  remove
}

export default modelContextWindowAPI
