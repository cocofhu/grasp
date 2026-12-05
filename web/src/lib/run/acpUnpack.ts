/**
 * Shared ACP frame unpack helpers.
 * Peels {op:"event", data:{type:"session_update", update:...}} and extracts
 * agent_message_chunk text across string / array / parts content shapes.
 */

import { i18n } from '../shared/i18n'

/** Peel a persisted event frame ({op:"event",data:{…}}) down to the bare event. */
function unwrapFrame(f: unknown): any {
  const frame = f as { op?: string; data?: unknown } | null
  return frame && typeof frame === 'object' && frame.op === 'event' && frame.data ? frame.data : f
}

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

type AcpMessageDelta = {
  kind: string
  text: string
}

/**
 * Parse one ACP envelope (nested op:event or bare session_update) and return
 * the agent_message_chunk text delta when present. Non-session_update frames
 * and other kinds yield null (caller should ignore, not mis-accumulate).
 */
export function extractAgentMessageDelta(raw: unknown): AcpMessageDelta | null {
  let envelope: any = raw
  if (typeof raw === 'string') {
    try {
      envelope = JSON.parse(raw)
    } catch {
      return null
    }
  }
  if (!envelope || typeof envelope !== 'object') return null

  // Peel {op:"event",data} then fall back to envelope.data ?? envelope.
  const peeled = unwrapFrame(envelope)
  const ev = peeled?.type ? peeled : (peeled?.data ?? peeled ?? envelope?.data ?? envelope)
  if (!ev || typeof ev !== 'object' || ev.type !== 'session_update' || !ev.update) return null

  const u = flattenUpdate(ev.update)
  const kind = normalizeKind(u.sessionUpdate || u.session_update || u.type || u.kind || '')
  if (kind !== 'agent_message_chunk') return null
  const text = contentText(u.content)
  if (!text) return null
  return { kind, text }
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
