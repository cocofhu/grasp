import { describe, expect, it, vi } from 'vitest'
import { createSoloChatClient } from './soloClient'

describe('createSoloChatClient.listSoloMessagePage', () => {
  const row = { id: 'm1', sessionId: 's/1', role: 'user', content: 'hi', createdAt: '' }

  it('binds a replay cursor to its stream and supports legacy connections', () => {
    const client = createSoloChatClient(vi.fn(), p => p, id => `/solo/sessions/${id}`)
    expect(client.soloChatWsUrl('s', 0, 'a&b')).toBe('/solo/sessions/s/chat?after=0&streamId=a%26b')
    expect(client.soloChatWsUrl('s', 4)).toBe('/solo/sessions/s/chat?after=4')
    expect(client.soloChatWsUrl('s', -1, 'abc')).toBe('/solo/sessions/s/chat')
  })

  it('reads a page of the latest or older messages', async () => {
    const req = vi.fn().mockResolvedValue({ messages: [row], hasMore: true })
    const client = createSoloChatClient(req as never, (p) => p, (id) => `/solo/sessions/${encodeURIComponent(id)}`)
    const { signal } = new AbortController()
    await client.getSoloSession('s/1', signal)
    expect(req).toHaveBeenLastCalledWith('/solo/sessions/s%2F1', { signal })
    await client.getSoloSession('s/1', signal, ['m&1', 'm:2'])
    expect(req).toHaveBeenLastCalledWith('/solo/sessions/s%2F1?turnId=m%261&turnId=m%3A2', { signal })
    await expect(client.listSoloMessagePage('s/1', 40, undefined, signal)).resolves.toEqual({ messages: [row], hasMore: true })
    expect(req).toHaveBeenLastCalledWith('/solo/sessions/s%2F1/messages?limit=40', { signal })
    await client.listSoloMessagePage('s/1', 40, 'm 1')
    expect(req).toHaveBeenLastCalledWith('/solo/sessions/s%2F1/messages?limit=40&cursor=m%201', { signal: undefined })
  })

  it('treats a whole-history answer as one page', async () => {
    const req = vi.fn().mockResolvedValue([row])
    const client = createSoloChatClient(req as never, (p) => p, () => '')
    await expect(client.listSoloMessagePage('s1', 40)).resolves.toEqual({ messages: [row], hasMore: false })
    await expect(client.listSoloMessagePage('s1', 40, 'm1')).resolves.toEqual({ messages: [], hasMore: false })
  })
})
