import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

describe('Composite channel platform options', () => {
  it('includes the CN concrete providers for pricing and model mapping', () => {
    const source = readFileSync(resolve('src/views/admin/ChannelsView.vue'), 'utf8')
    const declaration = source.match(/const compositePlatforms:[^=]+=[^\n]+/)?.[0]

    expect(declaration).toContain("'kimi'")
    expect(declaration).toContain("'zhipu'")
    expect(declaration).toContain("'deepseek'")
    expect(declaration).toContain("'minimax'")
  })

  // 回归防护：渠道页 platformOrder 是硬编码清单，曾漏掉视频平台，导致
  // 渠道无法配 wujie_video 的 model_mapping，模型广场因此永远不出现 h3。
  it('includes video platforms in the channel platform order', () => {
    const source = readFileSync(resolve('src/views/admin/ChannelsView.vue'), 'utf8')
    const declaration = source.match(/const platformOrder:[^=]+=[^\n]+/)?.[0]

    expect(declaration).toContain("'ctyun_video'")
    expect(declaration).toContain("'wujie_video'")
  })
})
