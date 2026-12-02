import { computed, nextTick, ref, type Ref } from 'vue'
import type { MessageReference } from '@/lib/api/apiTypes'
import { isComposingKey } from '@/lib/chat/composerKeys'
import { MAX_REFERENCES, activeTrigger, parseGitHubReferences, referenceTargetKey } from './referenceTokens'
import type { ReferenceTab } from './useReferenceSearch'

/** What the composer needs from a mounted ReferencePicker. */
type ReferencePickerHandle = {
  move: (delta: number) => void
  confirm: () => boolean
  cycleTab: (delta: number) => void
}

/**
 * @ references for one textarea. Typing @ opens the picker; a picked reference
 * becomes a chip above the input and the typed `@query` is removed, so the
 * text never carries reference labels.
 */
export function useReferenceComposer(opts: {
  input: Ref<string>
  textarea: Ref<HTMLTextAreaElement | null>
  composing: Ref<boolean>
  defaultRepo: Ref<string>
  /** False turns the composer back into plain text (e.g. workflow mode). */
  enabled?: Ref<boolean>
}) {
  const { input, textarea, composing } = opts
  const refs = ref<MessageReference[]>([])
  const trigger = ref<{ start: number; query: string } | null>(null)
  const pickerTab = ref<ReferenceTab>('all')
  const picker = ref<ReferencePickerHandle | null>(null)
  let dismissedAt = -1
  const targets = computed(() => refs.value.map(referenceTargetKey))
  const full = computed(() => refs.value.length >= MAX_REFERENCES)
  const enabled = () => opts.enabled?.value !== false

  function set(text: string, next: MessageReference[], caret?: number) {
    input.value = text
    refs.value = next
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

  /** Drop every chip and leave the text alone (it may be mid-update from a parent v-model). */
  function clearRefs() {
    refs.value = []
  }

  function updateTrigger() {
    const el = textarea.value
    if (!enabled() || !el || composing.value || el.selectionStart !== el.selectionEnd) {
      if (!composing.value) trigger.value = null
      return
    }
    const next = activeTrigger(input.value, el.selectionStart)
    if (!next || next.start !== dismissedAt) dismissedAt = -1
    trigger.value = next && next.start !== dismissedAt ? next : null
    if (!trigger.value) pickerTab.value = 'all'
  }

  function add(next: MessageReference[], ref: MessageReference) {
    if (next.length >= MAX_REFERENCES || next.some((r) => referenceTargetKey(r) === referenceTargetKey(ref))) return next
    return [...next, ref]
  }

  /** Replace the typed `@query` with the picked reference's chip. */
  function pick(ref: MessageReference) {
    const at = trigger.value
    if (!at) return
    trigger.value = null
    const text = input.value
    const end = at.start + 1 + at.query.length
    set(text.slice(0, at.start) + text.slice(end), add(refs.value, ref), at.start)
  }

  /** Add a reference (a dropped one); the outcome says why it was not added. */
  function insert(ref: MessageReference): 'ok' | 'off' | 'taken' | 'full' {
    if (!enabled()) return 'off'
    if (targets.value.includes(referenceTargetKey(ref))) return 'taken'
    if (full.value) return 'full'
    trigger.value = null
    refs.value = add(refs.value, ref)
    return 'ok'
  }

  function drop(index: number) {
    refs.value = refs.value.filter((_, i) => i !== index)
  }

  /** Menu entries open the picker on a tab by typing the @ for the user. */
  function open(tab: ReferenceTab) {
    const el = textarea.value
    const caret = el ? el.selectionEnd : input.value.length
    const text = input.value
    const lead = caret > 0 && !/\s/.test(text[caret - 1]!) ? ' ' : ''
    pickerTab.value = tab
    set(text.slice(0, caret) + lead + '@' + text.slice(caret), refs.value, caret + lead.length + 1)
  }

  /**
   * Call after attachment handling; pasted GitHub links become references.
   * Links already referenced are skipped; those past the limit stay as text.
   */
  function onPaste(e: ClipboardEvent, allowDiscussion = true) {
    if (e.defaultPrevented || !enabled()) return
    const parsed = parseGitHubReferences(e.clipboardData?.getData('text/plain') || '')
    const el = textarea.value
    if (!parsed || !el || full.value) return
    if (!allowDiscussion && parsed.some(({ ref }) => ref.kind === 'github_discussion')) return
    e.preventDefault()
    let next = refs.value
    const overflow: string[] = []
    for (const { ref: link, raw } of parsed) {
      if (next.some((r) => referenceTargetKey(r) === referenceTargetKey(link))) continue
      if (next.length >= MAX_REFERENCES) overflow.push(raw)
      else next = [...next, { ...link, title: '' } as MessageReference]
    }
    const before = input.value
    const extra = overflow.join(' ')
    const text = before.slice(0, el.selectionStart) + extra + before.slice(el.selectionEnd)
    set(text, next, el.selectionStart + extra.length)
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
      } else if (!(e.key === 'Enter' && !e.shiftKey && p.confirm())) return backspace(e)
      e.preventDefault()
      return true
    }
    return backspace(e)
  }

  /** Backspace at the very start of the input removes the last chip. */
  function backspace(e: KeyboardEvent): boolean {
    const el = textarea.value
    if (e.key !== 'Backspace' || !el || el.selectionStart !== 0 || el.selectionEnd !== 0 || !refs.value.length) return false
    e.preventDefault()
    drop(refs.value.length - 1)
    return true
  }

  /** Put a sent message back in the composer with its references as chips. */
  function load(text: string, references: MessageReference[]) {
    trigger.value = null
    let next: MessageReference[] = []
    for (const ref of references) next = add(next, ref)
    set(text, next, text.length)
  }

  /** Snapshot for restoring the composer when a send fails. */
  function snapshot() {
    const text = input.value
    const saved = refs.value.slice()
    return () => set(text, saved)
  }

  return { trigger, pickerTab, picker, refs, targets, full, set, clear, clearRefs, load, updateTrigger, pick, insert, drop, open, onPaste, onKeydown, snapshot }
}
