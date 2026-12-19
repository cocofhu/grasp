import { describe, expect, it } from 'vitest'
import { createSessionStateCursor } from './sessionQueue'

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

  it.each(['queue_state', 'turn_begin', 'turn_done', 'error'])('rejects %s without a complete version even on a new connection', event => {
    const cursor = createSessionStateCursor()
    for (const invalid of [{}, { sessionGeneration: 1 }, { revision: 1 }, { sessionGeneration: 1, revision: -1 }, { sessionGeneration: NaN, revision: 1 }]) {
      expect(cursor.acceptServer({ event, ...invalid })).toBe(false)
    }
    expect(cursor.acceptServer({ event, sessionGeneration: 1, revision: 0 })).toBe(true)
    cursor.reset()
    expect(cursor.acceptServer({ event })).toBe(false)
  })

  it('does not let an unversioned server idle or rejection end a versioned active turn', () => {
    const cursor = createSessionStateCursor()
    expect(cursor.acceptServer({ event: 'turn_begin', sessionGeneration: 2, revision: 7 })).toBe(true)
    expect(cursor.acceptServer({ event: 'queue_state' })).toBe(false)
    expect(cursor.acceptServer({ event: 'error' })).toBe(false)
    expect(cursor.acceptServer({ event: 'request_rejected' })).toBe(true)
  })
})
