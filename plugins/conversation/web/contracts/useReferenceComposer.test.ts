// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { nextTick, ref, watch } from 'vue'
import { MAX_REFERENCES, REFERENCE_CLIPBOARD_TYPE } from './referenceTokens'
import { useReferenceComposer } from './useReferenceComposer'
import { referenceSource } from './referenceSources'
import * as features from '@/plugins/api/features'
import { withoutReference } from '@/test/plugins'

function numberedRef(n: number) {
  return { kind: 'conversation' as const, target: 'numbered-' + n, title: '#' + n }
}

function setup(text = '') {
  const input = ref(text)
  const el = document.createElement('textarea')
  document.body.append(el)
  el.value = text
  watch(input, (value) => { el.value = value }, { flush: 'sync' })
  const textarea = ref<HTMLTextAreaElement | null>(el)
  const mention = useReferenceComposer({ input, textarea, composing: ref(false), defaultRepo: ref('acme/web') })
  return { input, el, textarea, mention }
}

function clipboard(initial: Record<string, string> = {}) {
  const store = { ...initial }
  return { store, data: { getData: (type: string) => store[type] ?? '', setData: (type: string, value: string) => { store[type] = value } } }
}

function clipEvent(type: 'paste' | 'copy' | 'cut', data: ReturnType<typeof clipboard>['data']) {
  return Object.assign(new Event(type, { cancelable: true }), { clipboardData: data }) as unknown as ClipboardEvent
}

const paste = (text: string) => clipEvent('paste', clipboard({ 'text/plain': text }).data)
const keydown = (key: string, init: KeyboardEventInit = {}) => new KeyboardEvent('keydown', { key, cancelable: true, ...init })

describe('useReferenceComposer.insert', () => {
  it.skipIf(!referenceSource('artifact'))('puts the reference at the caret', () => {
    const { input, el, mention } = setup('看看 这个')
    el.setSelectionRange(3, 3)
    expect(mention.insert({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 })).toBe('ok')
    expect(input.value).toBe('看看 @design.md 这个')
    expect(mention.tokens.value).toEqual([{ ref: { kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 }, start: 3, end: 13 }])
  })

  it.skipIf(withoutReference)('never lands inside another token', () => {
    const { input, el, mention } = setup('x')
    el.setSelectionRange(0, 0)
    mention.insert(numberedRef(12))
    el.setSelectionRange(2, 2)
    mention.insert(numberedRef(9))
    expect(input.value).toBe('@#12 @#9 x')
    expect(mention.tokens.value.map((t) => [t.start, t.end])).toEqual([[0, 4], [5, 8]])
  })

  it('rejects all sources when the reference plugin is absent', () => {
    const registry = vi.spyOn(features, 'getFeatures').mockReturnValue({ ...features.getFeatures(), reference: undefined })
    try {
      const { mention } = setup()
      expect(mention.insert(numberedRef(1))).toBe('off')
      mention.load('@#1', [numberedRef(1)])
      expect(mention.refs.value).toEqual([])
    } finally {
      registry.mockRestore()
    }
  })

  it.skipIf(withoutReference)('reports why a reference was not added', () => {
    const { mention } = setup()
    if (referenceSource('github_pr')) {
      expect(mention.insert({ kind: 'github_pr', target: 'Acme/Web#1', title: '' })).toBe('ok')
      expect(mention.insert({ kind: 'github_issue', target: 'acme/web#1', title: '' })).toBe('taken')
    } else {
      expect(mention.insert({ kind: 'github_pr', target: 'Acme/Web#1', title: '' })).toBe('off')
      expect(mention.insert(numberedRef(1))).toBe('ok')
      expect(mention.insert(numberedRef(1))).toBe('taken')
    }
    for (let i = 1; i < MAX_REFERENCES; i++) mention.insert({ kind: 'conversation', target: `s${i}`, title: `t${i}` })
    expect(mention.insert({ kind: 'conversation', target: 'extra', title: 'x' })).toBe('full')
  })
})

describe('useReferenceComposer.pick', () => {
  it.skipIf(withoutReference)('replaces the typed @query in place and puts the caret after it', async () => {
    const { input, el, mention } = setup('看 @14 下')
    el.setSelectionRange(5, 5)
    mention.updateTrigger()
    expect(mention.trigger.value).toEqual({ start: 2, query: '14' })
    mention.pick(numberedRef(1412))
    expect(input.value).toBe('看 @#1412 下')
    expect(mention.tokens.value).toMatchObject([{ start: 2, end: 8 }])
    expect(mention.trigger.value).toBeNull()
    await nextTick()
    expect(el.selectionStart).toBe(9)
  })
})

describe('useReferenceComposer tokens', () => {
  it.skipIf(withoutReference)('shifts tokens with edits around them and drops one whose text is edited', () => {
    const { input, mention } = setup('@#1 x')
    mention.load('@#1 x', [numberedRef(1)])
    input.value = 'ab @#1 x'
    return nextTick().then(() => {
      expect(mention.tokens.value).toMatchObject([{ start: 3, end: 6 }])
      input.value = 'ab @# x'
      return nextTick()
    }).then(() => expect(mention.tokens.value).toEqual([]))
  })

  it.skipIf(withoutReference)('turns pasted links into tokens and keeps those past the limit as text', () => {
    const { input, el, mention } = setup('a b')
    for (let i = 1; i < MAX_REFERENCES; i++) {
      el.setSelectionRange(0, 0)
      mention.insert({ kind: 'conversation', target: `s${i}`, title: `t${i}` })
    }
    el.setSelectionRange(input.value.length - 1, input.value.length - 1)
    const e = paste('acme/web#1 acme/web#2')
    mention.onPaste(e)
    if (!referenceSource('github_issue')) {
      expect(e.defaultPrevented).toBe(false)
      expect(mention.refs.value).toHaveLength(MAX_REFERENCES - 1)
      return
    }
    expect(e.defaultPrevented).toBe(true)
    expect(mention.refs.value.at(-1)).toMatchObject({ kind: 'github_issue', target: 'acme/web#1' })
    expect(input.value.endsWith('a @#1 acme/web#2b')).toBe(true)
  })

  it.skipIf(withoutReference)('removes a whole token on Backspace after it or Delete before it', () => {
    const { input, el, mention } = setup('hi')
    el.setSelectionRange(2, 2)
    mention.insert({ kind: 'conversation', target: 's1', title: 'a' })
    expect(input.value).toBe('hi @a ')
    el.setSelectionRange(4, 4)
    expect(mention.onKeydown(keydown('Backspace'))).toBe(false)
    el.setSelectionRange(5, 5)
    expect(mention.onKeydown(keydown('Backspace'))).toBe(true)
    expect(input.value).toBe('hi  ')
    expect(mention.refs.value).toEqual([])

    el.setSelectionRange(3, 3)
    mention.insert({ kind: 'conversation', target: 's2', title: 'b' })
    el.setSelectionRange(3, 3)
    expect(mention.onKeydown(keydown('Delete'))).toBe(true)
    expect(mention.refs.value).toEqual([])
  })

  it.skipIf(withoutReference)('steps the caret over a token with plain arrows', () => {
    const { el, mention } = setup()
    mention.load('看 @#12 下', [numberedRef(12)])
    el.setSelectionRange(6, 6)
    expect(mention.onKeydown(keydown('ArrowLeft'))).toBe(true)
    expect(el.selectionStart).toBe(2)
    expect(mention.onKeydown(keydown('ArrowRight'))).toBe(true)
    expect(el.selectionStart).toBe(6)
    expect(mention.onKeydown(keydown('ArrowRight', { shiftKey: true }))).toBe(false)
  })

  it.skipIf(withoutReference)('snaps a caret or selection off token interiors', () => {
    const { el, mention } = setup()
    mention.load('看 @#12 下', [numberedRef(12)])
    el.focus()
    el.setSelectionRange(3, 3)
    mention.snapSelection()
    expect([el.selectionStart, el.selectionEnd]).toEqual([2, 2])
    el.setSelectionRange(5, 5)
    mention.snapSelection()
    expect([el.selectionStart, el.selectionEnd]).toEqual([6, 6])
    el.setSelectionRange(0, 4)
    mention.snapSelection()
    expect([el.selectionStart, el.selectionEnd]).toEqual([0, 6])
  })

  it.skipIf(withoutReference)('copies and pastes text with its references in place', async () => {
    const issue = numberedRef(12)
    const a = setup()
    a.mention.load('看 @#12 下', [issue])
    a.el.setSelectionRange(0, 8)
    const clip = clipboard()
    const copy = clipEvent('copy', clip.data)
    expect(a.mention.onCopy(copy)).toBe(true)
    expect(copy.defaultPrevented).toBe(true)
    expect(clip.store['text/plain']).toBe('看 @#12 下')
    expect(JSON.parse(clip.store[REFERENCE_CLIPBOARD_TYPE]!)).toEqual({ text: '看 @#12 下', tokens: [{ ref: issue, start: 2, end: 6 }] })

    const b = setup('前后')
    b.el.setSelectionRange(1, 1)
    const e = clipEvent('paste', clip.data)
    b.mention.onPaste(e)
    expect(e.defaultPrevented).toBe(true)
    expect(b.input.value).toBe('前看 @#12 下后')
    expect(b.mention.tokens.value).toEqual([{ ref: issue, start: 3, end: 7 }])
    await nextTick()
    expect(b.el.selectionStart).toBe(9)
  })

  it.skipIf(withoutReference)('cuts a selection with its references and leaves plain copies to the browser', () => {
    const { input, el, mention } = setup()
    mention.load('a @#12 b', [numberedRef(12)])
    el.setSelectionRange(0, 1)
    const plain = clipEvent('copy', clipboard().data)
    expect(mention.onCopy(plain)).toBe(false)
    expect(plain.defaultPrevented).toBe(false)

    el.setSelectionRange(2, 7)
    const clip = clipboard()
    mention.onCut(clipEvent('cut', clip.data))
    expect(input.value).toBe('a b')
    expect(mention.refs.value).toEqual([])
    expect(clip.store['text/plain']).toBe('@#12 ')
  })

  it.skipIf(withoutReference)('pastes references the composer refuses, or already has, as plain text', () => {
    const issue = { kind: 'github_issue' as const, target: 'acme/web#12', title: '' }
    const clip = clipboard({ 'text/plain': '@#12', [REFERENCE_CLIPBOARD_TYPE]: JSON.stringify({ text: '@#12', tokens: [{ ref: issue, start: 0, end: 4 }] }) })
    const { input, mention } = setup()
    mention.onPaste(clipEvent('paste', clip.data), () => false)
    expect(input.value).toBe('@#12')
    expect(mention.refs.value).toEqual([])
  })

  it.skipIf(withoutReference)('keeps disabled sources as plain text on paste, restore and insertion', () => {
    const missing = { kind: 'x_removed' as const, target: '123', title: 'old' }
    const conversation = { kind: 'conversation' as const, target: 's1', title: 'chat' }
    const text = '@old @chat'
    const tokens = [{ ref: missing, start: 0, end: 4 }, { ref: conversation, start: 5, end: 10 }]
    const clip = clipboard({ 'text/plain': text, [REFERENCE_CLIPBOARD_TYPE]: JSON.stringify({ text, tokens }) })
    const { input, mention } = setup()
    mention.onPaste(clipEvent('paste', clip.data))
    expect(input.value).toBe(text)
    expect(mention.refs.value).toEqual([conversation])
    mention.set(text, tokens)
    expect(mention.refs.value).toEqual([conversation])
    mention.load(text, [missing, conversation])
    expect(input.value).toBe(text)
    expect(mention.refs.value).toEqual([conversation])
    expect(mention.insert(missing)).toBe('off')
  })

  it('keeps the original text when a removed source used a different label', () => {
    const { input, mention } = setup()
    const text = '看 @#12 下'
    mention.load(text, [{ kind: 'x_removed', target: 'acme/web#12', title: 'Bug' }])
    expect(input.value).toBe(text)
    expect(mention.refs.value).toEqual([])
  })

  it('ignores a references payload that does not match the pasted text', () => {
    const clip = clipboard({ 'text/plain': 'other', [REFERENCE_CLIPBOARD_TYPE]: JSON.stringify({ text: '@#12', tokens: [{ ref: { kind: 'github_issue', target: 'acme/web#12' }, start: 0, end: 4 }] }) })
    const { mention } = setup()
    const e = clipEvent('paste', clip.data)
    mention.onPaste(e)
    expect(e.defaultPrevented).toBe(false)
  })

  it.skipIf(withoutReference)('loads a sent message with its references in place, once each', () => {
    const { input, mention } = setup()
    mention.load('@旧标题 看下', [{ kind: 'conversation', target: 's1', title: '旧标题' }, { kind: 'conversation', target: 's1', title: '旧标题' }])
    expect(input.value).toBe('@旧标题 看下')
    expect(mention.tokens.value).toMatchObject([{ start: 0, end: 4 }])
  })
})
