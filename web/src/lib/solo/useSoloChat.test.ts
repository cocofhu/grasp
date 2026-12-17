// @vitest-environment happy-dom
import { createApp, defineComponent, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import common from '@/locales/zh-CN/common.json'
import errors from '@/locales/zh-CN/errors.json'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => {
  const listSoloMessages = vi.fn()
  return {
    getSoloSession: vi.fn(),
    listSoloMessages,
    listSoloMessagePage: vi.fn(),
    sendSoloTurn: vi.fn(),
    cancelSoloTurn: vi.fn(),
    closeSoloSession: vi.fn(),
    renameSoloSession: vi.fn(),
    stopSoloSession: vi.fn(),
    wakeSoloSession: vi.fn(),
    removeSoloQueued: vi.fn(),
    steerSoloQueued: vi.fn(),
    reorderSoloQueue: vi.fn(),
    setSoloSessionModel: vi.fn(),
    setSoloSessionReasoningEffort: vi.fn(),
    setSoloSessionServiceTier: vi.fn(),
    soloChatWsUrl: vi.fn(() => 'ws://example.test/solo'),
  }
})

vi.mock('@/lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api/api')>('@/lib/api/api')
  return { ...actual, api: { ...actual.api, ...mocks } }
})

import { useSoloChat } from './useSoloChat'
import { modelRouteValue } from '@/lib/agent/modelBindings'

class FakeSocket {
  static all: FakeSocket[] = []
  static OPEN = 1
  readyState = 0
  sent: string[] = []
  onopen: (() => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  onclose: ((event?: Pick<CloseEvent, 'code' | 'reason'>) => void) | null = null
  onerror: (() => void) | null = null
  constructor(public url: string) {
    FakeSocket.all.push(this)
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  emit(frame: unknown) {
    this.onmessage?.({ data: JSON.stringify(frame) })
  }
  send(data: string) {
    this.sent.push(data)
  }
  close() {
    this.readyState = 3
  }
}

const session = (over: Record<string, unknown> = {}) => ({
  id: 's1',
  userId: 'u',
  title: 'T',
  agentName: 'coder',
  status: 'running',
  restarts: 0,
  busy: false,
  waiting: 0,
  createdAt: '',
  updatedAt: '',
  ...over,
})

function mountChat(workflowVisit?: () => string | undefined) {
  let chat!: ReturnType<typeof useSoloChat>
  const id = ref('s1')
  const app = createApp(
    defineComponent({
      setup() {
        chat = useSoloChat(id, undefined, workflowVisit)
        return () => null
      },
    }),
  )
  app.use(createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages, ...errors } } }))
  app.mount(document.createElement('div'))
  return { chat, app, id }
}

const acp = (text: string) => ({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } } } } })

describe('useSoloChat', () => {
  beforeEach(() => {
    FakeSocket.all = []
    vi.stubGlobal('WebSocket', FakeSocket)
    Object.values(mocks).forEach((m) => m.mockReset())
    mocks.soloChatWsUrl.mockImplementation((_id: string, after?: number) =>
      `ws://example.test/solo${after != null && after >= 0 ? `?after=${after}` : ''}`,
    )
    mocks.getSoloSession.mockResolvedValue(session())
    mocks.listSoloMessages.mockResolvedValue([])
    // Most cases hand back the whole history as the latest page.
    mocks.listSoloMessagePage.mockImplementation(async (id: string) => ({ messages: await mocks.listSoloMessages(id), hasMore: false }))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('recovers a missing prefix from the same finalized turn on a legacy socket', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      const a = { id: 'A', text: 'task A', images: [] }
      const snapshot = { type: 'session', event: 'queue_state', busy: true, items: [], echoesClientMessageId: true }
      ws.emit({ ...snapshot, seq: 3, sessionGeneration: 9, revision: 8, activeItem: a })
      ws.emit({ ...acp('reply A'), seq: 4 })
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B', admission: 'queue' })
      await chat.send('task B')
      const b = { id: 'B', text: 'task B', images: [], clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId }
      ws.emit({ ...snapshot, seq: 5, sessionGeneration: 9, revision: 9, items: [b], activeItem: a })
      const prior = [
        { id: 'A', role: 'user', content: a.text },
        { id: 'reply:A', turnId: 'A', role: 'assistant', status: 'stopped', content: 'reply A' },
      ]
      mocks.listSoloMessages.mockResolvedValue(prior)
      mocks.getSoloSession.mockResolvedValue(session({ busy: true, turnStates: { B: 'active' } }))
      ws.onclose?.()
      await vi.advanceTimersByTimeAsync(1500)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(ws)
      const partial = [...prior, { id: 'B', role: 'user', content: b.text }]
      mocks.listSoloMessages.mockResolvedValue(partial)
      next.open()
      await flushPromises()
      // Mirror Stream.Subscribe. Only buffered events past after are replayed.
      // Every subsequent live frame is sent, regardless of the old cursor.
      const after = Number(new URL(next.url).searchParams.get('after') ?? -1)
      next.emit({ ...snapshot, seq: 4, sessionGeneration: 1, revision: 3, activeItem: b })
      if (after < 4) next.emit({ ...acp('first part '), seq: 4 })
      next.emit({ ...acp('last part'), seq: 5 })
      const final = [...partial, { id: 'reply:B', role: 'assistant', turnId: 'B', content: 'first part last part', status: 'ok' }]
      mocks.listSoloMessages.mockResolvedValue(final)
      next.emit({ type: 'session', event: 'turn_done', sessionGeneration: 1, revision: 4, seq: 6, busy: false, items: [], userMsgId: 'B' })
      await flushPromises()
      await chat.retryHistory()
      expect(chat.turns.value.at(-1)?.text, next.url).toBe('first part last part')
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('allows retry when the first metadata read ignores cancellation', async () => {
    vi.useFakeTimers()
    mocks.getSoloSession.mockReturnValueOnce(new Promise(() => {}))
    const { chat, app } = mountChat()
    try {
      await vi.advanceTimersByTimeAsync(30_000)
      expect(chat.loading.value).toBe(false)
      expect(chat.loadError.value).toBe('请求超时')
      expect(FakeSocket.all).toHaveLength(0)
      await chat.load()
      expect(chat.loadError.value).toBe('')
      expect(FakeSocket.all).toHaveLength(1)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('targets the current workflow turn and waits for queue state before clearing busy', async () => {
    let visit = '1'
    const { chat, app } = mountChat(() => visit)
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    visit = '2'
    const turn = { id: 'workflow-active', text: 'implement', images: [] }
    const pending = { id: 'workflow-extra', text: 'extra', images: [] }
    socket.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: turn, items: [pending] })
    mocks.cancelSoloTurn.mockRejectedValueOnce(new Error('stale visit'))
    await chat.cancel()
    expect(mocks.cancelSoloTurn).toHaveBeenCalledWith('s1', turn.id, '2')
    expect(socket.sent).toEqual([])
    expect(chat.actionError.value).toContain('stale visit')
    expect(chat.busy.value).toBe(true)
    expect(chat.queued.value[0]?.id).toBe(pending.id)
    await chat.cancel()
    expect(chat.actionError.value).toBe('')
    expect(chat.busy.value).toBe(true)
    expect(chat.queued.value[0]?.id).toBe(pending.id)
    socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    expect(chat.busy.value).toBe(false)
    app.unmount()
  })

  it('waits for the workflow visit before submitting a message during handoff', async () => {
    const visit = ref<string>()
    const { chat, app } = mountChat(() => visit.value)
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [], echoesClientMessageId: true })
      expect(chat.canSend.value).toBe(false)
      expect(await chat.send('keep this draft')).toBe(false)
      expect(mocks.sendSoloTurn).not.toHaveBeenCalled()
      expect(chat.queued.value).toHaveLength(0)
      expect(chat.turns.value).toHaveLength(0)
      visit.value = '12'
      expect(chat.canSend.value).toBe(true)
      await chat.send('keep this draft')
      expect(mocks.sendSoloTurn).toHaveBeenCalledExactlyOnceWith('s1', expect.objectContaining({ text: 'keep this draft' }), '12')
    } finally {
      app.unmount()
    }
  })

  it('binds workflow messages to a visit and never sends a local stop id', async () => {
    const { chat, app } = mountChat(() => '12')
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    await chat.send('supplement')
    expect(mocks.sendSoloTurn).toHaveBeenCalledWith('s1', { clientMessageId: expect.any(String), text: 'supplement', images: [] }, '12')
    expect(chat.canCancel.value).toBe(false)
    await chat.cancel()
    expect(mocks.cancelSoloTurn).not.toHaveBeenCalled()
    app.unmount()
  })

  it('stops only the confirmed workflow turn and ignores a stale cancellation error', async () => {
    let visit = '12'
    const { chat, app } = mountChat(() => visit)
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    await chat.send('follow up')
    const clientMessageId = mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId
    expect(clientMessageId).toMatch(/^[0-9a-f-]{36}$/)
    await chat.cancel()
    expect(mocks.cancelSoloTurn).not.toHaveBeenCalled()
    const item = { id: 'server-active', text: 'follow up', clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
    expect(chat.canCancel.value).toBe(false)
    ws.emit({ type: 'session', event: 'turn_begin', item })
    let reject!: (err: Error) => void
    mocks.cancelSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const stopping = chat.cancel()
    expect(mocks.cancelSoloTurn).toHaveBeenCalledWith('s1', item.id, '12')
    visit = '13'
    reject(new Error('obsolete visit'))
    await stopping
    expect(chat.actionError.value).toBe('')
    ws.close()
    ws.onclose?.()
    await chat.cancel()
    expect(mocks.cancelSoloTurn).toHaveBeenCalledOnce()
    app.unmount()
  })

  it('deduplicates file delivery, rejects another turn and retains files after reload', async () => {
    const file = { artifactId: 'artifact-1', revision: 2, name: 'report.pdf', kind: 'pdf', sizeBytes: 100 }
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    socket.emit({ type: 'session', event: 'turn_begin', userMsgId: 'user-1', text: 'report', images: [] })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'other', file: { ...file, artifactId: 'wrong' } })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    expect(chat.turns.value.find(turn => turn.role === 'agent')?.files).toEqual([file])
    app.unmount()
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'user-1', role: 'user', content: 'report', createdAt: '' },
      { id: 'reply:user-1', turnId: 'user-1', role: 'assistant', content: '', files: [file], createdAt: '' },
    ])
    const next = mountChat()
    await flushPromises()
    FakeSocket.all.at(-1)!.open()
    await flushPromises()
    expect(next.chat.turns.value.filter(turn => turn.role === 'agent')).toHaveLength(1)
    expect(next.chat.turns.value.find(turn => turn.role === 'agent')?.files).toEqual([file])
    next.app.unmount()
  })

  it('folds the delivery placeholder into the live turn when reopened mid-turn', async () => {
    const file = { artifactId: 'artifact-1', revision: 1, name: 'shot.png', kind: 'image', sizeBytes: 100 }
    mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'user-1', role: 'user', content: 'look', createdAt: '' },
      { id: 'reply:user-1', turnId: 'user-1', role: 'assistant', content: '', files: [file], createdAt: '' },
    ])
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    socket.emit({ type: 'session', event: 'turn_begin', userMsgId: 'user-1', text: 'look', images: [] })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    expect(chat.turns.value.map(turn => turn.id)).toEqual(['u:user-1', 'live:user-1'])
    expect(chat.turns.value[1]!.files).toEqual([file])
    app.unmount()
  })

  it.each(['queue', 'http'])('folds a file saved before the first %s confirmation into one streaming reply', async first => {
    const { chat, app, ws } = await openChat()
    let accept!: () => void
    mocks.sendSoloTurn.mockReturnValueOnce(new Promise(resolve => {
      accept = () => resolve({ waiting: 0, userMsgId: 'report' })
    }))
    const sending = chat.send('make a report')
    const item = { id: 'report', clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId, text: 'make a report', images: [] }
    const file = { artifactId: 'pdf', revision: 1, name: 'one.pdf', kind: 'pdf', sizeBytes: 100 }
    const questions = [{ id: 'q1', question: 'Ready?' }]
    const forms = [{ id: 'form1', title: 'Confirm' }]
    mocks.listSoloMessages.mockResolvedValue([
      { id: item.id, role: 'user', content: item.text },
      { id: 'reply:report', turnId: item.id, role: 'assistant', content: '', files: [file], questions, forms },
    ])
    await chat.retryHistory()
    if (first === 'http') {
      accept()
      await sending
    }
    ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: true, activeItem: item, items: [] })
    ws.emit({ type: 'session', event: 'turn_begin', item })
    ws.emit({ type: 'session', event: 'artifact', userMsgId: item.id, file })
    ws.emit(acp('first'))
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:report', 'live:report'])
    if (first === 'queue') accept()
    expect(await sending).toBe(true)
    ws.emit(acp(' second'))
    const next = { ...file, revision: 2 }
    ws.emit({ type: 'session', event: 'artifact', userMsgId: item.id, file: next })
    expect(chat.turns.value).toHaveLength(2)
    expect(chat.turns.value[1]).toMatchObject({ text: 'first second', streaming: true, files: [file, next], questions, forms })
    expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    app.unmount()
  })

  it.each(['turn_done', 'error'] as const)('rejects an older busy queue snapshot after %s', async (event) => {
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    const item = { id: 'active', text: 'active', images: [] }
    socket.emit({ type: 'session', event: 'queue_state', seq: 0, sessionGeneration: 7, revision: 2, busy: true, activeItem: item, items: [{ id: 'queued', text: 'later' }] })
    expect(chat.queued.value).toHaveLength(1)
    socket.emit({ type: 'session', event, seq: 1, sessionGeneration: 7, revision: 4, message: 'stopped', items: [], waiting: 0 })
    await flushPromises()
    expect(chat.busy.value).toBe(false)
    // Cancel captured busy before the native cancellation completed the turn.
    socket.emit({ type: 'session', event: 'queue_state', seq: 2, sessionGeneration: 7, revision: 3, busy: true, activeItem: item, items: [] })
    expect(chat.busy.value).toBe(false)
    expect(chat.queued.value).toEqual([])
    expect(chat.turns.value.some(turn => turn.streaming)).toBe(false)
    app.unmount()
  })

  describe('quiet busy turn', () => {
    const item = { id: 'active', text: 'active', images: [] }
    async function busyChat() {
      vi.useFakeTimers()
      const mounted = mountChat()
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      await flushPromises()
      socket.emit({ type: 'session', event: 'queue_state', seq: 0, sessionGeneration: 1, revision: 1, busy: true, activeItem: item, items: [] })
      await flushPromises()
      expect(mounted.chat.busy.value).toBe(true)
      mocks.getSoloSession.mockClear()
      return { ...mounted, socket }
    }
    afterEach(() => vi.useRealTimers())

    it('resubscribes when the server is idle after a missed turn_done', async () => {
      const { chat, app, socket } = await busyChat()
      mocks.getSoloSession.mockResolvedValue(session({ busy: false }))
      await vi.advanceTimersByTimeAsync(30_000)
      expect(mocks.getSoloSession).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1500)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(socket)
      next.open()
      await flushPromises()
      next.emit({ type: 'session', event: 'queue_state', seq: 2, sessionGeneration: 1, revision: 3, busy: false, items: [] })
      await flushPromises()
      expect(chat.busy.value).toBe(false)
      expect(chat.turns.value.some(turn => turn.streaming)).toBe(false)
      app.unmount()
    })

    it('keeps a long silent turn on its socket while the server is still busy', async () => {
      const { chat, app } = await busyChat()
      mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
      await vi.advanceTimersByTimeAsync(30_000)
      await vi.advanceTimersByTimeAsync(30_000)
      expect(mocks.getSoloSession).toHaveBeenCalledTimes(2)
      expect(FakeSocket.all).toHaveLength(1)
      expect(chat.busy.value).toBe(true)
      app.unmount()
    })

    it('discards an idle read when a live frame arrives during it', async () => {
      const { chat, app, socket } = await busyChat()
      let resolve!: (row: unknown) => void
      mocks.getSoloSession.mockReturnValueOnce(new Promise(r => { resolve = r }))
      await vi.advanceTimersByTimeAsync(30_000)
      socket.emit({ ...acp('still working'), seq: 1 })
      resolve(session({ busy: false }))
      await vi.advanceTimersByTimeAsync(1500)
      expect(FakeSocket.all).toHaveLength(1)
      expect(chat.busy.value).toBe(true)
      app.unmount()
    })
  })

  it('applies a running turn replayed after the history read in one batch', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    const item = { id: 'active', text: 'active', images: [] }
    socket.emit({ type: 'session', event: 'queue_state', seq: 3, sessionGeneration: 1, revision: 1, busy: true, activeItem: item, items: [] })
    socket.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: 1, revision: 2, item })
    socket.emit({ ...acp('long '), seq: 2 })
    expect(chat.busy.value).toBe(true)
    expect(chat.turns.value.find(turn => turn.id === 'live:active')?.steps).toEqual([])
    socket.emit({ ...acp('reply'), seq: 3 })
    expect(chat.turns.value.find(turn => turn.id === 'live:active')?.text).toBe('long reply')
    expect(chat.turns.value.find(turn => turn.id === 'live:active')?.replayBatches).toBe(1)
    socket.emit({ ...acp('!'), seq: 4 })
    expect(chat.turns.value.find(turn => turn.id === 'live:active')?.text).toBe('long reply!')
    expect(chat.turns.value.find(turn => turn.id === 'live:active')?.replayBatches).toBe(1)
    app.unmount()
  })

  it('ends a replay that stops before the snapshot seq after a quiet pause', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      await flushPromises()
      const item = { id: 'active', text: 'active', images: [] }
      // The last published frame (seq 4) was a status frame, which is not replayed.
      socket.emit({ type: 'session', event: 'queue_state', seq: 4, sessionGeneration: 1, revision: 1, busy: true, activeItem: item, items: [] })
      socket.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: 1, revision: 2, item })
      socket.emit({ ...acp('partial'), seq: 2 })
      expect(chat.turns.value.find(turn => turn.id === 'live:active')?.steps).toEqual([])
      await vi.advanceTimersByTimeAsync(150)
      expect(chat.turns.value.find(turn => turn.id === 'live:active')?.text).toBe('partial')
      // Replay frames delayed past the pause still batch until the first live frame.
      socket.emit({ ...acp(' more'), seq: 3 })
      expect(chat.turns.value.find(turn => turn.id === 'live:active')?.text).toBe('partial')
      socket.emit({ ...acp(' live'), seq: 5 })
      expect(chat.turns.value.find(turn => turn.id === 'live:active')?.text).toBe('partial more live')
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each([
    { streamId: undefined, generation: 1 },
    { streamId: 'new-stream', generation: 9 },
  ])('resets replay when the server recreates the stream ($streamId, $generation)', async ({ streamId, generation }) => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const first = FakeSocket.all[0]!
      first.open()
      await flushPromises()
      first.emit({ type: 'session', event: 'queue_state', seq: 0, streamId: streamId && 'old-stream', sessionGeneration: 9, revision: 20, busy: false, items: [] })
      first.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: 9, revision: 21, item: { id: 'old', text: 'old', images: [] } })
      first.emit({ ...acp('old output'), seq: 2 })
      first.emit({ type: 'session', event: 'turn_done', seq: 3, sessionGeneration: 9, revision: 22 })
      first.onclose?.()
      await vi.advanceTimersByTimeAsync(1500)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(first)
      next.open()
      await flushPromises()
      if (streamId) expect(mocks.soloChatWsUrl).toHaveBeenLastCalledWith('s1', 3, 'old-stream')
      const item = { id: 'new', text: 'new', images: [] }
      next.emit({ type: 'session', event: 'queue_state', seq: 0, streamId, sessionGeneration: generation, revision: 1, busy: true, activeItem: item, items: [] })
      next.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: generation, revision: 2, item })
      // This collides with the prior stream's ACP sequence number.
      next.emit({ ...acp('new output'), seq: 2 })
      expect(chat.busy.value).toBe(true)
      expect(chat.turns.value.find(turn => turn.id === 'live:new')?.text).toBe('new output')
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  describe('history pages', () => {
    const msg = (n: number) => ({ id: `m${n}`, sessionId: 's1', role: n % 2 ? 'assistant' : 'user', content: `c${n}`, createdAt: '' }) as const
    const range = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => msg(from + i))
    const ids = (chat: ReturnType<typeof useSoloChat>) => chat.turns.value.map((x) => x.id.slice(2))

    async function opened(first: { messages: ReturnType<typeof msg>[]; hasMore: boolean }) {
      mocks.listSoloMessagePage.mockResolvedValueOnce(first)
      const mounted = mountChat()
      await flushPromises()
      FakeSocket.all[0]!.open()
      await flushPromises()
      return { ...mounted, ws: FakeSocket.all[0]! }
    }

    it('shows history before the socket opens and catches up if a turn finished during the handshake', async () => {
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true }))
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      await flushPromises()
      expect(chat.link.value).toBe('connecting')
      expect(chat.historyState.value).toBe('ready')
      expect(ids(chat)).toEqual(['m0'])
      FakeSocket.all[0]!.open()
      await flushPromises()
      expect(ids(chat)).toEqual(['m0', 'm1'])
      app.unmount()
    })

    it('catches up if the handshake cannot verify the early history against session metadata', async () => {
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true })).mockRejectedValueOnce(new Error('offline'))
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(ids(chat)).toEqual(['m0', 'm1'])
      expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
      app.unmount()
    })

    it.each(['metadata timeout', 'history 502', 'history timeout'])('keeps the first page visible and catches up after %s', async failure => {
      vi.useFakeTimers()
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true }))
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
      if (failure === 'metadata timeout') mocks.getSoloSession.mockReturnValueOnce(new Promise(() => {}))
      else if (failure === 'history timeout') mocks.listSoloMessagePage.mockReturnValueOnce(new Promise(() => {}))
      else mocks.listSoloMessagePage.mockRejectedValueOnce(new Error('502'))
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(chat.historyState.value).toBe('ready')
        expect(chat.canSend.value).toBe(true)
        expect(ids(chat)).toEqual(['m0'])
        await vi.advanceTimersByTimeAsync(90_000)
        if (failure === 'metadata timeout') expect(mocks.getSoloSession.mock.calls[1]![1].aborted).toBe(true)
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(failure === 'metadata timeout' ? 2 : 3)
        expect(chat.link.value).toBe('open')
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([1200, 2600])('restores a failed send when history catches up with an older identical turn after %i ms', async delay => {
      vi.useFakeTimers()
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true, waiting: 1 }))
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockResolvedValue({ messages: [msg(0), msg(1), { ...msg(2), content: 'continue' }, msg(3)], hasMore: false })
      let reject!: (error: Error) => void
      mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const sent = chat.send('continue')
        await vi.advanceTimersByTimeAsync(delay)
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(ids(chat)).toEqual(['m0', 'm1', 'm2', 'm3'])
        reject(new Error('offline'))
        expect(await sent).toBe(false)
        expect(chat.actionError.value).toBe('offline')
        expect(ids(chat)).toEqual(['m0', 'm1', 'm2', 'm3'])
        expect(chat.queued.value).toEqual([])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([false, true])('retries a timed out final reply after stop and bounds automatic reads (persistent failure: %s)', async persistent => {
      vi.useFakeTimers()
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true })).mockResolvedValue(session({ status: 'stopped' }))
      const complete = { messages: range(0, 1), hasMore: false }
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockReturnValueOnce(new Promise(() => {}))
      if (persistent) mocks.listSoloMessagePage.mockRejectedValue(new Error('offline'))
      else mocks.listSoloMessagePage.mockResolvedValue(complete)
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', status: 'stopped', busy: false, items: [] })
        await flushPromises()
        await vi.advanceTimersByTimeAsync(90_000)
        expect(mocks.listSoloMessagePage.mock.calls[1]![3].aborted).toBe(true)
        expect(chat.stopped.value).toBe(true)
        expect(chat.historyState.value).toBe('ready')
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(persistent ? 4 : 3)
        if (persistent) {
          expect(ids(chat)).toEqual(['m0'])
          expect(chat.historySyncFailed.value).toBe(true)
          mocks.listSoloMessagePage.mockResolvedValueOnce(complete)
          await chat.retryHistory()
        }
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(chat.historySyncFailed.value).toBe(false)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['automatic', 'manual'])('verifies the %s retry in progress when the socket opens after a 502', async mode => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true, updatedAt: 'before' }))
        .mockResolvedValue(session({ busy: false, updatedAt: 'after' }))
      mocks.listSoloMessagePage.mockRejectedValueOnce(new Error('502'))
        .mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        .mockResolvedValue({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        expect(chat.historyState.value).toBe('error')
        if (mode === 'automatic') await vi.advanceTimersByTimeAsync(2500)
        else void chat.retryHistory()
        expect(chat.historyState.value).toBe('loading')
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
        expect(mocks.listSoloMessagePage.mock.calls[1]![3].aborted).toBe(false)
        release({ messages: [msg(0)], hasMore: false })
        await vi.advanceTimersByTimeAsync(90_000)
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(3)
        expect(chat.canSend.value).toBe(true)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([false, true])('catches up when the first page spans a reconnect (first socket opened: %s)', async firstOpened => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true, updatedAt: 't1' }))
        .mockResolvedValue(session({ busy: false, updatedAt: 't2' }))
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        if (firstOpened) {
          FakeSocket.all[0]!.open()
          await flushPromises()
          expect(chat.session.value?.updatedAt).toBe('t2')
        }
        FakeSocket.all[0]!.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        FakeSocket.all[1]!.open()
        FakeSocket.all[1]!.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(1)
        release({ messages: [msg(0)], hasMore: false })
        await flushPromises()
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('shares one slow first page across polling and socket replay, including an empty result', async () => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(1)
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'turn_begin', userMsgId: 'live', text: 'next' })
        await vi.advanceTimersByTimeAsync(7500)
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(1)
        expect(chat.historyState.value).toBe('loading')
        expect(chat.canSend.value).toBe(false)
        expect(chat.turns.value).toEqual([])
        release({ messages: [], hasMore: false })
        await flushPromises()
        expect(chat.historyState.value).toBe('ready')
        expect(chat.canSend.value).toBe(true)
        expect(chat.turns.value.map(row => row.id)).toEqual(['u:live', 'live:live'])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('releases held frames and retries a hung first read, ignoring its late response', async () => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'waiting', text: 'next' }] })
        await vi.advanceTimersByTimeAsync(30_000)
        expect(chat.historyState.value).toBe('error')
        expect(mocks.listSoloMessagePage.mock.calls[0]![3].aborted).toBe(true)
        expect(chat.queued.value.map(item => item.id)).toEqual(['waiting'])
        await vi.advanceTimersByTimeAsync(2500)
        expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
        expect(chat.canSend.value).toBe(true)
        release({ messages: range(4, 7), hasMore: false })
        await flushPromises()
        expect(ids(chat)).toEqual(['m0', 'm1'])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('allows retry on a stopped session, ignoring the previous session’s late failure', async () => {
      let reject!: (error: Error) => void
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))
        .mockRejectedValueOnce(new Error('offline'))
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app, id } = mountChat()
      await flushPromises()
      mocks.getSoloSession.mockResolvedValue(session({ id: 's2', status: 'stopped' }))
      id.value = 's2'
      await flushPromises()
      expect(mocks.listSoloMessagePage.mock.calls[0]![3].aborted).toBe(true)
      expect(chat.historyState.value).toBe('error')
      const retry = chat.retryHistory()
      expect(chat.historyState.value).toBe('loading')
      await retry
      reject(new Error('previous session'))
      await flushPromises()
      expect(chat.historyState.value).toBe('ready')
      expect(ids(chat)).toEqual(['m0', 'm1'])
      expect(chat.canSend.value).toBe(false)
      app.unmount()
    })

    it('opens on the latest page and prepends older pages on request', async () => {
      const { chat, app } = await opened({ messages: range(4, 7), hasMore: true })
      expect(mocks.listSoloMessagePage).toHaveBeenLastCalledWith('s1', 20, undefined, expect.any(AbortSignal))
      expect(ids(chat)).toEqual(['m4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(true)

      let release!: (page: unknown) => void
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise((resolve) => { release = resolve }))
      const loading = chat.loadOlder()
      expect(chat.loadingOlder.value).toBe(true)
      void chat.loadOlder()
      expect(mocks.listSoloMessagePage).toHaveBeenLastCalledWith('s1', 20, 'm4')
      release({ messages: range(0, 3), hasMore: false })
      await loading
      expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
      expect(ids(chat)).toEqual(['m0', 'm1', 'm2', 'm3', 'm4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(false)
      expect(chat.loadingOlder.value).toBe(false)
      await chat.loadOlder()
      expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(2)
      app.unmount()
    })

    it('keeps opened older pages when the latest page moves on, and replaces them after a gap', async () => {
      const { chat, app, ws } = await opened({ messages: range(4, 7), hasMore: true })
      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: range(2, 3), hasMore: true })
      await chat.loadOlder()
      expect(ids(chat)).toEqual(['m2', 'm3', 'm4', 'm5', 'm6', 'm7'])

      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: range(6, 9), hasMore: true })
      ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
      await flushPromises()
      expect(ids(chat)).toEqual(['m2', 'm3', 'm4', 'm5', 'm6', 'm7', 'm8', 'm9'])
      expect(chat.hasOlder.value).toBe(true)

      mocks.listSoloMessagePage.mockResolvedValueOnce({ messages: range(20, 23), hasMore: true })
      ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
      await flushPromises()
      expect(ids(chat)).toEqual(['m20', 'm21', 'm22', 'm23'])
      expect(chat.hasOlder.value).toBe(true)
      app.unmount()
    })

    it('keeps an older page when its request fails or the session changes meanwhile', async () => {
      const { chat, app, id } = await opened({ messages: range(4, 7), hasMore: true })
      mocks.listSoloMessagePage.mockRejectedValueOnce(new Error('offline'))
      await chat.loadOlder()
      expect(ids(chat)).toEqual(['m4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(true)

      let release!: (page: unknown) => void
      mocks.listSoloMessagePage.mockImplementationOnce(() => new Promise((resolve) => { release = resolve }))
      const loading = chat.loadOlder()
      id.value = 's2'
      await flushPromises()
      release({ messages: range(0, 3), hasMore: false })
      await loading
      expect(ids(chat)).not.toContain('m0')
      app.unmount()
    })
  })

  it('streams a turn from turn_begin to turn_done and then reloads history', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()

    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [{ id: 'q1', text: 'next', images: [] }] })
    expect(chat.queued.value.map((q) => q.id)).toEqual(['q1'])

    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'next', images: [] }, userMsgId: 'q1' })
    ws.emit({ type: 'session', event: 'phase', phase: 'running' })
    ws.emit(acp('Hel'))
    ws.emit(acp('lo'))
    expect(chat.queued.value).toEqual([])
    expect(chat.phase.value).toBe('running')
    expect(chat.turns.value.map((x) => x.id)).toEqual(['u:q1', 'live:q1'])
    expect(chat.turns.value[1]!.text).toBe('Hello')
    expect(chat.turns.value[1]!.streaming).toBe(true)

    mocks.listSoloMessages.mockResolvedValue([
      { id: 'q1', sessionId: 's1', role: 'user', content: 'next', createdAt: '' },
      { id: 'a1', sessionId: 's1', role: 'assistant', content: 'Hello', status: 'ok', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
    expect(chat.turns.value[1]!.streaming).toBe(false)
    await flushPromises()
    expect(chat.turns.value.map((x) => x.id)).toEqual(['u:q1', 'a:a1'])
    app.unmount()
  })

  it('replaces the persisted user message when a reconnect replays the active turn', async () => {
    mocks.listSoloMessages.mockResolvedValue([{ id: 'q1', sessionId: 's1', role: 'user', content: 'hi', createdAt: '' }])
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    // Frames arriving before history loads are held, then replayed in order.
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [], phase: 'preparing' })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'hi', images: [] } })
    await flushPromises()
    expect(chat.turns.value.map((x) => x.id)).toEqual(['u:q1', 'live:q1'])
    expect(chat.phase.value).toBe('preparing')
    expect(chat.busy.value).toBe(true)
    app.unmount()
  })

  it('settles an optimistic slash command as one system message', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      mocks.sendSoloTurn.mockResolvedValue({ waiting: 0 })
      expect(await chat.send('/new chat')).toBe(true)
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'reset', text: '/new chat', images: [] } })
      mocks.listSoloMessages.mockResolvedValue([
        { id: 'reset', sessionId: 's1', role: 'system', content: '/new chat', status: 'context_new', createdAt: '' },
      ])
      ws.emit({ type: 'session', event: 'turn_done' })
      await flushPromises()
      expect(chat.turns.value.map(row => row.id)).toEqual(['s:reset'])
      expect(chat.turns.value[0]?.contextCommand).toBe('new')
      expect(chat.queued.value).toEqual([])
    } finally {
      app.unmount()
    }
  })

  it('applies status frames and blocks sending once closed', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    expect(chat.canSend.value).toBe(true)
    mocks.getSoloSession.mockResolvedValue(session({ status: 'closed' }))
    ws.emit({ type: 'session', event: 'status', status: 'closed', error: '' })
    expect(chat.closed.value).toBe(true)
    expect(chat.canSend.value).toBe(false)
    expect(await chat.send('x')).toBe(false)
    expect(mocks.sendSoloTurn).not.toHaveBeenCalled()
    app.unmount()
  })

  it('keeps sending while paused and shows waking until the status frame clears the pause', async () => {
    const paused = session({ sandbox: { id: 9, name: 'sb', status: 'running', containerStatus: 'exited', connected: false, hasCodeServer: true, paused: true } })
    mocks.getSoloSession.mockResolvedValue(paused)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    expect(chat.sandboxPaused.value).toBe(true)
    expect(chat.canSend.value).toBe(true)
    expect(chat.sandboxWaking.value).toBe(false)
    let accept: () => void = () => undefined
    mocks.sendSoloTurn.mockImplementation(() => new Promise<void>((resolve) => { accept = resolve }))
    const sent = chat.send('hello')
    expect(chat.sandboxWaking.value).toBe(true)
    accept()
    expect(await sent).toBe(true)
    expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(1)
    expect(chat.sandboxWaking.value).toBe(true)
    mocks.getSoloSession.mockResolvedValue(session({ sandbox: { ...paused.sandbox, containerStatus: 'running', connected: true, paused: false } }))
    ws.emit({ type: 'session', event: 'status', status: 'running', error: '', sandboxId: 9 })
    await flushPromises()
    expect(chat.sandboxPaused.value).toBe(false)
    expect(chat.sandboxWaking.value).toBe(false)
    app.unmount()
  })

  it('clears waking when the waking turn fails', async () => {
    const paused = session({ sandbox: { id: 9, name: 'sb', status: 'running', connected: false, hasCodeServer: true, paused: true } })
    mocks.getSoloSession.mockResolvedValue(paused)
    mocks.sendSoloTurn.mockResolvedValue(undefined)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    await chat.send('hello')
    expect(chat.sandboxWaking.value).toBe(true)
    mocks.getSoloSession.mockClear()
    ws.emit({ type: 'session', event: 'error', message: '沙箱恢复失败' })
    await flushPromises()
    expect(chat.sandboxWaking.value).toBe(false)
    expect(chat.sandboxPaused.value).toBe(true)
    expect(mocks.getSoloSession).toHaveBeenCalled()
    app.unmount()
  })

  it('wakes the paused sandbox once and applies the live session', async () => {
    const paused = session({ sandbox: { id: 9, name: 'sb', status: 'running', connected: false, hasCodeServer: true, paused: true } })
    mocks.getSoloSession.mockResolvedValue(paused)
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    let finish: (row: unknown) => void = () => undefined
    mocks.wakeSoloSession.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    const woke = chat.wake()
    expect(chat.sandboxWaking.value).toBe(true)
    expect(await chat.wake()).toBeUndefined()
    expect(mocks.wakeSoloSession).toHaveBeenCalledTimes(1)
    finish(session({ sandbox: { ...paused.sandbox, paused: false } }))
    expect((await woke)?.sandbox?.paused).toBe(false)
    expect(chat.sandboxPaused.value).toBe(false)
    expect(chat.sandboxWaking.value).toBe(false)

    mocks.wakeSoloSession.mockRejectedValueOnce(new Error('gateway down'))
    await expect(chat.wake()).rejects.toThrow('gateway down')
    expect(chat.sandboxWaking.value).toBe(false)
    app.unmount()
  })

  it('stops a session and reloads the transcript once the stop settles', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    mocks.stopSoloSession.mockResolvedValueOnce(session({ status: 'stopping' }))
    expect(await chat.stop()).toBe(true)
    expect(mocks.stopSoloSession).toHaveBeenCalledWith('s1')
    expect(chat.stopped.value).toBe(true)
    expect(chat.canSend.value).toBe(false)
    mocks.listSoloMessages.mockClear()
    ws.emit({ type: 'session', event: 'status', status: 'stopping', error: '' })
    await flushPromises()
    expect(mocks.listSoloMessages).not.toHaveBeenCalled()
    mocks.getSoloSession.mockResolvedValue(session({ status: 'stopped' }))
    ws.emit({ type: 'session', event: 'status', status: 'stopped', error: '' })
    await flushPromises()
    expect(chat.status.value).toBe('stopped')
    expect(mocks.listSoloMessages).toHaveBeenCalled()
    mocks.stopSoloSession.mockRejectedValueOnce(new Error('busy'))
    expect(await chat.stop()).toBe(false)
    app.unmount()
  })

  it('shows a local queue item until the server confirms, and rolls back on failure', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    mocks.sendSoloTurn.mockRejectedValueOnce(new Error('排队已满'))
    const pending = chat.send('hello')
    expect(chat.queued.value).toHaveLength(1)
    expect(chat.queued.value[0]!.local).toBe(true)
    expect(await pending).toBe(false)
    expect(chat.queued.value).toEqual([])
    expect(chat.actionError.value).toBe('排队已满')
    expect(chat.turns.value.some((turn) => turn.text === 'hello')).toBe(false)
    app.unmount()
  })

  it('shows an accepted message before turn_begin and keeps it when history is short', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    mocks.sendSoloTurn.mockResolvedValue(undefined)
    const pending = chat.send('你好')
    expect(chat.turns.value.some((turn) => turn.role === 'user' && turn.text === '你好')).toBe(true)
    expect(await pending).toBe(true)

    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    ws.emit({
      type: 'session',
      event: 'turn_begin',
      item: { id: 'srv', text: '你好', images: [] },
      userMsgId: 'srv',
    })
    expect(chat.turns.value.filter((turn) => turn.role === 'user' && turn.text === '你好')).toHaveLength(1)

    mocks.listSoloMessages.mockResolvedValue([])
    ws.emit({ type: 'session', event: 'turn_done' })
    await flushPromises()
    expect(chat.turns.value.some((turn) => turn.role === 'user' && turn.text === '你好')).toBe(true)

    mocks.listSoloMessages.mockResolvedValue([
      { id: 'srv', sessionId: 's1', role: 'user', content: '你好', createdAt: '' },
      { id: 'a1', sessionId: 's1', role: 'assistant', content: '收到', status: 'ok', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    expect(chat.turns.value.filter((turn) => turn.role === 'user' && turn.text === '你好')).toHaveLength(1)
    expect(chat.turns.value.some((turn) => turn.text === '收到')).toBe(true)
    app.unmount()
  })

  it.each(['ws', 'http'])('keeps the queue visible when a stop fails over %s', async transport => {
    const { chat, app, ws } = await openChat()
    try {
      const a = { id: 'A', text: 'first', images: [] }
      const b = { id: 'B', text: 'second', images: [] }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: a, items: [b] })
      expect(chat.queued.value.map(r => r.id)).toEqual(['B'])
      if (transport === 'http') {
        // Closed transport before its onclose handler runs. This keeps the
        // cancellation result independent of an unrelated reconnect snapshot.
        ws.close()
        mocks.cancelSoloTurn.mockRejectedValueOnce(new Error('could not persist the message queue'))
      }
      await chat.cancel()
      await flushPromises()
      if (transport === 'ws') {
        expect(ws.sent).toContain(JSON.stringify({ type: 'cancel' }))
        expect(chat.queued.value.map(r => r.id)).toEqual(['B'])
        ws.onclose?.({ code: 1013, reason: 'cancel failed' })
        await flushPromises()
        expect(chat.link.value).toBe('reconnecting')
        expect(mocks.cancelSoloTurn).not.toHaveBeenCalled()
      } else {
        expect(mocks.cancelSoloTurn).toHaveBeenCalledOnce()
        expect(chat.actionError.value).toContain('could not persist')
      }
      expect(chat.actionError.value).toContain('排队的消息仍可能执行')
      expect(chat.busy.value).toBe(true)
      expect(chat.queued.value.map(r => r.id)).toEqual(['B'])
      expect(chat.session.value?.waiting).toBe(1)
    } finally {
      app.unmount()
    }
  })

  it('does not clear a new message when a previous HTTP stop succeeds late', async () => {
    const { chat, app, ws } = await openChat()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: true,
        activeItem: { id: 'A', text: 'first' }, items: [{ id: 'B', text: 'second' }] })
      ws.close()
      let confirm!: () => void
      mocks.cancelSoloTurn.mockReturnValueOnce(new Promise(resolve => { confirm = () => resolve({ ok: true }) }))
      const stopping = chat.cancel()
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'C', admission: 'queue' })
      await chat.send('third')
      confirm()
      await stopping
      expect(chat.queued.value.map(row => row.text)).toEqual(['third'])
      expect(chat.session.value?.waiting).toBe(1)
    } finally {
      app.unmount()
    }
  })

  it.each([true, false])('keeps waiters through an empty reconnect until their status is known (local sender: %s)', async own => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      const a = { id: 'A', text: 'first', images: [] }
      const b = { id: 'B', text: 'second', images: [] }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: a, items: [] })
      ws.emit(acp('first'))
      if (own) {
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B', admission: 'queue' })
        await chat.send('second')
      }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: a, items: [b] })
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      mocks.listSoloMessages.mockResolvedValue([
        { id: 'A', role: 'user', content: 'first' },
        { id: 'reply:A', turnId: 'A', role: 'assistant', content: 'first saved', status: 'ok' },
      ])
      mocks.getSoloSession.mockClear().mockImplementation(async (_id, _signal, keys) =>
        session({ busy: false, waiting: 0, turnStates: keys?.includes('B') ? { B: 'unknown' } : undefined }))
      ws.onclose?.()
      await flushPromises()
      expect(mocks.getSoloSession).toHaveBeenCalled()
      expect(mocks.getSoloSession.mock.calls.at(-1)?.[2]).toContain('B')
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      await vi.advanceTimersByTimeAsync(1600)
      const again = FakeSocket.all.at(-1)!
      again.open()
      again.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      expect(chat.session.value?.waiting).toBe(1)
      mocks.getSoloSession.mockResolvedValue(session({ turnStates: { B: 'absent' } }))
      await vi.advanceTimersByTimeAsync(2100)
      expect(chat.queued.value).toEqual([])
      expect(chat.session.value?.waiting).toBe(0)
      expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(own ? 1 : 0)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('uses an empty legacy subscription for previous server waiters only', async () => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'A', text: 'previous' }] })
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B', admission: 'queue' })
      await chat.send('new')
      mocks.getSoloSession.mockResolvedValue(session({ waiting: undefined }))
      ws.onclose?.()
      await vi.advanceTimersByTimeAsync(1600)
      const again = FakeSocket.all.at(-1)!
      again.open()
      again.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value.map(item => item.text)).toEqual(['new'])
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['', 'partial message'])('idle reconnect keeps the stopped status and partial output (saved=%j)', async content => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'A', admission: 'queue' })
      await chat.send('first')
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'A', text: 'first', images: [] } })
      ws.emit(acp('partial message'))
      expect(chat.turns.value.at(-1)?.text).toBe('partial message')
      mocks.listSoloMessages.mockResolvedValue([
        { id: 'A', role: 'user', content: 'first', status: 'stopped' },
        { id: 'reply:A', turnId: 'A', role: 'assistant', content, status: 'stopped', error: 'stopped during restart' },
      ])
      ws.onclose?.()
      await flushPromises()
      expect(chat.busy.value).toBe(false)
      expect(chat.turns.value.at(-1)).toMatchObject({ text: 'partial message', streaming: false, status: 'stopped' })
      await vi.advanceTimersByTimeAsync(1600)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(ws)
      next.open()
      await flushPromises()
      next.emit({ type: 'session', event: 'queue_state', busy: false, waiting: 0, items: [] })
      await flushPromises()
      await chat.retryHistory()
      const reply = chat.turns.value.find(row => row.role === 'agent')
      expect(reply).toMatchObject({ text: 'partial message', streaming: false, status: 'stopped', error: 'stopped during restart' })
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  describe('offline HTTP receipt without a queue frame', () => {
    const saved = (id: string) => [
      { id, role: 'user', content: 'ask ' + id },
      { id: 'reply:' + id, turnId: id, role: 'assistant', content: 'answer ' + id, status: 'ok' },
    ]

    it('keeps a first workflow reply until both the outbox and Solo confirm its absence', async () => {
      const { chat, app, ws } = await openChat(() => '12')
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 0, userMsgId: 'B' })
        await chat.send('ask B')
        mocks.getSoloSession.mockResolvedValue(session({ busy: false, waiting: 0, workflowPendingIds: ['B'] }))
        ws.onclose?.()
        await flushPromises()
        expect(chat.queued.value).toMatchObject([{ text: 'ask B', local: true }])
        mocks.getSoloSession.mockResolvedValue(session({ busy: false, waiting: 0, workflowPendingIds: [] }))
        await chat.retryHistory()
        await flushPromises()
        expect(chat.queued.value).toHaveLength(0)
        expect(chat.turns.value).toHaveLength(0)
        expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
      }
    })

    it('retires an optimistic first send withdrawn before this tab saw the other active turn', async () => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        // Another tab starts A. B is accepted behind it and withdrawn before any queue frames arrive here.
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        mocks.getSoloSession.mockResolvedValue(session({ busy: false, waiting: 0 }))
        mocks.listSoloMessages.mockResolvedValue(saved('A'))
        ws.onclose?.()
        await flushPromises()
        expect(chat.queued.value).toHaveLength(0)
        expect(chat.turns.value.map(row => row.text)).toEqual(['ask A', 'answer A'])
        expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
        expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
      }
    })

    it.each(['unacknowledged', 'busy', 'read failed'])('keeps an unverified first send (%s)', async reason => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        if (reason !== 'unacknowledged') mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        mocks.getSoloSession.mockClear().mockResolvedValue(session({ busy: reason === 'busy', waiting: 0 }))
        mocks.listSoloMessages.mockResolvedValueOnce(saved('A')).mockRejectedValueOnce(new Error('offline'))
        ws.onclose?.()
        await flushPromises()
        expect(chat.queued.value).toMatchObject([{ text: 'ask B', local: true }])
        expect(chat.turns.value.at(-1)?.streaming).toBe(true)
        expect(mocks.getSoloSession).toHaveBeenCalledTimes(reason === 'unacknowledged' ? 0 : 1)
      } finally {
        app.unmount()
      }
    })

    it('stops paging once the first acknowledged send is on the latest page', async () => {
      const { chat, app, ws } = await openChat()
      try {
        const earlier = Array.from({ length: 34 }, (_, i) => saved('old-' + i)).flat()
        const completed = [...earlier, ...saved('B')]
        let available = earlier
        const cursors: string[] = []
        mocks.listSoloMessagePage.mockImplementation(async (_id: string, limit: number, cursor?: string) => {
          if (cursor) cursors.push(cursor)
          const end = cursor ? available.findIndex(row => row.id === cursor) : available.length
          return { messages: available.slice(Math.max(0, end - limit), end), hasMore: end > limit }
        })
        await chat.retryHistory()
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        // B finishes between the first offline read and the idle check.
        mocks.getSoloSession.mockImplementation(async () => {
          available = completed
          return session({ busy: false, waiting: 0 })
        })
        ws.onclose?.()
        await flushPromises()
        expect(chat.turns.value.at(-1)?.text).toBe('answer B')
        expect(cursors).toEqual([])
      } finally {
        app.unmount()
      }
    })

    it('clears busy if offline history consumes the last local queue entry between turns', async () => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: true,
          activeItem: { id: 'A', text: 'ask A' }, items: [] })
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        // A's terminal frame was in flight when B arrived at the server.
        ws.emit({ type: 'session', event: 'turn_done', userMsgId: 'A', busy: false, waiting: 0, items: [] })
        mocks.getSoloSession.mockResolvedValue(session({ busy: false, waiting: 0 }))
        mocks.listSoloMessages.mockResolvedValue([...saved('A'), ...saved('B')])
        ws.onclose?.()
        await flushPromises()
        expect(chat.turns.value.map(row => row.text)).toEqual(['ask A', 'answer A', 'ask B', 'answer B'])
        expect(chat.queued.value).toHaveLength(0)
        expect(chat.busy.value).toBe(false)
        expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      } finally {
        app.unmount()
      }
    })
  })

  async function openChat(workflowVisit?: () => string) {
    const context = mountChat(workflowVisit)
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    mocks.sendSoloTurn.mockResolvedValue({ waiting: 1 })
    return { ...context, ws }
  }

  it('replaces a local queued item with its server acknowledgement once', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    await chat.send('queued')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'server-queued', text: 'queued', images: [] }] })
    expect(chat.queued.value.map(row => row.id)).toEqual(['server-queued'])
    expect(chat.session.value?.waiting).toBe(1)
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'server-queued', text: 'queued', images: [] }] })
    expect(chat.queued.value.map(row => row.id)).toEqual(['server-queued'])
    expect(chat.turns.value.filter(row => row.role === 'user' && row.text === 'queued')).toHaveLength(0)
    app.unmount()
  })

  it('keeps a send behind a running turn out of the transcript while the turn streams', async () => {
    const { chat, app, ws } = await openChat()
    const first = { id: 'srv-1', text: 'first', images: [] }
    const second = { id: 'srv-2', text: 'second', images: [] }
    await chat.send('first')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [first] })
    ws.emit({ type: 'session', event: 'turn_begin', item: first, activeItem: first })
    ws.emit(acp('a1 '))
    await chat.send('second')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [second], activeItem: first, phase: 'running', userMsgId: 'srv-1' })
    ws.emit(acp('a2'))
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:srv-1', 'live:srv-1'])
    expect(chat.turns.value[1]).toMatchObject({ text: 'a1 a2', streaming: true })
    expect(chat.queued.value.map(row => row.id)).toEqual(['srv-2'])
    app.unmount()
  })

  it('keeps repeated queued prompts and their replies separate before history returns', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('continue')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'server-1', text: 'continue', images: [] } })
    ws.emit(acp('first reply'))
    await chat.send('continue')
    ws.emit({ type: 'session', event: 'turn_done' })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'server-2', text: 'continue', images: [] } })
    ws.emit(acp('second reply'))
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.id)).toEqual(['u:server-1', 'u:server-2'])
    expect(chat.turns.value.filter(row => row.role === 'agent').map(row => row.text)).toEqual(['first reply', 'second reply'])
    // The first turn's HTTP history response may arrive while the next streams.
    await flushPromises()
    expect(chat.turns.value.filter(row => row.role === 'agent').map(row => row.text)).toEqual(['first reply', 'second reply'])
    app.unmount()
  })

  it('adopts image-only sends and preserves their order through queue and opening frames', async () => {
    const { chat, app, ws } = await openChat()
    const first = [{ mimeType: 'image/png', data: 'first-image', name: 'first.png' }]
    const second = [{ mimeType: 'image/png', data: 'second-image', name: 'second.png' }]
    await chat.send('', first)
    await chat.send('', second)
    const item1 = { id: 'image-1', text: '', images: [{ mimeType: 'image/png', ref: 'blob:first', name: 'first.png' }] }
    const item2 = { id: 'image-2', text: '', images: [{ mimeType: 'image/png', ref: 'blob:second', name: 'second.png' }] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item1, item2] })
    ws.emit({ type: 'session', event: 'turn_begin', item: item1 })
    ws.emit(acp('first image reply'))
    ws.emit({ type: 'session', event: 'turn_done' })
    ws.emit({ type: 'session', event: 'turn_begin', item: item2 })
    ws.emit(acp('second image reply'))
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.id)).toEqual(['u:image-1', 'u:image-2'])
    expect(chat.turns.value.filter(row => row.role === 'agent').map(row => row.text)).toEqual(['first image reply', 'second image reply'])
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it('sends reference-only messages and carries references through queue and opening frames', async () => {
    const { chat, app, ws } = await openChat()
    mocks.sendSoloTurn.mockResolvedValue(undefined)
    const ref = { kind: 'github_pr' as const, target: 'acme/web#7', title: 'Fix' }
    expect(await chat.send('', [], [ref])).toBe(true)
    expect(mocks.sendSoloTurn).toHaveBeenLastCalledWith('s1', expect.objectContaining({ references: [{ kind: 'github_pr', target: 'acme/web#7' }] }))
    const pinned = { ...ref, id: 'ref-1', access: 'ok' }
    const item = { id: 'r1', text: '', references: [pinned] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
    ws.emit({ type: 'session', event: 'turn_begin', item })
    const user = chat.turns.value.find(row => row.role === 'user')
    expect(user?.references).toEqual([pinned])
    app.unmount()
  })

  it('keeps sends behind a running turn in the queue, in send order, until they begin', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('one')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'server-one', text: 'one', images: [] } })
    ws.emit(acp('first answer'))
    await chat.send('two')
    await chat.send('three')
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'server-one', sessionId: 's1', role: 'user', content: 'one', createdAt: '' },
      { id: 'answer-one', sessionId: 's1', role: 'assistant', content: 'first answer', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'turn_done' })
    await flushPromises()
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.text)).toEqual(['one'])
    expect(chat.queued.value.map(row => row.text)).toEqual(['two', 'three'])
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'server-two', text: 'two', images: [] }, { id: 'server-three', text: 'three', images: [] }] })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'server-two', text: 'two', images: [] } })
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.text)).toEqual(['one', 'two'])
    expect(chat.queued.value.map(row => row.text)).toEqual(['three'])
    app.unmount()
  })

  it('steers an acknowledged queued turn and renders the joined input inside the reply', async () => {
    const { chat, app, ws } = await openChat()
    mocks.steerSoloQueued.mockResolvedValue({ steer: 'joined' })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    ws.emit(acp('working'))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'server-queued', text: 'also this', images: [] }] })
    await chat.steerQueued('missing')
    expect(mocks.steerSoloQueued).not.toHaveBeenCalled()
    await chat.steerQueued('server-queued')
    expect(mocks.steerSoloQueued).toHaveBeenCalledWith('s1', 'server-queued')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [] })
    ws.emit({ type: 'acp', data: { op: 'event', data: { type: 'user_steer', text: 'also this' } } })
    await flushPromises()
    expect(chat.queued.value).toEqual([])
    const reply = chat.turns.value.find(row => row.role === 'agent')!
    expect(reply.steps.map(step => step.kind)).toEqual(['message', 'steer'])
    mocks.steerSoloQueued.mockRejectedValueOnce(new Error('steer failed'))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'again', text: 'x', images: [] }] })
    await chat.steerQueued('again')
    expect(chat.actionError.value).toBe('steer failed')
    app.unmount()
  })

  it('carries the server steer mark and keeps quiet when a long steer request is cut off after the server took it', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'q', text: 'x', images: [], steer: 'bogus' }] })
    expect(chat.queued.value[0]!.steer).toBeUndefined()
    mocks.steerSoloQueued.mockImplementationOnce(async () => {
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'q', text: 'x', images: [], steer: 'pending' }] })
      throw new Error('Gateway Timeout')
    })
    await chat.steerQueued('q')
    expect(chat.queued.value[0]!.steer).toBe('pending')
    expect(chat.actionError.value).toBe('')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'q', text: 'x', images: [], steer: 'queued' }] })
    expect(chat.queued.value[0]!.steer).toBe('queued')
    app.unmount()
  })

  it.each(['cancel', 'remove'] as const)('cleans pending transcript rows after queue %s', async action => {
    const { chat, app, ws } = await openChat()
    mocks.removeSoloQueued.mockResolvedValue({ ok: true })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    ws.emit(acp('first partial reply'))
    await chat.send('do not execute')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'server-queued', text: 'do not execute', images: [] }] })
    if (action === 'cancel') await chat.cancel()
    else await chat.removeQueued('server-queued')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    ws.emit({ type: 'session', event: 'turn_done', interrupted: action === 'cancel' })
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    expect(chat.turns.value.some(row => row.text === 'do not execute')).toBe(false)
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it.each([
    { activeMatch: false, status: 409, code: 'solo_queue_full', message: 'Solo 会话排队已满，请稍候' },
    { activeMatch: true, status: 409, code: 'solo_queue_full', message: 'Solo 会话排队已满，请稍候' },
    { activeMatch: false, status: 503, code: 'server_halting', message: '服务正在关闭，请在服务重启后重试。' },
    { activeMatch: false, status: undefined, code: undefined, message: 'offline' },
    { activeMatch: true, status: undefined, code: undefined, message: 'offline' },
  ])('does not confirm a failed POST from the initial snapshot ($message, active match: $activeMatch)', async ({ activeMatch, status, code, message }) => {
    mocks.getSoloSession.mockResolvedValue(session({ busy: true, waiting: 16 }))
    let reject!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.send('continue')
    const ws = FakeSocket.all[0]!
    ws.open()
    const activeItem = { id: 'current', text: activeMatch ? 'continue' : 'active', images: [] }
    const items = Array.from({ length: 16 }, (_, i) => ({ id: `old-${i}`, text: i ? `waiting ${i}` : 'continue', images: [] }))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items })
    await flushPromises()
    reject(Object.assign(new Error('offline'), { status, code }))
    expect(await pending).toBe(false)
    expect(chat.actionError.value).toBe(message)
    expect(chat.queued.value).toEqual(items)
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:current', 'live:current'])
    expect(chat.session.value?.waiting).toBe(16)
    app.unmount()
  })

  it('matches a new live queue id even after an identical older snapshot and a lost HTTP response', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ busy: true, waiting: 1 }))
    let reject!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.send('continue')
    const ws = FakeSocket.all[0]!
    const old = { id: 'old', text: 'continue', images: [] }
    const fresh = { ...old, id: 'fresh' }
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [old] })
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [old, fresh] })
    await flushPromises()
    reject(new Error('offline'))
    expect(await pending).toBe(true)
    expect(chat.queued.value).toEqual([old, fresh])
    expect(chat.actionError.value).toBe('')
    app.unmount()
  })

  it.each([true, false])('uses a client ID to distinguish the first snapshot from a different tab’s live send (own: %s)', async own => {
    const { chat, app, ws } = await openChat()
    mocks.sendSoloTurn.mockRejectedValueOnce(new Error('offline'))
    const pending = chat.send('continue')
    const { clientMessageId } = mocks.sendSoloTurn.mock.calls[0]![1]
    expect(clientMessageId).toMatch(/^[0-9a-f-]{36}$/)
    if (!own) ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    const item = { id: 'server', clientMessageId: own ? clientMessageId : 'another-tab', text: 'continue', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
    expect(await pending).toBe(own)
    expect(chat.actionError.value).toBe(own ? '' : 'offline')
    expect(chat.queued.value).toEqual([item])
    app.unmount()
  })

  it.each([true, false])('reconciles a successful POST with saved history by server ID (history first: %s)', async historyFirst => {
    const { chat, app, ws } = await openChat()
    let accept!: () => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise(resolve => {
      accept = () => resolve({ waiting: 1, userMsgId: 'new' })
    }))
    const pending = chat.send('continue')
    const pair = (id: string) => [
      { id, role: 'user', content: 'continue', createdAt: '' },
      { id: 'reply:' + id, role: 'assistant', content: 'answer ' + id, createdAt: '' },
    ]
    if (!historyFirst) {
      accept()
      await pending
      mocks.listSoloMessages.mockResolvedValue(pair('old'))
      await chat.retryHistory()
      expect(chat.queued.value).toHaveLength(1)
    }
    mocks.listSoloMessages.mockResolvedValue([...pair('old'), ...pair('new')])
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    if (historyFirst) accept()
    expect(await pending).toBe(true)
    expect(chat.turns.value.map(turn => turn.text)).toEqual(['continue', 'answer old', 'continue', 'answer new'])
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  const arrivalOrders = ['history queue http', 'history http queue', 'http history queue', 'queue history http', 'queue http history', 'http queue history']
  it.each(arrivalOrders.flatMap(order => ['solo', 'workflow'].map(kind => ({ order, kind }))))(
    'merges a single $kind POST with saved and live rows in order $order', async ({ order, kind }) => {
      const workflow = kind === 'workflow'
      const { chat, app, ws } = await openChat(workflow ? () => '12' : undefined)
      if (workflow) ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
      let accept!: () => void
      mocks.sendSoloTurn.mockImplementationOnce(() => new Promise(resolve => {
        accept = () => resolve({ waiting: workflow ? 0 : 1, userMsgId: 'new' })
      }))
      const images = [{ mimeType: 'image/png', data: 'inline', name: 'image.png' }]
      const ref = { kind: 'github_pr' as const, target: 'acme/web#7', title: 'Picked' }
      const pending = chat.send('second task', images, [ref])
      const { clientMessageId } = mocks.sendSoloTurn.mock.calls[0]![1]
      const stored = [{ mimeType: 'image/png', ref: 'blob:new', name: 'image.png' }]
      const pinned = [{ ...ref, id: 'ref-1', access: 'ok' }]
      const item = { id: 'new', text: 'second task', clientMessageId, images: stored, references: pinned }
      for (const event of order.split(' ')) {
        if (event === 'history') {
          mocks.listSoloMessages.mockResolvedValue([{ id: 'new', role: 'user', content: item.text, images: stored, references: pinned }])
          await chat.retryHistory()
        } else if (event === 'queue') {
          ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: item, items: [] })
          ws.emit({ type: 'session', event: 'turn_begin', item: { ...item, clientMessageId: undefined } })
          ws.emit(acp('streamed'))
        } else {
          accept()
          expect(await pending).toBe(true)
        }
        expect(new Set(chat.turns.value.map(row => row.id)).size).toBe(chat.turns.value.length)
      }
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:new', 'live:new'])
      expect(chat.turns.value[0]).toMatchObject({ images, references: pinned })
      expect(chat.turns.value[1]).toMatchObject({ turnId: 'new', text: 'streamed', streaming: true })
      expect(chat.queued.value).toEqual([])
      app.unmount()
    },
  )

  it.each([true, false])('reports an earlier failed send after a later send succeeds (rejected: %s)', async rejected => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: true, items: [] })
    let fail!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, reject) => { fail = reject }))
      .mockResolvedValueOnce({ waiting: 1, userMsgId: 'second' })
    const a = chat.send('A')
    expect(await chat.send('B')).toBe(true)
    const second = { id: 'second', text: 'B', images: [], clientMessageId: mocks.sendSoloTurn.mock.calls[1]![1].clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [second] })
    fail(Object.assign(new Error('offline'), rejected ? { status: 409, code: 'solo_queue_full' } : {}))
    expect(await a).toBe(false)
    expect(chat.queued.value).toEqual([second])
    expect(chat.actionError.value).toBe(rejected ? 'Solo 会话排队已满，请稍候' : 'offline')
    const first = { id: 'first', text: 'A', images: [], clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [second, first] })
    expect(chat.actionError.value === '').toBe(!rejected)
    expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  it('matches concurrent lost responses independently even when the text and errors are identical', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: true, items: [] })
    const observer = { failed: vi.fn(), confirmed: vi.fn() }
    mocks.sendSoloTurn.mockRejectedValue(new Error('offline'))
    const send = () => chat.send('same', [], [], [], observer)
    expect(await Promise.all([send(), send()])).toEqual([false, false])
    const ids = mocks.sendSoloTurn.mock.calls.map(call => call[1].clientMessageId)
    expect(observer.failed.mock.calls).toEqual(ids.map(id => [id, 'offline', true]))
    const items = ids.map((clientMessageId, i) => ({ id: 'item-' + i, text: 'same', clientMessageId }))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [items[1]] })
    expect(observer.confirmed.mock.calls).toEqual([[ids[1]]])
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items })
    expect(observer.confirmed.mock.calls).toEqual([[ids[1]], [ids[0]]])
    expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  it('never treats an untagged preview as a receipt when the server echoes client IDs', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
    mocks.sendSoloTurn.mockRejectedValueOnce(new Error('offline'))
    const sent = chat.send('continue')
    const preview = { id: 'preview', text: 'continue', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [preview] })
    ws.emit({ type: 'session', event: 'turn_begin', item: preview })
    expect(await sent).toBe(false)
    expect(chat.actionError.value).toBe('offline')
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:preview', 'live:preview'])
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it('shows the saved answer in place of a blank optimistic reply before the socket connects', async () => {
    vi.useFakeTimers()
    mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'new' })
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      await chat.send('question')
      mocks.listSoloMessages.mockResolvedValue([
        { id: 'new', role: 'user', content: 'question' },
        { id: 'reply:new', role: 'assistant', content: 'saved' },
      ])
      await vi.advanceTimersByTimeAsync(7500)
      expect(chat.turns.value.map(row => row.text)).toEqual(['question', 'saved'])
      expect(chat.queued.value).toEqual([])
      expect(chat.confirmedActiveId.value).toBe('')
      expect(chat.busy.value).toBe(false)
      expect(chat.session.value?.waiting).toBe(0)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['timer', 'snapshot', 'legacy', 'unavailable'])('keeps a workflow receipt until dispatch despite an idle Solo queue (%s)', async source => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat(() => '12')
    try {
      const idle = { type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] }
      ws.emit(idle)
      await flushPromises()
      const id = 'workflow-queued'
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 0, userMsgId: id })
      expect(await chat.send('awaiting dispatch')).toBe(true)
      const { clientMessageId } = mocks.sendSoloTurn.mock.calls[0]![1]
      if (source === 'unavailable') mocks.getSoloSession.mockRejectedValue(new Error('offline'))
      else if (source !== 'legacy') mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: [id] }))
      if (source === 'snapshot') ws.emit(idle)
      await vi.advanceTimersByTimeAsync(1500)
      await flushPromises()
      expect(chat.queued.value).toMatchObject([{ id: clientMessageId, local: true, awaitingDispatch: true }])
      expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.text)).toEqual(['awaiting dispatch'])
      const item = { id, clientMessageId, text: 'awaiting dispatch', images: [] }
      ws.emit({ ...idle, busy: true, activeItem: item })
      ws.emit({ type: 'session', event: 'turn_begin', item })
      await vi.advanceTimersByTimeAsync(5000)
      expect(chat.queued.value).toEqual([])
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:' + id, 'live:' + id])
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('uses keyed workflow receipts even when the scheduler outbox is stale', async () => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat(() => '12')
    try {
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 0, userMsgId: 'reply', admission: 'scheduler' })
      mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: [], turnStates: { reply: 'pending' } }))
      await chat.send('supplement')
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await vi.advanceTimersByTimeAsync(1100)
      expect(mocks.getSoloSession).toHaveBeenLastCalledWith('s1', expect.anything(), ['reply'])
      expect(chat.queued.value).toMatchObject([{ text: 'supplement', awaitingDispatch: true }])
      mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: ['reply'], turnStates: { reply: 'stopped' } }))
      await vi.advanceTimersByTimeAsync(2100)
      expect(chat.queued.value).toEqual([])
      expect(chat.session.value?.waiting).toBe(0)
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('clears only workflow receipts absent from both queues and subsequent history', async () => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat(() => '12')
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [], echoesClientMessageId: true })
      await flushPromises()
      for (const id of ['withdrawn', 'waiting', 'completed']) {
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 0, userMsgId: id })
        await chat.send(id)
      }
      mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: ['waiting'] }))
      mocks.listSoloMessages.mockResolvedValue([{ id: 'completed', role: 'user', content: 'completed' }])
      await vi.advanceTimersByTimeAsync(1500)
      expect(chat.queued.value.map(row => row.text)).toEqual(['waiting'])
      expect(chat.turns.value.map(row => row.text)).toEqual(['completed'])
      // A failed or cancelled run may never produce a Solo queue event.
      mocks.getSoloSession.mockRejectedValueOnce(new Error('temporary read failure'))
      await vi.advanceTimersByTimeAsync(2000)
      expect(chat.queued.value.map(row => row.text)).toEqual(['waiting'])
      mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: [] }))
      await vi.advanceTimersByTimeAsync(6000)
      expect(chat.queued.value).toEqual([])
      expect(chat.session.value?.waiting).toBe(0)
      expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(3)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each([true, false])('checks a withdrawn HTTP receipt against a newer subscription and subsequent history (newer: %s)', async newer => {
    mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
    mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'withdrawn' })
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    if (!newer) ws.open()
    await chat.send('withdrawn in tab B')
    if (newer) ws.open()
    let release!: (messages: unknown[]) => void
    mocks.listSoloMessages.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    expect(chat.queued.value).toHaveLength(1)
    release([])
    await flushPromises()
    expect(chat.queued.value).toHaveLength(newer ? 0 : 1)
    if (!newer) {
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
    }
    expect(chat.queued.value).toEqual([])
    expect(chat.busy.value).toBe(false)
    expect(chat.session.value?.waiting).toBe(0)
    app.unmount()
  })

  it.each(['unknown', 'queued', 'active', 'pending', undefined])('retains an acknowledged send until its own receipt resolves (%s)', async state => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'receipt', admission: 'queue' })
      mocks.getSoloSession.mockResolvedValue(session({ turnStates: state ? { receipt: state } : {} }))
      await chat.send('unresolved')
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await vi.advanceTimersByTimeAsync(1100)
      expect(mocks.getSoloSession).toHaveBeenLastCalledWith('s1', expect.anything(), ['receipt'])
      expect(chat.queued.value).toHaveLength(1)
      mocks.getSoloSession.mockResolvedValue(session({ busy: true, waiting: 1, turnStates: { receipt: 'absent' } }))
      await vi.advanceTimersByTimeAsync(2100)
      expect(chat.queued.value).toHaveLength(0)
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['empty', 'waiting', 'completed', 'confirmed', 'unavailable', 'switched'])('verifies a receipt arriving after an empty subscription just once (%s)', async state => {
    vi.useFakeTimers()
    mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
    const { chat, app, id } = mountChat()
    try {
      await flushPromises()
      let accept!: () => void
      mocks.sendSoloTurn.mockImplementationOnce(() => new Promise(resolve => {
        accept = () => resolve({ waiting: 1, userMsgId: 'first' })
      }))
      const sent = chat.send('A')
      const ws = FakeSocket.all[0]!
      mocks.getSoloSession.mockResolvedValue(session())
      ws.open()
      ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value).toHaveLength(1)
      mocks.getSoloSession.mockClear()
      mocks.listSoloMessages.mockClear()
      if (state === 'waiting') mocks.getSoloSession.mockResolvedValue(session({ waiting: 1 }))
      if (state === 'unavailable') mocks.getSoloSession.mockRejectedValue(new Error('offline'))
      if (state === 'completed') mocks.listSoloMessages.mockResolvedValue([
        { id: 'first', role: 'user', content: 'A' },
        { id: 'reply:first', role: 'assistant', content: 'done' },
      ])
      accept()
      expect(await sent).toBe(true)
      expect(chat.queued.value).toHaveLength(1)
      if (state === 'confirmed') ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [{ id: 'first', text: 'A', images: [] }] })
      if (state === 'switched') {
        mocks.getSoloSession.mockResolvedValue(session({ id: 's2' }))
        id.value = 's2'
      }
      await vi.advanceTimersByTimeAsync(120_000)
      const kept = ['waiting', 'unavailable', 'confirmed'].includes(state)
      expect(chat.queued.value).toHaveLength(kept ? 1 : 0)
      if (state === 'switched') {
        expect(mocks.getSoloSession.mock.calls.map(call => call[0])).not.toContain('s1')
        return
      }
      expect(mocks.getSoloSession).toHaveBeenCalledTimes(state === 'confirmed' ? 0 : 1)
      expect(chat.session.value?.waiting).toBe(kept ? 1 : 0)
      expect(chat.turns.value.map(row => row.text)).toEqual(state === 'completed' ? ['A', 'done'] : [])
      expect(chat.busy.value).toBe(false)
      expect(FakeSocket.all).toHaveLength(1)
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each([false, true])('an in-flight receipt check cannot remove newer sends or supersede a queue update (new frame: %s)', async update => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'one' })
        .mockResolvedValueOnce({ waiting: 1, userMsgId: 'two' })
      let release!: () => void
      mocks.getSoloSession.mockImplementationOnce(() => new Promise(resolve => { release = () => resolve(session()) }))
      await chat.send('A')
      await vi.advanceTimersByTimeAsync(1000)
      await chat.send('B')
      const item = { id: 'one', text: 'A', images: [] }
      if (update) ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
      release()
      await flushPromises()
      expect(chat.queued.value.map(q => q.text)).toEqual(update ? ['A', 'B'] : ['B'])
      expect(chat.queued.value.at(-1)?.local).toBe(true)
      expect(mocks.sendSoloTurn).toHaveBeenCalledTimes(2)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['unknown', 'rejected', 'expired', 'different'])('associates a late receipt only with its own uncertain send (%s)', async outcome => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      const error = Object.assign(new Error('offline'), outcome === 'rejected' ? { status: 409 } : {})
      mocks.sendSoloTurn.mockRejectedValueOnce(error)
      expect(await chat.send('A')).toBe(false)
      expect(chat.actionError.value).toBeTruthy()
      const clientMessageId = outcome === 'different' ? 'another-tab' : mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId
      if (outcome === 'expired') await vi.advanceTimersByTimeAsync(61_000)
      const item = { id: 'server', text: 'A', images: [], clientMessageId }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
      expect(chat.queued.value).toEqual([item])
      expect(chat.actionError.value === '').toBe(outcome === 'unknown')
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('distinguishes a server-confirmed active turn from a queued or optimistic local UUID', async () => {
    const { chat, app, ws, id } = await openChat()
    await chat.send('question')
    expect(chat.confirmedActiveId.value).toBe('')
    const item = { id: 'server', clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId, text: 'question' }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
    expect(chat.confirmedActiveId.value).toBe('')
    ws.emit({ type: 'session', event: 'turn_begin', item })
    expect(chat.confirmedActiveId.value).toBe('server')
    ws.emit({ type: 'session', event: 'turn_done', userMsgId: 'server' })
    expect(chat.confirmedActiveId.value).toBe('')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: { id: 'other' }, items: [] })
    expect(chat.confirmedActiveId.value).toBe('other')
    id.value = 's2'
    await flushPromises()
    expect(chat.confirmedActiveId.value).toBe('')
    app.unmount()
  })

  it('keeps the older server image when an identical-looking upload is refused', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ busy: true, waiting: 1 }))
    let reject!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const { chat, app } = mountChat()
    await flushPromises()
    const image = { mimeType: 'image/png', name: 'image.png', sizeBytes: 68 }
    const pending = chat.send('continue', [{ ...image, data: 'new' }])
    const ws = FakeSocket.all[0]!
    const old = { id: 'old', text: 'continue', images: [{ ...image, ref: 'blob:old' }] }
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [old] })
    ws.emit({ type: 'session', event: 'turn_begin', item: old })
    await flushPromises()
    reject(Object.assign(new Error('rejected'), { status: 503, code: 'server_halting' }))
    expect(await pending).toBe(false)
    expect(chat.turns.value.find(turn => turn.id === 'u:old')?.images).toEqual(old.images)
    app.unmount()
  })

  it('removes the early placeholder when a different turn is running and displays the send only on turn_begin', async () => {
    let accept!: () => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise<void>(resolve => { accept = resolve }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.send('next')
    const ws = FakeSocket.all[0]!
    const activeItem = { id: 'current', text: 'earlier', images: [] }
    const next = { id: 'new', text: 'next', images: [] }
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [] })
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [next] })
    accept()
    await flushPromises()
    expect(await pending).toBe(true)
    expect(chat.queued.value).toEqual([next])
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:current', 'live:current'])
    ws.emit({ type: 'session', event: 'turn_done' })
    ws.emit({ type: 'session', event: 'turn_begin', item: next })
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:current', 'live:current', 'u:new', 'live:new'])
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it('distinguishes an actual queue update from the subscription snapshot when HTTP fails', async () => {
    const { chat, app, ws } = await openChat()
    const activeItem = { id: 'active', text: 'earlier', images: [] }
    const queued = { id: 'new', text: 'next', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [] })
    mocks.sendSoloTurn.mockRejectedValueOnce(new Error('response lost'))
    const pending = chat.send('next')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [queued] })
    expect(await pending).toBe(true)
    expect(chat.actionError.value).toBe('')
    expect(chat.queued.value).toEqual([queued])
    app.unmount()
  })

  it('keeps accepted rows when the HTTP send fails after socket acknowledgement', async () => {
    const { chat, app, ws } = await openChat()
    let reject!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const pending = chat.send('accepted')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'confirmed', text: 'accepted', images: [] } })
    ws.emit(acp('reply'))
    reject(new Error('connection lost after acceptance'))
    expect(await pending).toBe(true)
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:confirmed', 'live:confirmed'])
    expect(chat.turns.value[1]?.text).toBe('reply')
    expect(chat.actionError.value).toBe('')
    app.unmount()
  })

  it.each([false, true])('ignores a pending send after navigating away and back (failure: %s)', async fails => {
    const { chat, app, id } = await openChat()
    let resolve!: (value: { waiting: number }) => void
    let reject!: (error: Error) => void
    mocks.sendSoloTurn.mockImplementationOnce(() => new Promise((done, fail) => { resolve = done; reject = fail }))
    const pending = chat.send('old draft')
    mocks.getSoloSession.mockResolvedValueOnce(session({ id: 's2' })).mockResolvedValue(session())
    id.value = 's2'
    await flushPromises()
    id.value = 's1'
    await flushPromises()
    if (fails) reject(new Error('old request failed'))
    else resolve({ waiting: 1 })
    expect(await pending).toBe(false)
    expect(chat.turns.value).toEqual([])
    expect(chat.queued.value).toEqual([])
    expect(chat.actionError.value).toBe('')
    app.unmount()
  })

  it.each([false, true])('cleans a remotely removed acknowledged queue item (idle: %s)', async idle => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    await chat.send('removed elsewhere')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'remote-removed', text: 'removed elsewhere', images: [] }] })
    ws.emit({ type: 'session', event: 'queue_state', busy: !idle, userMsgId: idle ? '' : 'active', items: [] })
    await flushPromises()
    expect(chat.turns.value.some(row => row.text === 'removed elsewhere')).toBe(false)
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it('reconciles a completed queued turn when its opening and terminal frames were missed', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('completed while disconnected')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'completed', text: 'completed while disconnected', images: [] }] })
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'completed', sessionId: 's1', role: 'user', content: 'completed while disconnected', createdAt: '' },
      { id: 'answer', sessionId: 's1', role: 'assistant', content: 'saved reply', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:completed', 'a:answer'])
    app.unmount()
  })

  it('keeps an active remote turn before local pending sends after a history refresh', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'remote-active', text: 'first', images: [] } })
    ws.emit(acp('first partial reply'))
    await chat.send('later')
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.text)).toEqual(['first'])
    expect(chat.turns.value[1]?.text).toBe('first partial reply')
    expect(chat.queued.value.map(row => row.text)).toEqual(['later'])
    app.unmount()
  })

  it('preserves live tool output until persisted history contains it', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('run tool')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'tools', text: 'run tool', images: [] } })
    ws.emit(acp('reply'))
    const tool = { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'tool_call', toolCallId: 'tool-1', title: 'Read', status: 'completed', rawOutput: 'important result' } } }
    ws.emit({ type: 'acp', data: tool })
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'tools', sessionId: 's1', role: 'user', content: 'run tool', createdAt: '' },
      { id: 'answer', sessionId: 's1', role: 'assistant', content: 'reply', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'turn_done' })
    await flushPromises()
    expect(chat.turns.value.filter(row => row.role === 'agent')).toHaveLength(1)
    expect(chat.turns.value[1]?.tools[0]?.output).toBe('important result')
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'tools', sessionId: 's1', role: 'user', content: 'run tool', createdAt: '' },
      { id: 'answer', sessionId: 's1', role: 'assistant', content: 'reply', events: [acp('reply').data, tool], createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:tools', 'a:answer'])
    expect(chat.turns.value[1]?.tools[0]?.output).toBe('important result')
    app.unmount()
  })

  it('keeps already streamed output when cancel arrives before the opening frame', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('started without opening frame')
    ws.emit(acp('partial reply'))
    await chat.cancel()
    ws.emit({ type: 'session', event: 'turn_done', interrupted: true })
    await flushPromises()
    expect(chat.turns.value.some(row => row.text === 'started without opening frame')).toBe(true)
    expect(chat.turns.value.find(row => row.role === 'agent')?.text).toBe('partial reply')
    app.unmount()
  })

  it('loads old message identities before accepting a same-text send', async () => {
    let releaseHistory!: (messages: unknown[]) => void
    mocks.listSoloMessages.mockImplementationOnce(() => new Promise(resolve => { releaseHistory = resolve }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    expect(chat.canSend.value).toBe(false)
    expect(await chat.send('continue')).toBe(false)
    expect(mocks.sendSoloTurn).not.toHaveBeenCalled()
    releaseHistory([
      { id: 'old-user', sessionId: 's1', role: 'user', content: 'continue', createdAt: '' },
      { id: 'old-answer', sessionId: 's1', role: 'assistant', content: 'old reply', createdAt: '' },
    ])
    await flushPromises()
    expect(chat.canSend.value).toBe(true)
    await chat.send('continue')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'new-user', text: 'continue', images: [] } })
    ws.emit(acp('new reply'))
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.id)).toEqual(['u:old-user', 'u:new-user'])
    expect(chat.turns.value.filter(row => row.role === 'agent').map(row => row.text)).toEqual(['old reply', 'new reply'])
    app.unmount()
  })

  it('retries a failed initial history read before enabling the composer', async () => {
    vi.useFakeTimers()
    mocks.listSoloMessages.mockRejectedValueOnce(new Error('temporary history failure')).mockResolvedValue([])
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    expect(chat.canSend.value).toBe(false)
    await vi.advanceTimersByTimeAsync(2500)
    expect(chat.canSend.value).toBe(true)
    expect(mocks.listSoloMessages).toHaveBeenCalledTimes(2)
    app.unmount()
    vi.useRealTimers()
  })

  it('adopts the active repeated prompt before its queued twin on a resume snapshot', async () => {
    const { chat, app, ws } = await openChat()
    await chat.send('continue')
    await chat.send('continue')
    ws.emit({
      type: 'session', event: 'queue_state', busy: true,
      activeItem: { id: 'active-same', text: 'continue', images: [] },
      items: [{ id: 'queued-same', text: 'continue', images: [] }],
    })
    ws.emit(acp('first reply'))
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.id)).toEqual(['u:active-same'])
    expect(chat.turns.value[1]?.text).toBe('first reply')
    expect(chat.queued.value.map(row => row.id)).toEqual(['queued-same'])
    app.unmount()
  })

  it('restores an active item ahead of queued items when turn_begin is outside replay', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({
      type: 'session', event: 'queue_state', busy: true,
      activeItem: { id: 'active-resumed', text: 'first', images: [] },
      items: [{ id: 'later', text: 'second', images: [] }],
    })
    ws.emit(acp('first reply'))
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:active-resumed', 'live:active-resumed'])
    expect(chat.turns.value[1]?.text).toBe('first reply')
    expect(chat.queued.value.map(row => row.id)).toEqual(['later'])
    app.unmount()
  })

  it('adopts blob-in-data image acknowledgements without replacing the inline preview', async () => {
    const { chat, app, ws } = await openChat()
    const images = [{ mimeType: 'image/png', data: 'aW1hZ2UtYnl0ZXM=', name: 'preview.png' }]
    await chat.send('', images)
    const item = { id: 'blob-in-data', text: '', images: [{ mimeType: 'image/png', data: 'blob:waiting-asset', name: 'preview.png' }] }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
    expect(chat.queued.value.map(row => row.id)).toEqual(['blob-in-data'])
    ws.emit({ type: 'session', event: 'turn_begin', item })
    const users = chat.turns.value.filter(row => row.role === 'user')
    expect(users).toHaveLength(1)
    expect(users[0]?.id).toBe('u:blob-in-data')
    expect(users[0]?.images).toEqual(images)
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  it('sends cancel over the socket', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    await chat.cancel()
    expect(ws.sent).toEqual([JSON.stringify({ type: 'cancel' })])
    app.unmount()
  })

  it('keeps an old session on its opening model and switches the saved model for later turns', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ initialModelId: 'aux' }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(chat.currentModelId.value).toBe('aux')

    mocks.getSoloSession.mockResolvedValue(session({ initialModelId: 'aux', currentModelSet: true, currentModelId: 'aux' }))
    mocks.setSoloSessionModel.mockResolvedValue(session({ initialModelId: 'aux', currentModelSet: true, currentModelId: 'aux2' }))
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'hi', images: [] }, userMsgId: 'q1' })
    const pending = chat.setCurrentModel('aux2')
    expect(chat.currentModelId.value).toBe('aux2')
    expect(await pending).toBe(true)
    expect(mocks.setSoloSessionModel).toHaveBeenCalledWith('s1', 'aux2')

    ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
    app.unmount()
  })

  it('restores the previous model when saving the selection fails', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux', initialModelId: 'primary' }))
    mocks.setSoloSessionModel.mockRejectedValueOnce(Object.assign(new Error('nope'), { code: 'model_not_in_configuration' }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('other')).toBe(false)
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.actionError.value).toContain('不在该 Agent 的模型配置中')
    app.unmount()
  })

  it('rolls the selector back when the sandbox rejects the switch', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux2' }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({
      type: 'session',
      event: 'model',
      currentModelId: 'aux',
      currentModelSet: true,
      modelNotice: 'model_switch_failed',
      error: '切换模型失败，已改回原来的模型',
    })
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.actionError.value).toContain('恢复原来的模型')
    app.unmount()
  })
  it('changes the effort optimistically during a reply and keeps the model unchanged', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.setSoloSessionReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    const pending = chat.setCurrentReasoningEffort('high')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.modelChangePending.value).toBe(false)
    await flushPromises()
    expect(mocks.setSoloSessionReasoningEffort).toHaveBeenCalledWith('s1', 'high')
    expect(mocks.setSoloSessionModel).not.toHaveBeenCalled()
    resolve(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'high', reasoningEfforts: ['low', 'high'] }))
    expect(await pending).toBe(true)
    expect(chat.currentModelId.value).toBe('aux')
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    app.unmount()
  })

  it('serializes Fast after effort, ignores stale acknowledgements and rolls back only the failed Fast choice', async () => {
    const initial = { currentModelSet: true, currentModelId: 'gpt-6.2-sol', reasoningEffort: 'low', serviceTier: '', serviceTiers: ['fast'] }
    mocks.getSoloSession.mockResolvedValue(session(initial))
    let resolveEffort!: (value: ReturnType<typeof session>) => void
    let rejectFast!: (error: Error) => void
    mocks.setSoloSessionReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolveEffort = done }))
    mocks.setSoloSessionServiceTier.mockImplementationOnce(() => new Promise((_, reject) => { rejectFast = reject }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    const effort = chat.setCurrentReasoningEffort('high')
    const fast = chat.setCurrentServiceTier('fast')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentServiceTier.value).toBe('fast')
    await flushPromises()
    expect(mocks.setSoloSessionServiceTier).not.toHaveBeenCalled()
    ws.emit({ type: 'session', event: 'model', ...initial })
    expect(chat.currentServiceTier.value).toBe('fast')
    resolveEffort(session({ ...initial, reasoningEffort: 'high' }))
    expect(await effort).toBe(true)
    await flushPromises()
    expect(mocks.setSoloSessionServiceTier).toHaveBeenCalledWith('s1', 'fast')
    expect(chat.currentServiceTier.value).toBe('fast')
    rejectFast(Object.assign(new Error('Fast unavailable'), { code: 'service_tier_unavailable' }))
    expect(await fast).toBe(false)
    expect(chat.currentServiceTier.value).toBe('')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentModelId.value).toBe('gpt-6.2-sol')
    app.unmount()
  })

  it('does not let background metadata reads overwrite a pending effort selection', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ reasoningEffort: 'low' }))
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.setSoloSessionReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.setCurrentReasoningEffort('high')
    await flushPromises()
    await chat.refreshSession()
    expect(mocks.getSoloSession).toHaveBeenCalledTimes(1)
    resolve(session({ reasoningEffort: 'high' }))
    expect(await pending).toBe(true)
    expect(chat.currentReasoningEffort.value).toBe('high')
    app.unmount()
  })

  it('serializes slider choices and rolls a failed latest choice back to the last confirmed effort', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'low' }))
    let resolveFirst!: (value: ReturnType<typeof session>) => void
    let rejectSecond!: (error: Error) => void
    mocks.setSoloSessionReasoningEffort
      .mockImplementationOnce(() => new Promise(done => { resolveFirst = done }))
      .mockImplementationOnce(() => new Promise((_, reject) => { rejectSecond = reject }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    const first = chat.setCurrentReasoningEffort('medium')
    const second = chat.setCurrentReasoningEffort('high')
    expect(chat.currentReasoningEffort.value).toBe('high')
    await flushPromises()
    expect(mocks.setSoloSessionReasoningEffort).toHaveBeenCalledTimes(1)
    resolveFirst(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'medium' }))
    expect(await first).toBe(true)
    await flushPromises()
    expect(mocks.setSoloSessionReasoningEffort.mock.calls.map(call => call[1])).toEqual(['medium', 'high'])
    expect(chat.currentReasoningEffort.value).toBe('high')
    ws.emit({ type: 'session', event: 'model', currentModelId: 'aux', reasoningEffort: 'medium' })
    expect(chat.currentReasoningEffort.value).toBe('high')
    rejectSecond(Object.assign(new Error('unsupported effort'), { code: 'reasoning_effort_unavailable' }))
    expect(await second).toBe(false)
    expect(chat.currentReasoningEffort.value).toBe('medium')
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.actionError.value).not.toBe('')
    app.unmount()
  })

  it('queues effort writes after model writes without losing the latest optimistic choice', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    let resolveModel!: (value: ReturnType<typeof session>) => void
    mocks.setSoloSessionModel.mockImplementationOnce(() => new Promise(done => { resolveModel = done }))
    mocks.setSoloSessionReasoningEffort.mockResolvedValueOnce(session({ currentModelSet: true, currentModelId: 'new', reasoningEffort: 'high', reasoningEfforts: ['high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    const modelRequest = chat.setCurrentModel('new')
    const effortRequest = chat.setCurrentReasoningEffort('high')
    expect(chat.currentModelId.value).toBe('new')
    expect(chat.modelChangePending.value).toBe(true)
    expect(chat.session.value?.reasoningEfforts).toEqual([])
    await flushPromises()
    expect(mocks.setSoloSessionReasoningEffort).not.toHaveBeenCalled()
    resolveModel(session({ currentModelSet: true, currentModelId: 'new', reasoningEffort: 'low', reasoningEfforts: ['high'] }))
    expect(await modelRequest).toBe(true)
    expect(await effortRequest).toBe(true)
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentModelId.value).toBe('new')
    expect(chat.modelChangePending.value).toBe(false)
    app.unmount()
  })

  it('writes the new model highest effort when a switch clears the saved level', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    mocks.setSoloSessionModel.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'gemini-4-argon', reasoningEffort: '', reasoningEfforts: ['low', 'medium', 'high'] }))
    mocks.setSoloSessionReasoningEffort.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'gemini-4-argon', reasoningEffort: 'high', reasoningEfforts: ['low', 'medium', 'high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('gemini-4-argon')).toBe(true)
    expect(mocks.setSoloSessionModel).toHaveBeenCalledWith('s1', 'gemini-4-argon')
    expect(mocks.setSoloSessionReasoningEffort).toHaveBeenCalledWith('s1', 'high')
    expect(chat.currentReasoningEffort.value).toBe('high')
    app.unmount()
  })

  it('does not raise a lower effort that the new model still accepts', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium', 'high'] }))
    mocks.setSoloSessionModel.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'gemini-4-argon', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium', 'high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('gemini-4-argon')).toBe(true)
    expect(mocks.setSoloSessionReasoningEffort).not.toHaveBeenCalled()
    expect(chat.currentReasoningEffort.value).toBe('low')
    app.unmount()
  })

  it.each([false, true])('ignores an old session effort response after navigation (failure: %s)', async (fails) => {
    mocks.getSoloSession.mockResolvedValueOnce(session({ reasoningEffort: 'low' }))
      .mockResolvedValueOnce(session({ id: 's2', reasoningEffort: 'medium' }))
    let resolve!: (value: ReturnType<typeof session>) => void
    let reject!: (error: Error) => void
    mocks.setSoloSessionReasoningEffort.mockImplementationOnce(() => new Promise((done, fail) => { resolve = done; reject = fail }))
    const { chat, app, id } = mountChat()
    await flushPromises()
    const pending = chat.setCurrentReasoningEffort('high')
    await flushPromises()
    id.value = 's2'
    await flushPromises()
    if (fails) reject(new Error('old request failed'))
    else resolve(session({ reasoningEffort: 'high' }))
    expect(await pending).toBe(false)
    expect(chat.session.value?.id).toBe('s2')
    expect(chat.currentReasoningEffort.value).toBe('medium')
    expect(chat.actionError.value).toBe('')
    app.unmount()
  })

  it('keeps a runtime effort rollback authoritative over a late HTTP response', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'low' }))
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.setSoloSessionReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    const pending = chat.setCurrentReasoningEffort('high')
    await flushPromises()
    ws.emit({ type: 'session', event: 'model', currentModelId: 'aux', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium'], modelNotice: 'model_switch_failed', error: 'switch rolled back' })
    expect(chat.currentReasoningEffort.value).toBe('low')
    resolve(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'high' }))
    expect(await pending).toBe(false)
    expect(chat.currentReasoningEffort.value).toBe('low')
    expect(chat.session.value?.reasoningEfforts).toEqual(['low', 'medium'])
    expect(chat.actionError.value).not.toBe('')
    app.unmount()
  })

  it('applies effort-only WebSocket updates without changing the model', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'aux', reasoningEffort: 'low' }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'model', reasoningEffort: 'high', reasoningEfforts: ['low', 'high'] })
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.currentReasoningEffort.value).toBe('high')
    app.unmount()
  })

  it('writes a second turn and output that arrives before turn_begin', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()

    ws.emit({ type: 'session', event: 'turn_begin', seq: 1, item: { id: 'q1', text: 'first', images: [] } })
    ws.emit({ ...acp('One'), seq: 2 })
    ws.emit({ type: 'session', event: 'turn_done', seq: 3 })
    expect(chat.turns.value[1]!.text).toBe('One')
    expect(chat.turns.value[1]!.streaming).toBe(false)

    ws.emit({ type: 'session', event: 'queue_state', seq: 4, busy: true, items: [{ id: 'q2', text: 'second', images: [] }] })
    ws.emit({ ...acp('Two'), seq: 5 })
    expect(chat.turns.value.some((t) => t.id === 'live:q2' && t.text === 'Two' && t.streaming)).toBe(true)
    expect(chat.turns.value.filter((t) => t.text === 'Two')).toHaveLength(1)

    ws.emit({ type: 'session', event: 'turn_begin', seq: 6, item: { id: 'q2', text: 'second', images: [] } })
    expect(chat.turns.value.find((t) => t.id === 'live:q2')!.text).toBe('Two')
    app.unmount()
  })

  it('replays turn_begin when the subscription snapshot has the same sequence', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()

    // 订阅快照复用最新真实事件的 seq，不能因此吞掉随后的真实回放开场帧。
    const item = { id: 'q1', text: '刚发送的消息', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', seq: 7, busy: true, items: [], activeItem: item })
    ws.emit({ type: 'session', event: 'turn_begin', seq: 7, item, userMsgId: 'q1' })
    ws.emit({ type: 'session', event: 'turn_begin', seq: 7, item, userMsgId: 'q1' })

    expect(chat.turns.value.map((turn) => turn.id)).toEqual(['u:q1', 'live:q1'])
    expect(chat.turns.value[0]!.text).toBe('刚发送的消息')
    app.unmount()
  })

  it('replays the opening frame when a disconnect follows its same-sequence snapshot', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()

    const item = { id: 'q1', text: '断线前发送的消息', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', seq: 7, busy: true, items: [], activeItem: item })
    // 快照可以推进缺口检测高水位，但同 seq 开场未处理，不能进入重连确认游标。
    ws.onclose?.()
    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    expect(again).not.toBe(ws)
    expect(again.url).not.toContain('after=')
    again.open()
    await flushPromises()

    // 与服务端一致：快照照常发送，回放只包含 seq > after 的真实帧。
    const after = Number(new URL(again.url).searchParams.get('after') ?? -1)
    again.emit({ type: 'session', event: 'queue_state', seq: 7, busy: true, items: [], activeItem: item })
    if (7 > after) again.emit({ type: 'session', event: 'turn_begin', seq: 7, item, userMsgId: 'q1' })
    again.emit({ ...acp('回复'), seq: 8 })

    expect(chat.turns.value.map((turn) => turn.id)).toEqual(['u:q1', 'live:q1'])
    expect(chat.turns.value[0]!.text).toBe('断线前发送的消息')
    expect(chat.turns.value[1]!.text).toBe('回复')
    vi.useRealTimers()
    app.unmount()
  })

  it('resumes unacknowledged replay across legal KeepNone sequence holes', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()

    const item = { id: 'q1', text: '跨空洞恢复', images: [] }
    ws.emit({ type: 'session', event: 'queue_state', seq: 5, busy: true, items: [], activeItem: item })
    ws.emit({ type: 'session', event: 'turn_begin', seq: 2, item, userMsgId: 'q1' })
    // seq 3 是不进入回放的 KeepNone 帧；确认游标只能到已处理的 seq 2。
    ws.onclose?.()
    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    expect(again.url).toContain('after=2')
    again.open()
    await flushPromises()

    const after = Number(new URL(again.url).searchParams.get('after') ?? -1)
    again.emit({ type: 'session', event: 'queue_state', seq: 5, busy: true, items: [], activeItem: item })
    const replay = [
      { type: 'session', event: 'phase', seq: 4, phase: 'running' },
      { ...acp('完整恢复'), seq: 5 },
    ]
    for (const frame of replay) {
      if (frame.seq > after) again.emit(frame)
    }

    expect(chat.turns.value.map((turn) => turn.id)).toEqual(['u:q1', 'live:q1'])
    expect(chat.turns.value[1]!.text).toBe('完整恢复')
    expect(chat.phase.value).toBe('running')
    expect(FakeSocket.all).toHaveLength(2)
    vi.useRealTimers()
    app.unmount()
  })

  it('restores KeepNone session and model state from the subscribe snapshot', async () => {
    let releaseStale: (row: ReturnType<typeof session>) => void = () => {}
    mocks.getSoloSession
      .mockResolvedValueOnce(session({ status: 'running', currentModelSet: true, currentModelId: 'old' }))
      .mockImplementationOnce(() => new Promise((resolve) => { releaseStale = resolve }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    ws.emit({
      type: 'session',
      event: 'queue_state',
      busy: false,
      items: [],
      status: 'closed',
      error: '会话已关闭',
      sandboxId: 9,
      currentModelId: 'model-b',
      currentModelSet: true,
      reasoningEffort: 'high',
      modelNotice: 'rolled',
    })
    await flushPromises()
    expect(chat.session.value?.status).toBe('closed')
    expect(chat.session.value?.error).toBe('会话已关闭')
    expect(chat.session.value?.sandboxId).toBe(9)
    expect(chat.session.value?.currentModelId).toBe('model-b')
    expect(chat.session.value?.currentModelSet).toBe(true)
    expect(chat.session.value?.reasoningEffort).toBe('high')
    expect(chat.session.value?.modelNotice).toBe('rolled')
    expect(mocks.getSoloSession).toHaveBeenCalledTimes(2)
    releaseStale(session({ status: 'running', currentModelSet: true, currentModelId: 'old' }))
    await flushPromises()
    expect(chat.session.value?.status).toBe('closed')
    expect(chat.session.value?.error).toBe('会话已关闭')
    expect(chat.session.value?.sandboxId).toBe(9)
    expect(chat.session.value?.currentModelId).toBe('model-b')
    expect(chat.session.value?.currentModelSet).toBe(true)
    expect(chat.session.value?.reasoningEffort).toBe('high')
    expect(chat.session.value?.modelNotice).toBe('rolled')
    app.unmount()
  })

  it('reconnects after the socket closes and does not draw the same frame twice', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: 3, revision: 2, item: { id: 'q1', text: 'hi', images: [] } })
    ws.emit({ ...acp('Hello'), seq: 2 })
    expect(chat.turns.value[1]!.text).toBe('Hello')

    ws.onclose?.()
    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    expect(again).not.toBe(ws)
    expect(again.url).toContain('after=2')
    again.open()
    await flushPromises()
    again.emit({ type: 'session', event: 'queue_state', seq: 2, sessionGeneration: 3, revision: 2, busy: true, items: [], activeItem: { id: 'q1', text: 'hi', images: [] } })
    again.emit({ ...acp('Hello'), seq: 2 })
    again.emit({ ...acp('!'), seq: 3 })
    expect(chat.turns.value.find((t) => t.id === 'live:q1')!.text).toBe('Hello!')
    vi.useRealTimers()
    app.unmount()
  })

  it.each(['ok', 'failed', 'stopped'])('finishes a disconnected stream before reconnect when history is %s and the server is idle', async status => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'ask' } })
    ws.emit(acp('initial fragment'))
    mocks.listSoloMessages.mockResolvedValue([
      { id: 'q1', role: 'user', content: 'ask' },
      { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: 'initial fragment and full answer', status },
    ])
    await chat.retryHistory()
    expect(chat.turns.value[1]).toMatchObject({ text: 'initial fragment', streaming: true })
    mocks.getSoloSession.mockClear()
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ text: 'initial fragment and full answer', streaming: false })
    expect(chat.busy.value).toBe(false)
    expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
    await chat.retryHistory()
    expect(mocks.getSoloSession).toHaveBeenCalledOnce()
    app.unmount()
  })

  async function openWithQueuedSend() {
    const { chat, app, ws } = await openChat()
    const activeItem = { id: 'q1', text: 'ask' }
    const next = { id: 'q2', text: 'next' }
    ws.emit({ type: 'session', event: 'turn_begin', item: activeItem })
    ws.emit(acp('first'))
    mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
    await chat.send(next.text)
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [next] })
    expect(chat.queued.value.map(item => item.id)).toEqual([next.id])
    const history = [
      { id: activeItem.id, role: 'user', content: activeItem.text },
      { id: 'reply:q1', turnId: activeItem.id, role: 'assistant', content: 'first complete', status: 'ok' },
    ]
    mocks.getSoloSession.mockClear()
    mocks.listSoloMessages.mockClear().mockResolvedValue(history)
    return { chat, app, ws, history }
  }

  it.each(['completed', 'withdrawn'])('checks fresh history after idle before clearing a disconnected queue (%s)', async outcome => {
    const { chat, app, ws, history } = await openWithQueuedSend()
    const final = outcome === 'completed' ? [
      ...history,
      { id: 'q2', role: 'user', content: 'next' },
      { id: 'reply:q2', role: 'assistant', turnId: 'q2', content: 'another answer', status: 'ok' },
    ] : history
    mocks.listSoloMessages.mockResolvedValueOnce(history).mockResolvedValue(final)
    ws.onclose?.()
    await flushPromises()
    expect(mocks.getSoloSession).toHaveBeenCalledOnce()
    expect(mocks.listSoloMessages).toHaveBeenCalledTimes(2)
    expect(chat.turns.value.map(row => row.text)).toEqual(final.map(row => row.content))
    expect(chat.queued.value).toEqual([])
    expect(chat.busy.value).toBe(false)
    expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
    app.unmount()
  })

  it.each(['withdrawn', 'unconfirmed', 'workflow pending', 'workflow removed', 'legacy'])(
    'checks a send disconnected before its first queue snapshot (%s)', async state => {
      const workflow = state.startsWith('workflow') || state === 'legacy'
      const { chat, app, ws } = await openChat(workflow ? () => '12' : undefined)
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'ask' } })
      ws.emit(acp('first'))
      if (state !== 'unconfirmed') mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'q2' })
      await chat.send('next')
      mocks.listSoloMessages.mockResolvedValue([
        { id: 'q1', role: 'user', content: 'ask' },
        { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: 'first complete', status: 'ok' },
      ])
      if (workflow && state !== 'legacy') {
        mocks.getSoloSession.mockResolvedValue(session({ workflowPendingIds: state === 'workflow pending' ? ['q2'] : [] }))
      }
      ws.onclose?.()
      await flushPromises()
      const removed = state === 'withdrawn' || state === 'workflow removed'
      expect(chat.queued.value.map(item => item.text)).toEqual(removed ? [] : ['next'])
      expect(chat.turns.value[1]?.text).toBe(removed ? 'first complete' : 'first')
      expect(chat.busy.value).toBe(!removed)
      app.unmount()
    },
  )

  it.each(['waiting', 'unavailable', 'history failed', 'new send'])('keeps an unverified disconnected queue (%s)', async reason => {
    const { chat, app, ws, history } = await openWithQueuedSend()
    if (reason === 'waiting') mocks.getSoloSession.mockResolvedValueOnce(session({ waiting: 1 }))
    if (reason === 'unavailable') mocks.getSoloSession.mockRejectedValueOnce(new Error('offline'))
    if (reason === 'history failed') mocks.listSoloMessages.mockResolvedValueOnce(history).mockRejectedValueOnce(new Error('offline'))
    if (reason === 'new send') mocks.listSoloMessages.mockResolvedValueOnce(history).mockImplementationOnce(async () => {
      await chat.send('later')
      return history
    })
    ws.onclose?.()
    await flushPromises()
    expect(mocks.getSoloSession).toHaveBeenCalledOnce()
    expect(chat.turns.value[1]).toMatchObject({ text: 'first', streaming: true })
    expect(chat.queued.value.map(item => item.text)).toEqual(reason === 'new send' ? ['next', 'later'] : ['next'])
    expect(chat.busy.value).toBe(true)
    app.unmount()
  })

  describe('disconnect with a server queue', () => {
    const first = { id: 'q1', text: 'first', images: [] }
    const next = { id: 'q2', text: 'second', images: [] }
    const completed = [
      { id: first.id, role: 'user', content: first.text },
      { id: 'reply:q1', turnId: first.id, role: 'assistant', content: 'first complete', status: 'ok' },
    ]

    async function streamingWithQueue() {
      const context = await openChat()
      const { ws } = context
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [next] })
      ws.emit(acp('first'))
      mocks.getSoloSession.mockClear()
      mocks.listSoloMessages.mockClear().mockResolvedValue(completed)
      return context
    }

    it.each(['streaming', 'turn_done', 'error'])('rechecks a missed withdrawal on busy resubscribe (first turn: %s)', async state => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        const snapshot = { type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [], echoesClientMessageId: true }
        ws.emit({ ...snapshot, seq: 1 })
        ws.emit({ ...acp('first'), seq: 2 })
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id, admission: 'queue' })
        await chat.send(next.text)
        // The socket missed both the enqueue and another viewer's removal.
        // Neither frame replays, and the original receipt timer has elapsed.
        mocks.listSoloMessages.mockResolvedValue([completed[0]])
        mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
        ws.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all[1]!
        again.open()
        again.emit({ ...snapshot, seq: 4 })
        await flushPromises()
        if (state !== 'streaming') {
          mocks.listSoloMessages.mockResolvedValue(completed)
          again.emit({ type: 'session', event: state, userMsgId: first.id, seq: 5, busy: false, waiting: 0, items: [] })
          await flushPromises()
        }
        expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
        mocks.getSoloSession.mockResolvedValue(session({ busy: state === 'streaming', turnStates: { [next.id]: 'absent' } }))
        await vi.advanceTimersByTimeAsync(1100)
        expect(mocks.getSoloSession).toHaveBeenLastCalledWith('s1', expect.anything(), [next.id])
        expect(chat.queued.value).toEqual([])
        expect(chat.busy.value).toBe(state === 'streaming')
        expect(chat.session.value).toMatchObject({ busy: state === 'streaming', waiting: 0 })
        if (state === 'streaming') {
          expect(chat.confirmedActiveId.value).toBe(first.id)
          expect(chat.turns.value[1]).toMatchObject({ text: 'first', streaming: true })
        } else expect(chat.turns.value.map(row => row.text)).toEqual(['first', 'first complete'])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('replaces an in-flight receipt check on a busy queue update and keeps unverified receipts', async () => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        const snapshot = { type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [] }
        ws.emit(snapshot)
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id, admission: 'queue' })
        await chat.send(next.text)
        mocks.getSoloSession.mockReturnValueOnce(new Promise(() => {}))
        await vi.advanceTimersByTimeAsync(1100)
        const signal = mocks.getSoloSession.mock.calls.at(-1)![1] as AbortSignal
        ws.emit(snapshot)
        expect(signal.aborted).toBe(true)
        mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true, turnStates: {} }))
        await vi.advanceTimersByTimeAsync(1100)
        expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
        mocks.getSoloSession.mockReturnValueOnce(new Promise(() => {}))
        await vi.advanceTimersByTimeAsync(2100)
        const retry = mocks.getSoloSession.mock.calls.at(-1)![1] as AbortSignal
        expect(retry.aborted).toBe(false)
        ws.onclose?.()
        expect(retry.aborted).toBe(true)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([true, false])('keeps the session busy for a server waiter after turn_done (legacy: %s)', async legacy => {
      const { chat, app, ws } = await streamingWithQueue()
      ws.emit({ type: 'session', event: 'turn_done', ...(legacy ? {} : { busy: false, waiting: 1, items: [next] }) })
      await flushPromises()
      expect(chat.queued.value).toEqual([next])
      expect(chat.busy.value).toBe(true)
      expect(chat.session.value).toMatchObject({ busy: true, waiting: 1 })
      app.unmount()
    })

    it.each(['turn_done', 'error'])('reconciles a queue disconnected between %s and the next turn', async event => {
      const { chat, app, ws } = await streamingWithQueue()
      ws.emit({ type: 'session', event, busy: true, items: [next], waiting: 1 })
      ws.onclose?.()
      await flushPromises()
      expect(chat.queued.value).toEqual([])
      expect(chat.busy.value).toBe(false)
      expect(mocks.getSoloSession).toHaveBeenCalledOnce()
      app.unmount()
    })

    function pagedHistory(count: number, beforeOlder?: () => void) {
      const items = Array.from({ length: count }, (_, i) => ({ id: 'other' + i, text: 'next' + i }))
      const history = [...completed, ...items.flatMap(item => [
        { id: item.id, role: 'user', content: item.text },
        { id: 'reply:' + item.id, turnId: item.id, role: 'assistant', content: item.text + ' complete', status: 'ok' },
      ])]
      mocks.listSoloMessagePage.mockImplementation(async (_id: string, limit: number, cursor?: string) => {
        if (cursor) beforeOlder?.()
        const end = cursor ? history.findIndex(row => row.id === cursor) : history.length
        return { messages: history.slice(Math.max(end - limit, 0), end), hasMore: end > limit }
      })
      return { history, items }
    }

    it.each([9, 10, 20])('finds the original stream after %i later replies while offline', async count => {
      const { chat, app, ws } = await openChat()
      const { history, items } = pagedHistory(count)
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: first, items: items.slice(0, 16) })
      ws.emit(acp('first'))
      ws.onclose?.()
      await flushPromises()
      expect(chat.queued.value).toEqual([])
      expect(chat.busy.value).toBe(false)
      expect(chat.turns.value.map(row => row.text)).toEqual(history.map(row => row.content))
      app.unmount()
    })

    it.each(['offline read stalled', 'offline read failed', 'still busy', 'next turn', 'cursor failed', 'between turns'])('reconnects past the first page of a local stream (%s)', async mode => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: first.id })
        await chat.send(first.text)
        const activeItem = { ...first, clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId }
        let olderReads = 0
        const { history, items } = pagedHistory(10, () => {
          olderReads++
          if (mode === 'cursor failed' && olderReads === 1) throw new Error('offline')
        })
        ws.emit({ type: 'session', event: 'turn_begin', item: activeItem })
        ws.emit(acp('first'))
        ws.emit({ type: 'session', event: 'queue_state', activeItem, busy: true, items })

        if (mode === 'between turns') ws.emit({ type: 'session', event: 'turn_done', items, busy: true })
        if (mode === 'offline read stalled') mocks.listSoloMessagePage.mockReturnValueOnce(new Promise(() => {}))
        else if (mode === 'offline read failed') mocks.listSoloMessagePage.mockRejectedValueOnce(new Error('offline'))
        else mocks.getSoloSession.mockResolvedValueOnce(session({ busy: true }))
        ws.onclose?.()
        await flushPromises()
        const pending = mocks.listSoloMessagePage.mock.calls.at(-1)![3] as AbortSignal
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        const running = mode === 'next turn'
        again.open()
        again.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: running, activeItem: running ? next : undefined, items: [] })
        if (running) {
          again.emit(acp('second answer'))
          // Neither a new history request nor a superseded one can block replay.
          expect(chat.turns.value.at(-1)?.text).toBe('second answer')
        }
        await flushPromises()

        if (mode === 'cursor failed') {
          await vi.advanceTimersByTimeAsync(2500)
          expect(olderReads).toBe(2)
        }
        if (mode === 'offline read stalled') expect(pending.aborted).toBe(true)
        expect(chat.link.value).toBe('open')
        expect(chat.busy.value).toBe(running)
        expect(chat.queued.value).toEqual([])
        const expected = history.map(row => row.content)
        if (running) expected.push(next.text, 'second answer')
        expect(chat.turns.value.map(row => row.text)).toEqual(expected)
        expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('never looks for an unconfirmed send in older pages on reconnect', async () => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        await chat.send('unconfirmed')
        const older = vi.fn()
        pagedHistory(10, older)
        ws.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        again.open()
        again.emit({ type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] })
        await flushPromises()
        expect(older).not.toHaveBeenCalled()
        expect(chat.queued.value).toMatchObject([{ text: 'unconfirmed', local: true }])
        expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['missing reply', 'stalled cursor', 'read error'])('keeps a stream across an unverified history gap (%s)', async reason => {
      const { chat, app, ws } = await streamingWithQueue()
      const page = { messages: [{ id: next.id, role: 'user', content: next.text }], hasMore: true }
      mocks.listSoloMessagePage.mockClear().mockImplementation(async (_id: string, _limit: number, cursor?: string) => {
        if (!cursor || reason === 'stalled cursor') return page
        if (reason === 'read error') throw new Error('offline')
        return { messages: [completed[0]], hasMore: false }
      })
      ws.onclose?.()
      await flushPromises()
      expect(mocks.listSoloMessagePage).toHaveBeenCalledTimes(3)
      expect(chat.queued.value).toEqual([next])
      expect(chat.busy.value).toBe(true)
      expect(chat.turns.value.filter(row => row.id === 'u:q2')).toHaveLength(1)
      expect(chat.turns.value.find(row => row.turnId === first.id)).toMatchObject({ text: 'first', streaming: true })
      app.unmount()
    })

    it.each(['completed', 'withdrawn'])('checks fresh history before retiring a %s item', async outcome => {
      const { chat, app, ws } = await streamingWithQueue()
      const history = outcome === 'withdrawn' ? completed : [
        ...completed,
        { id: next.id, role: 'user', content: next.text },
        { id: 'reply:q2', turnId: next.id, role: 'assistant', content: 'second complete', status: 'ok' },
      ]
      // The initial history can predate the queued turn finishing.
      mocks.listSoloMessages.mockResolvedValueOnce(completed).mockResolvedValue(history)
      ws.onclose?.()
      await flushPromises()
      expect(chat.link.value).toBe('reconnecting')
      expect(chat.turns.value.map(row => row.text)).toEqual(history.map(row => row.content))
      expect(chat.turns.value.some(row => row.streaming)).toBe(false)
      expect(chat.queued.value).toEqual([])
      expect(chat.busy.value).toBe(false)
      expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      expect(mocks.listSoloMessages).toHaveBeenCalledTimes(2)
      await chat.retryHistory()
      expect(mocks.getSoloSession).toHaveBeenCalledOnce()
      app.unmount()
    })

    it.each(['withdrawn', 'completed', 'unconfirmed'])('checks a send disconnected before its first queue snapshot (%s)', async outcome => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: first })
      ws.emit(acp('first'))
      if (outcome !== 'unconfirmed') mocks.sendSoloTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
      await chat.send(next.text)
      expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
      const history = outcome === 'completed' ? [
        ...completed,
        { id: next.id, role: 'user', content: next.text },
        { id: 'reply:q2', turnId: next.id, role: 'assistant', content: 'second complete', status: 'ok' },
      ] : completed
      mocks.getSoloSession.mockClear()
      mocks.listSoloMessages.mockResolvedValueOnce(completed).mockResolvedValue(history)
      ws.onclose?.()
      await flushPromises()
      const pending = outcome === 'unconfirmed'
      expect(chat.queued.value.map(row => row.text)).toEqual(pending ? [next.text] : [])
      expect(chat.turns.value.map(row => row.text)).toEqual(pending ? [first.text, 'first'] : history.map(row => row.content))
      expect(chat.busy.value).toBe(pending)
      expect(mocks.getSoloSession).toHaveBeenCalledTimes(pending ? 0 : 1)
      expect(mocks.sendSoloTurn).toHaveBeenCalledOnce()
      app.unmount()
    })

    it('retires a withdrawn local send already acknowledged by the queue even if HTTP returns last', async () => {
      const { chat, app, ws } = await streamingWithQueue()
      let accept!: () => void
      mocks.sendSoloTurn.mockReturnValueOnce(new Promise(resolve => {
        accept = () => resolve({ waiting: 2, userMsgId: 'q3' })
      }))
      const sending = chat.send('third')
      const third = { id: 'q3', text: 'third', clientMessageId: mocks.sendSoloTurn.mock.calls[0]![1].clientMessageId }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [next, third] })
      expect(chat.queued.value.map(row => row.id)).toEqual(['q2', 'q3'])
      mocks.listSoloMessages.mockResolvedValue([
        ...completed,
        { id: next.id, role: 'user', content: next.text },
        { id: 'reply:q2', turnId: next.id, role: 'assistant', content: 'second complete', status: 'ok' },
      ])
      ws.onclose?.()
      await flushPromises()
      accept()
      expect(await sending).toBe(true)
      expect(chat.queued.value).toEqual([])
      expect(chat.turns.value.map(row => row.text)).toEqual(['first', 'first complete', 'second', 'second complete'])
      expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      app.unmount()
    })

    it.each(['busy', 'waiting', 'unavailable', 'history failed', 'local send'])('retains unverified queue entries (%s)', async reason => {
      const { chat, app, ws } = await streamingWithQueue()
      if (reason === 'busy') mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
      if (reason === 'waiting') mocks.getSoloSession.mockResolvedValue(session({ waiting: 1 }))
      if (reason === 'unavailable') mocks.getSoloSession.mockRejectedValue(new Error('offline'))
      if (reason === 'history failed') mocks.listSoloMessages.mockResolvedValueOnce(completed).mockRejectedValueOnce(new Error('offline'))
      if (reason === 'local send') await chat.send('pending')
      ws.onclose?.()
      await flushPromises()
      expect(chat.turns.value[1]).toMatchObject({ text: 'first', streaming: true })
      expect(chat.queued.value.map(row => row.text)).toEqual(reason === 'local send' ? ['second', 'pending'] : ['second'])
      expect(chat.busy.value).toBe(true)
      expect(mocks.getSoloSession).toHaveBeenCalledTimes(reason === 'local send' ? 0 : 1)
      expect(mocks.listSoloMessages).toHaveBeenCalledTimes(reason === 'history failed' ? 2 : 1)
      if (reason === 'history failed') {
        await chat.retryHistory()
        await flushPromises()
        expect(chat.queued.value).toEqual([])
        expect(chat.busy.value).toBe(false)
      }
      app.unmount()
    })

    it.each(['history', 'snapshot'])('replays the next turn despite a stalled post-idle read (%s first)', async firstResponse => {
      vi.useFakeTimers()
      const { chat, app, ws } = await streamingWithQueue()
      try {
        mocks.listSoloMessages.mockResolvedValueOnce(completed).mockImplementationOnce(() => new Promise(() => {}))
        ws.onclose?.()
        await flushPromises()
        const pending = mocks.listSoloMessagePage.mock.calls.at(-1)![3] as AbortSignal
        expect(pending.aborted).toBe(false)
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
        let release!: (page: typeof completed) => void
        if (firstResponse === 'snapshot') mocks.listSoloMessages.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        again.open()
        if (firstResponse === 'history') await flushPromises()
        again.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: { id: 'q3', text: 'third' }, items: [] })
        again.emit(acp('third answer'))
        await flushPromises()
        if (firstResponse === 'snapshot') {
          expect(chat.turns.value.at(-1)?.text).toBe('third answer')
          release(completed)
          await flushPromises()
        }
        expect(chat.turns.value.map(row => row.text)).toEqual(['first', 'first complete', 'third', 'third answer'])
        expect(chat.queued.value).toEqual([])
        expect(pending.aborted).toBe(true)
        expect(mocks.listSoloMessages).toHaveBeenCalledTimes(3)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['send', 'reconnect'])('ignores a delayed post-idle history read after a new %s', async change => {
      vi.useFakeTimers()
      const { chat, app, ws } = await streamingWithQueue()
      try {
        let release!: (messages: typeof completed) => void
        mocks.listSoloMessages.mockResolvedValueOnce(completed).mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        ws.onclose?.()
        await flushPromises()
        expect(mocks.listSoloMessages).toHaveBeenCalledTimes(2)
        expect(chat.queued.value).toEqual([next])
        if (change === 'send') await chat.send('pending')
        else {
          await vi.advanceTimersByTimeAsync(1500)
          const again = FakeSocket.all.at(-1)!
          again.open()
          again.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [{ ...next, text: 'updated' }] })
          again.emit(acp(' more'))
        }
        release(completed)
        await flushPromises()
        expect(chat.turns.value[1]).toMatchObject({ text: change === 'send' ? 'first' : 'first more', streaming: true })
        expect(chat.queued.value.map(row => row.text)).toEqual(change === 'send' ? ['second', 'pending'] : ['updated'])
        expect(chat.busy.value).toBe(true)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })
  })

  it.each(['short', 'delivery', 'other', 'busy', 'unavailable'])('keeps disconnected output if completion is not proven (%s)', async reason => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'ask' } })
    ws.emit(acp('live text'))
    const reply = { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: 'live text plus more', status: 'ok' }
    if (reason === 'short') reply.content = 'live'
    if (reason === 'delivery') reply.status = ''
    if (reason === 'other') reply.turnId = 'other'
    if (reason === 'busy') mocks.getSoloSession.mockResolvedValue(session({ busy: true }))
    if (reason === 'unavailable') mocks.getSoloSession.mockRejectedValue(new Error('offline'))
    mocks.listSoloMessages.mockResolvedValue([{ id: 'q1', role: 'user', content: 'ask' }, reply])
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ text: 'live text', streaming: true })
    expect(chat.busy.value).toBe(true)
    app.unmount()
  })

  it.each(['send', 'reconnect'])('ignores a delayed idle check after a new %s', async change => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      const item = { id: 'q1', text: 'ask' }
      ws.emit({ type: 'session', event: 'turn_begin', item })
      ws.emit(acp('first'))
      mocks.listSoloMessages.mockResolvedValue([
        { id: item.id, role: 'user', content: item.text },
        { id: 'reply:q1', turnId: item.id, role: 'assistant', content: 'first complete', status: 'ok' },
      ])
      let resolve!: (row: ReturnType<typeof session>) => void
      mocks.getSoloSession.mockReturnValueOnce(new Promise(done => { resolve = done }))
      ws.onclose?.()
      await flushPromises()
      if (change === 'send') {
        await chat.send('next task')
        expect(chat.queued.value).toHaveLength(1)
      } else {
        await vi.advanceTimersByTimeAsync(1500)
        const next = FakeSocket.all.at(-1)!
        next.open()
        await flushPromises()
        next.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: item, items: [] })
        next.emit(acp(' more'))
      }
      resolve(session())
      await flushPromises()
      expect(chat.turns.value[1]).toMatchObject({ text: change === 'send' ? 'first' : 'first more', streaming: true })
      expect(chat.busy.value).toBe(true)
      expect(chat.session.value?.busy).toBe(true)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('keeps an in-progress file delivery until an explicit terminal reply arrives during disconnection', async () => {
    const { chat, app, ws } = await openChat()
    const file = { artifactId: 'report', revision: 1, name: 'one.pdf', kind: 'file' }
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'ask' } })
    const user = { id: 'q1', role: 'user', content: 'ask' }
    const delivery = { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: '', files: [file] }
    mocks.listSoloMessages.mockResolvedValue([user, delivery])
    mocks.getSoloSession.mockClear()
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ streaming: true, files: [file] })
    expect(mocks.getSoloSession).not.toHaveBeenCalled()
    mocks.listSoloMessages.mockResolvedValue([user, { ...delivery, status: 'ok' }])
    await chat.retryHistory()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ streaming: false, files: [file] })
    expect(chat.busy.value).toBe(false)
    app.unmount()
  })

  it('settles a missing terminal frame from persisted history after reconnect idle', async () => {
    vi.useFakeTimers()
    mocks.listSoloMessages.mockResolvedValueOnce([])
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', seq: 1, item: { id: 'q1', text: 'hi', images: [] } })
    ws.emit({ ...acp('partial'), seq: 2 })
    expect(chat.turns.value[1]?.streaming).toBe(true)

    mocks.listSoloMessages.mockResolvedValue([
      { id: 'q1', sessionId: 's1', role: 'user', content: 'hi', createdAt: '' },
      { id: 'a1', sessionId: 's1', role: 'assistant', content: 'final reply', status: 'ok', createdAt: '' },
    ])
    // The server closes an undeliverable subscription; no later seq or done arrives.
    ws.onclose?.()
    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    again.open()
    await flushPromises()
    again.emit({ type: 'session', event: 'queue_state', seq: 2, busy: false, items: [] })
    await flushPromises()

    expect(chat.turns.value.map((turn) => turn.id)).toEqual(['u:q1', 'a:a1'])
    expect(chat.turns.value[1]?.text).toBe('final reply')
    expect(chat.turns.value.some((turn) => turn.streaming)).toBe(false)
    expect(chat.busy.value).toBe(false)
    vi.useRealTimers()
    app.unmount()
  })

  it('fills a sequence hole by replaying after the last frame', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', seq: 1, item: { id: 'q1', text: 'hi', images: [] } })
    ws.emit({ ...acp('A'), seq: 2 })
    ws.emit({ ...acp('SKIP'), seq: 5 })
    expect(chat.turns.value[1]!.text).toBe('A')

    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    expect(again.url).toContain('after=2')
    again.open()
    await flushPromises()
    // 重连快照先到且只推高水位，不能把它自身当成需要重连的序号缺口。
    again.emit({ type: 'session', event: 'queue_state', seq: 5, busy: true, items: [], activeItem: { id: 'q1', text: 'hi', images: [] } })
    again.emit({ ...acp('B'), seq: 3 })
    again.emit({ ...acp('C'), seq: 4 })
    again.emit({ ...acp('D'), seq: 5 })
    expect(chat.turns.value.find((t) => t.id === 'live:q1')!.text).toBe('ABCD')
    expect(chat.turns.value.filter((t) => t.role === 'agent')).toHaveLength(1)
    vi.useRealTimers()
    app.unmount()
  })
  it('switches the same model through another group and restores the group on runtime rollback', async () => {
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex' }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    mocks.setSoloSessionModel.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode' }))
    const pending = chat.setCurrentModel(modelRouteValue('account-b', 'same/model'))
    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(await pending).toBe(true)
    expect(mocks.setSoloSessionModel).toHaveBeenCalledWith('s1', 'same/model', undefined, 'account-b')
    expect(chat.session.value?.backend).toBe('opencode')
    ws.emit({ type: 'session', event: 'model', currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex', modelNotice: 'model_switch_failed' })
    expect(chat.currentConfigurationId.value).toBe('account-a')
    expect(chat.session.value?.backend).toBe('codex')
    app.unmount()
  })

  it('allows a qualified model choice while initial history still blocks sending', async () => {
    let releaseHistory!: (messages: unknown[]) => void
    mocks.listSoloMessages.mockImplementationOnce(() => new Promise(resolve => { releaseHistory = resolve }))
    mocks.getSoloSession.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex' }))
    mocks.setSoloSessionModel.mockResolvedValue(session({ currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode' }))
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()

    expect(chat.canSend.value).toBe(false)
    expect(await chat.setCurrentModel(modelRouteValue('account-b', 'same/model'))).toBe(true)
    expect(mocks.setSoloSessionModel).toHaveBeenCalledWith('s1', 'same/model', undefined, 'account-b')
    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(chat.session.value?.backend).toBe('opencode')
    expect(await chat.send('continue')).toBe(false)
    expect(mocks.sendSoloTurn).not.toHaveBeenCalled()

    releaseHistory([])
    await flushPromises()
    expect(chat.canSend.value).toBe(true)
    expect(chat.currentConfigurationId.value).toBe('account-b')
    app.unmount()
  })

  it('keeps recorded reply execution and usage when the next-turn selection changes', async () => {
    const execution = { agentName: 'Original', backend: 'opencode', configurationId: 'old-group', modelId: 'old/model', startedAt: '2026-10-28T08:00:00Z' }
    const usage = { inputTokens: 0, outputTokens: 12, cacheReadTokens: 34, cacheWriteTokens: 0 }
    mocks.listSoloMessages.mockResolvedValue([{ id: 'old', sessionId: 's1', role: 'assistant', content: 'Recorded reply', createdAt: '2026-10-28T08:00:25Z', durationMs: 25000, execution, usage, usageByModel: { 'old/model': usage } }])
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    mocks.setSoloSessionModel.mockResolvedValue(session({ currentModelSet: true, currentConfigurationId: 'new-group', currentModelId: 'new/model', backend: 'codex' }))
    expect(await chat.setCurrentModel(modelRouteValue('new-group', 'new/model'))).toBe(true)
    expect(chat.turns.value[0]).toMatchObject({ execution, usage, durationMs: 25000, startedAt: execution.startedAt, usageByModel: { 'old/model': usage } })
    app.unmount()
  })

  it('retains an execution snapshot from the reconnect head before turn_begin is replayed', async () => {
    const execution = { agentName: 'Actual', backend: 'opencode', configurationId: 'recorded', modelId: 'recorded/model', startedAt: '2026-10-28T08:00:00Z' }
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'q1', activeItem: { id: 'q1', text: 'Continue' }, items: [], execution })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'Continue' } })
    const reply = () => chat.turns.value.find(turn => turn.id === 'live:q1')
    expect(reply()?.execution).toEqual(execution)
    expect(reply()?.startedAt).toBe(execution.startedAt)
    ws.emit({ type: 'session', event: 'execution', userMsgId: 'another-turn', execution: { ...execution, modelId: 'another/model' } })
    expect(reply()?.execution?.modelId).toBe('recorded/model')
    app.unmount()
  })

  it('keeps another tab’s qualified selection when an older metadata request finishes during a turn', async () => {
    const before = session({ currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex', reasoningEffort: 'low' })
    mocks.getSoloSession.mockResolvedValue(before)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.getSoloSession.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const background = chat.refreshSession()

    ws.emit({ type: 'session', event: 'model', currentModelSet: true, currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode', reasoningEffort: 'high', reasoningEfforts: ['low', 'high'], modelNotice: '', pendingChange: 'model' })
    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.busy.value).toBe(true)
    resolve(before)
    await background

    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(chat.currentModelId.value).toBe('same/model')
    expect(chat.session.value?.backend).toBe('opencode')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.busy.value).toBe(true)
    expect(mocks.setSoloSessionModel).not.toHaveBeenCalled()
    app.unmount()
  })

  it.each(['model', 'effort'] as const)('keeps the saved %s selection when its notification arrives during the current turn', async kind => {
    const before = session({ currentModelSet: true, currentModelId: 'aux', currentConfigurationId: 'account-a', reasoningEffort: 'low' })
    const saved = session({ ...before, ...(kind === 'model' ? { currentModelId: 'aux2' } : { reasoningEffort: 'high' }) })
    mocks.getSoloSession.mockResolvedValue(before)
    mocks.setSoloSessionModel.mockResolvedValue(saved)
    mocks.setSoloSessionReasoningEffort.mockResolvedValue(saved)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    expect(await (kind === 'model' ? chat.setCurrentModel('aux2') : chat.setCurrentReasoningEffort('high'))).toBe(true)

    ws.emit({ type: 'session', event: 'model', currentConfigurationId: saved.currentConfigurationId, currentModelId: saved.currentModelId, reasoningEffort: saved.reasoningEffort, pendingChange: kind })
    expect(chat.currentModelId.value).toBe(saved.currentModelId)
    expect(chat.currentReasoningEffort.value).toBe(saved.reasoningEffort)
    expect(chat.busy.value).toBe(true)
    ws.emit({ type: 'session', event: 'model', currentConfigurationId: saved.currentConfigurationId, currentModelId: saved.currentModelId, reasoningEffort: saved.reasoningEffort, pendingChange: '' })
    app.unmount()
  })

  describe('queue reorder and withdraw', () => {
    const qa = { id: 'qa', text: 'alpha', images: [] }
    const qb = { id: 'qb', text: 'beta', images: [] }
    const qc = { id: 'qc', text: 'gamma', images: [] }
    const shownIds = (chat: ReturnType<typeof useSoloChat>) => chat.displayQueued.value.map(row => row.id)
    function pending<T = unknown>() {
      let resolve!: (value: T) => void
      let reject!: (error: Error) => void
      const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail })
      return { promise, resolve, reject }
    }

    it('attributes output before turn_begin to the server queue head while a drag is unconfirmed', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      const put = pending()
      mocks.reorderSoloQueue.mockReturnValueOnce(put.promise)
      void chat.reorderQueued(1, 0)
      expect(mocks.reorderSoloQueue).toHaveBeenCalledWith('s1', ['qb', 'qa'])
      expect(shownIds(chat)).toEqual(['qb', 'qa'])
      expect(chat.queued.value.map(row => row.id)).toEqual(['qa', 'qb'])
      expect(chat.session.value?.waiting).toBe(2)
      // Queued sends stay out of the transcript until they begin (#1054).
      expect(chat.turns.value.filter(row => row.role === 'user')).toEqual([])
      ws.emit(acp('reply'))
      expect(chat.turns.value.find(row => row.id === 'live:qa')?.text).toBe('reply')
      expect(chat.turns.value.some(row => row.id === 'live:qb' || row.id === 'u:qb')).toBe(false)
      put.resolve({ ok: true })
      await flushPromises()
      app.unmount()
    })

    it('shows the latest queue_state, not a pre-drag snapshot, when the reorder fails', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb, qc] })
      const put = pending()
      mocks.reorderSoloQueue.mockReturnValueOnce(put.promise)
      const reorder = chat.reorderQueued(2, 0)
      expect(shownIds(chat)).toEqual(['qc', 'qa', 'qb'])
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qb, qc] })
      put.reject(new Error('item count mismatch'))
      await reorder
      expect(shownIds(chat)).toEqual(['qb', 'qc'])
      expect(chat.queued.value.map(row => row.id)).toEqual(['qb', 'qc'])
      expect(chat.actionError.value).toBe('')
      app.unmount()
    })

    it('drops the display order when the reorder fails without a newer frame', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      mocks.reorderSoloQueue.mockRejectedValueOnce(new Error('item count mismatch'))
      await chat.reorderQueued(1, 0)
      expect(shownIds(chat)).toEqual(['qa', 'qb'])
      app.unmount()
    })

    it('lets every queue_state replace the display order', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      mocks.reorderSoloQueue.mockResolvedValue({ ok: true })
      await chat.reorderQueued(1, 0)
      expect(shownIds(chat)).toEqual(['qb', 'qa'])
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qb, qa] })
      expect(shownIds(chat)).toEqual(['qb', 'qa'])
      // Another viewer moved them back.
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      expect(shownIds(chat)).toEqual(['qa', 'qb'])
      app.unmount()
    })

    it('keeps unacknowledged local sends at the tail and out of the submitted order', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [qa, qb] })
      mocks.sendSoloTurn.mockReturnValueOnce(new Promise(() => {}))
      void chat.send('local text')
      const local = chat.displayQueued.value[2]!
      expect(local.local).toBe(true)
      mocks.reorderSoloQueue.mockResolvedValue({ ok: true })
      await chat.reorderQueued(2, 0)
      await chat.reorderQueued(0, 2)
      expect(mocks.reorderSoloQueue).not.toHaveBeenCalled()
      await chat.reorderQueued(1, 0)
      expect(mocks.reorderSoloQueue).toHaveBeenCalledWith('s1', ['qb', 'qa'])
      expect(shownIds(chat)).toEqual(['qb', 'qa', local.id])
      expect(chat.session.value?.waiting).toBe(3)
      app.unmount()
    })

    it('withdraws once when the removal queue_state precedes the HTTP response', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
      const image = { mimeType: 'image/png', data: 'img', name: 'a.png' }
      const ref = { kind: 'github_issue' as const, target: 'acme/web#3', title: 'Bug' }
      await chat.send('edit me', [image], [ref])
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-e', text: 'edit me', images: [image], references: [ref] }] })
      const del = pending()
      mocks.removeSoloQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued('srv-e')
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [] })
      await flushPromises()
      del.resolve({ ok: true })
      expect(await taking).toEqual({ id: 'srv-e', text: 'edit me', images: [image], references: [ref] })
      expect(mocks.removeSoloQueued).toHaveBeenCalledTimes(1)
      expect(chat.queued.value).toEqual([])
      expect(chat.turns.value.some(row => row.text === 'edit me')).toBe(false)
      expect(chat.actionError.value).toBe('')
      app.unmount()
    })

    it('does not hand back an item that began while it was being withdrawn', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      const del = pending()
      mocks.removeSoloQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued('qa')
      expect(shownIds(chat)).toEqual(['qb'])
      ws.emit({ type: 'session', event: 'turn_begin', item: qa })
      ws.emit(acp('started'))
      del.reject(new Error('cannot remove active item'))
      expect(await taking).toBeNull()
      expect(chat.queued.value.map(row => row.id)).toEqual(['qb'])
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:qa', 'live:qa'])
      expect(chat.turns.value[1]?.text).toBe('started')
      app.unmount()
    })

    it('rechecks an ambiguous withdrawal once without replaying the request', async () => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qb] })
        mocks.removeSoloQueued.mockRejectedValueOnce(new Error('response lost'))
        expect(await chat.takeQueued(qb.id)).toBeNull()
        expect(shownIds(chat)).toEqual([qb.id])
        await vi.advanceTimersByTimeAsync(1500)
        const next = FakeSocket.all[1]!
        next.open()
        await flushPromises()
        next.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        expect(shownIds(chat)).toEqual([])
        expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
        expect(mocks.removeSoloQueued).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['completed', 'completed before snapshot', 'removed in another tab'])('keeps the queue idle when a late DELETE fails after the item was %s', async outcome => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', activeItem: qa, busy: true, items: [qb] })
      const del = pending()
      mocks.removeSoloQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued(qb.id)
      expect(shownIds(chat)).toEqual([])
      ws.emit({ type: 'session', event: 'turn_done', userMsgId: qa.id })
      if (outcome !== 'removed in another tab') {
        ws.emit({ type: 'session', event: 'turn_begin', item: qb })
        mocks.listSoloMessages.mockResolvedValue([
          { id: qb.id, role: 'user', content: qb.text, createdAt: '' },
          { id: 'reply:qb', turnId: qb.id, role: 'assistant', content: 'finished', createdAt: '' },
        ])
        ws.emit({ type: 'session', event: 'turn_done', userMsgId: qb.id })
      }
      if (outcome !== 'completed before snapshot') ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      del.reject(Object.assign(new Error('not queued'), { status: 409 }))
      expect(await taking).toBeNull()
      await chat.retryHistory()
      expect(chat.queued.value).toEqual([])
      expect(shownIds(chat)).toEqual([])
      expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      expect(chat.turns.value.some(row => row.text === 'finished')).toBe(outcome !== 'removed in another tab')
      app.unmount()
    })

    it('reveals failed withdrawals in server order even if other withdrawals are pending', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb, qc] })
      const first = pending()
      const second = pending()
      mocks.removeSoloQueued.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
      const removeB = chat.removeQueued(qb.id)
      const removeA = chat.removeQueued(qa.id)
      expect(shownIds(chat)).toEqual(['qc'])
      first.reject(new Error('offline'))
      await removeB
      expect(shownIds(chat)).toEqual(['qb', 'qc'])
      second.reject(new Error('offline'))
      await removeA
      expect(shownIds(chat)).toEqual(['qa', 'qb', 'qc'])
      app.unmount()
    })

    it('hides a pending withdrawal across snapshots and removes it once on success', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      const del = pending()
      mocks.removeSoloQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued(qb.id)
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qc, qb, qa] })
      expect(shownIds(chat)).toEqual(['qc', 'qa'])
      expect(await chat.takeQueued(qb.id)).toBeNull()
      del.resolve({ ok: true })
      expect(await taking).toEqual(qb)
      expect(mocks.removeSoloQueued).toHaveBeenCalledTimes(1)
      expect(chat.queued.value.map(item => item.id)).toEqual(['qc', 'qa'])
      expect(chat.session.value?.waiting).toBe(2)
      app.unmount()
    })

    it('puts a failed withdrawal back in place and returns nothing', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      mocks.removeSoloQueued.mockRejectedValueOnce(new Error('排队消息不存在'))
      expect(await chat.takeQueued('qa')).toBeNull()
      expect(chat.queued.value.map(row => row.id)).toEqual(['qa', 'qb'])
      expect(await chat.takeQueued('missing')).toBeNull()
      expect(mocks.removeSoloQueued).toHaveBeenCalledTimes(1)
      app.unmount()
    })

    it('never binds a resend of withdrawn content to the old server message', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
      await chat.send('again')
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-old', text: 'again', images: [] }] })
      mocks.removeSoloQueued.mockResolvedValue({ ok: true })
      const taken = await chat.takeQueued('srv-old')
      expect(taken?.text).toBe('again')
      await chat.send(taken!.text, taken!.images, taken!.references)
      // A late frame still naming the withdrawn item must not acknowledge the resend.
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-old', text: 'again', images: [] }] })
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-new', text: 'again', images: [] }] })
      expect(chat.queued.value.map(row => row.id)).toEqual(['srv-new'])
      ws.emit({ type: 'session', event: 'turn_done' })
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'srv-new', text: 'again', images: [] } })
      ws.emit(acp('new reply'))
      const users = chat.turns.value.filter(row => row.role === 'user' && row.text === 'again')
      expect(users.map(row => row.id)).toEqual(['u:srv-new'])
      expect(chat.turns.value.find(row => row.id === 'live:srv-new')?.text).toBe('new reply')
      app.unmount()
    })

    it('ignores reorder and withdrawal results from a session the user left', async () => {
      const { chat, app, id } = await openChat()
      FakeSocket.all[0]!.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      const put = pending()
      const del = pending()
      mocks.reorderSoloQueue.mockReturnValueOnce(put.promise)
      mocks.removeSoloQueued.mockReturnValueOnce(del.promise)
      void chat.reorderQueued(1, 0)
      const taking = chat.takeQueued('qa')
      mocks.getSoloSession.mockResolvedValue(session({ id: 's2' }))
      id.value = 's2'
      await flushPromises()
      const next = FakeSocket.all.at(-1)!
      next.open()
      await flushPromises()
      next.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'x1', text: 'one', images: [] }, { id: 'x2', text: 'two', images: [] }] })
      mocks.reorderSoloQueue.mockReturnValueOnce(new Promise(() => {}))
      void chat.reorderQueued(1, 0)
      put.reject(new Error('old session'))
      del.resolve({ ok: true })
      expect(await taking).toBeNull()
      await flushPromises()
      expect(shownIds(chat)).toEqual(['x2', 'x1'])
      expect(chat.queued.value.map(row => row.id)).toEqual(['x1', 'x2'])
      app.unmount()
    })
  })
})
