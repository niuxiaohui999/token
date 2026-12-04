/**
 * Admin 实时看板 API
 *
 * 数据分两类：
 *  - /admin/dashboard/realtime-overview 走进程内存滑窗（RPM/TPM/分位/连接数）+ 两张轻查询
 *    （滚动使用记录、24h 用量排行），5 秒轮询；
 *  - /admin/model-probes/overview 读 model_probe_status 当前态，由后台探测任务每 10 分钟刷新。
 */
import { apiClient } from '../client'
import type { UserSpendingRankingResponse } from '@/types'

/** 序列上的一个点（10 秒聚合）。 */
export interface RealtimePoint {
  at: number
  requests: number
  tokens: number
  bytes_in: number
  bytes_out: number
  errors: number
  rpm: number
  tpm: number
}

/** 进程级实时指标快照。 */
export interface RealtimeMetrics {
  collected_at: string
  window_seconds: number
  /** 最近 60 秒口径（不随 window 参数变化）。 */
  rpm: number
  tpm: number
  window_tokens: number
  window_requests: number
  /** 当前在途请求数（并发）。 */
  in_flight: number
  /** 当前 TCP 连接数。 */
  connections: number
  bytes_in_per_sec: number
  bytes_out_per_sec: number
  bytes_in_total: number
  bytes_out_total: number
  p50_ms: number
  p95_ms: number
  p99_ms: number
  max_ms: number
  sample_size: number
  /** 首 token 时延分位（毫秒）。与 p50/p95/p99 是两个口径：后者是整条请求耗时。 */
  ttft_p50_ms: number
  ttft_p95_ms: number
  ttft_p99_ms: number
  ttft_max_ms: number
  ttft_sample_size: number
  error_rate: number
  series: RealtimePoint[]
}

/** 滚动窗口里的一条使用记录。 */
export interface RecentUsageRow {
  id: number
  created_at: string
  email: string
  username: string
  api_key_name: string
  model: string
  upstream_model: string
  account_name: string
  tokens: number
  duration_ms: number
  actual_cost: number
  stream: boolean
}

export interface RealtimeOverviewResponse {
  metrics: RealtimeMetrics
  recent_usage: RecentUsageRow[] | null
  user_ranking: UserSpendingRankingResponse | null
  server_time: string
}

/** 拉取实时区总览。window 为分位与流量的统计窗口（秒，≤300）。 */
export async function getRealtimeOverview(params?: {
  window?: number
  hours?: number
  limit?: number
}): Promise<RealtimeOverviewResponse> {
  const { data } = await apiClient.get<RealtimeOverviewResponse>('/admin/dashboard/realtime-overview', {
    params
  })
  return data
}

export interface ModelProbeConfig {
  enabled: boolean
  interval_minutes: number
  attempts: number
  timeout_seconds: number
  cooldown_minutes: number
  /** 连续多少轮判离线才发告警（默认 2）。 */
  offline_rounds: number
  notify_recovery: boolean
  recipients: string[]
}

export interface ModelProbeStatus {
  model: string
  platform: string
  account_id?: number
  account_name: string
  upstream_model: string
  /** false 表示该模型不具备探测条件（无凭据 / 协议不支持），不等于离线。 */
  probed: boolean
  healthy: boolean
  consecutive_failures: number
  /** 连续判离线的轮数；健康一轮即归零。 */
  offline_rounds: number
  last_checked_at?: string
  last_success_at?: string
  last_latency_ms?: number
  last_status_code?: number
  last_error: string
  alerted_at?: string
  recovered_at?: string
  skip_reason?: string
}

export interface ModelProbeOverview {
  config: ModelProbeConfig
  models: ModelProbeStatus[]
  updated_at?: string
  healthy: number
  offline: number
  unprobed: number
  running: boolean
}

export async function getModelProbeOverview(): Promise<ModelProbeOverview> {
  const { data } = await apiClient.get<ModelProbeOverview>('/admin/model-probes/overview')
  return data
}

export async function updateModelProbeConfig(config: ModelProbeConfig): Promise<ModelProbeConfig> {
  const { data } = await apiClient.put<ModelProbeConfig>('/admin/model-probes/config', config)
  return data
}

export async function runModelProbeNow(): Promise<{ ok: boolean; overview?: ModelProbeOverview }> {
  const { data } = await apiClient.post<{ ok: boolean; overview?: ModelProbeOverview }>(
    '/admin/model-probes/run',
    {}
  )
  return data
}
