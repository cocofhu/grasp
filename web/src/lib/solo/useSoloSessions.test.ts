import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SoloSession, SoloSessionList } from '@/lib/api/apiTypes'

const listSoloSessions = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api/api', () => ({ api: { listSoloSessions } }))
import { useSoloSessions } from './useSoloSessions'

const session = (id: string, at: Partial<SoloSession> = {}): SoloSession =>
  ({ id, userId: 'u', title: `会话 ${id}`, agentName: 'a', status: 'closed', restarts: 0, createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', busy: false, waiting: 0, ...at })

function deferred() {
  let resolve!: (v: SoloSessionList) => void
  const promise = new Promise<SoloSessionList>((r) => { resolve = r })
  return { promise, resolve }
}

describe('useSoloSessions refresh vs local edits', () => {
  beforeEach(async () => {
    listSoloSessions.mockReset()
    listSoloSessions.mockResolvedValue({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await useSoloSessions().refresh()
  })

  it('keeps a delete, rename and create made while an older snapshot is in flight', async () => {
    const store = useSoloSessions()
    const pending = deferred()
    listSoloSessions.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    store.remove('a')
    store.upsert({ ...session('b'), title: '改名' })
    store.upsert(session('c'))
    pending.resolve({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.map((s) => [s.id, s.title])).toEqual([['c', '会话 c'], ['b', '改名']])
  })

  it('lets a snapshot newer than the local write win', async () => {
    const store = useSoloSessions()
    const pending = deferred()
    listSoloSessions.mockReturnValueOnce(pending.promise)
    const refreshing = store.refresh()
    store.upsert({ ...session('b'), title: '本地' })
    pending.resolve({ sessions: [session('a'), session('b', { title: '服务端', updatedAt: '2026-11-02T00:00:00Z' })], maxSandboxes: 5 })
    await refreshing
    expect(store.sessions.value.find((s) => s.id === 'b')?.title).toBe('服务端')
  })

  it('does not apply edits from an earlier refresh to the next one', async () => {
    const store = useSoloSessions()
    store.remove('a')
    listSoloSessions.mockResolvedValueOnce({ sessions: [session('a'), session('b')], maxSandboxes: 5 })
    await store.refresh()
    expect(store.sessions.value.map((s) => s.id)).toEqual(['a', 'b'])
  })
})
