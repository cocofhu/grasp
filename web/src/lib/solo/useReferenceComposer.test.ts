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

describe('useReferenceComposer.insert', () => {
  it('inserts at the caret and tracks the token', async () => {
    const { input, el, mention } = setup('看看 这个')
    el.setSelectionRange(3, 3)
    expect(mention.insert({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 })).toBe('ok')
    expect(input.value).toBe('看看 @design.md 这个')
    expect(mention.tokens.value).toEqual([{ ref: { kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 }, start: 3, end: 13 }])
    await nextTick()
    expect(el.selectionStart).toBe(14)
  })

  it('moves a caret inside a token to its end and appends without a textarea', () => {
    const { input, el, textarea, mention } = setup()
    mention.insert({ kind: 'solo', target: 's1', title: '登录' })
    el.setSelectionRange(2, 2)
    mention.insert({ kind: 'solo', target: 's2', title: '支付' })
    expect(input.value).toBe('@登录 @支付 ')
    textarea.value = null
    mention.insert({ kind: 'solo', target: 's3', title: '订单' })
    expect(input.value.endsWith('@订单 ')).toBe(true)
    expect(mention.tokens.value.map((t) => t.ref.target)).toEqual(['s1', 's2', 's3'])
  })

  it('reports why a reference was not added', () => {
    expect(setup('', false).mention.insert({ kind: 'solo', target: 's1', title: 'a' })).toBe('off')
    const { mention } = setup()
    expect(mention.insert({ kind: 'github_pr', target: 'Acme/Web#1', title: '' })).toBe('ok')
    expect(mention.insert({ kind: 'github_issue', target: 'acme/web#1', title: '' })).toBe('taken')
    for (let i = 1; i < MAX_REFERENCES; i++) mention.insert({ kind: 'solo', target: `s${i}`, title: `t${i}` })
    expect(mention.insert({ kind: 'solo', target: 'extra', title: 'x' })).toBe('full')
  })

  it('keeps a token that starts where the new one is inserted', () => {
    const { input, el, mention } = setup()
    mention.insert({ kind: 'github_pr', target: 'acme/web#1', title: '' })
    el.setSelectionRange(0, 0)
    mention.insert({ kind: 'solo', target: 's1', title: 't1' })
    expect(input.value).toBe('@t1 @acme/web#1 ')
    expect(mention.tokens.value.map((t) => [t.ref.target, input.value.slice(t.start, t.end)])).toEqual([['s1', '@t1'], ['acme/web#1', '@acme/web#1']])
  })
})
