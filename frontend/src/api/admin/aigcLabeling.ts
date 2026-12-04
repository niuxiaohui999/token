import { apiClient } from '@/api/client'

/**
 * 生成合成内容标识配置（服务提供者编码占位）。
 *
 * 依据《人工智能生成合成内容标识办法》第五条，隐式标识须含「服务提供者名称或编码」。
 * 本平台编码待备案号下发后填写，**当前留空不影响任何行为**。
 */
export interface AIGCLabelingConfig {
  /** 是否在交付通道（生成内容端点的响应头）回传本平台标识。默认关闭。 */
  enabled: boolean
  provider_code: string
  provider_name: string
  /** 编码与名称至少有一个非空即视为已配置。 */
  configured: boolean
  /** 是否真的在交付通道生效（已启用 **且** 已配置）。 */
  active: boolean
  /** 各字段允许的最大字符数（后端下发，前端据此提示）。 */
  field_max_len: number
}

export interface UpdateAIGCLabelingConfigRequest {
  enabled?: boolean
  provider_code?: string
  provider_name?: string
}

export const aigcLabelingAPI = {
  async getConfig(): Promise<AIGCLabelingConfig> {
    const { data } = await apiClient.get<AIGCLabelingConfig>('/admin/aigc-labeling/config')
    return data
  },

  async updateConfig(payload: UpdateAIGCLabelingConfigRequest): Promise<AIGCLabelingConfig> {
    const { data } = await apiClient.put<AIGCLabelingConfig>('/admin/aigc-labeling/config', payload)
    return data
  }
}

export default aigcLabelingAPI
