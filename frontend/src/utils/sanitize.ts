import DOMPurify from 'dompurify'

export function sanitizeSvg(svg: string): string {
  if (!svg) return ''
  return DOMPurify.sanitize(svg, { USE_PROFILES: { svg: true, svgFilters: true } })
}

// Sanitize admin-authored rich HTML (home_content / api_docs / announcements)
// before v-html rendering. Admin content is trusted by policy, but sanitizing
// keeps the rendering layer uniform and limits blast radius if an admin
// account is ever compromised. (security audit L-1, 2026-09-14)
export function sanitizeHtml(html: string): string {
  if (!html) return ''
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true, svg: true, svgFilters: true },
    ADD_ATTR: ['target', 'rel'],
  })
}
