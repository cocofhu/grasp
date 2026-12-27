import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { formatAuditSummary, prettyAuditPayload } from './auditPayload'
import { i18n } from '@/plugins/api/shared/i18n'
import { loadLocaleMessages } from '@/plugins/api/shared/loadLocaleMessages'
import type { AuditEvent } from '@/plugins/api/shared/types'

describe('prettyAuditPayload', () => {
  it('HTML-escapes angle brackets to prevent stored XSS', () => {
    const html = prettyAuditPayload({
      form: { note: '<img onerror=alert(1)>' },
    })
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;img onerror=alert(1)&gt;')
  })

  it('HTML-escapes ampersands and quotes in string values', () => {
    const html = prettyAuditPayload({ msg: 'a & b "c"' })
    expect(html).toContain('&amp;')
    expect(html).toContain('&quot;')
    // JSON encodes value quotes as \"; after escapeHtml they become \&quot; entities.
    // Do not use /[^;]">/ — it false-positives on legitimate class="tok-*"> spans.
    expect(html).toContain('a &amp; b \\&quot;c\\&quot;')
    const contentOnly = html.replace(/<span class="[^"]*">/g, '').replace(/<\/span>/g, '')
    expect(contentOnly).not.toContain('"')
  })

  it('highlights **** mask values', () => {
    const html = prettyAuditPayload({ token: '****' })
    expect(html).toContain('audit-mask')
    expect(html).toContain('****')
  })
})

const event: AuditEvent = {
  id: '1', occurredAt: '', actor: 'system', callerKind: 'system', unattributable: false, action: 'mcp.call',
  resource: 'mcp/register_artifact', sessionId: '',
  resourceType: 'mcp', resourceId: 'register_artifact', outcome: 'fail', summary: 'stored summary',
  payload: { mcpSummary: { action: 'register_artifact', detail: '计划.md', reason: 'disk full' } },
}

beforeAll(async () => {
  for (const locale of ['en', 'zh-CN'] as const) {
    i18n.global.setLocaleMessage(locale, await loadLocaleMessages(locale))
  }
})
afterEach(() => { i18n.global.locale.value = 'zh-CN' })

describe('MCP audit summaries', () => {
  it('renders the same event in the current locale and preserves user wording', () => {
    i18n.global.locale.value = 'zh-CN'
    expect(formatAuditSummary(event)).toBe('登记产物 计划.md 失败 · disk full')
    i18n.global.locale.value = 'en'
    expect(formatAuditSummary(event)).toBe('register artifact 计划.md failed · disk full')
  })

  it('formats port and node outcomes independently of raw tool arguments', () => {
    expect(formatAuditSummary({ ...event, outcome: 'ok', payload: {
      mcpSummary: { action: 'set_preview_port', detail: '8080' }, arguments: { label: 'private' },
    } })).toBe('注册预览 · 端口 8080')
    expect(formatAuditSummary({ ...event, payload: {
      mcpSummary: { action: 'unsupported', detail: 'failed', reason: 'timeout' },
    } })).toBe('stored summary')
  })

  it('keeps recorded text when no localized MCP summary is available', () => {
    for (const payload of [null, { arguments: { name: 'example' } }, { mcpSummary: { action: 'future_action' } }]) {
      expect(formatAuditSummary({ ...event, payload })).toBe(event.summary)
    }
    expect(formatAuditSummary({ ...event, action: 'run.completed' })).toBe(event.summary)
  })
})
