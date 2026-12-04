import { describe, expect, it } from 'vitest'
import {
  API_DOCS_PAGE_TEXT,
  API_DOCS_PAGE_VIDEO,
  apiDocsAgentPageKey,
  filterApiDocsForPage,
  isApiDocsUrl,
  parseApiDocsAgents,
} from '../apiDocs'

const DOC = [
  '<p data-doc="text,video">站点说明</p>',
  '<h2 data-doc="text,video">一、接入信息</h2>',
  '<p>鉴权说明</p>',
  '<h2 data-doc="text">二、对话接口</h2>',
  '<pre>curl chat</pre>',
  '<h2 data-doc="video">三、视频生成</h2>',
  '<p>创建任务</p>',
  '<h2 data-doc="agent:claude" data-title="Claude Code">接入 Claude Code</h2>',
  '<h3>第一步</h3>',
  '<h2 data-doc="agent:cursor" data-title="Cursor">接入 Cursor</h2>',
].join('\n')

describe('apiDocs 分块与按页筛选', () => {
  it('文本页只拿到 text 与共享块，不含 video / agent 块', () => {
    const html = filterApiDocsForPage(DOC, API_DOCS_PAGE_TEXT)
    expect(html).toContain('一、接入信息')
    expect(html).toContain('二、对话接口')
    expect(html).toContain('curl chat')
    expect(html).not.toContain('三、视频生成')
    expect(html).not.toContain('接入 Claude Code')
  })

  it('视频页拿到 video 与共享块，不含对话接口与 agent 块', () => {
    const html = filterApiDocsForPage(DOC, API_DOCS_PAGE_VIDEO)
    expect(html).toContain('一、接入信息')
    expect(html).toContain('三、视频生成')
    expect(html).not.toContain('二、对话接口')
    expect(html).not.toContain('接入 Claude Code')
  })

  it('数据块内的后续未标记元素跟随该块（标题与正文同进同出）', () => {
    const html = filterApiDocsForPage(DOC, API_DOCS_PAGE_VIDEO)
    // 「创建任务」是「三、视频生成」之后未标记的段落，必须一起出现
    expect(html).toContain('创建任务')
    // 「鉴权说明」属于 text,video 块，视频页同样可见
    expect(html).toContain('鉴权说明')
  })

  it('agent 页只拿到该 agent 的块', () => {
    const claude = filterApiDocsForPage(DOC, apiDocsAgentPageKey('claude'))
    expect(claude).toContain('接入 Claude Code')
    expect(claude).toContain('第一步')
    expect(claude).not.toContain('一、接入信息')
    expect(claude).not.toContain('接入 Cursor')

    const cursor = filterApiDocsForPage(DOC, apiDocsAgentPageKey('cursor'))
    expect(cursor).toContain('接入 Cursor')
    expect(cursor).not.toContain('接入 Claude Code')
  })

  it('未标记的文档在所有页面照旧整篇显示（向后兼容）', () => {
    const legacy = '<h1>API 接口文档</h1><h2>一、接入信息</h2><p>正文</p>'
    for (const page of [API_DOCS_PAGE_TEXT, API_DOCS_PAGE_VIDEO, apiDocsAgentPageKey('claude')]) {
      expect(filterApiDocsForPage(legacy, page)).toBe(legacy)
    }
  })

  it('空文档 / 空页面 key 不抛错', () => {
    expect(filterApiDocsForPage('', API_DOCS_PAGE_TEXT)).toBe('')
    expect(filterApiDocsForPage(DOC, '')).not.toContain('二、对话接口')
  })

  it('parseApiDocsAgents 按文档顺序给出子项，标题取 data-title', () => {
    expect(parseApiDocsAgents(DOC)).toEqual([
      { slug: 'claude', title: 'Claude Code' },
      { slug: 'cursor', title: 'Cursor' },
    ])
  })

  it('parseApiDocsAgents 无 agent 块时返回空数组；缺 data-title 回落 slug', () => {
    expect(parseApiDocsAgents('<h2 data-doc="text">只有文本</h2>')).toEqual([])
    expect(parseApiDocsAgents('<h2 data-doc="agent:foo">x</h2>')).toEqual([
      { slug: 'foo', title: 'foo' },
    ])
  })

  it('isApiDocsUrl 只认 http(s)', () => {
    expect(isApiDocsUrl('https://docs.example.com')).toBe(true)
    expect(isApiDocsUrl('http://a.b')).toBe(true)
    expect(isApiDocsUrl('<h1>正文</h1>')).toBe(false)
    expect(isApiDocsUrl('')).toBe(false)
  })
})
