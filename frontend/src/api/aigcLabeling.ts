import { apiClient } from '@/api/client'

/**
 * 生成合成内容标识 —— 服务提供者信息（免认证公开端点）。
 *
 * 服务提供者编码属应公示信息（协议页等未登录场景也要能读到）。
 * 未配置时 configured=false，前端据此隐藏展示块。
 */
export interface AIGCLabelingInfo {
  provider_code: string
  provider_name: string
  configured: boolean
}

export async function getAIGCLabelingInfo(): Promise<AIGCLabelingInfo> {
  const { data } = await apiClient.get<AIGCLabelingInfo>('/aigc-labeling/info')
  return data
}
