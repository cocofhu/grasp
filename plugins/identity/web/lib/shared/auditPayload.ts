import { i18n } from '@/plugins/api/shared/i18n'
import type { AuditEvent } from '@/plugins/api/shared/types'

import { highlightJson } from '@/plugins/api/shared/highlightJson'

/**
 * Pretty-print audit payload JSON for v-html display.
 * Always HTML-escapes first (via highlightJson) so stored payloads cannot XSS.
 */
export function prettyAuditPayload(payload: AuditEvent['payload']): string {
  const json = JSON.stringify(payload ?? {}, null, 2)
  return highlightJson(json).replace(
    /(&quot;)(\*{4})(&quot;)/g,
    '$1<span class="audit-mask">$2</span>$3',
  )
}

/** Localize structured MCP actions and preserve the recorded summary for other events. */
export function formatAuditSummary(event: AuditEvent): string {
  const message = event.payload?.mcpSummary
  if (event.action !== 'mcp.call' || !message || typeof message !== 'object') return event.summary
  const { action, detail, reason } = message as Record<string, unknown>
  if (typeof action !== 'string' || !/^[a-z][a-z0-9_]*$/.test(action)) return event.summary
  const key = `pages.installation.audit.mcpActions.${action}`
  const { t, te } = i18n.global
  if (!te(key)) return event.summary
  const summary = t(key, { detail: typeof detail === 'string' ? detail : '' }).trimEnd()
  if (event.outcome !== 'fail' || typeof reason !== 'string' || !reason) return summary
  return t('pages.installation.audit.summaryFailed', { summary, reason })
}
