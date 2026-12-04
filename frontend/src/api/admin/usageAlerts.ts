import { apiClient } from '../client'

export type UsageAlertScopeType = 'global' | 'user' | 'api_key'

export interface UsageAlertRule {
  id: number
  name: string
  description: string
  enabled: boolean
  scope_type: UsageAlertScopeType
  scope_id: number | null
  window_minutes: number
  threshold_amount: number
  baseline_enabled: boolean
  baseline_multiplier: number
  baseline_floor_amount: number
  baseline_days: number
  cooldown_minutes: number
  recipients: string[]
  notify_email: boolean
  auto_disable_key: boolean
  last_triggered_at: string | null
  created_at: string
  updated_at: string
}

export interface UsageAlertPresetSpec {
  name: string
  scope_type: UsageAlertScopeType
  window_minutes: number
  threshold_amount: number
}

export interface UsageAlertBreakdown {
  label: string
  amount: number
  requests: number
}

export interface UsageAlertDetails {
  users?: UsageAlertBreakdown[]
  api_keys?: UsageAlertBreakdown[]
  models?: UsageAlertBreakdown[]
  upstreams?: UsageAlertBreakdown[]
  ips?: UsageAlertBreakdown[]
  first_used_at?: string
  last_used_at?: string
}

export interface UsageAlertEvent {
  id: number
  rule_id: number | null
  rule_name: string
  scope_type: UsageAlertScopeType
  scope_id: number | null
  scope_label: string
  window_minutes: number
  window_start: string
  window_end: string
  amount: number
  threshold_amount: number
  baseline_amount: number | null
  baseline_multiplier: number | null
  trigger_reason: string
  request_count: number
  details: UsageAlertDetails
  email_sent: boolean
  email_error: string
  action_taken: string
  fired_at: string
}

export interface UsageAlertPreviewItem {
  rule_id: number
  rule_name: string
  scope_type: UsageAlertScopeType
  scope_id: number | null
  scope_label: string
  window_minutes: number
  amount: number
  requests: number
  threshold_amount: number
  baseline_amount: number | null
  baseline_multiple: number | null
  would_trigger: boolean
  reason: string
  in_cooldown: boolean
}

export interface UsageAlertRuleInput {
  name: string
  description?: string
  enabled: boolean
  scope_type: UsageAlertScopeType
  scope_id?: number | null
  window_minutes: number
  threshold_amount: number
  baseline_enabled: boolean
  baseline_multiplier: number
  baseline_floor_amount: number
  baseline_days: number
  cooldown_minutes: number
  recipients: string[]
  notify_email: boolean
  auto_disable_key: boolean
}

export async function listUsageAlertRules(): Promise<{ rules: UsageAlertRule[]; presets: UsageAlertPresetSpec[] }> {
  const { data } = await apiClient.get<{ rules: UsageAlertRule[]; presets: UsageAlertPresetSpec[] }>(
    '/admin/usage-alerts/rules'
  )
  return data
}

export async function createUsageAlertRule(input: UsageAlertRuleInput): Promise<UsageAlertRule> {
  const { data } = await apiClient.post<UsageAlertRule>('/admin/usage-alerts/rules', input)
  return data
}

export async function updateUsageAlertRule(id: number, input: UsageAlertRuleInput): Promise<UsageAlertRule> {
  const { data } = await apiClient.put<UsageAlertRule>(`/admin/usage-alerts/rules/${id}`, input)
  return data
}

export async function deleteUsageAlertRule(id: number): Promise<void> {
  await apiClient.delete(`/admin/usage-alerts/rules/${id}`)
}

export async function listUsageAlertEvents(limit = 50, offset = 0): Promise<{ events: UsageAlertEvent[]; total: number }> {
  const { data } = await apiClient.get<{ events: UsageAlertEvent[]; total: number }>('/admin/usage-alerts/events', {
    params: { limit, offset }
  })
  return data
}

export async function previewUsageAlerts(): Promise<UsageAlertPreviewItem[]> {
  const { data } = await apiClient.get<{ items: UsageAlertPreviewItem[] }>('/admin/usage-alerts/preview')
  return data.items || []
}

export async function runUsageAlertCheck(): Promise<void> {
  await apiClient.post('/admin/usage-alerts/check')
}

export async function getUsageAlertDefaultRecipients(): Promise<string[]> {
  const { data } = await apiClient.get<{ recipients: string[] }>('/admin/usage-alerts/defaults')
  return data.recipients || []
}

export async function setUsageAlertDefaultRecipients(recipients: string[]): Promise<void> {
  await apiClient.put('/admin/usage-alerts/defaults', { recipients })
}

export async function sendUsageAlertTestEmail(recipients: string[]): Promise<{ sent: boolean; recipients: string[] }> {
  const { data } = await apiClient.post<{ sent: boolean; recipients: string[] }>('/admin/usage-alerts/test-email', {
    recipients
  })
  return data
}

export async function applyUsageAlertPresets(): Promise<{ created: UsageAlertRule[]; count: number }> {
  const { data } = await apiClient.post<{ created: UsageAlertRule[]; count: number }>('/admin/usage-alerts/presets')
  return data
}
