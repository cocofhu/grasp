// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createTurnCancellation } from './turnCancellation'

describe('turn cancellation', () => {
  beforeEach(() => { vi.useFakeTimers() })
  afterEach(() => { vi.useRealTimers() })

  it('keeps the HTTP intent when retrying over WS, even with a second intent in flight', async () => {
    const post = vi.fn().mockRejectedValueOnce(new Error('lost HTTP reply'))
    const send = vi.fn()
    let socket: WebSocket | null = null
    const failed = vi.fn()
    const stops = createTurnCancellation(() => socket, post, failed)
    await stops.request('one', 'A')
    const original = post.mock.calls[0][1]
    expect(failed).toHaveBeenCalledWith(expect.any(Error), 'A')
    socket = { readyState: WebSocket.OPEN, send } as unknown as WebSocket
    await stops.request('one', 'A')
    await stops.request('one', 'B')
    const [a, b] = send.mock.calls.map(([message]) => JSON.parse(message))
    expect(a).toEqual({ type: 'cancel', ...original })
    expect(b.controlId).not.toBe(a.controlId)
    stops.acknowledge({ ...a, controlId: b.controlId, ok: true, state: 'active' })
    stops.acknowledge({ ...b, ok: true, state: 'active' })
    post.mockResolvedValueOnce({ ...original, ok: true, state: 'active' })
    await vi.advanceTimersByTimeAsync(4000)
    expect(post.mock.calls).toEqual([['one', original], ['one', original]])
    expect(vi.getTimerCount()).toBe(0)
  })

  it('ignores stale responses after reset and cancels the previous timer', async () => {
    const failed = vi.fn()
    let fail!: () => void
    const post = vi.fn().mockImplementationOnce(() => new Promise((_, reject) => { fail = reject }))
    const stops = createTurnCancellation(() => null, post, failed)
    const first = stops.request('one', 'A')
    stops.reset()
    fail()
    await first
    await vi.advanceTimersByTimeAsync(8000)
    expect(post).toHaveBeenCalledTimes(1)
    expect(failed).not.toHaveBeenCalled()
  })

  it('never guesses a missing turn or repeats a definitive rejection', async () => {
    const post = vi.fn().mockRejectedValue({ status: 409 })
    const failed = vi.fn()
    const stops = createTurnCancellation(() => null, post, failed)
    await stops.request('one', '')
    await stops.request('one', 'A')
    await vi.advanceTimersByTimeAsync(8000)
    expect(post).toHaveBeenCalledExactlyOnceWith('one', { turnId: 'A', controlId: expect.any(String) })
    expect(failed).toHaveBeenCalledWith({ status: 409 }, 'A')
  })
})
