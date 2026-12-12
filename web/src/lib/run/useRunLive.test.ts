// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref } from 'vue'
import { useRunLive } from './useRunLive'

const { getRun, replace, recent } = vi.hoisted(() => ({
  getRun: vi.fn(),
  replace: vi.fn(),
  recent: vi.fn(),
}))
vi.mock('@/lib/api/api', () => ({ api: { getRun, runEventsWsUrl: (id: string) => id } }))
vi.mock('vue-router', () => ({ useRouter: () => ({ replace }) }))
vi.mock('./recentRuns', () => ({ notifyRecentActivity: recent }))
vi.mock('@/lib/inbox/sidebarHandoff', () => ({ applySidebarEnter: vi.fn(), noteSidebarRunStatus: vi.fn() }))

const sockets: Socket[] = []
class Socket {
  onclose = () => {}
  onmessage = (_event: { data: string }) => {}
  close = vi.fn(() => this.onclose())
  constructor(public url: string) { sockets.push(this) }
}

describe('useRunLive session binding', () => {
  let scope: ReturnType<typeof effectScope>
  const session = { id: 'a', status: 'running', workflowSession: { id: 'one', canWrite: false } }
  beforeEach(() => {
    vi.useFakeTimers()
    vi.resetAllMocks()
    sockets.length = 0
    vi.stubGlobal('WebSocket', Socket)
    scope = effectScope()
  })
  afterEach(() => {
    scope.stop()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('ignores a late response when the route changes during the first request', async () => {
    const id = ref('old')
    let finish!: (value: unknown) => void
    getRun.mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue(session)
    const view = scope.run(() => useRunLive(id))!
    const { signal } = getRun.mock.calls[0][1]
    id.value = 'a'
    await vi.advanceTimersByTimeAsync(0)
    expect(signal.aborted).toBe(true)
    finish({ id: 'old' })
    await vi.advanceTimersByTimeAsync(0)
    expect(replace).not.toHaveBeenCalled()
    expect(view.run.value?.id).toBe('a')
    expect(sockets.map(s => s.url)).toEqual(['a'])
  })

  it('polls a queued run and refreshes confirm access from the server on events', async () => {
    getRun.mockResolvedValueOnce({ id: 'a', status: 'queued', workflowSession: { canWrite: false } })
      .mockResolvedValueOnce(session)
      .mockResolvedValue({ ...session, workflowSession: { id: 'one', canWrite: true, confirmNodeId: 'ask' } })
    const view = scope.run(() => useRunLive(ref('a')))!
    await vi.advanceTimersByTimeAsync(4000)
    expect(replace).not.toHaveBeenCalled()
    expect(view.run.value?.workflowSession).toEqual(session.workflowSession)
    sockets[0].onmessage({ data: '{"type":"node_enter","nodeId":"ask"}' })
    sockets[0].onmessage({ data: '{"type":"session"}' })
    await vi.advanceTimersByTimeAsync(151)
    expect(recent).toHaveBeenCalledOnce()
    expect(getRun).toHaveBeenCalledTimes(3)
    expect(view.run.value?.workflowSession?.confirmNodeId).toBe('ask')
  })

  it('reconnects stalled sockets and stops polling once the run ends', async () => {
    getRun.mockResolvedValue(session)
    const view = scope.run(() => useRunLive(ref('a')))!
    await vi.advanceTimersByTimeAsync(61_000)
    expect(sockets[0].close).toHaveBeenCalledOnce()
    expect(sockets).toHaveLength(2)
    getRun.mockResolvedValue({ ...session, status: 'completed' })
    sockets[1].onmessage({ data: '{"type":"status","status":"completed"}' })
    await vi.advanceTimersByTimeAsync(151)
    expect(view.run.value?.status).toBe('completed')
    expect(sockets[1].close).toHaveBeenCalledOnce()
    getRun.mockClear()
    await vi.advanceTimersByTimeAsync(12_000)
    expect(getRun).not.toHaveBeenCalled()
    expect(sockets).toHaveLength(2)
  })

  it('allows an initial error to be retried and routes a historical run to read-only detail', async () => {
    getRun.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ id: 'a', status: 'completed' })
    const view = scope.run(() => useRunLive(ref('a')))!
    await vi.advanceTimersByTimeAsync(0)
    expect(view.loadError.value).toBe(true)
    await view.reload()
    expect(replace).toHaveBeenCalledWith({ name: 'run-detail', params: { id: 'a' } })
    await vi.advanceTimersByTimeAsync(5000)
    expect(getRun).toHaveBeenCalledTimes(2)
    expect(sockets).toHaveLength(0)
  })
})
