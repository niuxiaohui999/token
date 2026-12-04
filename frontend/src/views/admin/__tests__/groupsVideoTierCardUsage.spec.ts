import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

function readSource(path: string): string {
  return readFileSync(resolve(path), 'utf8')
}

/**
 * 分组卡的定价卡契约（2026-10-10 起改为**按条目二选一：文本 / 生图·视频**）：
 *
 * 1. **模态由条目决定，不再由分组平台整卡决定**。两张卡都传 `modality-toggle`；
 *    旧的 `video-tiers-only`（按平台整卡切换、并隐藏兜底标准价）退役 —— 视频平台
 *    分组的存量条目仍会进视频档位卡（卡片按「档位行含视频标签」推导），文本平台
 *    也能为单个模型选「生图/视频」。两种模态**都保留标准价块**（生图/视频 = 标准价
 *    + 分辨率档位行）。
 * 2. **添加入口二选一**：创建/编辑表单各有「文本模型」「生图/视频」两个按钮，
 *    显式给定新条目的 modality（前端合成字段，保存映射只取显式字段，不下发后端）。
 * 3. **分组卡不给「+ 添加区间」入口**（后端 `GroupVideoTierIntervals` 只留档位行），
 *    且文本模态下不提供「+ 添加档位」（那是生图/视频卡的入口）。
 * 4. **视频平台分组的条目缺价仍拦保存**（blockWhenVideoTierPriceMissing）；
 *    文本平台的「生图/视频」条目由后端区间校验兜底（档位行至少一个价格）。
 * 5. **模态切换丢档位要确认**：切回文本会剔除视频档位行（否则档位行随保存写回、
 *    重开后又被推导成生图/视频，选择无法保持），已有价格的档位先 window.confirm。
 */
describe('GroupsView pricing modality wiring', () => {
  const groupsSource = readSource('src/views/admin/GroupsView.vue')
  const cardSource = readSource('src/components/admin/channel/PricingEntryCard.vue')

  it('passes modality-toggle on both group cards and drops the platform-gated video-tiers-only', () => {
    expect(groupsSource.match(/modality-toggle/g) || []).toHaveLength(2)
    expect(groupsSource.match(/video-tiers-only/g) || []).toHaveLength(0)
    expect(groupsSource.match(/IsVideoTierGroup/g) || []).toHaveLength(0)
  })

  it('adds entries via the text/media pair on both forms', () => {
    expect(groupsSource.match(/data-testid="add-text-pricing"/g) || []).toHaveLength(1)
    expect(groupsSource.match(/data-testid="edit-add-text-pricing"/g) || []).toHaveLength(1)
    expect(groupsSource.match(/data-testid="add-media-pricing"/g) || []).toHaveLength(1)
    expect(groupsSource.match(/data-testid="edit-add-media-pricing"/g) || []).toHaveLength(1)
    expect(groupsSource.match(/addGroupPricing\((?:create|edit)Form\.model_pricing, '(?:text|media)'\)/g) || []).toHaveLength(4)
  })

  it('keeps hiding the context-interval entry and exposing the cost multiplier on group cards', () => {
    expect(groupsSource.match(/hide-add-interval-button/g) || []).toHaveLength(2)
    expect(groupsSource.match(/enable-cost-multiplier/g) || []).toHaveLength(2)
  })

  it('still blocks saving a video-platform entry that has neither a tier row nor a cost price', () => {
    expect(groupsSource.match(/blockWhenVideoTierPriceMissing\(/g) || []).toHaveLength(2)
  })

  it('renders the text/media toggle only for group cards with token billing', () => {
    expect(cardSource.match(/modalityToggle\?: boolean/g) || []).toHaveLength(1)
    expect(cardSource.match(/data-testid="modality-text"/g) || []).toHaveLength(1)
    expect(cardSource.match(/data-testid="modality-media"/g) || []).toHaveLength(1)
    expect(cardSource.match(/modalityToggle && entry\.billing_mode === 'token'/g) || []).toHaveLength(1)
    // 模态缺省推导：显式字段优先，否则按档位行里是否有视频标签。
    expect(cardSource.match(/hasVideoTierRows\(props\.entry\) \? 'media' : 'text'/g) || []).toHaveLength(1)
    // 文本模态下不给「+ 添加档位」。
    expect(cardSource.match(/!modalityToggle \|\| isVideoTierCard/g) || []).toHaveLength(1)
  })

  it('confirm-drops priced tier rows when switching back to text', () => {
    expect(cardSource.match(/modalitySwitchDropTiers/g) || []).toHaveLength(1)
    // 定义 1 处 + 模板两个按钮各 1 处。
    expect(cardSource.match(/setModality/g) || []).toHaveLength(3)
    // 切回文本必须剔除视频档位行（否则选择无法在重开后保持）。
    expect(cardSource.match(/modality: 'text',\n\s+intervals:/g) || []).toHaveLength(1)
  })
})
