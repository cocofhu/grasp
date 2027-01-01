// @vitest-environment happy-dom
import { createApp, defineComponent, ref } from 'vue'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { referenceSource } from '../../contracts/referenceSources'
import common from '@/locales/zh-CN/common.json'
import errors from 'virtual:grasp/error-messages/zh-CN'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => {
  const listConversationMessages = vi.fn()
  return {
    listConversations: vi.fn(),
    listProjects: vi.fn(),
    getConversation: vi.fn(),
    listConversationMessages,
    listConversationMessagePage: vi.fn(),
    sendConversationTurn: vi.fn(),
    cancelConversationTurn: vi.fn(),
    decideConversationReview: vi.fn(),
    closeConversation: vi.fn(),
    updateConversation: vi.fn(),
    wakeSandbox: vi.fn(),
    removeConversationQueued: vi.fn(),
    steerConversationQueued: vi.fn(),
    reorderConversationQueue: vi.fn(),
    setConversationModel: vi.fn(),
    setConversationReasoningEffort: vi.fn(),
    setConversationServiceTier: vi.fn(),
    conversationChatWsUrl: vi.fn((_id: string, _after?: number) => 'ws://example.test/conversation'),
  }
})

vi.mock('@plugins/conversation/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/conversation/web/contracts/client')>('@plugins/conversation/web/contracts/client')
  return { ...actual, api: { ...actual.api, ...mocks } }
})
vi.mock('@plugins/projects/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/projects/web/contracts/client')>('@plugins/projects/web/contracts/client')
  return { ...actual, api: { ...actual.api, ...mocks } }
})
vi.mock('@plugins/sandbox/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/sandbox/web/contracts/client')>('@plugins/sandbox/web/contracts/client')
  return { ...actual, api: { ...actual.api, ...mocks } }
})

import { useConversationChat } from './useConversationChat'
import { beginSubmission, discardDrafts, takeFirstTurn } from '../../contracts/sessionDrafts'
import { useConversations } from '../../contracts/useConversations'
import { modelRouteValue } from '@plugins/agent/web/contracts/modelBindings'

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
  private revision = 0
  emit(frame: Record<string, unknown>) {
    if (frame.type === 'session' && ['queue_state', 'turn_begin', 'turn_done', 'error'].includes(String(frame.event))) {
      frame = { streamId: 'stream', sessionGeneration: 1, revision: ++this.revision, ...frame }
    }
    this.onmessage?.({ data: JSON.stringify(frame) })
  }
  send(data: string) {
    this.sent.push(data)
  }
  close() {
    this.readyState = 3
  }
}

const session = <T extends Record<string, unknown>>(over?: T) => Object.assign({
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
}, over)

function mountChat() {
  let chat!: ReturnType<typeof useConversationChat>
  const id = ref('s1')
  const app = createApp(
    defineComponent({
      setup() {
        chat = useConversationChat(id)
        return () => null
      },
    }),
  )
  app.use(createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages, ...errors } } }))
  app.mount(document.createElement('div'))
  return { chat, app, id }
}

const acp = (text: string) => ({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } } } } })

describe('useConversationChat', () => {
  beforeEach(() => {
    FakeSocket.all = []
    vi.stubGlobal('WebSocket', FakeSocket)
    Object.values(mocks).forEach((m) => m.mockReset())
    mocks.conversationChatWsUrl.mockImplementation((_id: string, after?: number) =>
      `ws://example.test/conversation${after != null && after >= 0 ? `?after=${after}` : ''}`,
    )
    mocks.getConversation.mockResolvedValue(session())
    mocks.listConversationMessages.mockResolvedValue([])
    // Most cases hand back the whole history as the latest page.
    mocks.listConversationMessagePage.mockImplementation(async (id: string) => ({ messages: await mocks.listConversationMessages(id), hasMore: false }))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('adopts the first receipt once and reconciles a slow history read with the active turn', async () => {
    const images = [{ name: 'preview.png', data: 'aW1hZ2U=', mimeType: 'image/png' }]
    const request = beginSubmission('home:shop:', { text: 'Review', images, tokens: [], picks: [] })
    request.session = session({ status: 'running' as const })
    request.userMsgId = 'saved'
    mocks.getConversation.mockResolvedValueOnce(session({ title: 'Server title' }))
    let finish!: () => void
    mocks.listConversationMessages.mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve([{ id: 'saved', role: 'user', content: 'Review', images: [{ ref: 'blob:1' }] }])
    }))
    expect(takeFirstTurn('other')).toBeUndefined()
    const { chat, app } = mountChat()
    try {
      expect(takeFirstTurn('s1')).toBeUndefined()
      expect(chat.session.value?.id).toBe('s1')
      expect(chat.openingTitle.value).toBe('Review')
      expect(chat.session.value?.title).toBe('T')
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:' + request.id, 'live:' + request.id])
      expect(chat.phase.value).toBe('preparing')
      expect(chat.displayQueued.value).toEqual([])
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'queue_state', busy: true, items: [],
        activeItem: { id: 'saved', clientMessageId: request.id, text: 'Review' } })
      finish()
      await flushPromises()
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:saved', 'live:saved'])
      expect(chat.turns.value[0]?.images).toEqual(images)
      expect(chat.confirmedActiveId.value).toBe('saved')
      expect(chat.openingTitle.value).toBe('')
      expect(chat.session.value?.title).toBe('Server title')
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
    } finally {
      app.unmount()
      discardDrafts()
    }
  })

  it('keeps the first title and local preview while queued and retires them on withdrawal', async () => {
    const images = [{ name: 'layout.png', data: 'aW1hZ2U=', mimeType: 'image/png' }]
    const request = beginSubmission('home:shop:', { text: 'Review', images, tokens: [], picks: [] })
    request.session = session({ status: 'running' as const })
    request.userMsgId = 'first'
    const { chat, app } = mountChat()
    try {
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [
        { id: 'first', clientMessageId: request.id, text: 'Review', images: [{ ref: 'blob:1' }] },
      ] })
      await flushPromises()
      expect(chat.openingTitle.value).toBe('Review')
      expect(chat.openingId.value).toBe('first')
      expect(chat.confirmedActiveId.value).toBe('')
      expect(chat.busy.value).toBe(false)
      expect(chat.displayQueued.value[0]?.images).toEqual(images)
      expect(await chat.takeQueued('first')).toMatchObject({ text: 'Review', images })
      expect(mocks.removeConversationQueued).toHaveBeenCalledWith('s1', 'first')
      expect(chat.openingTitle.value).toBe('')
      expect(chat.openingId.value).toBe('')
      expect(chat.turns.value).toEqual([])
      expect(chat.displayQueued.value).toEqual([])
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
    } finally {
      app.unmount()
      discardDrafts()
    }
  })

  it('reloads the persisted title after subscribing late and after a native update', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      await flushPromises()
      const frame = { type: 'session', event: 'queue_state', busy: false, items: [] }
      mocks.getConversation.mockResolvedValue(session({ title: 'First sentence' }))
      socket.emit({ ...frame, title: 'First sentence' })
      await flushPromises()
      expect(chat.session.value?.title).toBe('First sentence')
      // A delayed event must read back the latest edit, not overwrite it.
      mocks.getConversation.mockResolvedValue(session({ title: 'Manual rename' }))
      socket.emit({ ...frame, sessionChanged: true, title: 'Native name' })
      await flushPromises()
      expect(chat.session.value?.title).toBe('Manual rename')
    } finally {
      app.unmount()
    }
  })

  it('waits for the authoritative queue after deciding once, even when another tab won', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      await flushPromises()
      const actionReview = { turnId: 'a', waiting: 1, actions: [{ callId: 'fixture-1', kind: 'send' }] }
      socket.emit({ type: 'session', event: 'queue_state', busy: false, actionReview, items: [{ id: 'b', text: 'B' }] })
      expect(chat.actionReview.value).toEqual(actionReview)
      expect(chat.canSend.value).toBe(false)
      expect(await chat.send('new work')).toBe(false)
      expect(chat.queued.value.map(q => q.id)).toEqual(['b'])
      let acknowledge!: () => void
      mocks.decideConversationReview.mockReturnValue(new Promise<void>(resolve => { acknowledge = resolve }))
      const pending = chat.decideReview('cancel')
      await chat.decideReview('continue')
      expect(mocks.decideConversationReview).toHaveBeenCalledExactlyOnceWith('s1', { turnId: 'a', choice: 'cancel' })
      expect(chat.actionReview.value).toEqual(actionReview)
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      acknowledge()
      await pending
      expect(chat.actionReview.value).toBeUndefined()
      expect(chat.canSend.value).toBe(true)
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
      expect(mocks.cancelConversationTurn).not.toHaveBeenCalled()
    } finally {
      app.unmount()
    }
  })

  it('loads retained messages without a live subscription or write access', async () => {
    mocks.getConversation.mockResolvedValue(session({ status: 'closed', workspaceDeleted: true }))
    mocks.listConversationMessages.mockResolvedValue([{ id: 'm', role: 'user', content: 'History' }])
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      expect(chat.turns.value.map(turn => turn.text)).toEqual(['History'])
      expect(chat.closed.value).toBe(true)
      expect(chat.canSend.value).toBe(false)
      expect(await chat.send('send')).toBe(false)
      expect(await chat.setCurrentModel('other')).toBe(false)
      expect(await chat.wake()).toBeUndefined()
      expect(FakeSocket.all).toHaveLength(0)
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
      expect(mocks.wakeSandbox).not.toHaveBeenCalled()
    } finally {
      app.unmount()
    }
  })

  it('switches an open stopped chat to read-only after its workspace is removed', async () => {
    mocks.getConversation.mockResolvedValue(session({ status: 'closed' }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      await flushPromises()
      const store = useConversations()
      store.upsert({ ...chat.session.value!, status: 'closed', workspaceDeleted: true })
      await flushPromises()
      expect(chat.session.value?.workspaceDeleted).toBe(true)
      expect(chat.closed.value).toBe(true)
      expect(socket.readyState).toBe(3)
      expect(chat.link.value).toBe('idle')
    } finally {
      app.unmount()
    }
  })

  it('invalidates resources without delivering a file or requiring a live turn', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'artifact', action: 'changed', artifactId: 'a', artifactRevision: 2 })
      await flushPromises()
      expect(chat.artifactChanges.value).toBe(1)
      socket.emit({ type: 'session', event: 'artifact', file: { artifactId: 'a', revision: 2 }, userMsgId: 'old' })
      expect(chat.artifactChanges.value).toBe(1)
      expect(chat.turns.value).toEqual([])
    } finally {
      app.unmount()
    }
  })

  it('refreshes workspace and target links without adding a turn to the source', async () => {
    mocks.listConversations.mockResolvedValue({ sessions: [session(), session({ id: 'child', sourceSessionId: 's1' })] })
    mocks.listProjects.mockResolvedValue({ projects: [] })
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    socket.emit({ type: 'session', event: 'workspace_changed' })
    await flushPromises()
    expect(mocks.listConversations).toHaveBeenCalledTimes(1)
    expect(mocks.listProjects).toHaveBeenCalledTimes(1)
    expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
    expect(chat.turns.value).toEqual([])
    app.unmount()
  })

  it('gets the new target even when an earlier checkout refresh is still loading', async () => {
    mocks.listConversations.mockResolvedValueOnce({ sessions: [session()] })
      .mockResolvedValue({ sessions: [session(), session({ id: 'target', sourceSessionId: 's1' })] })
    mocks.listProjects.mockResolvedValue({ projects: [] })
    const { app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'workspace_changed' })
      socket.emit({ type: 'session', event: 'workspace_changed' })
      await flushPromises()
      expect(useConversations().sessions.value.some((row) => row.id === 'target')).toBe(true)
      expect(mocks.listConversations).toHaveBeenCalledTimes(2)
      expect(mocks.listProjects).toHaveBeenCalledTimes(2)
    } finally {
      app.unmount()
    }
  })

  it('ignores a malformed first snapshot without blocking the valid subscription', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      const frame = { type: 'session', event: 'queue_state', busy: true, seq: 2, items: [{ id: 'q', text: 'queued' }] }
      ws.onmessage?.({ data: '{bad' })
      ws.emit({ type: 'unknown', seq: 4 })
      ws.emit({ type: 'acp', seq: 5, data: { type: 'session_update' } })
      ws.emit({ ...frame, revision: undefined })
      ws.emit({ ...frame, streamId: undefined })
      expect(chat.queued.value).toEqual([])
      ws.emit(frame)
      expect(chat.queued.value.map(item => item.id)).toEqual(['q'])
      ws.emit({ type: 'session', event: 'turn_done', seq: 3, sessionGeneration: undefined })
      expect(chat.busy.value).toBe(true)
    } finally {
      app.unmount()
    }
  })

  it('recovers a missing prefix from the same finalized turn across a stream restart', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      const a = { id: 'A', text: 'task A', images: [] }
      const snapshot = { type: 'session', event: 'queue_state', busy: true, items: [] }
      ws.emit({ ...snapshot, seq: 3, sessionGeneration: 9, revision: 8, activeItem: a })
      ws.emit({ ...acp('reply A'), seq: 4 })
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
      await chat.send('task B')
      const b = { id: 'B', text: 'task B', images: [], clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
      ws.emit({ ...snapshot, seq: 5, sessionGeneration: 9, revision: 9, items: [b], activeItem: a })
      const prior = [
        { id: 'A', role: 'user', content: a.text },
        { id: 'reply:A', turnId: 'A', role: 'assistant', status: 'stopped', content: 'reply A' },
      ]
      mocks.listConversationMessages.mockResolvedValue(prior)
      mocks.getConversation.mockResolvedValue(session({ busy: true, turnStates: { B: 'active' } }))
      ws.onclose?.()
      await vi.advanceTimersByTimeAsync(1500)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(ws)
      const partial = [...prior, { id: 'B', role: 'user', content: b.text }]
      mocks.listConversationMessages.mockResolvedValue(partial)
      next.open()
      await flushPromises()
      // Mirror Stream.Subscribe. Only buffered events past after are replayed.
      // Every subsequent live frame is sent, regardless of the old cursor.
      const after = Number(new URL(next.url).searchParams.get('after') ?? -1)
      next.emit({ ...snapshot, streamId: 'next-stream', seq: 4, sessionGeneration: 1, revision: 3, activeItem: b })
      if (after < 4) next.emit({ ...acp('first part '), seq: 4 })
      next.emit({ ...acp('last part'), seq: 5 })
      const final = [...partial, { id: 'reply:B', role: 'assistant', turnId: 'B', content: 'first part last part', status: 'ok' }]
      mocks.listConversationMessages.mockResolvedValue(final)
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
    mocks.getConversation.mockReturnValueOnce(new Promise(() => {}))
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

  it.each(['gamma', 'beta'])('keeps separate deliveries of one revision with second caption %s across replay and reload', async caption => {
    const { chat, app, ws } = await openChat()
    const first = { deliveryId: 'first', artifactId: 'report', revision: 1, name: 'report.md', kind: 'markdown', sizeBytes: 5, caption: 'beta' }
    const second = { ...first, deliveryId: 'second', caption }
    const item = { id: 'report-turn', text: 'deliver', images: [] }
    const deliver = (file: typeof first) => ws.emit({ type: 'session', event: 'artifact', userMsgId: item.id, file })
    ws.emit({ type: 'session', event: 'turn_begin', item })
    deliver(first)
    deliver(second)
    deliver(first)
    deliver(second)
    expect(chat.turns.value[1]!.files).toEqual([first, second])
    const history = [
      { id: item.id, role: 'user', content: item.text },
      { id: 'reply:' + item.id, turnId: item.id, role: 'assistant', content: '', files: [first, second] },
    ]
    mocks.listConversationMessages.mockResolvedValue(history)
    await chat.retryHistory()
    deliver(second)
    expect(chat.turns.value[1]!.files).toEqual([first, second])
    app.unmount()

    const reopened = mountChat()
    await flushPromises()
    FakeSocket.all.at(-1)!.open()
    await flushPromises()
    expect(reopened.chat.turns.value[1]!.files).toEqual([first, second])
    reopened.app.unmount()
  })

  it('deduplicates file delivery, rejects another turn and retains files after reload', async () => {
    const file = { artifactId: 'artifact-1', revision: 2, name: 'report.pdf', kind: 'pdf', sizeBytes: 100 }
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    socket.emit({ type: 'session', event: 'turn_begin', item: { id: 'user-1', text: 'report', images: [] } })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'other', file: { ...file, artifactId: 'wrong' } })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    expect(chat.turns.value.find(turn => turn.role === 'agent')?.files).toEqual([file])
    app.unmount()
    mocks.listConversationMessages.mockResolvedValue([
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
    mocks.getConversation.mockResolvedValue(session({ busy: true }))
    mocks.listConversationMessages.mockResolvedValue([
      { id: 'user-1', role: 'user', content: 'look', createdAt: '' },
      { id: 'reply:user-1', turnId: 'user-1', role: 'assistant', content: '', files: [file], createdAt: '' },
    ])
    const { chat, app } = mountChat()
    await flushPromises()
    const socket = FakeSocket.all[0]!
    socket.open()
    await flushPromises()
    socket.emit({ type: 'session', event: 'turn_begin', item: { id: 'user-1', text: 'look', images: [] } })
    socket.emit({ type: 'session', event: 'artifact', userMsgId: 'user-1', file })
    expect(chat.turns.value.map(turn => turn.id)).toEqual(['u:user-1', 'live:user-1'])
    expect(chat.turns.value[1]!.files).toEqual([file])
    app.unmount()
  })

  it.each(['queue', 'http'])('folds a file saved before the first %s confirmation into one streaming reply', async first => {
    const { chat, app, ws } = await openChat()
    let accept!: () => void
    mocks.sendConversationTurn.mockReturnValueOnce(new Promise(resolve => {
      accept = () => resolve({ waiting: 0, userMsgId: 'report' })
    }))
    const sending = chat.send('make a report')
    const item = { id: 'report', clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId, text: 'make a report', images: [] }
    const file = { artifactId: 'pdf', revision: 1, name: 'one.pdf', kind: 'pdf', sizeBytes: 100 }
    const questions = [{ id: 'q1', question: 'Ready?' }]
    const forms = [{ id: 'form1', title: 'Confirm' }]
    mocks.listConversationMessages.mockResolvedValue([
      { id: item.id, role: 'user', content: item.text },
      { id: 'reply:report', turnId: item.id, role: 'assistant', content: '', files: [file], questions, forms },
    ])
    await chat.retryHistory()
    if (first === 'http') {
      accept()
      await sending
    }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: item, items: [] })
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
    expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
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
      mocks.getConversation.mockClear()
      return { ...mounted, socket }
    }
    afterEach(() => vi.useRealTimers())

    it('resubscribes when the server is idle after a missed turn_done', async () => {
      const { chat, app, socket } = await busyChat()
      mocks.getConversation.mockResolvedValue(session({ busy: false }))
      await vi.advanceTimersByTimeAsync(30_000)
      expect(mocks.getConversation).toHaveBeenCalledTimes(1)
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
      mocks.getConversation.mockResolvedValue(session({ busy: true }))
      await vi.advanceTimersByTimeAsync(30_000)
      await vi.advanceTimersByTimeAsync(30_000)
      expect(mocks.getConversation).toHaveBeenCalledTimes(2)
      expect(FakeSocket.all).toHaveLength(1)
      expect(chat.busy.value).toBe(true)
      app.unmount()
    })

    it('discards an idle read when a live frame arrives during it', async () => {
      const { chat, app, socket } = await busyChat()
      let resolve!: (row: unknown) => void
      mocks.getConversation.mockReturnValueOnce(new Promise(r => { resolve = r }))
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
    { streamId: 'another-stream', generation: 1 },
    { streamId: 'new-stream', generation: 9 },
  ])('resets replay when the server recreates the stream ($streamId, $generation)', async ({ streamId, generation }) => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const first = FakeSocket.all[0]!
      first.open()
      await flushPromises()
      first.emit({ type: 'session', event: 'queue_state', seq: 0, streamId: 'old-stream', sessionGeneration: 9, revision: 20, busy: false, items: [] })
      first.emit({ type: 'session', event: 'turn_begin', seq: 1, sessionGeneration: 9, revision: 21, item: { id: 'old', text: 'old', images: [] } })
      first.emit({ ...acp('old output'), seq: 2 })
      first.emit({ type: 'session', event: 'turn_done', seq: 3, sessionGeneration: 9, revision: 22 })
      first.onclose?.()
      await vi.advanceTimersByTimeAsync(1500)
      const next = FakeSocket.all.at(-1)!
      expect(next).not.toBe(first)
      next.open()
      await flushPromises()
      expect(mocks.conversationChatWsUrl).toHaveBeenLastCalledWith('s1', 3, 'old-stream')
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
    const ids = (chat: ReturnType<typeof useConversationChat>) => chat.turns.value.map((x) => x.id.slice(2))

    async function opened(first: { messages: ReturnType<typeof msg>[]; hasMore: boolean }) {
      mocks.listConversationMessagePage.mockResolvedValueOnce(first)
      const mounted = mountChat()
      await flushPromises()
      FakeSocket.all[0]!.open()
      await flushPromises()
      return { ...mounted, ws: FakeSocket.all[0]! }
    }

    it('shows history before the socket opens and catches up if a turn finished during the handshake', async () => {
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true }))
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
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
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true })).mockRejectedValueOnce(new Error('offline'))
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(ids(chat)).toEqual(['m0', 'm1'])
      expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
      app.unmount()
    })

    it.each(['metadata timeout', 'history 502', 'history timeout'])('keeps the first page visible and catches up after %s', async failure => {
      vi.useFakeTimers()
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true }))
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
      if (failure === 'metadata timeout') mocks.getConversation.mockReturnValueOnce(new Promise(() => {}))
      else if (failure === 'history timeout') mocks.listConversationMessagePage.mockReturnValueOnce(new Promise(() => {}))
      else mocks.listConversationMessagePage.mockRejectedValueOnce(new Error('502'))
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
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
        if (failure === 'metadata timeout') expect(mocks.getConversation.mock.calls[1]![1].aborted).toBe(true)
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(failure === 'metadata timeout' ? 2 : 3)
        expect(chat.link.value).toBe('open')
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([1200, 2600])('restores a failed send when history catches up with an older identical turn after %i ms', async delay => {
      vi.useFakeTimers()
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true, waiting: 1 }))
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockResolvedValue({ messages: [msg(0), msg(1), { ...msg(2), content: 'continue' }, msg(3)], hasMore: false })
      let reject!: (error: Error) => void
      mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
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

    it.each([false, true])('retries a timed out final reply after close and bounds automatic reads (persistent failure: %s)', async persistent => {
      vi.useFakeTimers()
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true })).mockResolvedValue(session({ status: 'closed' }))
      const complete = { messages: range(0, 1), hasMore: false }
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: [msg(0)], hasMore: false })
        .mockReturnValueOnce(new Promise(() => {}))
      if (persistent) mocks.listConversationMessagePage.mockRejectedValue(new Error('offline'))
      else mocks.listConversationMessagePage.mockResolvedValue(complete)
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', status: 'closed', busy: false, items: [] })
        await flushPromises()
        await vi.advanceTimersByTimeAsync(90_000)
        expect(mocks.listConversationMessagePage.mock.calls[1]![3].aborted).toBe(true)
        expect(chat.closed.value).toBe(true)
        expect(chat.historyState.value).toBe('ready')
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(persistent ? 4 : 3)
        if (persistent) {
          expect(ids(chat)).toEqual(['m0'])
          expect(chat.historySyncFailed.value).toBe(true)
          mocks.listConversationMessagePage.mockResolvedValueOnce(complete)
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
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true, updatedAt: 'before' }))
        .mockResolvedValue(session({ busy: false, updatedAt: 'after' }))
      mocks.listConversationMessagePage.mockRejectedValueOnce(new Error('502'))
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
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
        expect(mocks.listConversationMessagePage.mock.calls[1]![3].aborted).toBe(false)
        release({ messages: [msg(0)], hasMore: false })
        await vi.advanceTimersByTimeAsync(90_000)
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(3)
        expect(chat.canSend.value).toBe(true)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each([false, true])('catches up when the first page spans a reconnect (first socket opened: %s)', async firstOpened => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.getConversation.mockResolvedValueOnce(session({ busy: true, updatedAt: 't1' }))
        .mockResolvedValue(session({ busy: false, updatedAt: 't2' }))
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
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
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(1)
        release({ messages: [msg(0)], hasMore: false })
        await flushPromises()
        expect(ids(chat)).toEqual(['m0', 'm1'])
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('shares one slow first page across polling and socket replay, including an empty result', async () => {
      vi.useFakeTimers()
      let release!: (page: unknown) => void
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(1)
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'live', text: 'next' } })
        await vi.advanceTimersByTimeAsync(7500)
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(1)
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
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app } = mountChat()
      try {
        await flushPromises()
        const ws = FakeSocket.all[0]!
        ws.open()
        ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'waiting', text: 'next' }] })
        await vi.advanceTimersByTimeAsync(30_000)
        expect(chat.historyState.value).toBe('error')
        expect(mocks.listConversationMessagePage.mock.calls[0]![3].aborted).toBe(true)
        expect(chat.queued.value.map(item => item.id)).toEqual(['waiting'])
        await vi.advanceTimersByTimeAsync(2500)
        expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
        expect(chat.canSend.value).toBe(true)
        release({ messages: range(4, 7), hasMore: false })
        await flushPromises()
        expect(ids(chat)).toEqual(['m0', 'm1'])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('allows retry on a closed session, ignoring the previous session’s late failure', async () => {
      let reject!: (error: Error) => void
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise((_resolve, fail) => { reject = fail }))
        .mockRejectedValueOnce(new Error('offline'))
        .mockResolvedValueOnce({ messages: range(0, 1), hasMore: false })
      const { chat, app, id } = mountChat()
      await flushPromises()
      mocks.getConversation.mockResolvedValue(session({ id: 's2', status: 'closed' }))
      id.value = 's2'
      await flushPromises()
      expect(mocks.listConversationMessagePage.mock.calls[0]![3].aborted).toBe(true)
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
      expect(mocks.listConversationMessagePage).toHaveBeenLastCalledWith('s1', 20, undefined, expect.any(AbortSignal))
      expect(ids(chat)).toEqual(['m4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(true)

      let release!: (page: unknown) => void
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise((resolve) => { release = resolve }))
      const loading = chat.loadOlder()
      expect(chat.loadingOlder.value).toBe(true)
      void chat.loadOlder()
      expect(mocks.listConversationMessagePage).toHaveBeenLastCalledWith('s1', 20, 'm4')
      release({ messages: range(0, 3), hasMore: false })
      await loading
      expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
      expect(ids(chat)).toEqual(['m0', 'm1', 'm2', 'm3', 'm4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(false)
      expect(chat.loadingOlder.value).toBe(false)
      await chat.loadOlder()
      expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(2)
      app.unmount()
    })

    it('keeps opened older pages when the latest page moves on, and replaces them after a gap', async () => {
      const { chat, app, ws } = await opened({ messages: range(4, 7), hasMore: true })
      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: range(2, 3), hasMore: true })
      await chat.loadOlder()
      expect(ids(chat)).toEqual(['m2', 'm3', 'm4', 'm5', 'm6', 'm7'])

      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: range(6, 9), hasMore: true })
      ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
      await flushPromises()
      expect(ids(chat)).toEqual(['m2', 'm3', 'm4', 'm5', 'm6', 'm7', 'm8', 'm9'])
      expect(chat.hasOlder.value).toBe(true)

      mocks.listConversationMessagePage.mockResolvedValueOnce({ messages: range(20, 23), hasMore: true })
      ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
      await flushPromises()
      expect(ids(chat)).toEqual(['m20', 'm21', 'm22', 'm23'])
      expect(chat.hasOlder.value).toBe(true)
      app.unmount()
    })

    it('keeps an older page when its request fails or the session changes meanwhile', async () => {
      const { chat, app, id } = await opened({ messages: range(4, 7), hasMore: true })
      mocks.listConversationMessagePage.mockRejectedValueOnce(new Error('offline'))
      await chat.loadOlder()
      expect(ids(chat)).toEqual(['m4', 'm5', 'm6', 'm7'])
      expect(chat.hasOlder.value).toBe(true)

      let release!: (page: unknown) => void
      mocks.listConversationMessagePage.mockImplementationOnce(() => new Promise((resolve) => { release = resolve }))
      const loading = chat.loadOlder()
      id.value = 's2'
      await flushPromises()
      release({ messages: range(0, 3), hasMore: false })
      await loading
      expect(ids(chat)).not.toContain('m0')
      app.unmount()
    })
  })

  it('takes steer readiness from the current turn even when an earlier HTTP response arrives late', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    const activeItem = { id: 'first', text: 'first', images: [] }
    const items = [{ id: 'next', text: 'next', images: [] }]
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items, seq: 1, phase: 'preparing', steerable: false })
    expect(chat.steerable.value).toBe(false)
    for (const ready of [true, false]) {
      let release!: (row: unknown) => void
      mocks.getConversation.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
      const pending = chat.refreshSession()
      ws.emit({ type: 'session', event: 'phase', seq: ready ? 2 : 3, userMsgId: 'first', phase: 'running', steerable: ready })
      expect(chat.steerable.value).toBe(ready)
      release(session(ready ? {} : { steerable: true }))
      await pending
      expect(chat.steerable.value).toBe(ready)
      expect(chat.queued.value[0]?.id).toBe('next')
    }
    ws.emit({ type: 'session', event: 'phase', userMsgId: 'other', phase: 'running', steerable: true })
    expect(chat.steerable.value).toBe(false)
    app.unmount()
  })

  it('restores controls from a peer snapshot and ignores earlier phase replay across a takeover', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    const activeItem = { id: 'first', text: 'first', images: [] }
    const state = { type: 'session', event: 'queue_state', busy: true, activeItem, items: [], seq: 3, phase: 'running', steerable: true }
    ws.emit({ ...state, executionEpoch: 1 })
    expect(chat.steerable.value).toBe(true)
    ws.onclose?.()
    expect(chat.confirmedActiveId.value).toBe('')
    expect(chat.steerable.value).toBe(false)
    await vi.advanceTimersByTimeAsync(1500)
    const again = FakeSocket.all.at(-1)!
    again.open()
    await flushPromises()
    again.emit({ ...state, executionEpoch: 2 })
    again.emit({ type: 'session', event: 'phase', userMsgId: 'first', seq: 2, phase: 'preparing', steerable: false })
    expect(chat.confirmedActiveId.value).toBe('first')
    expect(chat.steerable.value).toBe(true)
    again.emit({ type: 'session', event: 'turn_begin', item: activeItem, seq: 4, executionEpoch: 3 })
    expect(chat.steerable.value).toBe(false)
    again.emit({ type: 'session', event: 'phase', seq: 5, phase: 'running', userMsgId: 'first', steerable: true })
    expect(chat.steerable.value).toBe(true)
    again.emit({ type: 'session', event: 'turn_done', seq: 6, userMsgId: 'first' })
    expect(chat.steerable.value).toBe(false)
    app.unmount()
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

    mocks.listConversationMessages.mockResolvedValue([
      { id: 'q1', sessionId: 's1', role: 'user', content: 'next', createdAt: '' },
      { id: 'a1', sessionId: 's1', role: 'assistant', content: 'Hello', status: 'ok', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
    expect(chat.turns.value[1]!.streaming).toBe(false)
    await flushPromises()
    expect(chat.turns.value.map((x) => x.id)).toEqual(['u:q1', 'a:a1'])
    app.unmount()
  })

  describe('numbered worker output', () => {
    const item = { id: 'request', text: 'continue', images: [] }
    const begin = { type: 'session', event: 'turn_begin', item, executionEpoch: 1 }
    const snapshot = { type: 'session', event: 'queue_state', busy: true, activeItem: item, items: [] }
    const delta = (turnSeq: number, text: string, seq = turnSeq, userMsgId = item.id) =>
      ({ ...acp(text), userMsgId, turnSeq, seq })

    it.each(['live', 'reconnect', 'same owner'])('continues a prefix across %s without resending or duplicating a replay', async path => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ ...snapshot, seq: -1, revision: 1 })
        ws.emit({ ...begin, seq: 0, revision: 2 })
        ws.emit(delta(1, 'Hello'))
        ws.emit({ type: 'session', event: 'artifact', userMsgId: item.id, file: { artifactId: 'report', revision: 1 }, seq: 2 })
        let current = ws
        const waiters = [{ ...item, id: 'second' }, { ...item, id: 'third' }]
        if (path === 'live') {
          ws.emit({ ...begin, executionEpoch: 2, seq: 3, revision: 3 })
        } else {
          ws.onclose?.()
          await vi.advanceTimersByTimeAsync(1500)
          expect(mocks.conversationChatWsUrl).toHaveBeenLastCalledWith('s1', 2, 'stream')
          current = FakeSocket.all.at(-1)!
          current.open()
          current.emit({ ...snapshot, executionEpoch: path === 'same owner' ? 1 : 2, revision: 5, seq: 4, turnSeq: 2, items: waiters })
          current.emit({ ...begin, revision: 3, seq: 3 })
        }
        current.emit(delta(2, ', world', 4))
        await flushPromises()
        expect(chat.turns.value.at(-1)?.text).toBe('Hello, world')
        current.emit(delta(1, 'Hello', 5))
        current.emit(delta(2, ', world', 6))
        current.emit(delta(3, ', world', 7))
        expect(chat.turns.value.map(row => row.id)).toEqual(['u:request', 'live:request'])
        expect(chat.turns.value.at(-1)).toMatchObject({ text: 'Hello, world, world', executionEpoch: path === 'same owner' ? 1 : 2 })
        expect(chat.turns.value.at(-1)?.files).toHaveLength(1)
        expect(chat.queued.value.map(row => row.id)).toEqual(path === 'live' ? [] : ['second', 'third'])
        expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('never acknowledges a hole hidden by a subscription high-water mark', async () => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ ...snapshot, seq: 4, turnSeq: 3 })
        ws.emit(delta(1, 'a', 1))
        ws.emit(delta(3, 'c', 4))
        await vi.advanceTimersByTimeAsync(1500)
        expect(chat.turns.value.at(-1)?.text).toBe('a')
        expect(mocks.conversationChatWsUrl).toHaveBeenLastCalledWith('s1', 1, 'stream')
        const next = FakeSocket.all.at(-1)!
        next.open()
        next.emit({ ...snapshot, seq: 4, turnSeq: 3 })
        next.emit(delta(2, 'b', 3))
        next.emit(delta(3, 'c', 4))
        expect(chat.turns.value.at(-1)?.text).toBe('abc')
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('isolates consecutive turns, late cancellation receipts and another session with reused positions', async () => {
      const { chat, app, id, ws } = await openChat()
      try {
        ws.emit({ ...begin, seq: 0 })
        ws.emit(delta(1, 'first'))
        await chat.cancel()
        const stop = JSON.parse(ws.sent[0]!)
        ws.emit({ type: 'session', event: 'turn_done', seq: 2, userMsgId: item.id, interrupted: true })
        ws.emit({ ...begin, seq: 3, item: { ...item, id: 'new' } })
        ws.emit(delta(2, 'old turn', 4))
        ws.emit(delta(1, 'new turn', 5, 'new'))
        ws.emit({ ...stop, type: 'cancel_ack', ok: true, state: 'active' })
        expect(chat.confirmedActiveId.value).toBe('new')
        expect(chat.turns.value.at(-1)).toMatchObject({ text: 'new turn', streaming: true })
        expect(chat.busy.value).toBe(true)
        expect(chat.actionError.value).toBe('')
        ws.onclose?.({ code: 1013, reason: 'cancel failed' })
        expect(chat.actionError.value).toBe('')
        expect(chat.turns.value.at(-1)?.text).toBe('new turn')
        id.value = 's2'
        mocks.getConversation.mockResolvedValue(session({ id: 's2' }))
        await flushPromises()
        const other = FakeSocket.all.at(-1)!
        other.open()
        await flushPromises()
        other.emit({ ...begin, seq: 0 })
        other.emit(delta(1, 'this chat'))
        ws.emit(delta(2, 'previous session', 6, 'new'))
        expect(chat.turns.value.map(row => row.text)).toEqual([item.text, 'this chat'])
      } finally { app.unmount() }
    })

    it.each(['before replay', 'during replay', 'after terminal'])('keeps the committed reply by turn ID when history arrives %s', async order => {
      const { chat, app, ws } = await openChat()
      try {
        const user = { id: item.id, role: 'user', content: item.text }
        const final = { id: 'answer', turnId: item.id, role: 'assistant', status: 'ok', content: 'authoritative answer' }
        const history = async () => {
          mocks.listConversationMessages.mockResolvedValue([user, final])
          await chat.retryHistory()
        }
        if (order === 'before replay') await history()
        ws.emit({ ...snapshot, seq: 1, turnSeq: 1 })
        ws.emit({ ...begin, seq: 0 })
        ws.emit(delta(1, 'temporary text'))
        if (order === 'during replay') await history()
        ws.emit({ ...begin, seq: 2, executionEpoch: 2 })
        ws.emit(delta(2, 'suffix', 3))
        if (order !== 'after terminal') {
          expect(chat.turns.value.at(-1)).toMatchObject({ id: 'a:answer', text: final.content, streaming: false })
        }
        if (order === 'after terminal') mocks.listConversationMessages.mockResolvedValue([user, final])
        ws.emit({ type: 'session', event: 'turn_done', userMsgId: item.id, seq: 4 })
        await flushPromises()
        mocks.listConversationMessages.mockResolvedValue([user, { ...final, status: '', content: '' }])
        await chat.retryHistory()
        expect(chat.turns.value.map(row => row.text)).toEqual([item.text, final.content])
        expect(chat.busy.value).toBe(false)
      } finally { app.unmount() }
    })

    it('rejects a late HTTP cancellation failure and terminal frame for the previous turn', async () => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ ...begin, seq: 0 })
        ws.close()
        let reject!: (error: unknown) => void
        mocks.cancelConversationTurn.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
        const stopping = chat.cancel()
        ws.emit({ ...begin, item: { ...item, id: 'second' }, seq: 1 })
        ws.emit(delta(1, 'second answer', 2, 'second'))
        ws.emit({ type: 'session', event: 'turn_done', seq: 3, userMsgId: item.id, interrupted: true })
        reject({ status: 409 })
        await stopping
        expect(chat.turns.value.at(-1)).toMatchObject({ text: 'second answer', streaming: true })
        expect(chat.confirmedActiveId.value).toBe('second')
        expect(chat.actionError.value).toBe('')
      } finally { app.unmount() }
    })

    it('folds a 12,026-frame replay including tools, thoughts, a steer and completion', async () => {
      const { chat, app, ws } = await openChat()
      try {
        // Matches longConversationTurn: one queue head and 12,025 worker events.
        ws.emit({ ...snapshot, seq: 12025, turnSeq: 12025 })
        let seq = 0
        function emit(data: object) {
          ws.emit({ type: 'acp', userMsgId: item.id, turnSeq: ++seq, seq, data: { op: 'event', data } })
        }
        function update(sessionUpdate: string, fields: object) {
          emit({ type: 'session_update', update: { sessionUpdate, ...fields } })
        }
        emit({ type: 'prompt_begin' })
        const thoughts = Array.from({ length: 4000 }, (_, i) => `t${i} `)
        for (let round = 0; round < 3; round++) {
          for (const content of thoughts) update('agent_thought_chunk', { content })
          for (const content of ['Step ', '<', String(round), '> & ', 'done.']) update('agent_message_chunk', { content, messageId: 'step' + round })
          const toolCallId = 'c' + round
          update('tool_call', { toolCallId, title: 'Shell', status: 'in_progress' })
          update('tool_call_update', { toolCallId, status: 'completed', rawOutput: 'ok' })
          if (round === 1) emit({ type: 'user_steer', text: 'also check the docs' })
        }
        update('agent_message_chunk', { content: 'Final answer.', messageId: 'final' })
        emit({ type: 'prompt_done', stopReason: 'end_turn' })
        expect(seq).toBe(12025)
        const reply = chat.turns.value.at(-1)!
        expect(reply.turnSeq).toBe(seq)
        expect(reply.replayBatches).toBe(1)
        expect(reply.thought).toBe(thoughts.join('').repeat(3))
        expect(reply.text).toBe('Step <0> & done.\n\nStep <1> & done.\n\nStep <2> & done.\n\nFinal answer.')
        expect(reply.tools.map(t => [t.id, t.output])).toEqual([['c0', 'ok'], ['c1', 'ok'], ['c2', 'ok']])
        expect(reply.steps.filter(step => step.kind === 'steer')).toEqual([{ kind: 'steer', text: 'also check the docs' }])
        expect(mocks.listConversationMessagePage).toHaveBeenCalledOnce()
      } finally { app.unmount() }
    })
  })

  it('checks details instead of redownloading unchanged history on every failed handshake and stops at close', async () => {
    vi.useFakeTimers()
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const history = [{ id: 'long', role: 'user', content: 'history'.repeat(10000) }]
      mocks.listConversationMessages.mockResolvedValue(history)
      await chat.retryHistory()
      const reads = mocks.listConversationMessagePage
      reads.mockClear()
      for (const delay of [1500, 2300, 4000, 8000]) {
        FakeSocket.all.at(-1)!.onclose?.()
        await vi.advanceTimersByTimeAsync(delay)
      }
      expect(reads).toHaveBeenCalledOnce()
      expect(mocks.getConversation.mock.calls.length).toBeGreaterThan(1)
      expect(chat.link.value).toBe('reconnecting')
      mocks.getConversation.mockResolvedValue(session({ status: 'closed' }))
      await vi.advanceTimersByTimeAsync(2500)
      expect(chat.closed.value).toBe(true)
      expect(chat.link.value).toBe('idle')
      expect(reads).toHaveBeenCalledTimes(2)
      // The sidebar can still report running after details confirm close.
      mocks.listConversations.mockResolvedValueOnce({ sessions: [session({ status: 'running' })] })
      await useConversations().refresh()
      await flushPromises()
      expect(chat.closed.value).toBe(true)
      expect(reads).toHaveBeenCalledTimes(2)
      const sockets = FakeSocket.all.length
      const checks = mocks.getConversation.mock.calls.length
      await vi.advanceTimersByTimeAsync(30_000)
      expect(FakeSocket.all).toHaveLength(sockets)
      expect(mocks.getConversation).toHaveBeenCalledTimes(checks)
      expect(reads).toHaveBeenCalledTimes(2)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('rebuilds temporary output only when another execution takes over the same turn', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [], seq: -1 })
    await flushPromises()
    const begin = { type: 'session', event: 'turn_begin', item: { id: 'request', text: 'review', images: [] } }
    ws.emit({ ...begin, executionEpoch: 2, seq: 0 })
    ws.emit({ type: 'session', event: 'artifact', userMsgId: 'request', file: { artifactId: 'report', revision: 1 }, seq: 1 })
    ws.emit({ ...acp('recovered'), seq: 2 })
    expect(chat.turns.value.at(-1)?.text).toBe('recovered')
    ws.emit({ ...begin, executionEpoch: 3, seq: 3 })
    ws.emit({ ...acp('recovered'), seq: 4 })
    expect(chat.turns.value.map(row => row.id)).toEqual(['u:request', 'live:request'])
    expect(chat.turns.value.at(-1)?.text).toBe('recovered')
    expect(chat.turns.value.at(-1)?.files).toHaveLength(1)
    ws.emit({ ...begin, executionEpoch: 3, seq: 5 })
    ws.emit({ ...acp('recovered'), seq: 6 })
    expect(chat.turns.value.at(-1)?.text).toBe('recoveredrecovered')
    app.unmount()
  })

  it('replaces the persisted user message when a reconnect replays the active turn', async () => {
    mocks.listConversationMessages.mockResolvedValue([{ id: 'q1', sessionId: 's1', role: 'user', content: 'hi', createdAt: '' }])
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
      acknowledge('reset')
      expect(await chat.send('/new chat')).toBe(true)
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'reset', text: '/new chat', images: [] } })
      mocks.listConversationMessages.mockResolvedValue([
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
    mocks.getConversation.mockResolvedValue(session({ status: 'closed' }))
    ws.emit({ type: 'session', event: 'status', status: 'closed', error: '' })
    expect(chat.closed.value).toBe(true)
    expect(chat.canSend.value).toBe(false)
    expect(await chat.send('x')).toBe(false)
    expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
    app.unmount()
  })

  it('keeps sending while paused and shows waking until the status frame clears the pause', async () => {
    const paused = session({ sandboxId: 9, sandbox: { id: 9, keepAlive: false, name: 'sb', status: 'running', containerStatus: 'exited', connected: false, hasCodeServer: true, paused: true } })
    mocks.getConversation.mockResolvedValue(paused)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    expect(chat.sandboxPaused.value).toBe(true)
    expect(chat.canSend.value).toBe(true)
    expect(chat.sandboxWaking.value).toBe(false)
    let accept: () => void = () => undefined
    mocks.sendConversationTurn.mockImplementation(() => new Promise(resolve => { accept = () => resolve({ waiting: 1, userMsgId: 'hello' }) }))
    const sent = chat.send('hello')
    expect(chat.sandboxWaking.value).toBe(true)
    accept()
    expect(await sent).toBe(true)
    expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(1)
    expect(chat.sandboxWaking.value).toBe(true)
    mocks.getConversation.mockResolvedValue(session({ sandbox: { ...paused.sandbox, containerStatus: 'running', connected: true, paused: false } }))
    ws.emit({ type: 'session', event: 'status', status: 'running', error: '', sandboxId: 9 })
    await flushPromises()
    expect(chat.sandboxPaused.value).toBe(false)
    expect(chat.sandboxWaking.value).toBe(false)
    app.unmount()
  })

  it('clears waking when the waking turn fails', async () => {
    const paused = session({ sandboxId: 9, sandbox: { id: 9, keepAlive: false, name: 'sb', status: 'running', connected: false, hasCodeServer: true, paused: true } })
    mocks.getConversation.mockResolvedValue(paused)
    acknowledge('hello')
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    await chat.send('hello')
    expect(chat.sandboxWaking.value).toBe(true)
    mocks.getConversation.mockClear()
    ws.emit({ type: 'session', event: 'error', message: '沙箱恢复失败' })
    await flushPromises()
    expect(chat.sandboxWaking.value).toBe(false)
    expect(chat.sandboxPaused.value).toBe(true)
    expect(mocks.getConversation).toHaveBeenCalled()
    app.unmount()
  })

  it('keeps live pause details through sidebar refresh and clears them on manual wake', async () => {
    const summary = { id: 9, name: 'sb', status: 'stopped', keepAlive: false, connected: false }
    mocks.getConversation.mockResolvedValue(session({ sandboxId: 9, sandbox: { ...summary, containerStatus: 'stopped', paused: true } }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      mocks.listConversations.mockResolvedValue({ sessions: [session({ sandboxId: 9, sandbox: { ...summary, keepAlive: true } })] })
      await useConversations().refresh()
      await flushPromises()
      expect(chat.sandboxPaused.value).toBe(true)
      expect(chat.session.value?.sandbox).toMatchObject({ containerStatus: 'stopped', keepAlive: true })
      mocks.wakeSandbox.mockResolvedValueOnce({ ...summary, status: 'running', containerStatus: 'running', connected: true })
      await chat.wake()
      await flushPromises()
      expect(mocks.wakeSandbox).toHaveBeenCalledWith(9)
      expect(chat.sandboxPaused.value).toBe(false)
    } finally { app.unmount() }
  })

  it('refreshes idle policy in a closed chat without reconnecting or losing the live container status', async () => {
    const sandbox = { id: 9, name: 'sb', status: 'running', connected: false, hasCodeServer: true, keepAlive: true }
    const closed = session({ status: 'closed', projectId: 'shop', sandboxId: 9 })
    mocks.getConversation.mockResolvedValue({ ...closed, sandbox: { ...sandbox, containerStatus: 'running' } })
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const subscription = FakeSocket.all.slice()
      let complete!: () => void
      mocks.getConversation.mockImplementationOnce(() => new Promise(resolve => {
        complete = () => resolve({ ...closed, sandbox: { ...sandbox, containerStatus: 'running' } })
      }))
      const pending = chat.refreshSession()
      const store = useConversations()
      store.updateSandbox({
        ...sandbox, projectId: 'shop', containerStatus: 'running', keepAlive: false,
        busy: false, hasAcp: false, createdAt: '', updatedAt: '',
      })
      await flushPromises()
      expect(chat.session.value?.sandbox).toMatchObject({ status: 'running', keepAlive: false, containerStatus: 'running' })
      complete()
      await pending
      expect(chat.session.value?.sandbox?.keepAlive).toBe(false)
      mocks.listConversations.mockResolvedValueOnce({ sessions: [{ ...closed, sandbox: { ...sandbox, keepAlive: false } }] })
      await store.refresh()
      await flushPromises()
      expect(chat.session.value?.sandbox).toMatchObject({ keepAlive: false, containerStatus: 'running' })
      expect(chat.closed.value).toBe(true)
      expect(chat.canSend.value).toBe(false)
      expect(mocks.wakeSandbox).not.toHaveBeenCalled()
      expect(FakeSocket.all).toEqual(subscription)
    } finally { app.unmount() }
  })

  it('rechecks live details when the sidebar sees a sandbox pause or another controller closes the chat', async () => {
    const sandbox = { id: 9, name: 'sb', status: 'running', connected: true, keepAlive: false }
    mocks.getConversation.mockResolvedValue(session({ sandboxId: 9, sandbox }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const stopped = { ...sandbox, status: 'stopped', connected: false }
      mocks.getConversation.mockResolvedValue(session({ sandboxId: 9, sandbox: { ...stopped, paused: true, containerStatus: 'stopped' } }))
      mocks.listConversations.mockResolvedValueOnce({ sessions: [session({ sandboxId: 9, sandbox: stopped })] })
      await useConversations().refresh()
      await flushPromises()
      expect(chat.sandboxPaused.value).toBe(true)
      const closed = session({ status: 'closed', sandboxId: 9, updatedAt: '2026-12-20T12:00:00Z' })
      mocks.getConversation.mockResolvedValue(closed)
      mocks.listConversations.mockResolvedValueOnce({ sessions: [closed] })
      await useConversations().refresh()
      await flushPromises()
      expect(chat.closed.value).toBe(true)
      expect(chat.canSend.value).toBe(false)
    } finally { app.unmount() }
  })

  it.each(['sidebar', 'socket'])('reloads another controller’s model and capabilities from the %s', async (source) => {
    const initial = session({ currentModelId: 'aux', updatedAt: '2026-12-20T12:00:00Z' })
    mocks.getConversation.mockResolvedValue(initial)
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      const summary = { ...initial, currentModelId: 'aux2', updatedAt: '2026-12-20T12:01:00Z' }
      mocks.getConversation.mockResolvedValue({ ...summary, reasoningEfforts: ['high'] })
      if (source === 'sidebar') {
        mocks.listConversations.mockResolvedValueOnce({ sessions: [summary] })
        await useConversations().refresh()
      } else {
        socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [], sessionChanged: true })
      }
      await flushPromises()
      expect(chat.currentModelId.value).toBe('aux2')
      expect(chat.session.value?.reasoningEfforts).toEqual(['high'])
    } finally { app.unmount() }
  })

  it.each(['sidebar', 'socket', 'disconnected history'])('stops sending and reconnecting after confirmed deletion via the %s', async (source) => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.canSend.value).toBe(true)
      if (source === 'sidebar') {
        // An omitted row with a successful detail read is still usable.
        mocks.listConversations.mockResolvedValueOnce({ sessions: [] }).mockResolvedValueOnce({ sessions: [] })
        await useConversations().refresh()
        await flushPromises()
        expect(chat.canSend.value).toBe(true)
        expect(socket.readyState).toBe(1)
        mocks.getConversation.mockRejectedValueOnce({ status: 404, code: 'session_not_found' })
        await useConversations().refresh()
      } else if (source === 'disconnected history') {
        mocks.listConversationMessages.mockRejectedValueOnce({ status: 404, code: 'session_not_found' })
        socket.close()
        socket.onclose?.()
      } else {
        socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [], sessionDeleted: true })
      }
      await flushPromises()
      expect(chat.loadError.value).toBe('会话不存在')
      expect(chat.canSend.value).toBe(false)
      expect(await chat.send('unsent')).toBe(false)
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
      expect(socket.readyState).toBe(3)
      socket.onclose?.()
      expect(chat.link.value).toBe('idle')
      expect(useConversations().sessions.value).toHaveLength(0)
    } finally { app.unmount() }
  })

  it('reloads a complete short peer turn even when the queue never looked busy', async () => {
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const socket = FakeSocket.all[0]!
      socket.open()
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      mocks.listConversationMessages.mockResolvedValue([{ id: 'peer', role: 'user', content: 'from peer' }])
      socket.emit({ type: 'session', event: 'queue_state', busy: false, items: [], historyChanged: true })
      await flushPromises()
      expect(chat.turns.value.some(turn => turn.id === 'u:peer')).toBe(true)
    } finally { app.unmount() }
  })

  it('wakes the paused sandbox once and applies the live session', async () => {
    const paused = session({ sandboxId: 9, sandbox: { id: 9, keepAlive: false, name: 'sb', status: 'running', connected: false, hasCodeServer: true, paused: true } })
    mocks.getConversation.mockResolvedValue(paused)
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    let finish: (row: unknown) => void = () => undefined
    mocks.wakeSandbox.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    const woke = chat.wake()
    expect(chat.sandboxWaking.value).toBe(true)
    expect(await chat.wake()).toBeUndefined()
    expect(mocks.wakeSandbox).toHaveBeenCalledTimes(1)
    expect(mocks.wakeSandbox).toHaveBeenCalledWith(9)
    finish({ id: 9, name: 'sb', status: 'running', connected: true, keepAlive: false, hasCodeServer: true })
    await woke
    await flushPromises()
    expect(chat.sandboxPaused.value).toBe(false)
    expect(chat.sandboxWaking.value).toBe(false)

    await chat.refreshSession()
    mocks.wakeSandbox.mockRejectedValueOnce(new Error('gateway down'))
    await expect(chat.wake()).rejects.toThrow('gateway down')
    expect(chat.sandboxWaking.value).toBe(false)
    app.unmount()
  })

  it('closes a session and reloads the transcript once closing settles', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    mocks.closeConversation.mockResolvedValueOnce(session({ status: 'closing' }))
    expect(await chat.close()).toBe(true)
    expect(mocks.closeConversation).toHaveBeenCalledWith('s1')
    expect(chat.status.value).toBe('closing')
    expect(chat.canSend.value).toBe(false)
    mocks.listConversationMessages.mockClear()
    ws.emit({ type: 'session', event: 'status', status: 'closing', error: '' })
    await flushPromises()
    expect(mocks.listConversationMessages).not.toHaveBeenCalled()
    mocks.getConversation.mockResolvedValue(session({ status: 'closed' }))
    ws.emit({ type: 'session', event: 'status', status: 'closed', error: '' })
    await flushPromises()
    expect(chat.status.value).toBe('closed')
    expect(mocks.listConversationMessages).toHaveBeenCalled()
    mocks.closeConversation.mockRejectedValueOnce(new Error('busy'))
    expect(await chat.close()).toBe(false)
    app.unmount()
  })

  it('shows a local queue item until the server confirms, and rolls back on failure', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    mocks.sendConversationTurn.mockRejectedValueOnce(new Error('排队已满'))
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
    acknowledge('srv')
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

    mocks.listConversationMessages.mockResolvedValue([])
    ws.emit({ type: 'session', event: 'turn_done' })
    await flushPromises()
    expect(chat.turns.value.some((turn) => turn.role === 'user' && turn.text === '你好')).toBe(true)

    mocks.listConversationMessages.mockResolvedValue([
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
        mocks.cancelConversationTurn.mockRejectedValueOnce(new Error('could not persist the message queue'))
      }
      await chat.cancel()
      await flushPromises()
      if (transport === 'ws') {
        expect(ws.sent.map(frame => JSON.parse(frame))).toEqual([{ type: 'cancel', turnId: 'A', controlId: expect.stringMatching(/^[a-f0-9-]{36}$/) }])
        expect(chat.queued.value.map(r => r.id)).toEqual(['B'])
        ws.onclose?.({ code: 1013, reason: 'cancel failed' })
        await flushPromises()
        expect(chat.link.value).toBe('reconnecting')
        expect(mocks.cancelConversationTurn).not.toHaveBeenCalled()
      } else {
        expect(mocks.cancelConversationTurn).toHaveBeenCalledOnce()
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
      mocks.cancelConversationTurn.mockImplementationOnce((_id, body) => new Promise(resolve => { confirm = () => resolve({ ok: true, ...body, state: 'active' }) }))
      const stopping = chat.cancel()
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'C' })
      await chat.send('third')
      confirm()
      await stopping
      expect(chat.queued.value.map(row => row.text)).toEqual(['second', 'third'])
      expect(chat.session.value?.waiting).toBe(2)
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: { id: 'B', text: 'second' }, items: [{ id: 'C', text: 'third' }] })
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
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('second')
      }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: a, items: [b] })
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      mocks.listConversationMessages.mockResolvedValue([
        { id: 'A', role: 'user', content: 'first' },
        { id: 'reply:A', turnId: 'A', role: 'assistant', content: 'first saved', status: 'ok' },
      ])
      mocks.getConversation.mockClear().mockImplementation(async (_id, _signal, keys) =>
        session({ busy: false, waiting: 0, turnStates: keys?.includes('B') ? { B: 'unknown' } : undefined }))
      ws.onclose?.()
      await flushPromises()
      expect(mocks.getConversation).toHaveBeenCalled()
      expect(mocks.getConversation.mock.calls.at(-1)?.[2]).toContain('B')
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      await vi.advanceTimersByTimeAsync(1600)
      const again = FakeSocket.all.at(-1)!
      again.open()
      again.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value.map(row => row.id)).toEqual(['B'])
      expect(chat.session.value?.waiting).toBe(1)
      mocks.getConversation.mockResolvedValue(session({ turnStates: { B: 'absent' } }))
      await vi.advanceTimersByTimeAsync(2100)
      expect(chat.queued.value).toEqual([])
      expect(chat.session.value?.waiting).toBe(0)
      expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(own ? 1 : 0)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('retains server waiters and local sends when the receipt response omits turn states', async () => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'A', text: 'previous' }] })
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
      await chat.send('new')
      mocks.getConversation.mockResolvedValue(session())
      ws.onclose?.()
      await vi.advanceTimersByTimeAsync(1600)
      const again = FakeSocket.all.at(-1)!
      again.open()
      again.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value.map(item => item.text)).toEqual(['previous', 'new'])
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
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'A' })
      await chat.send('first')
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'A', text: 'first', images: [] } })
      ws.emit(acp('partial message'))
      expect(chat.turns.value.at(-1)?.text).toBe('partial message')
      mocks.listConversationMessages.mockResolvedValue([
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

    it('retires an optimistic first send withdrawn before this tab saw the other active turn', async () => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        // Another tab starts A. B is accepted behind it and withdrawn before any queue frames arrive here.
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        mocks.getConversation.mockResolvedValue(session({ busy: false, waiting: 0, turnStates: { B: 'absent' } }))
        mocks.listConversationMessages.mockResolvedValue(saved('A'))
        ws.onclose?.()
        await flushPromises()
        expect(chat.queued.value).toHaveLength(0)
        expect(chat.turns.value.map(row => row.text)).toEqual(['ask A', 'answer A'])
        expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
        expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
      }
    })

    it.each(['unacknowledged', 'busy', 'read failed'])('keeps an unverified first send (%s)', async reason => {
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        if (reason !== 'unacknowledged') mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        mocks.getConversation.mockClear().mockResolvedValue(session({ busy: reason === 'busy', waiting: 0, turnStates: { B: 'absent' } }))
        mocks.listConversationMessages.mockResolvedValueOnce(saved('A')).mockRejectedValueOnce(new Error('offline'))
        ws.onclose?.()
        await flushPromises()
        expect(chat.queued.value).toMatchObject([{ text: 'ask B', local: true }])
        expect(chat.turns.value.at(-1)?.streaming).toBe(true)
        expect(mocks.getConversation).toHaveBeenCalledTimes(reason === 'unacknowledged' ? 0 : 1)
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
        mocks.listConversationMessagePage.mockImplementation(async (_id: string, limit: number, cursor?: string) => {
          if (cursor) cursors.push(cursor)
          const end = cursor ? available.findIndex(row => row.id === cursor) : available.length
          return { messages: available.slice(Math.max(0, end - limit), end), hasMore: end > limit }
        })
        await chat.retryHistory()
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        // B finishes between the first offline read and the idle check.
        mocks.getConversation.mockImplementation(async () => {
          available = completed
          return session({ busy: false, waiting: 0, turnStates: { B: 'succeeded' } })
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
        ws.emit({ type: 'session', event: 'queue_state', busy: true,
          activeItem: { id: 'A', text: 'ask A' }, items: [] })
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'B' })
        await chat.send('ask B')
        // A's terminal frame was in flight when B arrived at the server.
        ws.emit({ type: 'session', event: 'turn_done', userMsgId: 'A', busy: false, waiting: 0, items: [] })
        mocks.getConversation.mockResolvedValue(session({ busy: false, waiting: 0 }))
        mocks.listConversationMessages.mockResolvedValue([...saved('A'), ...saved('B')])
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

  function acknowledge(...ids: string[]) {
    for (const userMsgId of ids) mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId })
  }

  async function openChat() {
    const context = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    mocks.sendConversationTurn.mockResolvedValue({ waiting: 1 })
    return { ...context, ws }
  }

  it('replaces a local queued item with its server acknowledgement once', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    acknowledge('server-queued')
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
    acknowledge('srv-1', 'srv-2')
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
    acknowledge('server-1', 'server-2')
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
    acknowledge('image-1', 'image-2')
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

  it('never submits structured references for a removed source', async () => {
    const { chat, app } = await openChat()
    const missing = { kind: 'x_removed' as const, target: '123', title: 'old' }
    expect(await chat.send('', [], [missing])).toBe(false)
    acknowledge('r1')
    expect(await chat.send('@old', [], [missing])).toBe(true)
    const payload = mocks.sendConversationTurn.mock.calls.at(-1)?.[1]
    expect(payload.text).toBe('@old')
    expect(payload.references).toBeUndefined()
    app.unmount()
  })

  it.skipIf(!referenceSource('artifact'))('rejects broken file pins locally and sends the fixed revision on retry', async () => {
    const { chat, app } = await openChat()
    const file = { kind: 'artifact' as const, target: 'a1', title: 'file' }
    try {
      expect(await chat.send('@file', [], [{ ...file, anchor: '2.1' }])).toBe(false)
      expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
      expect(chat.actionError.value).toContain('2.1')
      expect(chat.queued.value).toEqual([])
      expect(chat.turns.value).toEqual([])
      acknowledge('r1')
      expect(await chat.send('@file', [], [{ ...file, anchor: '2' }])).toBe(true)
      expect(mocks.sendConversationTurn).toHaveBeenCalledWith('s1', expect.objectContaining({
        references: [{ kind: 'artifact', target: 'a1', revision: 2 }],
      }))
    } finally {
      app.unmount()
    }
  })

  it.skipIf(!referenceSource('github_pr'))('sends reference-only messages and carries references through queue and opening frames', async () => {
    const { chat, app, ws } = await openChat()
    acknowledge('r1')
    const ref = { kind: 'github_pr' as const, target: 'acme/web#7', title: 'Fix' }
    expect(await chat.send('', [], [ref])).toBe(true)
    expect(mocks.sendConversationTurn).toHaveBeenLastCalledWith('s1', expect.objectContaining({ references: [{ kind: 'github_pr', target: 'acme/web#7' }] }))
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
    acknowledge('server-one', 'server-two', 'server-three')
    await chat.send('one')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'server-one', text: 'one', images: [] } })
    ws.emit(acp('first answer'))
    await chat.send('two')
    await chat.send('three')
    mocks.listConversationMessages.mockResolvedValue([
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
    mocks.steerConversationQueued.mockResolvedValue({ steer: 'joined' })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    ws.emit(acp('working'))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'server-queued', text: 'also this', images: [] }] })
    await chat.steerQueued('missing')
    expect(mocks.steerConversationQueued).not.toHaveBeenCalled()
    await chat.steerQueued('server-queued')
    expect(mocks.steerConversationQueued).toHaveBeenCalledWith('s1', 'server-queued')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [] })
    ws.emit({ type: 'acp', data: { op: 'event', data: { type: 'user_steer', text: 'also this' } } })
    await flushPromises()
    expect(chat.queued.value).toEqual([])
    const reply = chat.turns.value.find(row => row.role === 'agent')!
    expect(reply.steps.map(step => step.kind)).toEqual(['message', 'steer'])
    mocks.steerConversationQueued.mockRejectedValueOnce(new Error('steer failed'))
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
    mocks.steerConversationQueued.mockImplementationOnce(async () => {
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
    mocks.removeConversationQueued.mockResolvedValue({ ok: true })
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
    ws.emit(acp('first partial reply'))
    acknowledge('server-queued')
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
    { activeMatch: false, status: 409, code: 'conversation_queue_full', message: '会话排队已满，请稍候' },
    { activeMatch: true, status: 409, code: 'conversation_queue_full', message: '会话排队已满，请稍候' },
    { activeMatch: false, status: 503, code: 'server_halting', message: '服务正在关闭，请在服务重启后重试。' },
    { activeMatch: false, status: undefined, code: undefined, message: 'offline' },
    { activeMatch: true, status: undefined, code: undefined, message: 'offline' },
  ])('does not confirm a failed POST from the initial snapshot ($message, active match: $activeMatch)', async ({ activeMatch, status, code, message }) => {
    mocks.getConversation.mockResolvedValue(session({ busy: true, waiting: 16 }))
    let reject!: (error: Error) => void
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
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
    mocks.getConversation.mockResolvedValue(session({ busy: true, waiting: 1 }))
    let reject!: (error: Error) => void
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.send('continue')
    const ws = FakeSocket.all[0]!
    const old = { id: 'old', text: 'continue', images: [] }
    const fresh = { ...old, id: 'fresh', clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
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
    mocks.sendConversationTurn.mockRejectedValueOnce(new Error('offline'))
    const pending = chat.send('continue')
    const { clientMessageId } = mocks.sendConversationTurn.mock.calls[0]![1]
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
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise(resolve => {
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
      mocks.listConversationMessages.mockResolvedValue(pair('old'))
      await chat.retryHistory()
      expect(chat.queued.value).toHaveLength(1)
    }
    mocks.listConversationMessages.mockResolvedValue([...pair('old'), ...pair('new')])
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    if (historyFirst) accept()
    expect(await pending).toBe(true)
    expect(chat.turns.value.map(turn => turn.text)).toEqual(['continue', 'answer old', 'continue', 'answer new'])
    expect(chat.queued.value).toEqual([])
    app.unmount()
  })

  const arrivalOrders = ['history queue http', 'history http queue', 'http history queue', 'queue history http', 'queue http history', 'http queue history']
  it.each(arrivalOrders.map(order => ({ order })))(
    'merges a single POST with saved and live rows in order $order', async ({ order }) => {
      const { chat, app, ws } = await openChat()
      let accept!: () => void
      mocks.sendConversationTurn.mockImplementationOnce(() => new Promise(resolve => {
        accept = () => resolve({ waiting: 1, userMsgId: 'new' })
      }))
      const images = [{ mimeType: 'image/png', data: 'inline', name: 'image.png' }]
      const ref = { kind: 'github_pr' as const, target: 'acme/web#7', title: 'Picked' }
      const pending = chat.send('second task', images, [ref])
      const { clientMessageId } = mocks.sendConversationTurn.mock.calls[0]![1]
      const stored = [{ mimeType: 'image/png', ref: 'blob:new', name: 'image.png' }]
      const pinned = [{ ...ref, id: 'ref-1', access: 'ok' }]
      const item = { id: 'new', text: 'second task', clientMessageId, images: stored, references: pinned }
      for (const event of order.split(' ')) {
        if (event === 'history') {
          mocks.listConversationMessages.mockResolvedValue([{ id: 'new', role: 'user', content: item.text, images: stored, references: pinned }])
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
      expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
      expect(chat.turns.value.map(row => row.id)).toEqual(['u:new', 'live:new'])
      expect(chat.turns.value[0]).toMatchObject({ images, references: pinned })
      expect(chat.turns.value[1]).toMatchObject({ turnId: 'new', text: 'streamed', streaming: true })
      expect(chat.queued.value).toEqual([])
      app.unmount()
    },
  )

  it.each([true, false])('reports an earlier failed send after a later send succeeds (rejected: %s)', async rejected => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    let fail!: (error: Error) => void
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, reject) => { fail = reject }))
      .mockResolvedValueOnce({ waiting: 1, userMsgId: 'second' })
    const a = chat.send('A')
    expect(await chat.send('B')).toBe(true)
    const second = { id: 'second', text: 'B', images: [], clientMessageId: mocks.sendConversationTurn.mock.calls[1]![1].clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [second] })
    fail(Object.assign(new Error('offline'), rejected ? { status: 409, code: 'conversation_queue_full' } : {}))
    expect(await a).toBe(false)
    expect(chat.queued.value).toEqual([second])
    expect(chat.actionError.value).toBe(rejected ? '会话排队已满，请稍候' : 'offline')
    const first = { id: 'first', text: 'A', images: [], clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [second, first] })
    expect(chat.actionError.value === '').toBe(!rejected)
    expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  it('matches concurrent lost responses independently even when the text and errors are identical', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    const observer = { failed: vi.fn(), confirmed: vi.fn() }
    mocks.sendConversationTurn.mockRejectedValue(new Error('offline'))
    const send = () => chat.send('same', [], [], [], observer)
    expect(await Promise.all([send(), send()])).toEqual([false, false])
    const ids = mocks.sendConversationTurn.mock.calls.map(call => call[1].clientMessageId)
    expect(observer.failed.mock.calls).toEqual(ids.map(id => [id, 'offline', true]))
    const items = ids.map((clientMessageId, i) => ({ id: 'item-' + i, text: 'same', clientMessageId }))
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [items[1]] })
    expect(observer.confirmed.mock.calls).toEqual([[ids[1]]])
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items })
    expect(observer.confirmed.mock.calls).toEqual([[ids[1]], [ids[0]]])
    expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  it('never treats an untagged preview as a receipt for a matching local submission', async () => {
    const { chat, app, ws } = await openChat()
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    mocks.sendConversationTurn.mockRejectedValueOnce(new Error('offline'))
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
    mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'new' })
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      await chat.send('question')
      mocks.listConversationMessages.mockResolvedValue([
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

  it.each([true, false])('checks a withdrawn receipt by ID regardless of subscription order (newer: %s)', async newer => {
    vi.useFakeTimers()
    mocks.getConversation.mockResolvedValue(session({ busy: true }))
    mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'withdrawn' })
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    if (!newer) ws.open()
    await chat.send('withdrawn in tab B')
    if (newer) ws.open()
    try {
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value).toHaveLength(1)
      let release!: (messages: unknown[]) => void
      mocks.getConversation.mockResolvedValue(session({ turnStates: { withdrawn: 'absent' } }))
      mocks.listConversationMessages.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
      await vi.advanceTimersByTimeAsync(1000)
      expect(mocks.getConversation).toHaveBeenLastCalledWith('s1', expect.any(AbortSignal), ['withdrawn'])
      expect(chat.queued.value).toHaveLength(1)
      release([])
      await flushPromises()
      expect(chat.queued.value).toEqual([])
      expect(chat.busy.value).toBe(false)
      expect(chat.session.value?.waiting).toBe(0)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['unknown', 'queued', 'active', 'pending', undefined])('retains an acknowledged send until its own receipt resolves (%s)', async state => {
    vi.useFakeTimers()
    const { chat, app, ws } = await openChat()
    try {
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'receipt' })
      mocks.getConversation.mockResolvedValue(session({ turnStates: state ? { receipt: state } : {} }))
      await chat.send('unresolved')
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await vi.advanceTimersByTimeAsync(1100)
      expect(mocks.getConversation).toHaveBeenLastCalledWith('s1', expect.anything(), ['receipt'])
      expect(chat.queued.value).toHaveLength(1)
      mocks.getConversation.mockResolvedValue(session({ busy: true, waiting: 1, turnStates: { receipt: 'absent' } }))
      await vi.advanceTimersByTimeAsync(2100)
      expect(chat.queued.value).toHaveLength(0)
      expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it.each(['empty', 'waiting', 'completed', 'confirmed', 'unavailable', 'switched'])('retries an unresolved receipt arriving after an empty subscription (%s)', async state => {
    vi.useFakeTimers()
    mocks.getConversation.mockResolvedValue(session({ busy: true }))
    const { chat, app, id } = mountChat()
    try {
      await flushPromises()
      let accept!: () => void
      mocks.sendConversationTurn.mockImplementationOnce(() => new Promise(resolve => {
        accept = () => resolve({ waiting: 1, userMsgId: 'first' })
      }))
      const sent = chat.send('A')
      const ws = FakeSocket.all[0]!
      mocks.getConversation.mockResolvedValue(session({ turnStates: { first: state === 'completed' ? 'succeeded' : 'absent' } }))
      ws.open()
      ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
      await flushPromises()
      expect(chat.queued.value).toHaveLength(1)
      mocks.getConversation.mockClear()
      mocks.listConversationMessages.mockClear()
      if (state === 'waiting') mocks.getConversation.mockResolvedValue(session({ waiting: 1, turnStates: { first: 'queued' } }))
      if (state === 'unavailable') mocks.getConversation.mockRejectedValue(new Error('offline'))
      if (state === 'completed') mocks.listConversationMessages.mockResolvedValue([
        { id: 'first', role: 'user', content: 'A' },
        { id: 'reply:first', role: 'assistant', content: 'done' },
      ])
      accept()
      expect(await sent).toBe(true)
      expect(chat.queued.value).toHaveLength(1)
      if (state === 'confirmed') ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [{ id: 'first', text: 'A', images: [] }] })
      if (state === 'switched') {
        mocks.getConversation.mockResolvedValue(session({ id: 's2' }))
        id.value = 's2'
      }
      await vi.advanceTimersByTimeAsync(120_000)
      const kept = ['waiting', 'unavailable', 'confirmed'].includes(state)
      expect(chat.queued.value).toHaveLength(kept ? 1 : 0)
      if (state === 'switched') {
        expect(mocks.getConversation.mock.calls.map(call => call[0])).not.toContain('s1')
        return
      }
      if (state === 'waiting' || state === 'unavailable') {
        expect(mocks.getConversation.mock.calls.length).toBeGreaterThan(1)
      } else expect(mocks.getConversation).toHaveBeenCalledTimes(state === 'confirmed' ? 0 : 1)
      expect(chat.session.value?.waiting).toBe(kept ? 1 : 0)
      expect(chat.turns.value.map(row => row.text)).toEqual(state === 'completed' ? ['A', 'done'] : [])
      expect(chat.busy.value).toBe(false)
      expect(FakeSocket.all).toHaveLength(1)
      expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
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
      mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'one' })
        .mockResolvedValueOnce({ waiting: 1, userMsgId: 'two' })
      let release!: () => void
      mocks.getConversation.mockImplementationOnce(() => new Promise(resolve => { release = () => resolve(session({ turnStates: { one: 'absent' } })) }))
      await chat.send('A')
      await vi.advanceTimersByTimeAsync(1000)
      await chat.send('B')
      const item = { id: 'one', text: 'A', images: [] }
      if (update) ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
      release()
      await flushPromises()
      expect(chat.queued.value.map(q => q.text)).toEqual(update ? ['A', 'B'] : ['B'])
      expect(chat.queued.value.at(-1)?.local).toBe(true)
      expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(2)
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
      mocks.sendConversationTurn.mockRejectedValueOnce(error)
      expect(await chat.send('A')).toBe(false)
      expect(chat.actionError.value).toBeTruthy()
      const clientMessageId = outcome === 'different' ? 'another-tab' : mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId
      if (outcome === 'expired') await vi.advanceTimersByTimeAsync(61_000)
      const item = { id: 'server', text: 'A', images: [], clientMessageId }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [item] })
      expect(chat.queued.value).toEqual([item])
      expect(chat.actionError.value === '').toBe(outcome === 'unknown')
      expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('distinguishes a server-confirmed active turn from a queued or optimistic local UUID', async () => {
    const { chat, app, ws, id } = await openChat()
    await chat.send('question')
    expect(chat.confirmedActiveId.value).toBe('')
    const item = { id: 'server', clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId, text: 'question' }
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
    mocks.getConversation.mockResolvedValue(session({ busy: true, waiting: 1 }))
    let reject!: (error: Error) => void
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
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
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise(resolve => { accept = () => resolve({ waiting: 1, userMsgId: 'new' }) }))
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
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [] })
    mocks.sendConversationTurn.mockRejectedValueOnce(new Error('response lost'))
    const pending = chat.send('next')
    const queued = { id: 'new', text: 'next', images: [], clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [queued] })
    expect(await pending).toBe(true)
    expect(chat.actionError.value).toBe('')
    expect(chat.queued.value).toEqual([queued])
    app.unmount()
  })

  it('keeps accepted rows when the HTTP send fails after socket acknowledgement', async () => {
    const { chat, app, ws } = await openChat()
    let reject!: (error: Error) => void
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const pending = chat.send('accepted')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'confirmed', text: 'accepted', images: [], clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId } })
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
    mocks.sendConversationTurn.mockImplementationOnce(() => new Promise((done, fail) => { resolve = done; reject = fail }))
    const pending = chat.send('old draft')
    mocks.getConversation.mockResolvedValueOnce(session({ id: 's2' })).mockResolvedValue(session())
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
    acknowledge('remote-removed')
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
    acknowledge('completed')
    await chat.send('completed while disconnected')
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'completed', text: 'completed while disconnected', images: [] }] })
    mocks.listConversationMessages.mockResolvedValue([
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
    acknowledge('tools')
    await chat.send('run tool')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'tools', text: 'run tool', images: [] } })
    ws.emit(acp('reply'))
    const tool = { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'tool_call', toolCallId: 'tool-1', title: 'Read', status: 'completed', rawOutput: 'important result' } } }
    ws.emit({ type: 'acp', data: tool })
    mocks.listConversationMessages.mockResolvedValue([
      { id: 'tools', sessionId: 's1', role: 'user', content: 'run tool', createdAt: '' },
      { id: 'answer', sessionId: 's1', role: 'assistant', content: 'reply', createdAt: '' },
    ])
    ws.emit({ type: 'session', event: 'turn_done' })
    await flushPromises()
    expect(chat.turns.value.filter(row => row.role === 'agent')).toHaveLength(1)
    expect(chat.turns.value[1]?.tools[0]?.output).toBe('important result')
    mocks.listConversationMessages.mockResolvedValue([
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
    mocks.listConversationMessages.mockImplementationOnce(() => new Promise(resolve => { releaseHistory = resolve }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    expect(chat.canSend.value).toBe(false)
    expect(await chat.send('continue')).toBe(false)
    expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
    releaseHistory([
      { id: 'old-user', sessionId: 's1', role: 'user', content: 'continue', createdAt: '' },
      { id: 'old-answer', sessionId: 's1', role: 'assistant', content: 'old reply', createdAt: '' },
    ])
    await flushPromises()
    expect(chat.canSend.value).toBe(true)
    acknowledge('new-user')
    await chat.send('continue')
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'new-user', text: 'continue', images: [] } })
    ws.emit(acp('new reply'))
    expect(chat.turns.value.filter(row => row.role === 'user').map(row => row.id)).toEqual(['u:old-user', 'u:new-user'])
    expect(chat.turns.value.filter(row => row.role === 'agent').map(row => row.text)).toEqual(['old reply', 'new reply'])
    app.unmount()
  })

  it('retries a failed initial history read before enabling the composer', async () => {
    vi.useFakeTimers()
    mocks.listConversationMessages.mockRejectedValueOnce(new Error('temporary history failure')).mockResolvedValue([])
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    expect(chat.canSend.value).toBe(false)
    await vi.advanceTimersByTimeAsync(2500)
    expect(chat.canSend.value).toBe(true)
    expect(mocks.listConversationMessages).toHaveBeenCalledTimes(2)
    app.unmount()
    vi.useRealTimers()
  })

  it('adopts the active repeated prompt before its queued twin on a resume snapshot', async () => {
    const { chat, app, ws } = await openChat()
    acknowledge('active-same', 'queued-same')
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
    acknowledge('blob-in-data')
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

  it('retries a lost stop with the original IDs after B has started and C is waiting', async () => {
    vi.useFakeTimers()
    const { app, chat, ws } = await openChat()
    try {
      const a = { id: 'A', text: 'first' }
      const b = { id: 'B', text: 'second' }
      const c = { id: 'C', text: 'third' }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: a, items: [b, c] })
      await chat.cancel()
      const { turnId, controlId } = JSON.parse(ws.sent[0]!)
      expect(turnId).toBe('A')
      expect(controlId).toMatch(/^[a-f0-9-]{36}$/)
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: b, items: [c] })
      ws.emit({ type: 'cancel_ack', ok: true, turnId: 'B', controlId })
      mocks.cancelConversationTurn.mockResolvedValueOnce({ ok: true, turnId, controlId, state: 'active' })
      await vi.advanceTimersByTimeAsync(4100)
      expect(mocks.cancelConversationTurn).toHaveBeenCalledExactlyOnceWith('s1', { turnId, controlId })
      expect(chat.confirmedActiveId.value).toBe('B')
      expect(chat.queued.value.map(item => item.id)).toEqual(['C'])
      await chat.cancel()
      const next = JSON.parse(ws.sent[1]!)
      expect(next.turnId).toBe('B')
      expect(next.controlId).not.toBe(controlId)
      ws.emit({ ...next, type: 'cancel_ack', ok: true, state: 'active' })
      await vi.advanceTimersByTimeAsync(4100)
      expect(mocks.cancelConversationTurn).toHaveBeenCalledTimes(1)
    } finally {
      app.unmount()
      vi.useRealTimers()
    }
  })

  it('sends cancel over the socket', async () => {
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    await chat.cancel()
    expect(ws.sent).toEqual([])
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'original', text: 'A' } })
    await chat.cancel()
    expect(ws.sent.map(frame => JSON.parse(frame))).toEqual([{ type: 'cancel', turnId: 'original', controlId: expect.stringMatching(/^[a-f0-9-]{36}$/) }])
    app.unmount()
  })

  it('keeps the primary model after a reset even when the session opened on an auxiliary model', async () => {
    mocks.getConversation.mockResolvedValue(session({ initialModelId: 'aux', initialConfigurationId: 'original' }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(chat.currentModelId.value).toBe('')
    expect(chat.currentConfigurationId.value).toBe('')
    expect(await chat.setCurrentModel('')).toBe(true)
    expect(mocks.setConversationModel).not.toHaveBeenCalled()
    app.unmount()
  })

  it('switches the saved model for later turns', async () => {
    mocks.getConversation.mockResolvedValue(session({ initialModelId: 'aux', currentModelId: 'aux' }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(chat.currentModelId.value).toBe('aux')
    mocks.setConversationModel.mockResolvedValue(session({ initialModelId: 'aux', currentModelId: 'aux2' }))
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'hi', images: [] }, userMsgId: 'q1' })
    const pending = chat.setCurrentModel('aux2')
    expect(chat.currentModelId.value).toBe('aux2')
    expect(await pending).toBe(true)
    expect(mocks.setConversationModel).toHaveBeenCalledWith('s1', 'aux2')

    ws.emit({ type: 'session', event: 'turn_done', interrupted: false })
    app.unmount()
  })

  it.each(['success', 'failure', 'consecutive'])('keeps a model save valid across sidebar refresh (%s)', async (mode) => {
    const sandbox = { id: 9, name: 'sb', status: 'running', connected: true, keepAlive: false }
    const initial = session({ currentModelId: 'old', sandboxId: 9, sandbox })
    mocks.getConversation.mockResolvedValue(initial)
    let finish!: () => void
    mocks.setConversationModel.mockImplementationOnce(() => new Promise((resolve, reject) => {
      finish = () => mode === 'failure'
        ? reject(Object.assign(new Error('nope'), { code: 'model_not_in_configuration' }))
        : resolve(session({ currentModelId: 'new' }))
    }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const first = chat.setCurrentModel('new')
      await flushPromises()
      mocks.setConversationModel.mockResolvedValueOnce(session({ currentModelId: 'last' }))
      const last = mode === 'consecutive' ? chat.setCurrentModel('last') : undefined
      mocks.listConversations.mockResolvedValueOnce({ sessions: [{ ...initial, sandbox: { ...sandbox, keepAlive: true } }] })
      await useConversations().refresh()
      await flushPromises()
      finish()
      expect(await first).toBe(mode !== 'failure')
      if (last) expect(await last).toBe(true)
      expect(chat.currentModelId.value).toBe(mode === 'failure' ? 'old' : last ? 'last' : 'new')
      if (mode === 'failure') expect(chat.actionError.value).toContain('不在该 Agent 的模型配置中')
      expect(chat.modelChangePending.value).toBe(false)
      expect(chat.session.value?.sandbox?.keepAlive).toBe(true)
    } finally { app.unmount() }
  })

  it('restores the previous model when saving the selection fails', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'aux', initialModelId: 'primary' }))
    mocks.setConversationModel.mockRejectedValueOnce(Object.assign(new Error('nope'), { code: 'model_not_in_configuration' }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('other')).toBe(false)
    expect(chat.currentModelId.value).toBe('aux')
    expect(chat.actionError.value).toContain('不在该 Agent 的模型配置中')
    app.unmount()
  })

  it('restores the confirmed route and capabilities when changing groups fails', async () => {
    mocks.getConversation.mockResolvedValue(session({
      currentModelId: 'aux', currentConfigurationId: 'account-a', backend: 'codex',
      reasoningEffort: 'high', reasoningEfforts: ['low', 'high'], serviceTiers: ['fast'],
    }))
    mocks.setConversationModel.mockRejectedValueOnce(Object.assign(new Error('nope'), { code: 'model_not_in_configuration' }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const pending = chat.setCurrentModel(modelRouteValue('account-b', 'aux'))
      expect(chat.currentConfigurationId.value).toBe('account-b')
      expect(chat.session.value?.reasoningEfforts).toEqual([])
      expect(await pending).toBe(false)
      expect(chat.currentConfigurationId.value).toBe('account-a')
      expect(chat.currentModelId.value).toBe('aux')
      expect(chat.session.value?.backend).toBe('codex')
      expect(chat.currentReasoningEffort.value).toBe('high')
      expect(chat.session.value?.reasoningEfforts).toEqual(['low', 'high'])
      expect(chat.session.value?.serviceTiers).toEqual(['fast'])
      expect(chat.actionError.value).toContain('不在该 Agent 的模型配置中')
      expect(chat.modelChangePending.value).toBe(false)
    } finally { app.unmount() }
  })

  it('changes the effort optimistically during a reply and keeps the model unchanged', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'aux', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.setConversationReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolve = done }))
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
    expect(mocks.setConversationReasoningEffort).toHaveBeenCalledWith('s1', 'high')
    expect(mocks.setConversationModel).not.toHaveBeenCalled()
    resolve(session({ currentModelId: 'aux', reasoningEffort: 'high', reasoningEfforts: ['low', 'high'] }))
    expect(await pending).toBe(true)
    expect(chat.currentModelId.value).toBe('aux')
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
    await flushPromises()
    app.unmount()
  })

  it('serializes Fast after effort, ignores stale acknowledgements and rolls back only the failed Fast choice', async () => {
    const initial = { currentModelId: 'gpt-6.2-sol', reasoningEffort: 'low', serviceTier: '', serviceTiers: ['fast'] }
    mocks.getConversation.mockResolvedValue(session(initial))
    let resolveEffort!: (value: ReturnType<typeof session>) => void
    let rejectFast!: (error: Error) => void
    mocks.setConversationReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolveEffort = done }))
    mocks.setConversationServiceTier.mockImplementationOnce(() => new Promise((_, reject) => { rejectFast = reject }))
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
    expect(mocks.setConversationServiceTier).not.toHaveBeenCalled()
    ws.emit({ type: 'session', event: 'model', ...initial })
    expect(chat.currentServiceTier.value).toBe('fast')
    resolveEffort(session({ ...initial, reasoningEffort: 'high' }))
    expect(await effort).toBe(true)
    await flushPromises()
    expect(mocks.setConversationServiceTier).toHaveBeenCalledWith('s1', 'fast')
    expect(chat.currentServiceTier.value).toBe('fast')
    rejectFast(Object.assign(new Error('Fast unavailable'), { code: 'service_tier_unavailable' }))
    expect(await fast).toBe(false)
    expect(chat.currentServiceTier.value).toBe('')
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentModelId.value).toBe('gpt-6.2-sol')
    app.unmount()
  })

  it('does not let background metadata reads overwrite a pending effort selection', async () => {
    mocks.getConversation.mockResolvedValue(session({ reasoningEffort: 'low' }))
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.setConversationReasoningEffort.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const { chat, app } = mountChat()
    await flushPromises()
    const pending = chat.setCurrentReasoningEffort('high')
    await flushPromises()
    await chat.refreshSession()
    expect(mocks.getConversation).toHaveBeenCalledTimes(1)
    const ws = FakeSocket.all[0]!
    ws.open()
    ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [], status: 'closing', reasoningEffort: 'low' })
    await flushPromises()
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.canSend.value).toBe(false)
    resolve(session({ reasoningEffort: 'high' }))
    expect(await pending).toBe(true)
    expect(chat.status.value).toBe('closing')
    expect(chat.currentReasoningEffort.value).toBe('high')
    app.unmount()
  })

  it('serializes slider choices and rolls a failed latest choice back to the last confirmed effort', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'aux', reasoningEffort: 'low' }))
    let resolveFirst!: (value: ReturnType<typeof session>) => void
    let rejectSecond!: (error: Error) => void
    mocks.setConversationReasoningEffort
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
    expect(mocks.setConversationReasoningEffort).toHaveBeenCalledTimes(1)
    resolveFirst(session({ currentModelId: 'aux', reasoningEffort: 'medium' }))
    expect(await first).toBe(true)
    await flushPromises()
    expect(mocks.setConversationReasoningEffort.mock.calls.map(call => call[1])).toEqual(['medium', 'high'])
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
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    let resolveModel!: (value: ReturnType<typeof session>) => void
    mocks.setConversationModel.mockImplementationOnce(() => new Promise(done => { resolveModel = done }))
    mocks.setConversationReasoningEffort.mockResolvedValueOnce(session({ currentModelId: 'new', reasoningEffort: 'high', reasoningEfforts: ['high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    const modelRequest = chat.setCurrentModel('new')
    const effortRequest = chat.setCurrentReasoningEffort('high')
    expect(chat.currentModelId.value).toBe('new')
    expect(chat.modelChangePending.value).toBe(true)
    expect(chat.session.value?.reasoningEfforts).toEqual([])
    await flushPromises()
    expect(mocks.setConversationReasoningEffort).not.toHaveBeenCalled()
    resolveModel(session({ currentModelId: 'new', reasoningEffort: 'low', reasoningEfforts: ['high'] }))
    expect(await modelRequest).toBe(true)
    expect(await effortRequest).toBe(true)
    expect(chat.currentReasoningEffort.value).toBe('high')
    expect(chat.currentModelId.value).toBe('new')
    expect(chat.modelChangePending.value).toBe(false)
    app.unmount()
  })

  it('writes the new model highest effort when a switch clears the saved level', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'high'] }))
    mocks.setConversationModel.mockResolvedValue(session({ currentModelId: 'gemini-4-argon', reasoningEffort: '', reasoningEfforts: ['low', 'medium', 'high'] }))
    mocks.setConversationReasoningEffort.mockResolvedValue(session({ currentModelId: 'gemini-4-argon', reasoningEffort: 'high', reasoningEfforts: ['low', 'medium', 'high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('gemini-4-argon')).toBe(true)
    expect(mocks.setConversationModel).toHaveBeenCalledWith('s1', 'gemini-4-argon')
    expect(mocks.setConversationReasoningEffort).toHaveBeenCalledWith('s1', 'high')
    expect(chat.currentReasoningEffort.value).toBe('high')
    app.unmount()
  })

  it('does not raise a lower effort that the new model still accepts', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'old', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium', 'high'] }))
    mocks.setConversationModel.mockResolvedValue(session({ currentModelId: 'gemini-4-argon', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium', 'high'] }))
    const { chat, app } = mountChat()
    await flushPromises()
    expect(await chat.setCurrentModel('gemini-4-argon')).toBe(true)
    expect(mocks.setConversationReasoningEffort).not.toHaveBeenCalled()
    expect(chat.currentReasoningEffort.value).toBe('low')
    app.unmount()
  })

  it.each([false, true])('ignores an old session effort response after navigation (failure: %s)', async (fails) => {
    mocks.getConversation.mockResolvedValueOnce(session({ reasoningEffort: 'low' }))
      .mockResolvedValueOnce(session({ id: 's2', reasoningEffort: 'medium' }))
    let resolve!: (value: ReturnType<typeof session>) => void
    let reject!: (error: Error) => void
    mocks.setConversationReasoningEffort.mockImplementationOnce(() => new Promise((done, fail) => { resolve = done; reject = fail }))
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

  it('ignores stale model events during an effort write and restores the last saved settings on rejection', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'aux', reasoningEffort: 'low', reasoningEfforts: ['low', 'medium'] }))
    let reject!: (error: Error) => void
    mocks.setConversationReasoningEffort.mockImplementationOnce(() => new Promise((_, fail) => { reject = fail }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      const pending = chat.setCurrentReasoningEffort('high')
      await flushPromises()
      ws.emit({ type: 'session', event: 'model', currentModelId: 'aux', reasoningEffort: 'medium', reasoningEfforts: ['medium'] })
      expect(chat.currentReasoningEffort.value).toBe('high')
      reject(new Error('effort unavailable'))
      expect(await pending).toBe(false)
      expect(chat.currentReasoningEffort.value).toBe('low')
      expect(chat.session.value?.reasoningEfforts).toEqual(['low', 'medium'])
      expect(chat.actionError.value).not.toBe('')
    } finally { app.unmount() }
  })

  it('clears model controls when the next model reports no selectable tiers or efforts', async () => {
    mocks.getConversation.mockResolvedValue(session({
      currentModelId: 'full', reasoningEfforts: ['high'], defaultReasoningEffort: 'high', serviceTiers: ['fast'],
    }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      ws.emit({ type: 'session', event: 'model', currentModelId: 'basic', reasoningEfforts: null, serviceTiers: null })
      expect(chat.session.value?.reasoningEfforts).toEqual([])
      expect(chat.session.value?.defaultReasoningEffort).toBeUndefined()
      expect(chat.session.value?.serviceTiers).toEqual([])
      expect(await chat.setCurrentServiceTier('fast')).toBe(false)
      expect(mocks.setConversationServiceTier).not.toHaveBeenCalled()
    } finally {
      app.unmount()
    }
  })

  it('drops the previous sandbox when a status frame clears its ID before HTTP refresh', async () => {
    mocks.getConversation.mockResolvedValue(session({ sandboxId: 9, sandbox: { id: 9, paused: true } }))
    const { chat, app } = mountChat()
    try {
      await flushPromises()
      const ws = FakeSocket.all[0]!
      ws.open()
      await flushPromises()
      mocks.getConversation.mockRejectedValueOnce(new Error('offline'))
      ws.emit({ type: 'session', event: 'status', status: 'closed', sandboxId: 0, error: '' })
      await flushPromises()
      expect(chat.session.value?.sandboxId).toBe(0)
      expect(chat.session.value?.sandbox).toBeUndefined()
    } finally {
      app.unmount()
    }
  })

  it('applies effort-only WebSocket updates without changing the model', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'aux', reasoningEffort: 'low' }))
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
    mocks.getConversation
      .mockResolvedValueOnce(session({ status: 'running', currentModelId: 'old' }))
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
      reasoningEffort: 'high',
      serviceTier: 'fast',
    })
    await flushPromises()
    expect(chat.session.value?.status).toBe('closed')
    expect(chat.session.value?.error).toBe('会话已关闭')
    expect(chat.session.value?.sandboxId).toBe(9)
    expect(chat.session.value?.currentModelId).toBe('model-b')
    expect(chat.session.value?.reasoningEffort).toBe('high')
    expect(chat.session.value?.serviceTier).toBe('fast')
    expect(mocks.getConversation).toHaveBeenCalledTimes(2)
    releaseStale(session({ status: 'running', currentModelId: 'old' }))
    await flushPromises()
    expect(chat.session.value?.status).toBe('closed')
    expect(chat.session.value?.error).toBe('会话已关闭')
    expect(chat.session.value?.sandboxId).toBe(9)
    expect(chat.session.value?.currentModelId).toBe('model-b')
    expect(chat.session.value?.reasoningEffort).toBe('high')
    expect(chat.session.value?.serviceTier).toBe('fast')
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
    mocks.listConversationMessages.mockResolvedValue([
      { id: 'q1', role: 'user', content: 'ask' },
      { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: 'initial fragment and full answer', status },
    ])
    await chat.retryHistory()
    expect(chat.turns.value[1]).toMatchObject({ text: 'initial fragment', streaming: true })
    mocks.getConversation.mockClear()
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ text: 'initial fragment and full answer', streaming: false })
    expect(chat.busy.value).toBe(false)
    expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
    await chat.retryHistory()
    expect(mocks.getConversation).toHaveBeenCalledOnce()
    app.unmount()
  })

  async function openWithQueuedSend() {
    const { chat, app, ws } = await openChat()
    const activeItem = { id: 'q1', text: 'ask' }
    const next = { id: 'q2', text: 'next' }
    ws.emit({ type: 'session', event: 'turn_begin', item: activeItem })
    ws.emit(acp('first'))
    mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
    await chat.send(next.text)
    ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [next] })
    expect(chat.queued.value.map(item => item.id)).toEqual([next.id])
    const history = [
      { id: activeItem.id, role: 'user', content: activeItem.text },
      { id: 'reply:q1', turnId: activeItem.id, role: 'assistant', content: 'first complete', status: 'ok' },
    ]
    mocks.getConversation.mockClear().mockResolvedValue(session({ turnStates: { q2: 'absent' } }))
    mocks.listConversationMessages.mockClear().mockResolvedValue(history)
    return { chat, app, ws, history }
  }

  it.each(['completed', 'withdrawn'])('checks fresh history after idle before clearing a disconnected queue (%s)', async outcome => {
    const { chat, app, ws, history } = await openWithQueuedSend()
    const final = outcome === 'completed' ? [
      ...history,
      { id: 'q2', role: 'user', content: 'next' },
      { id: 'reply:q2', role: 'assistant', turnId: 'q2', content: 'another answer', status: 'ok' },
    ] : history
    mocks.getConversation.mockResolvedValue(session({ turnStates: { q2: outcome === 'completed' ? 'succeeded' : 'absent' } }))
    mocks.listConversationMessages.mockResolvedValueOnce(history).mockResolvedValue(final)
    ws.onclose?.()
    await flushPromises()
    expect(mocks.getConversation).toHaveBeenCalledOnce()
    expect(mocks.listConversationMessages).toHaveBeenCalledTimes(2)
    expect(chat.turns.value.map(row => row.text)).toEqual(final.map(row => row.content))
    expect(chat.queued.value).toEqual([])
    expect(chat.busy.value).toBe(false)
    expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
    app.unmount()
  })

  it.each(['withdrawn', 'unconfirmed'])(
    'checks a send disconnected before its first queue snapshot (%s)', async state => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'q1', text: 'ask' } })
      ws.emit(acp('first'))
      if (state !== 'unconfirmed') mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: 'q2' })
      await chat.send('next')
      mocks.listConversationMessages.mockResolvedValue([
        { id: 'q1', role: 'user', content: 'ask' },
        { id: 'reply:q1', turnId: 'q1', role: 'assistant', content: 'first complete', status: 'ok' },
      ])
      mocks.getConversation.mockResolvedValue(session({ turnStates: { q2: 'absent' } }))
      ws.onclose?.()
      await flushPromises()
      const removed = state === 'withdrawn'
      expect(chat.queued.value.map(item => item.text)).toEqual(removed ? [] : ['next'])
      expect(chat.turns.value[1]?.text).toBe(removed ? 'first complete' : 'first')
      expect(chat.busy.value).toBe(!removed)
      app.unmount()
    },
  )

  it.each(['waiting', 'unavailable', 'history failed', 'new send'])('keeps an unverified disconnected queue (%s)', async reason => {
    const { chat, app, ws, history } = await openWithQueuedSend()
    if (reason === 'waiting') mocks.getConversation.mockResolvedValueOnce(session({ waiting: 1 }))
    if (reason === 'unavailable') mocks.getConversation.mockRejectedValueOnce(new Error('offline'))
    if (reason === 'history failed') mocks.listConversationMessages.mockResolvedValueOnce(history).mockRejectedValueOnce(new Error('offline'))
    if (reason === 'new send') mocks.listConversationMessages.mockResolvedValueOnce(history).mockImplementationOnce(async () => {
      await chat.send('later')
      return history
    })
    ws.onclose?.()
    await flushPromises()
    expect(mocks.getConversation).toHaveBeenCalledOnce()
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
      mocks.getConversation.mockClear().mockResolvedValue(session({ turnStates: { q2: 'absent' } }))
      mocks.listConversationMessages.mockClear().mockResolvedValue(completed)
      return context
    }

    it.each([1, 2])('restores execution %i even when a later queue edit precedes replay', async epoch => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        const snapshot = { type: 'session', event: 'queue_state', busy: true, activeItem: first }
        ws.emit({ ...snapshot, revision: 1, items: [], seq: -1 })
        const begin = { type: 'session', event: 'turn_begin', item: first }
        ws.emit({ ...begin, revision: 2, executionEpoch: 1, seq: 0 })
        ws.emit({ ...acp('Hello'), seq: 1 })
        expect(chat.turns.value.at(-1)?.text).toBe('Hello')

        mocks.getConversation.mockResolvedValue(session({ busy: true }))
        ws.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all[1]!
        again.open()
        again.emit({ ...snapshot, revision: 5, executionEpoch: epoch, items: [next], seq: 3 })
        // On takeover the new owner replays from the beginning. An ordinary
        // reconnect receives only the suffix following the saved cursor.
        if (epoch === 2) again.emit({ ...begin, revision: 3, executionEpoch: epoch, seq: 2 })
        again.emit({ ...acp(epoch === 2 ? 'Hello, world' : ', world'), seq: 3 })
        await flushPromises()
        expect(chat.turns.value.at(-1)).toMatchObject({ text: 'Hello, world', executionEpoch: epoch })
        expect(chat.queued.value.map(row => row.id)).toEqual([next.id])
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['streaming', 'turn_done', 'error'])('rechecks a missed withdrawal on busy resubscribe (first turn: %s)', async state => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        const snapshot = { type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [] }
        ws.emit({ ...snapshot, seq: 1 })
        ws.emit({ ...acp('first'), seq: 2 })
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
        await chat.send(next.text)
        // The socket missed both the enqueue and another viewer's removal.
        // Neither frame replays, and the original receipt timer has elapsed.
        mocks.listConversationMessages.mockResolvedValue([completed[0]])
        mocks.getConversation.mockResolvedValue(session({ busy: true }))
        ws.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all[1]!
        again.open()
        again.emit({ ...snapshot, seq: 4 })
        await flushPromises()
        if (state !== 'streaming') {
          mocks.listConversationMessages.mockResolvedValue(completed)
          again.emit({ type: 'session', event: state, userMsgId: first.id, seq: 5, busy: false, waiting: 0, items: [] })
          await flushPromises()
        }
        expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
        mocks.getConversation.mockResolvedValue(session({ busy: state === 'streaming', turnStates: { [next.id]: 'absent' } }))
        await vi.advanceTimersByTimeAsync(1100)
        expect(mocks.getConversation).toHaveBeenLastCalledWith('s1', expect.anything(), [next.id])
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
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
        await chat.send(next.text)
        mocks.getConversation.mockReturnValueOnce(new Promise(() => {}))
        await vi.advanceTimersByTimeAsync(1100)
        const signal = mocks.getConversation.mock.calls.at(-1)![1] as AbortSignal
        ws.emit(snapshot)
        expect(signal.aborted).toBe(true)
        mocks.getConversation.mockResolvedValueOnce(session({ busy: true, turnStates: {} }))
        await vi.advanceTimersByTimeAsync(1100)
        expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
        mocks.getConversation.mockReturnValueOnce(new Promise(() => {}))
        await vi.advanceTimersByTimeAsync(2100)
        const retry = mocks.getConversation.mock.calls.at(-1)![1] as AbortSignal
        expect(retry.aborted).toBe(false)
        ws.onclose?.()
        expect(retry.aborted).toBe(true)
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('keeps the session busy for a server waiter after turn_done', async () => {
      const { chat, app, ws } = await streamingWithQueue()
      ws.emit({ type: 'session', event: 'turn_done', busy: false, waiting: 1, items: [next] })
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
      expect(mocks.getConversation).toHaveBeenCalledOnce()
      app.unmount()
    })

    function pagedHistory(count: number, beforeOlder?: () => void) {
      const items = Array.from({ length: count }, (_, i) => ({ id: 'other' + i, text: 'next' + i }))
      const history = [...completed, ...items.flatMap(item => [
        { id: item.id, role: 'user', content: item.text },
        { id: 'reply:' + item.id, turnId: item.id, role: 'assistant', content: item.text + ' complete', status: 'ok' },
      ])]
      mocks.getConversation.mockResolvedValue(session({ turnStates: Object.fromEntries(items.map(item => [item.id, 'succeeded'])) }))
      mocks.listConversationMessagePage.mockImplementation(async (_id: string, limit: number, cursor?: string) => {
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
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: first.id })
        await chat.send(first.text)
        const activeItem = { ...first, clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
        let olderReads = 0
        const { history, items } = pagedHistory(10, () => {
          olderReads++
          if (mode === 'cursor failed' && olderReads === 1) throw new Error('offline')
        })
        ws.emit({ type: 'session', event: 'turn_begin', item: activeItem })
        ws.emit(acp('first'))
        ws.emit({ type: 'session', event: 'queue_state', activeItem, busy: true, items })

        if (mode === 'between turns') ws.emit({ type: 'session', event: 'turn_done', items, busy: true })
        if (mode === 'offline read stalled') mocks.listConversationMessagePage.mockReturnValueOnce(new Promise(() => {}))
        else if (mode === 'offline read failed') mocks.listConversationMessagePage.mockRejectedValueOnce(new Error('offline'))
        else mocks.getConversation.mockResolvedValueOnce(session({ busy: true }))
        ws.onclose?.()
        await flushPromises()
        const pending = mocks.listConversationMessagePage.mock.calls.at(-1)![3] as AbortSignal
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        const running = mode === 'next turn'
        again.open()
        again.emit({ type: 'session', event: 'queue_state', busy: running, activeItem: running ? next : undefined, items: [] })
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
        expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it('never looks for an unconfirmed send in older pages on reconnect', async () => {
      vi.useFakeTimers()
      const { chat, app, ws } = await openChat()
      try {
        ws.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await chat.send('unconfirmed')
        const older = vi.fn()
        pagedHistory(10, older)
        ws.onclose?.()
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        again.open()
        again.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(older).not.toHaveBeenCalled()
        expect(chat.queued.value).toMatchObject([{ text: 'unconfirmed', local: true }])
        expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['missing reply', 'stalled cursor', 'read error'])('keeps a stream across an unverified history gap (%s)', async reason => {
      const { chat, app, ws } = await streamingWithQueue()
      const page = { messages: [{ id: next.id, role: 'user', content: next.text }], hasMore: true }
      mocks.listConversationMessagePage.mockClear().mockImplementation(async (_id: string, _limit: number, cursor?: string) => {
        if (!cursor || reason === 'stalled cursor') return page
        if (reason === 'read error') throw new Error('offline')
        return { messages: [completed[0]], hasMore: false }
      })
      ws.onclose?.()
      await flushPromises()
      expect(mocks.listConversationMessagePage).toHaveBeenCalledTimes(3)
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
      mocks.getConversation.mockResolvedValue(session({ turnStates: { q2: outcome === 'completed' ? 'succeeded' : 'absent' } }))
      mocks.listConversationMessages.mockResolvedValueOnce(completed).mockResolvedValue(history)
      ws.onclose?.()
      await flushPromises()
      expect(chat.link.value).toBe('reconnecting')
      expect(chat.turns.value.map(row => row.text)).toEqual(history.map(row => row.content))
      expect(chat.turns.value.some(row => row.streaming)).toBe(false)
      expect(chat.queued.value).toEqual([])
      expect(chat.busy.value).toBe(false)
      expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
      expect(mocks.listConversationMessages).toHaveBeenCalledTimes(2)
      await chat.retryHistory()
      expect(mocks.getConversation).toHaveBeenCalledOnce()
      app.unmount()
    })

    it.each(['withdrawn', 'completed', 'unconfirmed'])('checks a send disconnected before its first queue snapshot (%s)', async outcome => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: first })
      ws.emit(acp('first'))
      if (outcome !== 'unconfirmed') mocks.sendConversationTurn.mockResolvedValueOnce({ waiting: 1, userMsgId: next.id })
      await chat.send(next.text)
      expect(chat.queued.value).toMatchObject([{ text: next.text, local: true }])
      const history = outcome === 'completed' ? [
        ...completed,
        { id: next.id, role: 'user', content: next.text },
        { id: 'reply:q2', turnId: next.id, role: 'assistant', content: 'second complete', status: 'ok' },
      ] : completed
      mocks.getConversation.mockClear().mockResolvedValue(session({ turnStates: { q2: outcome === 'completed' ? 'succeeded' : 'absent' } }))
      mocks.listConversationMessages.mockResolvedValueOnce(completed).mockResolvedValue(history)
      ws.onclose?.()
      await flushPromises()
      const pending = outcome === 'unconfirmed'
      expect(chat.queued.value.map(row => row.text)).toEqual(pending ? [next.text] : [])
      expect(chat.turns.value.map(row => row.text)).toEqual(pending ? [first.text, 'first'] : history.map(row => row.content))
      expect(chat.busy.value).toBe(pending)
      expect(mocks.getConversation).toHaveBeenCalledTimes(pending ? 0 : 1)
      expect(mocks.sendConversationTurn).toHaveBeenCalledOnce()
      app.unmount()
    })

    it('retires a withdrawn local send already acknowledged by the queue even if HTTP returns last', async () => {
      const { chat, app, ws } = await streamingWithQueue()
      let accept!: () => void
      mocks.sendConversationTurn.mockReturnValueOnce(new Promise(resolve => {
        accept = () => resolve({ waiting: 2, userMsgId: 'q3' })
      }))
      const sending = chat.send('third')
      const third = { id: 'q3', text: 'third', clientMessageId: mocks.sendConversationTurn.mock.calls[0]![1].clientMessageId }
      ws.emit({ type: 'session', event: 'queue_state', busy: true, activeItem: first, items: [next, third] })
      expect(chat.queued.value.map(row => row.id)).toEqual(['q2', 'q3'])
      mocks.listConversationMessages.mockResolvedValue([
        ...completed,
        { id: next.id, role: 'user', content: next.text },
        { id: 'reply:q2', turnId: next.id, role: 'assistant', content: 'second complete', status: 'ok' },
      ])
      mocks.getConversation.mockResolvedValue(session({ turnStates: { q2: 'succeeded', q3: 'absent' } }))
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
      if (reason === 'busy') mocks.getConversation.mockResolvedValue(session({ busy: true }))
      if (reason === 'waiting') mocks.getConversation.mockResolvedValue(session({ waiting: 1 }))
      if (reason === 'unavailable') mocks.getConversation.mockRejectedValue(new Error('offline'))
      if (reason === 'history failed') mocks.listConversationMessages.mockResolvedValueOnce(completed).mockRejectedValueOnce(new Error('offline'))
      if (reason === 'local send') await chat.send('pending')
      ws.onclose?.()
      await flushPromises()
      expect(chat.turns.value[1]).toMatchObject({ text: 'first', streaming: true })
      expect(chat.queued.value.map(row => row.text)).toEqual(reason === 'local send' ? ['second', 'pending'] : ['second'])
      expect(chat.busy.value).toBe(true)
      expect(mocks.getConversation).toHaveBeenCalledTimes(reason === 'local send' ? 0 : 1)
      expect(mocks.listConversationMessages).toHaveBeenCalledTimes(reason === 'history failed' ? 2 : 1)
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
        mocks.listConversationMessages.mockResolvedValueOnce(completed).mockImplementationOnce(() => new Promise(() => {}))
        ws.onclose?.()
        await flushPromises()
        const pending = mocks.listConversationMessagePage.mock.calls.at(-1)![3] as AbortSignal
        expect(pending.aborted).toBe(false)
        await vi.advanceTimersByTimeAsync(1500)
        const again = FakeSocket.all.at(-1)!
        mocks.getConversation.mockResolvedValue(session({ busy: true }))
        let release!: (page: typeof completed) => void
        if (firstResponse === 'snapshot') mocks.listConversationMessages.mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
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
        expect(mocks.listConversationMessages).toHaveBeenCalledTimes(3)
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
        mocks.listConversationMessages.mockResolvedValueOnce(completed).mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
        ws.onclose?.()
        await flushPromises()
        expect(mocks.listConversationMessages).toHaveBeenCalledTimes(2)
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
    if (reason === 'busy') mocks.getConversation.mockResolvedValue(session({ busy: true }))
    if (reason === 'unavailable') mocks.getConversation.mockRejectedValue(new Error('offline'))
    mocks.listConversationMessages.mockResolvedValue([{ id: 'q1', role: 'user', content: 'ask' }, reply])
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
      mocks.listConversationMessages.mockResolvedValue([
        { id: item.id, role: 'user', content: item.text },
        { id: 'reply:q1', turnId: item.id, role: 'assistant', content: 'first complete', status: 'ok' },
      ])
      let resolve!: (row: ReturnType<typeof session>) => void
      mocks.getConversation.mockReturnValueOnce(new Promise(done => { resolve = done }))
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
    mocks.listConversationMessages.mockResolvedValue([user, delivery])
    mocks.getConversation.mockClear()
    ws.onclose?.()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ streaming: true, files: [file] })
    expect(mocks.getConversation).not.toHaveBeenCalled()
    mocks.listConversationMessages.mockResolvedValue([user, { ...delivery, status: 'ok' }])
    await chat.retryHistory()
    await flushPromises()
    expect(chat.turns.value[1]).toMatchObject({ streaming: false, files: [file] })
    expect(chat.busy.value).toBe(false)
    app.unmount()
  })

  it('settles a missing terminal frame from persisted history after reconnect idle', async () => {
    vi.useFakeTimers()
    mocks.listConversationMessages.mockResolvedValueOnce([])
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open()
    await flushPromises()
    ws.emit({ type: 'session', event: 'turn_begin', seq: 1, item: { id: 'q1', text: 'hi', images: [] } })
    ws.emit({ ...acp('partial'), seq: 2 })
    expect(chat.turns.value[1]?.streaming).toBe(true)

    mocks.listConversationMessages.mockResolvedValue([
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
  it('switches the same model through another group and follows a subsequent group change from another tab', async () => {
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex' }))
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    mocks.setConversationModel.mockResolvedValue(session({ currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode' }))
    const pending = chat.setCurrentModel(modelRouteValue('account-b', 'same/model'))
    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(await pending).toBe(true)
    expect(mocks.setConversationModel).toHaveBeenCalledWith('s1', 'same/model', undefined, 'account-b')
    expect(chat.session.value?.backend).toBe('opencode')
    ws.emit({ type: 'session', event: 'model', currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex' })
    expect(chat.currentConfigurationId.value).toBe('account-a')
    expect(chat.session.value?.backend).toBe('codex')
    app.unmount()
  })

  it('allows a qualified model choice while initial history still blocks sending', async () => {
    let releaseHistory!: (messages: unknown[]) => void
    mocks.listConversationMessages.mockImplementationOnce(() => new Promise(resolve => { releaseHistory = resolve }))
    mocks.getConversation.mockResolvedValue(session({ currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex' }))
    mocks.setConversationModel.mockResolvedValue(session({ currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode' }))
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()

    expect(chat.canSend.value).toBe(false)
    expect(await chat.setCurrentModel(modelRouteValue('account-b', 'same/model'))).toBe(true)
    expect(mocks.setConversationModel).toHaveBeenCalledWith('s1', 'same/model', undefined, 'account-b')
    expect(chat.currentConfigurationId.value).toBe('account-b')
    expect(chat.session.value?.backend).toBe('opencode')
    expect(await chat.send('continue')).toBe(false)
    expect(mocks.sendConversationTurn).not.toHaveBeenCalled()

    releaseHistory([])
    await flushPromises()
    expect(chat.canSend.value).toBe(true)
    expect(chat.currentConfigurationId.value).toBe('account-b')
    app.unmount()
  })

  it('keeps recorded reply execution and usage when the next-turn selection changes', async () => {
    const execution = { agentName: 'Original', backend: 'opencode', configurationId: 'old-group', modelId: 'old/model', startedAt: '2026-10-28T08:00:00Z' }
    const usage = { inputTokens: 0, outputTokens: 12, cacheReadTokens: 34, cacheWriteTokens: 0 }
    mocks.listConversationMessages.mockResolvedValue([{ id: 'old', sessionId: 's1', role: 'assistant', content: 'Recorded reply', createdAt: '2026-10-28T08:00:25Z', durationMs: 25000, execution, usage, usageByModel: { 'old/model': usage } }])
    const { chat, app } = mountChat()
    await flushPromises()
    FakeSocket.all[0]!.open()
    await flushPromises()
    mocks.setConversationModel.mockResolvedValue(session({ currentConfigurationId: 'new-group', currentModelId: 'new/model', backend: 'codex' }))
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
    const before = session({ currentModelId: 'same/model', currentConfigurationId: 'account-a', backend: 'codex', reasoningEffort: 'low' })
    mocks.getConversation.mockResolvedValue(before)
    const { chat, app } = mountChat()
    await flushPromises()
    const ws = FakeSocket.all[0]!
    ws.open(); await flushPromises()
    ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [] })
    let resolve!: (value: ReturnType<typeof session>) => void
    mocks.getConversation.mockImplementationOnce(() => new Promise(done => { resolve = done }))
    const background = chat.refreshSession()

    ws.emit({ type: 'session', event: 'model', currentModelId: 'same/model', currentConfigurationId: 'account-b', backend: 'opencode', reasoningEffort: 'high', reasoningEfforts: ['low', 'high'], pendingChange: 'model' })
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
    expect(mocks.setConversationModel).not.toHaveBeenCalled()
    app.unmount()
  })

  it.each(['model', 'effort'] as const)('keeps the saved %s selection when its notification arrives during the current turn', async kind => {
    const before = session({ currentModelId: 'aux', currentConfigurationId: 'account-a', reasoningEffort: 'low' })
    const saved = session({ ...before, ...(kind === 'model' ? { currentModelId: 'aux2' } : { reasoningEffort: 'high' }) })
    mocks.getConversation.mockResolvedValue(before)
    mocks.setConversationModel.mockResolvedValue(saved)
    mocks.setConversationReasoningEffort.mockResolvedValue(saved)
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
    const shownIds = (chat: ReturnType<typeof useConversationChat>) => chat.displayQueued.value.map(row => row.id)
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
      mocks.reorderConversationQueue.mockReturnValueOnce(put.promise)
      void chat.reorderQueued(1, 0)
      expect(mocks.reorderConversationQueue).toHaveBeenCalledWith('s1', ['qb', 'qa'])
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
      mocks.reorderConversationQueue.mockReturnValueOnce(put.promise)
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
      mocks.reorderConversationQueue.mockRejectedValueOnce(new Error('item count mismatch'))
      await chat.reorderQueued(1, 0)
      expect(shownIds(chat)).toEqual(['qa', 'qb'])
      expect(chat.actionError.value).toBe('item count mismatch')
      expect(chat.link.value).toBe('reconnecting')
      expect(mocks.reorderConversationQueue).toHaveBeenCalledOnce()
      app.unmount()
    })

    it('lets every queue_state replace the display order', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      mocks.reorderConversationQueue.mockResolvedValue({ ok: true })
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
      mocks.sendConversationTurn.mockReturnValueOnce(new Promise(() => {}))
      void chat.send('local text')
      const local = chat.displayQueued.value[2]!
      expect(local.local).toBe(true)
      mocks.reorderConversationQueue.mockResolvedValue({ ok: true })
      await chat.reorderQueued(2, 0)
      await chat.reorderQueued(0, 2)
      expect(mocks.reorderConversationQueue).not.toHaveBeenCalled()
      await chat.reorderQueued(1, 0)
      expect(mocks.reorderConversationQueue).toHaveBeenCalledWith('s1', ['qb', 'qa'])
      expect(shownIds(chat)).toEqual(['qb', 'qa', local.id])
      expect(chat.session.value?.waiting).toBe(3)
      app.unmount()
    })

    it('withdraws once when the removal queue_state precedes the HTTP response', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
      const image = { mimeType: 'image/png', data: 'img', name: 'a.png' }
      const ref = { kind: 'github_issue' as const, target: 'acme/web#3', title: 'Bug' }
      acknowledge('srv-e')
      await chat.send('edit me', [image], [ref])
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-e', text: 'edit me', images: [image], references: [ref] }] })
      const del = pending()
      mocks.removeConversationQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued('srv-e')
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [] })
      await flushPromises()
      del.resolve({ ok: true })
      expect(await taking).toEqual({ id: 'srv-e', text: 'edit me', images: [image], references: [ref] })
      expect(mocks.removeConversationQueued).toHaveBeenCalledTimes(1)
      expect(chat.queued.value).toEqual([])
      expect(chat.turns.value.some(row => row.text === 'edit me')).toBe(false)
      expect(chat.actionError.value).toBe('')
      app.unmount()
    })

    it('does not hand back an item that began while it was being withdrawn', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      const del = pending()
      mocks.removeConversationQueued.mockReturnValueOnce(del.promise)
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
        mocks.removeConversationQueued.mockRejectedValueOnce(new Error('response lost'))
        expect(await chat.takeQueued(qb.id)).toBeNull()
        expect(shownIds(chat)).toEqual([qb.id])
        await vi.advanceTimersByTimeAsync(1500)
        const next = FakeSocket.all[1]!
        next.open()
        await flushPromises()
        mocks.getConversation.mockResolvedValue(session({ turnStates: { [qb.id]: 'absent' } }))
        next.emit({ type: 'session', event: 'queue_state', busy: false, items: [] })
        await flushPromises()
        expect(shownIds(chat)).toEqual([])
        expect(chat.session.value).toMatchObject({ busy: false, waiting: 0 })
        expect(mocks.removeConversationQueued).toHaveBeenCalledOnce()
      } finally {
        app.unmount()
        vi.useRealTimers()
      }
    })

    it.each(['completed', 'completed before snapshot', 'removed in another tab'])('keeps the queue idle when a late DELETE fails after the item was %s', async outcome => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', activeItem: qa, busy: true, items: [qb] })
      const del = pending()
      mocks.removeConversationQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued(qb.id)
      expect(shownIds(chat)).toEqual([])
      ws.emit({ type: 'session', event: 'turn_done', userMsgId: qa.id })
      if (outcome !== 'removed in another tab') {
        ws.emit({ type: 'session', event: 'turn_begin', item: qb })
        mocks.listConversationMessages.mockResolvedValue([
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
      mocks.removeConversationQueued.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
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
      mocks.removeConversationQueued.mockReturnValueOnce(del.promise)
      const taking = chat.takeQueued(qb.id)
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qc, qb, qa] })
      expect(shownIds(chat)).toEqual(['qc', 'qa'])
      expect(await chat.takeQueued(qb.id)).toBeNull()
      del.resolve({ ok: true })
      expect(await taking).toEqual(qb)
      expect(mocks.removeConversationQueued).toHaveBeenCalledTimes(1)
      expect(chat.queued.value.map(item => item.id)).toEqual(['qc', 'qa'])
      expect(chat.session.value?.waiting).toBe(2)
      app.unmount()
    })

    it('puts a failed withdrawal back in place and returns nothing', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'queue_state', busy: true, items: [qa, qb] })
      mocks.removeConversationQueued.mockRejectedValueOnce(new Error('排队消息不存在'))
      expect(await chat.takeQueued('qa')).toBeNull()
      expect(chat.actionError.value).toBe('排队消息不存在')
      expect(chat.queued.value.map(row => row.id)).toEqual(['qa', 'qb'])
      expect(await chat.takeQueued('missing')).toBeNull()
      expect(mocks.removeConversationQueued).toHaveBeenCalledTimes(1)
      app.unmount()
    })

    it('never binds a resend of withdrawn content to the old server message', async () => {
      const { chat, app, ws } = await openChat()
      ws.emit({ type: 'session', event: 'turn_begin', item: { id: 'active', text: 'first', images: [] } })
      acknowledge('srv-old', 'srv-new')
      await chat.send('again')
      ws.emit({ type: 'session', event: 'queue_state', busy: true, userMsgId: 'active', items: [{ id: 'srv-old', text: 'again', images: [] }] })
      mocks.removeConversationQueued.mockResolvedValue({ ok: true })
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
      mocks.reorderConversationQueue.mockReturnValueOnce(put.promise)
      mocks.removeConversationQueued.mockReturnValueOnce(del.promise)
      void chat.reorderQueued(1, 0)
      const taking = chat.takeQueued('qa')
      mocks.getConversation.mockResolvedValue(session({ id: 's2' }))
      id.value = 's2'
      await flushPromises()
      const next = FakeSocket.all.at(-1)!
      next.open()
      await flushPromises()
      next.emit({ type: 'session', event: 'queue_state', busy: true, items: [{ id: 'x1', text: 'one', images: [] }, { id: 'x2', text: 'two', images: [] }] })
      mocks.reorderConversationQueue.mockReturnValueOnce(new Promise(() => {}))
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
