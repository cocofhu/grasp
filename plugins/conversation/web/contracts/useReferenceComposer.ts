import { computed, nextTick, ref, watch, type Ref } from 'vue'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import { isComposingKey } from '../lib/chat/composerKeys'
import {
  MAX_REFERENCES,
  activeTrigger,
  applyEdit,
  copyTokens,
  insertToken,
  parseGitHubReferences,
  readReferencePaste,
  referenceLabel,
  referenceTargetKey,
  restoreTokens,
  shiftTokens,
  snapToTokens,
  spliceTokens,
  type ReferenceToken,
} from './referenceTokens'
import { hasReferenceSource, referenceFeatureEnabled, referenceSource } from './referenceSources'
import type { ReferenceTab } from './useReferenceSearch'

/** What the composer needs from a mounted ReferencePickerHost. */
type ReferencePickerHandle = {
  move: (delta: number) => void
  confirm: () => boolean
  cycleTab: (delta: number) => void
}

/**
 * @ references in one textarea. Each picked reference owns an `@label` span
 * where it was inserted, drawn as a chip in place and sent in place. The span
 * behaves as one unit: the caret skips over it, Backspace/Delete remove it
 * whole, selections widen to cover it, and copy/paste carries the reference.
 */
export function useReferenceComposer(opts: {
  input: Ref<string>
  textarea: Ref<HTMLTextAreaElement | null>
  composing: Ref<boolean>
  defaultRepo: Ref<string>
  /** False turns the composer back into plain text. */
  enabled?: Ref<boolean>
}) {
  const { input, textarea, composing, defaultRepo } = opts
  const tokens = ref<ReferenceToken[]>([])
  const trigger = ref<{ start: number; query: string } | null>(null)
  const pickerTab = ref<ReferenceTab>('all')
  const picker = ref<ReferencePickerHandle | null>(null)
  let dismissedAt = -1
  let tracked = input.value
  const refs = computed(() => tokens.value.map((token) => token.ref))
  const targets = computed(() => refs.value.map(referenceTargetKey))
  const full = computed(() => tokens.value.length >= MAX_REFERENCES)
  const enabled = () => referenceFeatureEnabled() && opts.enabled?.value !== false

  watch(input, (next) => {
    tokens.value = applyEdit(tokens.value, tracked, next)
    tracked = next
  })

  function set(text: string, next: ReferenceToken[], caret?: number) {
    tracked = text
    input.value = text
    tokens.value = enabled() ? next.filter(token => hasReferenceSource(token.ref)) : []
    if (caret === undefined) return
    void nextTick(() => {
      const el = textarea.value
      if (!el) return
      el.focus()
      el.setSelectionRange(caret, caret)
      updateTrigger()
    })
  }

  function clear() {
    trigger.value = null
    set('', [])
  }

  /** Forget every reference; their `@label` text stays as plain text. */
  function clearRefs() {
    tokens.value = []
  }

  function updateTrigger() {
    const el = textarea.value
    const caret = el?.selectionStart ?? 0
    const onToken = tokens.value.some((t) => caret > t.start && caret <= t.end)
    if (!enabled() || !el || composing.value || el.selectionStart !== el.selectionEnd || onToken) {
      if (!composing.value) trigger.value = null
      return
    }
    const next = activeTrigger(input.value, caret)
    if (!next || next.start !== dismissedAt) dismissedAt = -1
    trigger.value = next && next.start !== dismissedAt ? next : null
    if (!trigger.value) pickerTab.value = 'all'
  }

  function taken(ref: MessageReference, among = tokens.value) {
    return among.some((t) => referenceTargetKey(t.ref) === referenceTargetKey(ref))
  }

  /**
   * `ref`'s `@label` in place of [start, end) of `text`. Tokens shift by the
   * known edit point: diffing the texts is ambiguous when the new `@label`
   * lands right before an identical one.
   */
  function withToken(text: string, next: ReferenceToken[], start: number, end: number, ref: MessageReference) {
    const res = insertToken(text, start, end, ref, referenceLabel(ref, defaultRepo.value))
    const eaten = text[end] === ' ' ? 1 : 0
    const kept = shiftTokens(next, start, end + eaten, res.text.length - text.length)
    return { text: res.text, tokens: [...kept, res.token].sort((a, b) => a.start - b.start), caret: res.caret }
  }

  /** Replace the typed `@query` with the picked reference. */
  function pick(ref: MessageReference) {
    const at = trigger.value
    if (!at || !enabled() || !hasReferenceSource(ref) || full.value || taken(ref)) return
    trigger.value = null
    const res = withToken(input.value, tokens.value, at.start, at.start + 1 + at.query.length, ref)
    set(res.text, res.tokens, res.caret)
  }

  /** Add a reference at the caret (a dropped one); the outcome says why it was not added. */
  function insert(ref: MessageReference): 'ok' | 'off' | 'taken' | 'full' {
    if (!enabled() || !hasReferenceSource(ref)) return 'off'
    if (taken(ref)) return 'taken'
    if (full.value) return 'full'
    trigger.value = null
    const el = textarea.value
    const len = input.value.length
    const caret = Math.min(el?.selectionEnd ?? len, len)
    const [, at] = snapToTokens(tokens.value, caret, caret)
    const res = withToken(input.value, tokens.value, at, at, ref)
    set(res.text, res.tokens, res.caret)
    return 'ok'
  }

  /** Menu entries open the picker on a tab by typing the @ for the user. */
  function open(tab: ReferenceTab) {
    const el = textarea.value
    const text = input.value
    const [, caret] = snapToTokens(tokens.value, el ? el.selectionEnd : text.length, el ? el.selectionEnd : text.length)
    const lead = caret > 0 && !/\s/.test(text[caret - 1]!) ? ' ' : ''
    pickerTab.value = tab
    const res = spliceTokens(text, tokens.value, caret, caret, lead + '@')
    set(res.text, res.tokens, caret + lead.length + 1)
  }

  /** Keep the selection off token interiors; call when it may have moved. */
  function snapSelection() {
    const el = textarea.value
    if (!el || composing.value || !tokens.value.length || el !== document.activeElement) return
    const [start, end] = snapToTokens(tokens.value, el.selectionStart, el.selectionEnd)
    if (start !== el.selectionStart || end !== el.selectionEnd) el.setSelectionRange(start, end, el.selectionDirection)
  }

  /** Copy keeps the references in the copied text; false means the browser copies as usual. */
  function onCopy(e: ClipboardEvent) {
    const el = textarea.value
    if (!el || !copyTokens(input.value, tokens.value, el.selectionStart, el.selectionEnd, e.clipboardData)) return false
    e.preventDefault()
    return true
  }

  function onCut(e: ClipboardEvent) {
    const el = textarea.value
    if (!el || el.readOnly || el.disabled || !onCopy(e)) return
    const start = el.selectionStart
    const res = spliceTokens(input.value, tokens.value, start, el.selectionEnd, '')
    set(res.text, res.tokens, start)
  }

  /**
   * Call after attachment handling. Text copied from a composer brings its
   * references back; pasted GitHub links become references. References that
   * are taken, refused by `accept`, or past the limit stay as plain text.
   */
  function onPaste(e: ClipboardEvent, allowDiscussion = true, accept?: (ref: MessageReference) => boolean) {
    if (e.defaultPrevented || !enabled()) return
    const el = textarea.value
    if (!el) return
    const [start, end] = snapToTokens(tokens.value, el.selectionStart, el.selectionEnd)
    const copied = readReferencePaste(e.clipboardData)
    if (copied) {
      e.preventDefault()
      const { text, tokens: kept } = spliceTokens(input.value, tokens.value, start, end, copied.text)
      let next = kept
      for (const token of copied.tokens) {
        const source = referenceSource(token.ref.kind)
        const ok = source && (allowDiscussion || source.lane !== 'discussion') && (!accept || accept(token.ref))
        if (!ok || next.length >= MAX_REFERENCES || taken(token.ref, next)) continue
        next = [...next, { ...token, start: token.start + start, end: token.end + start }]
      }
      set(text, next.sort((a, b) => a.start - b.start), start + copied.text.length)
      return
    }
    const parsed = parseGitHubReferences(e.clipboardData?.getData('text/plain') || '')
    if (!parsed || full.value) return
    if (!allowDiscussion && parsed.some(({ ref }) => referenceSource(ref.kind)?.lane === 'discussion')) return
    e.preventDefault()
    let { text, tokens: next } = spliceTokens(input.value, tokens.value, start, end, '')
    let caret = start
    const overflow: string[] = []
    for (const { ref: link, raw } of parsed) {
      if (taken(link as MessageReference, next)) continue
      if (next.length >= MAX_REFERENCES || (accept && !accept({ ...link, title: '' }))) {
        overflow.push(raw)
        continue
      }
      ;({ text, tokens: next, caret } = withToken(text, next, caret, caret, { ...link, title: '' } as MessageReference))
    }
    if (overflow.length) {
      const res = spliceTokens(text, next, caret, caret, overflow.join(' '))
      caret += overflow.join(' ').length
      text = res.text
      next = res.tokens
    }
    set(text, next.sort((a, b) => a.start - b.start), caret)
  }

  /** True when the key was handled here and the caller must ignore it. */
  function onKeydown(e: KeyboardEvent): boolean {
    if (isComposingKey(e, composing.value)) return false
    const p = picker.value
    if (trigger.value && p) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') p.move(e.key === 'ArrowDown' ? 1 : -1)
      else if (e.key === 'Tab') p.cycleTab(e.shiftKey ? -1 : 1)
      else if (e.key === 'Escape') {
        dismissedAt = trigger.value.start
        trigger.value = null
      } else if (!(e.key === 'Enter' && !e.shiftKey && p.confirm())) return atomicKey(e)
      e.preventDefault()
      return true
    }
    return atomicKey(e)
  }

  /** Backspace/Delete next to a token remove it whole; plain arrows step over it. */
  function atomicKey(e: KeyboardEvent): boolean {
    const el = textarea.value
    if (!el || el.selectionStart !== el.selectionEnd || e.altKey || e.ctrlKey || e.metaKey) return false
    const caret = el.selectionStart
    const before = tokens.value.findIndex((t) => t.end === caret)
    const after = tokens.value.findIndex((t) => t.start === caret)
    if (e.key === 'Backspace' && before >= 0) {
      e.preventDefault()
      const t = tokens.value[before]!
      const res = spliceTokens(input.value, tokens.value, t.start, t.end, '')
      set(res.text, res.tokens, t.start)
      return true
    }
    if (e.key === 'Delete' && after >= 0) {
      e.preventDefault()
      const t = tokens.value[after]!
      const res = spliceTokens(input.value, tokens.value, t.start, t.end, '')
      set(res.text, res.tokens, t.start)
      return true
    }
    if (e.shiftKey) return false
    const jump = e.key === 'ArrowLeft' && before >= 0 ? tokens.value[before]!.start : e.key === 'ArrowRight' && after >= 0 ? tokens.value[after]!.end : -1
    if (jump < 0) return false
    e.preventDefault()
    el.setSelectionRange(jump, jump)
    trigger.value = null
    return true
  }

  /** Put a sent message back in the composer with its references in place. */
  function load(text: string, references: MessageReference[]) {
    trigger.value = null
    // A removed source may no longer know how to format its original label.
    // Filter it before restoreTokens can append a second, different label.
    const available = enabled() ? references.filter(hasReferenceSource) : []
    const unique = available.filter((ref, i) => available.findIndex((r) => referenceTargetKey(r) === referenceTargetKey(ref)) === i)
    const res = restoreTokens(text, unique, (ref) => referenceLabel(ref, defaultRepo.value))
    set(res.text, res.tokens, res.text.length)
  }

  /** Snapshot for restoring the composer when a send fails. */
  function snapshot() {
    const text = input.value
    const saved = tokens.value.slice()
    return () => set(text, saved)
  }

  return {
    text: input,
    tokens,
    trigger,
    pickerTab,
    picker,
    refs,
    targets,
    full,
    set,
    clear,
    clearRefs,
    load,
    updateTrigger,
    pick,
    insert,
    open,
    snapSelection,
    onCopy,
    onCut,
    onPaste,
    onKeydown,
    snapshot,
  }
}

export type ReferenceComposer = ReturnType<typeof useReferenceComposer>
