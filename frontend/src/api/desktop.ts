import { apiClient } from './client'

/** 桌面 Agent 一次授权：用户在授权页点「同意」后签发一次性 code。 */
export interface DesktopConsentRequest {
  app_name: string
  device_id: string
  redirect_uri: string
  state?: string
}

export interface DesktopConsentResponse {
  code: string
  redirect_url: string
  expires_in: number
}

/**
 * 授权确认（需登录态）。
 * 返回的 redirect_url 已是拼好 code/state 的回跳地址，前端直接 location.href 即可。
 */
export async function authorizeDesktop(payload: DesktopConsentRequest): Promise<DesktopConsentResponse> {
  const { data } = await apiClient.post<DesktopConsentResponse>('/desktop/authorize/consent', payload)
  return data
}
