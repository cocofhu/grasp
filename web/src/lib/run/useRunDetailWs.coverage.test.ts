// @vitest-environment happy-dom
import { computed, nextTick, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AcpEvent, Run } from '@/lib/shared/types'

const mocks = vi.hoisted(() => ({
  runEventsWsUrl: vi.fn((id: string) => `ws://test/${id}`),
}))

vi.mock('@/lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api/api')>('@/lib/api/api')
  return { ...actual, api: { ...actual.api, runEventsWsUrl: mocks.runEventsWsUrl } }
})

import { useRunDetailWs } from './useRunDetailWs'

const rails: AcpEvent[] = [
  { kind: 'thought', text: 'thinking', t: 1 },
  { kind: 'message', text: 'answer', t: 2 },
]

class MockWebSocket {
  static instances: MockWebSocket[] = []
  static throwNext = false
  onopen: ((event: Event) => void) | null = null
  onclose: ((event: CloseEvent) => void) | null = null
  onmessage: ((event: MessageEvent) => void) | null = null
  close = vi.fn(() => this.onclose?.(new CloseEvent('close')))

  constructor(public url: string) {
    if (MockWebSocket.throwNext) {
      MockWebSocket.throwNext = false
      throw new Error('socket construction failed')
    }
    MockWebSocket.instances.push(this)
  }

  open() {
    this.onopen?.(new Event('open'))
  }

  message(value: unknown) {
    const data = typeof value === 'string' ? value : JSON.stringify(value)
    this.onmessage?.(new MessageEvent('message', { data }))
  }

  remoteClose() {
    this.onclose?.(new CloseEvent('close'))
  }
}

function harness(over: {
  status?: Run['status']
  runId?: string
  selected?: string | null
  manual?: boolean
  nodeTab?: string
  sessions?: Record<string, any>
  gateNode?: string
  clarifyNode?: string | null
  eventPages?: Record<string, any>
  clarifyBusy?: boolean
} = {}) {
  const run = ref({
    id: over.runId ?? 'run-1',
    status: over.status ?? 'running',
    reactSessions: over.sessions ?? {},
    gate: over.gateNode ? { reactUpstreamNodeId: over.gateNode, nodeId: 'gate' } : undefined,
    nodeRuns: {},
  } as unknown as Run)
  const selected = ref<string | null>(over.selected === undefined ? 'n1' : over.selected)
  const manual = ref(over.manual ?? false)
  const liveBusy: Record<string, boolean> = {}
  const liveNode = ref<string | null>(null)
  const eventPages: Record<string, any> = over.eventPages ?? {}
  const nodeTab = ref(over.nodeTab ?? 'output')
  const review = {
    isSessionBusy: vi.fn(() => false),
  }
  const gate = {
    applyReviewFrame: vi.fn(),
    applyAcpEvents: vi.fn((): boolean | void => true),
  }
  const reviewChatRef = ref<any>(review)
  const gateApprovalRef = ref<any>(gate)
  const fetchNodeEvents = vi.fn(async () => true)
  const mergeLiveWsAcpPage = vi.fn()
  const rehydrateByNode: Record<string, string> = {}
  const rehydrateNodeEvents = vi.fn(async () => undefined)
  const fetchSandboxLog = vi.fn()
  const maybePollSandboxForBoot = vi.fn()
  const loadRun = vi.fn()
  const patchRunChrome = vi.fn()
  const refreshArtifactPreview = vi.fn()
  const clarifyNode = ref(over.clarifyNode === undefined ? 'n1' : over.clarifyNode)
  const api = useRunDetailWs({
    runId: computed(() => over.runId ?? 'run-1'),
    run,
    selected,
    manual,
    liveBusy,
    liveNode,
    eventPages,
    nodeTab,
    reviewChatRef,
    gateApprovalRef,
    selClarify: computed(() => (clarifyNode.value ? { nodeId: clarifyNode.value } : null)),
    fetchNodeEvents,
    mergeLiveWsAcpPage,
    rehydrateByNode,
    rehydrateNodeEvents,
    fetchSandboxLog,
    maybePollSandboxForBoot,
    isClarifySessionBusy: () => over.clarifyBusy ?? false,
    loadRun,
    patchRunChrome,
    refreshArtifactPreview,
  })
  return {
    api,
    run,
    selected,
    manual,
    liveBusy,
    liveNode,
    eventPages,
    nodeTab,
    review,
    gate,
    reviewChatRef,
    gateApprovalRef,
    fetchNodeEvents,
    mergeLiveWsAcpPage,
    rehydrateByNode,
    rehydrateNodeEvents,
    fetchSandboxLog,
    maybePollSandboxForBoot,
    loadRun,
    patchRunChrome,
    refreshArtifactPreview,
    clarifyNode,
  }
}

describe('useRunDetailWs coverage', () => {
  beforeEach(() => {
    MockWebSocket.instances = []
    MockWebSocket.throwNext = false
    mocks.runEventsWsUrl.mockClear()
    vi.stubGlobal('WebSocket', MockWebSocket)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('connects, reconnects with backoff, ignores stale sockets, and parses snapshots', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const h = harness({
      sessions: { n1: { busy: false } },
      eventPages: { n1: { events: rails } },
    })
    h.api.connectWs()
    const first = MockWebSocket.instances[0]!
    expect(first.url).toBe('ws://test/run-1')
    first.open()
    expect(h.api.wsConnected).toBe(true)
    first.message('not json')

    first.remoteClose()
    expect(h.api.wsConnected).toBe(false)
    await vi.advanceTimersByTimeAsync(800)
    const second = MockWebSocket.instances[1]!
    second.open()
    await nextTick()
    expect(h.api.wsConnected).toBe(true)
    // Events from the stale first socket are ignored.
    first.message({ type: 'status' })
    expect(h.loadRun).not.toHaveBeenCalled()

    // Explicit reconnect closes the current socket and creates a replacement.
    h.api.connectWs({ fromReconnect: true })
    const third = MockWebSocket.instances[2]!
    expect(second.close).toHaveBeenCalled()
    third.open()
    await nextTick()

    h.api.teardownRealtime()
    third.remoteClose()
    await vi.advanceTimersByTimeAsync(1000)
    expect(MockWebSocket.instances).toHaveLength(3)
  })

  it('recovers when construction throws, but does not reconnect terminal or empty runs', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    MockWebSocket.throwNext = true
    const running = harness()
    running.api.connectWs()
    await vi.advanceTimersByTimeAsync(800)
    expect(MockWebSocket.instances).toHaveLength(1)
    running.api.teardownRealtime()

    const terminal = harness({ status: 'completed' })
    terminal.api.connectWs()
    MockWebSocket.instances.at(-1)!.remoteClose()
    await vi.advanceTimersByTimeAsync(2000)
    expect(MockWebSocket.instances).toHaveLength(2)
    terminal.api.teardownRealtime()

    const empty = harness({ runId: '' })
    empty.api.connectWs()
    expect(mocks.runEventsWsUrl).not.toHaveBeenCalledWith('')
  })

  it('retries reconnect construction and handshake failures without consuming an intentional close', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const h = harness()
    h.api.connectWs()
    MockWebSocket.instances[0]!.open()
    MockWebSocket.throwNext = true
    MockWebSocket.instances[0]!.remoteClose()
    await vi.advanceTimersByTimeAsync(800)
    expect(MockWebSocket.instances).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1600)
    expect(MockWebSocket.instances).toHaveLength(2)
    MockWebSocket.instances[1]!.remoteClose()
    await vi.advanceTimersByTimeAsync(3200)
    expect(MockWebSocket.instances).toHaveLength(3)
    h.api.teardownRealtime()
  })

  it('repairs a half-open socket without close and preserves the streaming session', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const h = harness({ sessions: { n1: { busy: true, waiting: 0, items: [] } } })
    h.api.connectWs()
    const stalled = MockWebSocket.instances[0]!
    stalled.open()
    h.liveBusy.n1 = true
    await vi.advanceTimersByTimeAsync(60_800)
    expect(stalled.close).toHaveBeenCalledTimes(1)
    expect(MockWebSocket.instances).toHaveLength(2)
    expect(h.liveBusy.n1).toBe(true)
    const replacement = MockWebSocket.instances[1]!
    replacement.open()
    for (let i = 0; i < 3; i++) {
      await vi.advanceTimersByTimeAsync(25_000)
      replacement.message({ type: 'heartbeat' })
    }
    expect(MockWebSocket.instances).toHaveLength(2)
    h.api.teardownRealtime()
    await vi.advanceTimersByTimeAsync(70_000)
    expect(MockWebSocket.instances).toHaveLength(2)
  })

  it('reconnects queued runs before their first node starts', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const h = harness({ status: 'queued' })
    h.api.connectWs()
    MockWebSocket.instances[0]!.open()
    MockWebSocket.instances[0]!.remoteClose()
    await vi.advanceTimersByTimeAsync(800)
    expect(MockWebSocket.instances).toHaveLength(2)
    h.api.teardownRealtime()
  })

  it('receives ACP progress to live and dialogue state', async () => {
    const h = harness({ gateNode: 'n1' })
    h.api.connectWs()
    const socket = MockWebSocket.instances[0]!
    socket.open()

    socket.message({ type: 'acp', nodeId: 'n1', events: rails, busy: true })
    expect(h.mergeLiveWsAcpPage).toHaveBeenCalledWith('n1', rails)
    expect(h.liveBusy.n1).toBe(true)
    expect(h.liveNode.value).toBe('n1')
    expect(h.selected.value).toBe('n1')

    h.manual.value = true
    h.selected.value = 'old'
    socket.message({ type: 'acp', nodeId: 'n2', events: [], busy: false })
    expect(h.selected.value).toBe('old')
    expect(h.liveBusy.n2).toBe(false)

    socket.message({ type: 'acp', nodeId: 'n1', busy: false, events: [] })
    expect(h.liveBusy.n1).toBe(false)
    expect(h.loadRun).not.toHaveBeenCalled()

    h.api.teardownRealtime()
  })

  it('refreshes the canvas when a new node starts or artifacts change', () => {
    const normal = harness()
    normal.api.connectWs()
    const socket = MockWebSocket.instances[0]!
    socket.open()
    for (const type of ['trace', 'node_enter', 'artifact_edit'] as const) socket.message({ type })
    socket.message({ type: 'status' })
    expect(normal.loadRun).toHaveBeenCalledTimes(4)
    expect(normal.loadRun).toHaveBeenCalledWith(false, true)
    expect(normal.liveNode.value).toBeNull()
    expect(normal.refreshArtifactPreview).toHaveBeenCalledWith(expect.objectContaining({ type: 'artifact_edit' }))
    normal.api.teardownRealtime()
  })

  it('initializes selection and covers every polling state', async () => {
    vi.useFakeTimers()
    const h = harness({ selected: null, nodeTab: 'sandbox', clarifyNode: null })
    const deep = vi.fn(() => true)
    const output = vi.fn(() => false)
    const sync = vi.fn()
    await h.api.initAfterLoadSuccess({
      applyDetailArtifactsDeepLink: deep,
      applyOutputDeepLinkFocus: output,
      defaultNode: 'n1',
      syncAllMcpCallsFromRun: sync,
    })
    expect(h.selected.value).toBe('n1')
    expect(sync).toHaveBeenCalled()
    expect(h.rehydrateNodeEvents).toHaveBeenCalledWith('n1')
    expect(h.fetchSandboxLog).toHaveBeenCalledWith('n1')
    MockWebSocket.instances[0]!.open()
    h.fetchSandboxLog.mockClear()

    h.rehydrateByNode.n1 = 'ready'
    await vi.advanceTimersByTimeAsync(2000)
    expect(h.loadRun).toHaveBeenCalledWith(false, true)
    expect(h.fetchNodeEvents).toHaveBeenCalledWith('n1')
    expect(h.fetchSandboxLog).toHaveBeenCalledWith('n1', { intent: 'silent_poll' })
    expect(h.maybePollSandboxForBoot).toHaveBeenCalled()

    h.rehydrateByNode.n1 = 'idle'
    await vi.advanceTimersByTimeAsync(2000)
    expect(h.rehydrateNodeEvents).toHaveBeenCalledWith('n1')
    h.rehydrateByNode.n1 = 'loading'
    h.fetchNodeEvents.mockClear()
    await vi.advanceTimersByTimeAsync(2000)
    expect(h.fetchNodeEvents).not.toHaveBeenCalled()
    h.rehydrateByNode.n1 = 'error'
    await vi.advanceTimersByTimeAsync(2000)

    // Displayable live events suppress the REST event poll.
    h.eventPages.n1 = { live: true, events: rails }
    h.liveNode.value = 'n1'
    h.fetchNodeEvents.mockClear()
    h.rehydrateByNode.n1 = 'ready'
    await vi.advanceTimersByTimeAsync(2000)
    expect(h.fetchNodeEvents).not.toHaveBeenCalled()

    h.run.value = { ...h.run.value, status: 'completed' } as Run
    h.loadRun.mockClear()
    await vi.advanceTimersByTimeAsync(2000)
    expect(h.loadRun).not.toHaveBeenCalled()
    h.api.teardownRealtime()
  })

  it('does not overwrite focused selection and skips full polling while clarify is busy', async () => {
    vi.useFakeTimers()
    const focused = harness({ selected: 'kept', clarifyBusy: true })
    await focused.api.initAfterLoadSuccess({
      applyDetailArtifactsDeepLink: () => false,
      applyOutputDeepLinkFocus: () => true,
      defaultNode: 'default',
      syncAllMcpCallsFromRun: vi.fn(),
    })
    expect(focused.selected.value).toBe('kept')
    await vi.advanceTimersByTimeAsync(2000)
    expect(focused.loadRun).toHaveBeenCalledWith(false, true)
    focused.api.teardownRealtime()
  })

  it('polls queued runs, skips hidden ticks, and never hard-loads on the timer (g1.2 / g1.3)', async () => {
    vi.useFakeTimers()
    const queued = harness({ status: 'queued' })
    await queued.api.initAfterLoadSuccess({
      applyDetailArtifactsDeepLink: () => false,
      applyOutputDeepLinkFocus: () => true,
      defaultNode: 'n1',
      syncAllMcpCallsFromRun: vi.fn(),
    })
    await vi.advanceTimersByTimeAsync(2000)
    expect(queued.loadRun).toHaveBeenCalledWith(false, true)
    expect(queued.loadRun.mock.calls.every((c) => c[0] !== true)).toBe(true)

    queued.loadRun.mockClear()
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => true })
    await vi.advanceTimersByTimeAsync(2000)
    expect(queued.loadRun).not.toHaveBeenCalled()
    expect(queued.patchRunChrome).not.toHaveBeenCalled()
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => false })
    queued.api.teardownRealtime()
    vi.useRealTimers()
  })
})
