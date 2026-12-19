import { describe, expect, it } from 'vitest'
import { REFERENCE_DRAG_TYPE, blockedReferenceDrop, hasReferenceDrag, readReferenceDrag, startReferenceDrag } from './referenceDrag'
import { withoutReference } from '@/test/plugins'

function fakeDataTransfer(initial: Record<string, string> = {}) {
  const store = new Map(Object.entries(initial))
  return {
    effectAllowed: 'all',
    dropEffect: 'none',
    get types() { return [...store.keys()] },
    setData: (type: string, value: string) => void store.set(type, value),
    getData: (type: string) => store.get(type) ?? '',
    clearData: () => store.clear(),
  }
}

const dragEvent = (dataTransfer: unknown) => ({ dataTransfer }) as unknown as DragEvent

describe('referenceDrag', () => {
  it.skipIf(withoutReference)('round-trips a reference and replaces link data with the title', () => {
    const data = fakeDataTransfer({ 'text/uri-list': 'http://localhost/conversation/s1' })
    startReferenceDrag(dragEvent(data), { kind: 'artifact', target: 'a1', title: 'design.md', revision: 2, anchor: 'x', url: 'u', state: 'open' })
    expect(data.types).toEqual([REFERENCE_DRAG_TYPE, 'text/plain'])
    expect(data.getData('text/plain')).toBe('design.md')
    expect(data.effectAllowed).toBe('copy')
    expect(hasReferenceDrag(dragEvent(data))).toBe(true)
    expect(readReferenceDrag(dragEvent(data))).toEqual({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2, state: 'open', url: 'u' })
  })

  it.skipIf(withoutReference)('drops a revision on non-artifact kinds and falls back to the target for plain text', () => {
    const data = fakeDataTransfer()
    startReferenceDrag(dragEvent(data), { kind: 'conversation', target: 's1', title: '', revision: 3 })
    expect(data.getData('text/plain')).toBe('s1')
    expect(readReferenceDrag(dragEvent(data))).toEqual({ kind: 'conversation', target: 's1', title: '' })
    startReferenceDrag(dragEvent(null), { kind: 'conversation', target: 's1', title: '' })
  })

  it.skipIf(withoutReference)('rejects malformed payloads', () => {
    for (const raw of ['', '{', 'null', '"x"', '{"kind":"jira","target":"a"}', '{"kind":"conversation","target":"  "}', '{"kind":"conversation"}']) {
      expect(readReferenceDrag(dragEvent(fakeDataTransfer(raw ? { [REFERENCE_DRAG_TYPE]: raw } : {})))).toBeNull()
    }
    const odd = fakeDataTransfer({ [REFERENCE_DRAG_TYPE]: JSON.stringify({ kind: 'artifact', target: ' a1 ', title: 7, revision: 1.5 }) })
    expect(readReferenceDrag(dragEvent(odd))).toEqual({ kind: 'artifact', target: 'a1', title: '' })
    expect(hasReferenceDrag(dragEvent(undefined))).toBe(false)
  })

  it.skipIf(withoutReference)('blocks a session referencing itself and workspace kinds where only GitHub is allowed', () => {
    const self = { kind: 'conversation' as const, target: 's1', title: '' }
    expect(blockedReferenceDrop(self, { sessionId: 's1' })).toBe('self')
    expect(blockedReferenceDrop(self, { sessionId: 's2' })).toBeNull()
    expect(blockedReferenceDrop(self, { sessionId: 'r' })).toBeNull()
    for (const kind of ['conversation', 'artifact', 'github_discussion'] as const) {
      expect(blockedReferenceDrop({ kind, target: 'x', title: '' }, { sessionId: 's' }, false)).toBe('unsupported')
    }
    expect(blockedReferenceDrop({ kind: 'github_pr', target: 'a/b#1', title: '' }, { sessionId: 's' }, false)).toBeNull()
  })
})
