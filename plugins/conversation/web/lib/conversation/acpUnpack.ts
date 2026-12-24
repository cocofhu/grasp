import { i18n } from '@/plugins/api/shared/i18n'

export function flattenUpdate(u: any): any {
  if (!u || typeof u !== 'object') return u
  const out: any = { ...u }
  const su = out.sessionUpdate ?? out.session_update
  if (su && typeof su === 'object') {
    for (const k of Object.keys(su)) if (!(k in out)) out[k] = su[k]
    delete out.sessionUpdate
    delete out.session_update
  }
  return out
}

export function normalizeKind(s: unknown): string {
  return String(s || '')
    .replace(/([a-z0-9])([A-Z])/g, '$1_$2')
    .replace(/-/g, '_')
    .toLowerCase()
}

/** Extract visible text from ACP content (string | array | {text} | {parts}). */
export function contentText(v: unknown): string {
  if (v == null) return ''
  if (typeof v === 'string') return v
  if (Array.isArray(v)) return v.map(contentText).join('')
  if (typeof v === 'object') {
    const o = v as { text?: unknown; content?: unknown; parts?: unknown }
    if (typeof o.text === 'string') return o.text
    // ACP tool call content: {type:"content", content:{type:"text", text}}.
    if (o.content !== undefined) return contentText(o.content)
    if (Array.isArray(o.parts)) return o.parts.map(contentText).join('')
  }
  return ''
}

/**
 * How a user_steer event reads in the reply: its text, then what it attached,
 * so input that is only attachments still shows. In the UI language; when
 * that is the node's language it matches the server's models.SteerText,
 * which the persisted timeline uses; both are tested against
 * __fixtures__/steer_text.json.
 */
export function steerText(ev: any): string {
  const attached: string[] = (Array.isArray(ev?.fileNames) ? ev.fileNames : [])
    .filter((name: unknown): name is string => typeof name === 'string')
    .map((name: string) => name.trim())
    .filter(Boolean)
  const images = Array.isArray(ev?.imageURLs) ? ev.imageURLs.length : 0
  const t = i18n.global.t
  if (images > 0) attached.push(t(images === 1 ? 'common.steer.image' : 'common.steer.images', { n: images }))
  const text = typeof ev?.text === 'string' ? ev.text.trim() : ''
  if (!attached.length) return text
  const line = t('common.steer.attachments', { list: attached.join(t('common.listSeparator')) })
  return text ? `${text}\n${line}` : line
}
