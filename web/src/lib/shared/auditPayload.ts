import { i18n } from './i18n'
import type { AuditEvent } from './types'

import { highlightJson } from './highlightJson'

/**
 * Pretty-print audit payload JSON for v-html display.
 * Always HTML-escapes first (via highlightJson) so stored payloads cannot XSS.
 */
export function prettyAuditPayload(payload: Record<string, unknown> | undefined): string {
  const json = JSON.stringify(payload ?? {}, null, 2)
  return highlightJson(json).replace(
    /(&quot;)(\*{4})(&quot;)/g,
    '$1<span class="audit-mask">$2</span>$3',
  )
}

/** Older events and events from a newer, unknown action keep their stored wording. */
export function formatAuditSummary(event: AuditEvent): string {
  const message = event.payload?.mcpSummary
  if (event.action !== 'mcp.call' || !message || typeof message !== 'object') return event.summary
  const { action, detail, reason } = message as Record<string, unknown>
  if (typeof action !== 'string' || !/^[a-z][a-z0-9_]*$/.test(action)) return event.summary
  const key = `pages.workspace.audit.mcpActions.${action}`
  const { t, te } = i18n.global
  if (!te(key)) return event.summary
  const summary = t(key, { detail: typeof detail === 'string' ? detail : '' }).trimEnd()
  if (event.outcome !== 'fail' || typeof reason !== 'string' || !reason) return summary
  return t(action === 'node_complete' || action === 'node_complete_status'
    ? 'pages.workspace.audit.summaryReason' : 'pages.workspace.audit.summaryFailed', { summary, reason })
}
