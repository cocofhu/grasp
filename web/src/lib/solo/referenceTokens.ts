import type { MessageReference } from '@/lib/api/apiTypes'

/** A reference and the `@label` span [start, end) it owns in the text. */
export type ReferenceToken = { ref: MessageReference; start: number; end: number }

export const MAX_REFERENCES = 5

const GITHUB_URL = /^https?:\/\/github\.com\/([\w.-]+)\/([\w.-]+)\/(issues|pull|discussions)\/(\d+)(?:$|[/?#])/i
const GITHUB_SHORT = /^([\w.-]+)\/([\w.-]+)#(\d+)$/

/** A pasted GitHub URL or owner/repo#n, normalized to the server's target form. */
export function parseGitHubReference(text: string): ReferenceInput | null {
  const t = text.trim()
  const url = t.match(GITHUB_URL)
  const match = url || t.match(GITHUB_SHORT)
  if (!match) return null
  const number = Number(match[url ? 4 : 3])
  if (!Number.isSafeInteger(number) || number < 1) return null
  const segment = url?.[3]?.toLowerCase()
  const kind = segment === 'discussions' ? 'github_discussion' : segment === 'pull' ? 'github_pr' : 'github_issue'
  return { kind, target: `${match[1]}/${match[2]}#${number}` }
}
type ReferenceInput = Pick<MessageReference, 'kind' | 'target' | 'revision'>

/** The part of a reference the server accepts; everything else it resolves itself. */
export function toReferenceInput({ kind, target, revision }: ReferenceInput): ReferenceInput {
  return kind === 'artifact' && revision && revision > 0 ? { kind, target, revision } : { kind, target }
}

export function referenceTargetKey(ref: ReferenceInput): string {
  if (ref.kind === 'github_discussion') return `discussion:${ref.target.toLowerCase()}`
  if (ref.kind === 'github_issue' || ref.kind === 'github_pr') return ref.target.toLowerCase()
  return ref.target
}

/**
 * Pasted text made only of GitHub links (one or more, whitespace separated),
 * deduplicated with each link's original text; null if anything else is mixed in.
 */
export function parseGitHubReferences(text: string): { ref: ReferenceInput; raw: string }[] | null {
  const pieces = text.split(/\s+/).filter(Boolean)
  if (!pieces.length) return null
  const out: { ref: ReferenceInput; raw: string }[] = []
  for (const raw of pieces) {
    const ref = parseGitHubReference(raw)
    if (!ref) return null
    if (!out.some((o) => referenceTargetKey(o.ref) === referenceTargetKey(ref))) out.push({ ref, raw })
  }
  return out
}

/** Chip text: a title or a GitHub target. */
export function referenceLabel(ref: Pick<MessageReference, 'kind' | 'target' | 'title'>, defaultRepo = ''): string {
  if (ref.kind === 'solo' || ref.kind === 'artifact' || ref.kind === 'credential') return ref.title.replace(/\s+/g, ' ').trim() || ref.target
  const [repo, n] = ref.target.split('#')
  return defaultRepo && repo?.toLowerCase() === defaultRepo.toLowerCase() ? `#${n}` : ref.target
}

/**
 * Shift token spans across one edit. An edit that touches a token's span
 * (even one character of it) removes that reference.
 */
export function applyEdit(tokens: ReferenceToken[], before: string, after: string): ReferenceToken[] {
  if (before === after || !tokens.length) return tokens
  let prefix = 0
  const limit = Math.min(before.length, after.length)
  while (prefix < limit && before[prefix] === after[prefix]) prefix++
  let suffix = 0
  while (suffix < limit - prefix && before[before.length - 1 - suffix] === after[after.length - 1 - suffix]) suffix++
  const editEnd = before.length - suffix
  const delta = after.length - before.length
  const out: ReferenceToken[] = []
  for (const token of tokens) {
    if (token.end <= prefix) out.push(token)
    else if (token.start >= editEnd) out.push({ ...token, start: token.start + delta, end: token.end + delta })
  }
  return out
}

/** Tokens across an edit of [start, end) that changed the length by delta: later ones shift, touched ones go. */
export function shiftTokens(tokens: ReferenceToken[], start: number, end: number, delta: number) {
  const kept: ReferenceToken[] = []
  for (const t of tokens) {
    if (t.end <= start) kept.push(t)
    else if (t.start >= end) kept.push({ ...t, start: t.start + delta, end: t.end + delta })
  }
  return kept
}

/** Replace [start, end) with `insert`, keeping the tokens it does not touch. */
export function spliceTokens(text: string, tokens: ReferenceToken[], start: number, end: number, insert: string) {
  return { text: text.slice(0, start) + insert + text.slice(end), tokens: shiftTokens(tokens, start, end, insert.length - (end - start)) }
}

/** The token whose span strictly contains the caret, if any. */
export function tokenAround(tokens: ReferenceToken[], caret: number) {
  return tokens.find((t) => caret > t.start && caret < t.end)
}

/** Widen a selection so it never cuts through a token; a caret inside one moves to its nearer edge. */
export function snapToTokens(tokens: ReferenceToken[], start: number, end: number): [number, number] {
  if (start === end) {
    const t = tokenAround(tokens, start)
    if (!t) return [start, end]
    const edge = start - t.start < t.end - start ? t.start : t.end
    return [edge, edge]
  }
  return [tokenAround(tokens, start)?.start ?? start, tokenAround(tokens, end)?.end ?? end]
}

/** Replace the `@query` at [start, end) with `@label ` and track the new span. */
export function insertToken(text: string, start: number, end: number, ref: MessageReference, label: string) {
  const lead = start > 0 && !/\s/.test(text[start - 1]!) ? ' ' : ''
  const mention = `@${label}`
  const next = text.slice(0, start) + lead + mention + ' ' + text.slice(end).replace(/^ /, '')
  const tokenStart = start + lead.length
  return { text: next, token: { ref, start: tokenStart, end: tokenStart + mention.length }, caret: tokenStart + mention.length + 1 }
}

/**
 * Rebuild tokens for a sent message: each reference claims the first free
 * `@label` in the text; one without a match is appended so it is not lost.
 */
export function restoreTokens(text: string, refs: MessageReference[], labelOf: (ref: MessageReference) => string) {
  let out = text
  const tokens: ReferenceToken[] = []
  const missing: { ref: MessageReference; label: string }[] = []
  for (const ref of refs.slice(0, MAX_REFERENCES)) {
    const label = labelOf(ref)
    const mention = `@${label}`
    let start = out.indexOf(mention)
    while (start >= 0) {
      const end = start + mention.length
      const free = !tokens.some((t) => start < t.end && end > t.start)
      const before = start === 0 || /\s/.test(out[start - 1]!)
      const after = end === out.length || !/[\p{L}\p{N}_]/u.test(out[end]!)
      if (free && before && after) break
      start = out.indexOf(mention, start + 1)
    }
    if (start >= 0) tokens.push({ ref, start, end: start + mention.length })
    else missing.push({ ref, label })
  }
  for (const { ref, label } of missing) {
    const res = insertToken(out, out.length, out.length, ref, label)
    out = res.text
    tokens.push(res.token)
  }
  return { text: out, tokens: tokens.sort((a, b) => a.start - b.start) }
}

/**
 * Split a sent message's references into those whose `@label` appears in the
 * text (shown in place) and the rest (shown beside the message).
 */
export function inlineReferences(text: string, refs: MessageReference[], labelOf: (ref: MessageReference) => string) {
  const { tokens } = restoreTokens(text, refs, labelOf)
  const inline = tokens.filter((t) => t.end <= text.length)
  const rest = refs.filter((ref) => !inline.some((t) => t.ref === ref))
  return { inline, rest }
}

/** Clipboard type carrying the references inside copied composer text. */
export const REFERENCE_CLIPBOARD_TYPE = 'application/x-grasp-references'

type CopiedReferences = { text: string; tokens: ReferenceToken[] }
let lastCopy: CopiedReferences | null = null

/** The tokens fully inside [start, end), relative to start. */
function sliceTokens(tokens: ReferenceToken[], start: number, end: number) {
  return tokens.filter((t) => t.start >= start && t.end <= end).map((t) => ({ ...t, start: t.start - start, end: t.end - start }))
}

/**
 * Remember copied text with its tokens so a paste can turn the `@label`s back
 * into references. Also written to the clipboard when one is given; the memory
 * covers copies that cannot carry a custom type (the clipboard API).
 */
export function rememberReferenceCopy(text: string, tokens: ReferenceToken[], data?: DataTransfer | null) {
  const own = sliceTokens(tokens, 0, text.length)
  lastCopy = own.length ? { text, tokens: own } : null
  if (!lastCopy || !data) return !!lastCopy
  data.setData('text/plain', text)
  data.setData(REFERENCE_CLIPBOARD_TYPE, JSON.stringify(lastCopy))
  return true
}

/** Copy [start, end) of the composer text; false when no token is inside (the browser copies as usual). */
export function copyTokens(text: string, tokens: ReferenceToken[], start: number, end: number, data: DataTransfer | null) {
  if (!data || start >= end) return false
  return rememberReferenceCopy(text.slice(start, end), sliceTokens(tokens, start, end), data)
}

function validTokens(text: string, value: unknown): ReferenceToken[] | null {
  if (!Array.isArray(value)) return null
  const out: ReferenceToken[] = []
  for (const item of value) {
    const t = item as Partial<ReferenceToken> | null
    const ref = t?.ref as Partial<MessageReference> | undefined
    if (!t || !ref || typeof ref.kind !== 'string' || typeof ref.target !== 'string') return null
    if (!Number.isInteger(t.start) || !Number.isInteger(t.end) || t.start! < 0 || t.end! > text.length || t.start! >= t.end!) return null
    if (text[t.start!] !== '@' || out.some((o) => t.start! < o.end && t.end! > o.start)) return null
    out.push({ ref: { ...ref, title: typeof ref.title === 'string' ? ref.title : '' } as MessageReference, start: t.start!, end: t.end! })
  }
  return out.sort((a, b) => a.start - b.start)
}

/** Tokens for pasted text, from the clipboard type or the last copy of the same text; null when there are none. */
export function readReferencePaste(data: DataTransfer | null): CopiedReferences | null {
  const text = data?.getData('text/plain') ?? ''
  if (!text) return null
  const raw = data?.getData(REFERENCE_CLIPBOARD_TYPE)
  if (raw) {
    try {
      const value = JSON.parse(raw) as Partial<CopiedReferences>
      const tokens = value.text === text ? validTokens(text, value.tokens) : null
      if (tokens?.length) return { text, tokens }
    } catch {
      // Fall through to the remembered copy.
    }
  }
  return lastCopy && lastCopy.text === text ? { text, tokens: lastCopy.tokens } : null
}

/**
 * The `@query` being typed right before the caret, or null. The `@` must follow
 * the start, whitespace, a Han character or CJK/fullwidth punctuation, so
 * `a@b` (emails, handles) never opens the picker.
 */
export function activeTrigger(text: string, caret: number): { start: number; query: string } | null {
  const m = text.slice(0, caret).match(/(^|[\s\p{Script=Han}\u3000-\u303F\uFF00-\uFFEF])@([^\s@]*)$/u)
  if (!m) return null
  return { start: caret - m[2]!.length - 1, query: m[2]! }
}

