import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Conversation, ConversationList } from '@/plugins/api/transport/apiTypes'

const listConversations = vi.hoisted(() => vi.fn())
const updateConversation = vi.hoisted(() => vi.fn())
vi.mock('@plugins/conversation/web/contracts/client', () => ({ api: { listConversations, updateConversation } }))
import { useConversations } from './useConversations'

const session = (id: string, at: Partial<Conversation> = {}): Conversation =>
  ({ id, userId: 'u', title: `会话 ${id}`, agentName: 'a', status: 'closed', restarts: 0, createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', busy: false, waiting: 0, ...at })

function deferred() {
  let resolve!: (v: ConversationList) => void
  const promise = new Promise<ConversationList>((r) => { resolve = r })
  return { promise, resolve }
}

describe('useConversations refresh vs local edits', () => {
  beforeEach(async () => {
    listConversations.mockReset()
    listConversations.mockResolvedValue({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await useConversations().refresh()
  })

  it('preserves live details during an avatar save and ignores a slower list response', async () => {
    const store = useConversations()
    store.upsert(session('a', { busy: true, waiting: 5, title: 'Concurrent rename' }))
    const pending = deferred()
    listConversations.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    const avatar = { shape: 'diamond', color: 'blue' } as const
    updateConversation.mockResolvedValueOnce({ id: 'a', title: 'Older', avatar, updatedAt: '2026-11-02T00:00:00Z' })
    await store.updatePresentation('a', { avatar })
    pending.resolve({ sessions: [session('a')], maxSandboxes: 5, usedSandboxes: 1 })
    await refreshing
    expect(store.sessions.value[0]).toMatchObject({ avatar, busy: true, waiting: 5, title: 'Concurrent rename' })
  })

  it('keeps a delete, rename and create made while an older snapshot is in flight', async () => {
    const store = useConversations()
    const pending = deferred()
    listConversations.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    store.remove('a')
    store.upsert({ ...session('b'), title: '改名' })
    store.upsert(session('c'))
    pending.resolve({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.map((s) => [s.id, s.title])).toEqual([['c', '会话 c'], ['b', '改名']])
  })

  it('removes a chat group in one update and ignores a delayed list that still contains the sides', async () => {
    const store = useConversations()
    const rows = [session('main'), session('side'), session('other')]
    store.sessions.value = rows
    const pending = deferred()
    listConversations.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    store.remove(['main', 'side'])
    expect(store.sessions.value.map(row => row.id)).toEqual(['other'])
    pending.resolve({ sessions: rows, maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.map(row => row.id)).toEqual(['other'])
  })

  it('shares sandbox changes with open and closed chats without exposing administrative fields', async () => {
    const store = useConversations()
    const sandbox = { id: 7, name: 'shared', status: 'stopped', keepAlive: false, connected: false, hasCodeServer: true, paused: true }
    const live = { projectId: 'shop', sandbox, sandboxId: sandbox.id, status: 'running' as const }
    const rows = [
      session('a', live), session('b', live),
      session('ended', { ...live, status: 'closed' }),
      session('archived', { ...live, status: 'closed', workspaceDeleted: true }),
      session('different-project', { ...live, projectId: 'other' }),
      session('other', { ...live, sandboxId: 8, sandbox: { ...sandbox, id: 8 } }),
    ]
    store.sessions.value = rows
    const pending = deferred()
    listConversations.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    const view = {
      ...sandbox, projectId: 'shop', keepAlive: true, password: 'fixture', busy: false,
      containerStatus: 'exited', hasAcp: false, createdAt: '', updatedAt: '',
    }
    store.updateSandbox(view)
    pending.resolve({ sessions: rows, maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.map(row => row.sandbox?.keepAlive)).toEqual([true, true, true, false, false, false])
    expect(store.sessions.value[0]?.sandbox?.paused).toBe(true)
    expect(store.sessions.value[2]?.status).toBe('closed')
    expect(store.sessions.value[2]?.sandbox?.paused).toBe(false)
    expect(store.sessions.value[2]?.sandbox).not.toHaveProperty('password')
    store.updateSandbox({ ...view, status: 'running', containerStatus: 'running' }, true)
    expect(store.sessions.value.map(row => row.sandbox?.paused)).toEqual([false, false, false, true, true, true])
    expect(store.sessions.value[0]?.sandbox).not.toHaveProperty('password')
  })

  it('lets a snapshot newer than the local write win', async () => {
    const store = useConversations()
    const pending = deferred()
    listConversations.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    store.upsert({ ...session('b'), title: '本地' })
    pending.resolve({ sessions: [session('a'), session('b', { title: '服务端', updatedAt: '2026-11-02T00:00:00Z' })], maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.find((s) => s.id === 'b')?.title).toBe('服务端')
  })

  it('does not apply edits from an earlier refresh to the next one', async () => {
    const store = useConversations()
    store.remove('a')
    listConversations.mockResolvedValueOnce({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await store.refresh()
    expect(store.sessions.value.map((s) => s.id)).toEqual(['a', 'b'])
  })
})
