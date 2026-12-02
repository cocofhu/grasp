// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { nextTick, ref, watch } from 'vue'
import { MAX_REFERENCES } from './referenceTokens'
import { useReferenceComposer } from './useReferenceComposer'

function setup(text = '', enabled = true) {
  const input = ref(text)
  const el = document.createElement('textarea')
  document.body.append(el)
  el.value = text
  watch(input, (value) => { el.value = value }, { flush: 'sync' })
  const textarea = ref<HTMLTextAreaElement | null>(el)
  const mention = useReferenceComposer({ input, textarea, composing: ref(false), defaultRepo: ref(''), enabled: ref(enabled) })
  return { input, el, textarea, mention }
}

function paste(text: string) {
  const data = { getData: () => text }
  return Object.assign(new Event('paste', { cancelable: true }), { clipboardData: data }) as unknown as ClipboardEvent
}

describe('useReferenceComposer.insert', () => {
  it('adds a chip and leaves the text alone', () => {
    const { input, el, mention } = setup('看看 这个')
    el.setSelectionRange(3, 3)
    expect(mention.insert({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 })).toBe('ok')
    expect(input.value).toBe('看看 这个')
    expect(mention.refs.value).toEqual([{ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 }])
  })

  it('reports why a reference was not added', () => {
    expect(setup('', false).mention.insert({ kind: 'solo', target: 's1', title: 'a' })).toBe('off')
    const { mention } = setup()
    expect(mention.insert({ kind: 'github_pr', target: 'Acme/Web#1', title: '' })).toBe('ok')
    expect(mention.insert({ kind: 'github_issue', target: 'acme/web#1', title: '' })).toBe('taken')
    for (let i = 1; i < MAX_REFERENCES; i++) mention.insert({ kind: 'solo', target: `s${i}`, title: `t${i}` })
    expect(mention.insert({ kind: 'solo', target: 'extra', title: 'x' })).toBe('full')
  })
})

describe('useReferenceComposer.pick', () => {
  it('removes the typed @query and keeps the caret there', async () => {
    const { input, el, mention } = setup('看 @14 下')
    el.setSelectionRange(5, 5)
    mention.updateTrigger()
    expect(mention.trigger.value).toEqual({ start: 2, query: '14' })
    mention.pick({ kind: 'github_pr', target: 'acme/web#1412', title: 'svg' })
    expect(input.value).toBe('看  下')
    expect(mention.refs.value.map((r) => r.target)).toEqual(['acme/web#1412'])
    expect(mention.trigger.value).toBeNull()
    await nextTick()
    expect(el.selectionStart).toBe(2)
  })
})

describe('useReferenceComposer chips', () => {
  it('turns pasted links into chips and keeps those past the limit as text', () => {
    const { input, el, mention } = setup('a b')
    for (let i = 1; i < MAX_REFERENCES; i++) mention.insert({ kind: 'solo', target: `s${i}`, title: `t${i}` })
    el.setSelectionRange(2, 2)
    const e = paste('acme/web#1 acme/web#2')
    mention.onPaste(e)
    expect(e.defaultPrevented).toBe(true)
    expect(mention.refs.value.at(-1)).toMatchObject({ kind: 'github_issue', target: 'acme/web#1' })
    expect(input.value).toBe('a acme/web#2b')
  })

  it('removes the last chip on Backspace at the start of the input', () => {
    const { el, mention } = setup('hi')
    mention.insert({ kind: 'solo', target: 's1', title: 'a' })
    mention.insert({ kind: 'solo', target: 's2', title: 'b' })
    el.setSelectionRange(1, 1)
    expect(mention.onKeydown(new KeyboardEvent('keydown', { key: 'Backspace' }))).toBe(false)
    el.setSelectionRange(0, 0)
    expect(mention.onKeydown(new KeyboardEvent('keydown', { key: 'Backspace' }))).toBe(true)
    expect(mention.refs.value.map((r) => r.target)).toEqual(['s1'])
  })

  it('loads a sent message without touching its text', () => {
    const { input, mention } = setup()
    mention.load('@旧标题 看下', [{ kind: 'solo', target: 's1', title: '旧标题' }, { kind: 'solo', target: 's1', title: '旧标题' }])
    expect(input.value).toBe('@旧标题 看下')
    expect(mention.refs.value.map((r) => r.target)).toEqual(['s1'])
  })
})
