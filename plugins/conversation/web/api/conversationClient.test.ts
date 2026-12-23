import { describe, expect, it, vi } from 'vitest'
import { createConversationChatClient } from './conversationClient'

describe('createConversationChatClient.listConversationMessagePage', () => {
  const row = { id: 'm1', sessionId: 's/1', role: 'user', content: 'hi', createdAt: '' }

  it('only replays a cursor tied to its source stream', () => {
    const client = createConversationChatClient(vi.fn(), p => p, id => `/conversations/${id}`)
    expect(client.conversationChatWsUrl('s', 0, 'a&b')).toBe('/conversations/s/chat?after=0&streamId=a%26b')
    expect(client.conversationChatWsUrl('s', 4)).toBe('/conversations/s/chat')
    expect(client.conversationChatWsUrl('s', -1, 'abc')).toBe('/conversations/s/chat')
  })

  it('reads a page of the latest or older messages', async () => {
    const req = vi.fn().mockResolvedValue({ messages: [row], hasMore: true })
    const client = createConversationChatClient(req as never, (p) => p, (id) => `/conversations/${encodeURIComponent(id)}`)
    const { signal } = new AbortController()
    await client.getConversation('s/1', signal)
    expect(req).toHaveBeenLastCalledWith('/conversations/s%2F1', { signal })
    await client.getConversation('s/1', signal, ['m&1', 'm:2'])
    expect(req).toHaveBeenLastCalledWith('/conversations/s%2F1?turnId=m%261&turnId=m%3A2', { signal })
    await expect(client.listConversationMessagePage('s/1', 40, undefined, signal)).resolves.toEqual({ messages: [row], hasMore: true })
    expect(req).toHaveBeenLastCalledWith('/conversations/s%2F1/messages?limit=40', { signal })
    await client.listConversationMessagePage('s/1', 40, 'm 1')
    expect(req).toHaveBeenLastCalledWith('/conversations/s%2F1/messages?limit=40&cursor=m%201', { signal: undefined })
  })
})
