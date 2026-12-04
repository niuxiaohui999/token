/**
 * 接口文档（`settings.api_docs`）的分块与按页筛选。
 *
 * 背景：接口文档原先是一整篇 HTML/Markdown，挂在单个 `/api-docs` 页。现在菜单拆成
 * 「文本对话 / 视频生成 / 接入 Agent（下含多个）」三块，但**内容仍存同一个 `api_docs` 键** ——
 * 这样既能沿用现有管理端编辑器，也不需要后端新增设置项；新增一个 Agent 只需在文档里
 * 追加一个 `data-doc="agent:<slug>"` 的块，**不用发版**。
 *
 * 分块约定：
 *   1. 以「带 `data-doc` 属性的顶层元素」为块边界，该元素与其后内容同属一块；
 *   2. 首个带 `data-doc` 的元素之前的内容为「前置区」，**所有页面都显示**；
 *   3. `data-doc` 取值为逗号分隔的页面 key：`text` / `video` / `agent:<slug>`，另有 `all` 表示所有页面；
 *   4. 整篇没有任何 `data-doc` 时（历史文档 / 未启用分页），**所有页面显示全文** —— 向后兼容，
 *      也就是说标记是可选增强，漏标不会把文档变空。
 *
 * 「接入 Agent」的子项由 `agent:<slug>` 块上的 `data-title` 派生（见 parseApiDocsAgents），
 * 所以菜单与文档内容天然同源，不会出现「菜单有项、文档没内容」的漂移。
 */

/** 内置的固定页面 key（Agent 页为 `agent:<slug>`，slug 由文档给出）。 */
export const API_DOCS_PAGE_TEXT = 'text'
export const API_DOCS_PAGE_VIDEO = 'video'
export const API_DOCS_AGENT_PAGE_PREFIX = 'agent:'
/** `data-doc` 里表示「所有页面」的取值。 */
const DOC_TOKEN_ALL = 'all'
/** 前置区（首个标记之前）的归属：所有页面。 */
const PREAMBLE_TOKEN = DOC_TOKEN_ALL

const ROOT_ID = '__api_docs_root'

export interface ApiDocsAgent {
  /** 路由参数：`/api-docs/agent/<slug>` */
  slug: string
  /** 菜单与页头标题；取自块的 `data-title`，缺省回落为 slug */
  title: string
}

/**
 * `api_docs` 是否被配置成外链（http/https）——此时所有页面都退化为同一个 iframe，
 * 分块不生效（与首页 `home_content` 同口径）。
 */
export function isApiDocsUrl(content: string | null | undefined): boolean {
  const value = (content || '').trim()
  return value.startsWith('http://') || value.startsWith('https://')
}

/** 构造某个 Agent 页的页面 key。 */
export function apiDocsAgentPageKey(slug: string): string {
  return API_DOCS_AGENT_PAGE_PREFIX + slug
}

function parseRoot(html: string): HTMLElement | null {
  if (!html) return null
  if (typeof DOMParser === 'undefined') return null
  const parsed = new DOMParser().parseFromString(`<div id="${ROOT_ID}">${html}</div>`, 'text/html')
  return parsed.getElementById(ROOT_ID)
}

function tokensOf(element: Element): string | null {
  const raw = element.getAttribute('data-doc')
  if (raw === null) return null
  return raw
    .split(',')
    .map((token) => token.trim().toLowerCase())
    .filter(Boolean)
    .join(',')
}

function blockMatches(token: string, pageKey: string): boolean {
  if (!token) return false
  if (token === DOC_TOKEN_ALL) return true
  return token.split(',').includes(pageKey.toLowerCase())
}

interface Block {
  /** 该块的 `data-doc` 取值（已归一化）；前置区固定为 `all` */
  token: string
  /** 已写入块内的元素 */
  nodes: Element[]
}

/**
 * 按块边界切分文档。返回值保留块顺序，便于调用方自行拼接。
 * 未标记的尾部内容归属前一个块；首个标记之前的内容单独成块（token = all）。
 */
function splitBlocks(html: string): Block[] | null {
  const root = parseRoot(html)
  if (!root) return null
  const blocks: Block[] = []
  let current: Block = { token: PREAMBLE_TOKEN, nodes: [] }

  for (const child of Array.from(root.children)) {
    const token = tokensOf(child)
    if (token === null) {
      // 未标记：并入当前块（首个标记之前 → 前置块）
      current.nodes.push(child)
      continue
    }
    // 新块的起点：先把上一块收尾（空的前置块不入列）
    if (current.nodes.length > 0) blocks.push(current)
    current = { token, nodes: [child] }
  }
  if (current.nodes.length > 0) blocks.push(current)
  return blocks
}

/**
 * 取某页面应显示的 HTML。若文档没有可解析的块（空文档、非 HTML 环境、
 * 或整篇都没有 `data-doc`），原样返回入参 —— 保证「未标记 = 全文显示」的向后兼容。
 */
export function filterApiDocsForPage(html: string, pageKey: string): string {
  const blocks = splitBlocks(html)
  if (!blocks || blocks.length === 0) return html
  const marked = blocks.some((block) => block.token !== PREAMBLE_TOKEN)
  if (!marked) return html
  return blocks
    .filter((block) => blockMatches(block.token, pageKey))
    .map((block) => block.nodes.map((node) => node.outerHTML).join('\n'))
    .join('\n')
}

/**
 * 从文档里解析「接入 Agent」子项：凡 `data-doc` 含 `agent:<slug>` 的块都会成为一项，
 * 标题取 `data-title`。顺序即文档顺序。
 */
export function parseApiDocsAgents(html: string): ApiDocsAgent[] {
  const root = parseRoot(html)
  if (!root) return []
  const agents: ApiDocsAgent[] = []
  const seen = new Set<string>()
  for (const child of Array.from(root.querySelectorAll('[data-doc]'))) {
    const token = tokensOf(child)
    if (!token) continue
    for (const part of token.split(',')) {
      if (!part.startsWith(API_DOCS_AGENT_PAGE_PREFIX)) continue
      const slug = part.slice(API_DOCS_AGENT_PAGE_PREFIX.length).trim()
      if (!slug || seen.has(slug)) continue
      seen.add(slug)
      agents.push({ slug, title: (child.getAttribute('data-title') || '').trim() || slug })
    }
  }
  return agents
}
