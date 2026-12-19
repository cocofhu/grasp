import { describe, expect, it } from 'vitest'
import {
  cloneAnnotations,
  cloneImages,
  createSessionStateCursor,
  dropGhostItems,
  isAuthoritativeIdle,
  reconcileQueue,
  takeTurnBeginItem,
  type SessionQueueItem,
} from './sessionQueue'

const q = (text: string, id?: string, extra: Partial<SessionQueueItem> = {}): SessionQueueItem => ({
  id,
  text,
  images: [],
  annotations: [],
  ...extra,
})

describe('sessionQueue', () => {
  it('rejects a delayed enqueue snapshot after several completed turns', () => {
    const cursor = createSessionStateCursor()
    const state = (revision: number) => ({ sessionGeneration: 4, revision })
    expect(cursor.acceptServer(state(1))).toBe(true)
    // A, B and C finish before B's captured queue snapshot is published.
    expect(cursor.acceptServer(state(9))).toBe(true)
    expect(cursor.acceptServer(state(3))).toBe(false)
    expect(cursor.acceptServer(state(8))).toBe(false)
    expect(cursor.acceptServer(state(9))).toBe(true)
  })

  it('rejects frames from retired FIFO instances', () => {
    const cursor = createSessionStateCursor()
    expect(cursor.acceptServer({ sessionGeneration: 8, revision: 40 })).toBe(true)
    expect(cursor.acceptServer({ sessionGeneration: 9, revision: 1 })).toBe(true)
    expect(cursor.acceptServer({ sessionGeneration: 8, revision: 900 })).toBe(false)
    expect(cursor.acceptServer({ sessionGeneration: 9, revision: 0 })).toBe(false)
  })

  it('can rebase at a new server connection without dropping unversioned messages', () => {
    const cursor = createSessionStateCursor()
    expect(cursor.acceptServer({ sessionGeneration: 500, revision: 4 })).toBe(true)
    expect(cursor.acceptServer({})).toBe(true)
    cursor.reset()
    expect(cursor.acceptServer({ sessionGeneration: 1, revision: 0 })).toBe(true)
  })

  it('does not let an unversioned server idle or rejection end a versioned active turn', () => {
    const cursor = createSessionStateCursor()
    expect(cursor.acceptServer({ event: 'turn_begin', sessionGeneration: 2, revision: 7 })).toBe(true)
    expect(cursor.acceptServer({ event: 'queue_state' })).toBe(false)
    expect(cursor.acceptServer({ event: 'error' })).toBe(false)
    expect(cursor.acceptServer({ event: 'request_rejected' })).toBe(true)
  })

  it('detects authoritative idle', () => {
    expect(isAuthoritativeIdle(0, false, null)).toBe(true)
    expect(isAuthoritativeIdle(0, undefined, undefined)).toBe(true)
    expect(isAuthoritativeIdle(1, false, null)).toBe(false)
    expect(isAuthoritativeIdle(0, true, null)).toBe(false)
    expect(isAuthoritativeIdle(0, false, { id: 'a' })).toBe(false)
  })

  it('matches by id, then text for optimistic rows, and prefers frame attachments', () => {
    const img = { data: 'x', mimeType: 'image/png' }
    const local = [q('first', 'a', { images: [img] }), q('second')]
    const out = reconcileQueue(local, [{ id: 'a', text: 'first' }, { id: 'b', text: 'second', images: [] }], true)
    expect(out.map((r) => r.id)).toEqual(['a', 'b'])
    expect(out[0]!.images).toEqual([img])
    expect(out[0]!.images[0]).not.toBe(img)
    expect(out[1]!.images).toEqual([])
  })

  it('never adopts another tab same-text queue item as its own optimistic send', () => {
    const ownImage = { data: 'own-image', mimeType: 'image/png' }
    const local = [q('continue', undefined, { clientMessageId: 'own-send', images: [ownImage] })]
    const remote = reconcileQueue(local, [{ id: 'remote-item', clientMessageId: 'remote-send', text: 'continue' }], true)
    expect(remote[0]).toMatchObject({ id: 'remote-item', clientMessageId: 'remote-send', images: [] })
    const own = reconcileQueue(local, [{ id: 'own-item', clientMessageId: 'own-send', text: 'continue' }], true)
    expect(own[0]).toMatchObject({ id: 'own-item', clientMessageId: 'own-send', images: [ownImage] })
  })

  it('keeps at most one optimistic row ahead when nothing is in flight', () => {
    const local = [q('a', 'a'), q('b'), q('c')]
    expect(reconcileQueue(local, [{ id: 'a', text: 'a' }], false).map((r) => r.text)).toEqual(['a', 'b'])
    expect(reconcileQueue(local, [{ id: 'a', text: 'a' }], true).map((r) => r.text)).toEqual(['a'])
    expect(reconcileQueue([q('a')], [{ id: 'a', text: 'a' }, { id: 'b', text: 'b' }], false)).toHaveLength(2)
    expect(reconcileQueue([q('a', 'a'), q('x')], [{ id: 'a', text: 'a' }], false).map((r) => r.text)).toEqual([
      'a',
      'x',
    ])
  })

  it('turn_begin removes the named item without stealing a same-text waiter', () => {
    const local = [q('same', 'a'), q('same', 'b')]
    const byId = takeTurnBeginItem(local, { id: 'b', text: 'same' })
    expect(byId.taken?.id).toBe('b')
    expect(byId.queue.map((r) => r.id)).toEqual(['a'])

    const gone = takeTurnBeginItem([q('same', 'a')], { id: 'zz', text: 'same' })
    expect(gone.taken).toBeUndefined()
    expect(gone.queue).toHaveLength(1)

    const byText = takeTurnBeginItem([q('hi')], { text: 'hi' })
    expect(byText.taken?.text).toBe('hi')
    expect(byText.queue).toHaveLength(0)

    expect(takeTurnBeginItem([q('hi')], null).queue).toHaveLength(1)
  })

  it('drops only optimistic rows after a turn ends', () => {
    const real = [q('a', 'a')]
    expect(dropGhostItems(real)).toBe(real)
    expect(dropGhostItems([q('a', 'a'), q('ghost')]).map((r) => r.text)).toEqual(['a'])
  })

  it('clones attachment lists element-wise', () => {
    const ann = { kind: 'element' } as never
    expect(cloneAnnotations([ann])[0]).not.toBe(ann)
    expect(cloneAnnotations(null)).toEqual([])
    expect(cloneImages(undefined)).toEqual([])
  })
})
