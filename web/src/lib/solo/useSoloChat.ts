import { parseModelRoute } from '@/lib/agent/modelBindings'
import { computed, onBeforeUnmount, ref, shallowRef, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/lib/api/api'
import { queueSteerMark, type MessageReference, type SoloMessage, type SoloMessagePage, type SoloSession } from '@/lib/api/apiTypes'
import type { ChatExecution, ClarifyImage, ReactAnnotation } from '@/lib/shared/types'
import { createWsReconnectController } from '@/lib/run/wsReconnect'
import { createReviewStateCursor } from '@/lib/chat/sessionQueue'
import {
  bindTurnIdentity, completedStream, matchSend, mergeQueue, receiptResolved, reconcileTranscript, sendKey, streamHistoryId, interruptedStreamId, subscriptionHistory,
  type LocalSend, type SoloQueueItem,
} from './soloMessageSync'
import { newClientMessageId } from '@/lib/chat/clientMessageId'
import { applyAcp } from '@/lib/run/acpReply'
import { emptyAgentTurn, turnsFromMessages, type SoloTurn } from './acpTurn'
import { soloErrorText } from './soloErrors'
import { defaultReasoningEffort, listedEfforts } from './configuredModels'
import { useSoloSessions } from './useSoloSessions'
import { toReferenceInput } from './referenceTokens'

export type { SoloQueueItem } from './soloMessageSync'

export type SoloSendObserver = {
  failed: (id: string, error: string, uncertain: boolean) => void
  confirmed: (id: string) => void
}

type SoloPhase = '' | 'preparing' | 'running'
type SoloLink = 'idle' | 'connecting' | 'open' | 'reconnecting'

const SANDBOX_POLL_MS = 2500
// Bridge liveness is not forwarded, so a long tool call can be silent: a quiet
// busy turn only triggers a read, and resubscribes when the server says idle.
const STALL_CHECK_MS = 30_000
// The running turn's replay arrives as one burst. When the last frame of the
// replay cannot be identified by seq, a pause this long ends it.
const REPLAY_QUIET_MS = 120
// Messages per history page; a turn is a user message and its reply.
const HISTORY_PAGE = 20
const HISTORY_TIMEOUT_MS = 30_000
const HISTORY_SYNC_RETRIES = 2
const LATE_RECEIPT_MS = 60_000
const RECEIPT_CHECK_MS = 1_000

// Bound both reads used to verify history on subscribe. Release the caller
// even when the transport ignores cancellation.
async function readWithTimeout<T>(controller: AbortController, read: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const { signal } = controller
  const timer = setTimeout(() => controller.abort(), HISTORY_TIMEOUT_MS)
  try {
    const aborted = new Promise<never>((_, reject) => {
      signal.addEventListener('abort', () => reject(signal.reason), { once: true })
    })
    return await Promise.race([read(signal), aborted])
  } finally {
    clearTimeout(timer)
  }
}

function parseFrame(data: unknown): any {
  if (typeof data !== 'string') return null
  try {
    return JSON.parse(data)
  } catch {
    return null
  }
}

function queueItem(raw: any): SoloQueueItem {
  const steer = queueSteerMark(raw?.steer)
  return {
    id: String(raw?.id ?? ''),
    ...(raw?.clientMessageId ? { clientMessageId: String(raw.clientMessageId) } : {}),
    text: String(raw?.text ?? ''),
    images: Array.isArray(raw?.images) ? raw.images : [],
    ...(Array.isArray(raw?.annotations) && raw.annotations.length ? { annotations: raw.annotations } : {}),
    ...(Array.isArray(raw?.references) && raw.references.length ? { references: raw.references } : {}),
    ...(steer ? { steer } : {}),
  }
}

/**
 * Live state of one Solo session: transcript from persisted messages plus the
 * active turn streamed over the session WebSocket (which replays the running
 * turn on reconnect, so a dropped socket only pauses the view).
 */
type SoloChatTransport = Pick<typeof api, 'getSoloSession' | 'listSoloMessagePage' | 'sendSoloTurn' | 'cancelSoloTurn' | 'soloChatWsUrl'
  | 'setSoloSessionModel' | 'setSoloSessionReasoningEffort' | 'setSoloSessionServiceTier' | 'removeSoloQueued' | 'steerSoloQueued' | 'reorderSoloQueue'> & {
  soloChatProtocols?: string[]
}

export function useSoloChat(sessionId: Ref<string>, transport: SoloChatTransport = api, workflowVisit?: () => string | undefined) {
  const { t, te, locale } = useI18n()
  const label = (key: string) => {
    const k = `pages.solo.tools.${key}`
    return te(k) ? t(k) : ''
  }
  const toolFallback = () => t('pages.solo.toolFallback')
  const sessions = useSoloSessions()

  const session = shallowRef<SoloSession | null>(null)
  const turns = ref<SoloTurn[]>([])
  const queued = ref<SoloQueueItem[]>([])
  // A drag only reorders the display. queued stays the server order, which
  // output arriving before turn_begin is attributed to, until queue_state.
  const orderOverlay = ref<string[] | null>(null)
  const withdrawing = ref(new Set<string>())
  let overlaySeq = 0
  const displayQueued = computed(() => {
    const visible = withdrawing.value.size
      ? queued.value.filter(item => !withdrawing.value.has(item.id))
      : queued.value
    const order = orderOverlay.value
    if (!order) return visible
    const rank = new Map(order.map((id, i) => [id, i]))
    const server = visible.filter((item) => !item.local)
    const ranked = server.filter((item) => rank.has(item.id)).sort((a, b) => rank.get(a.id)! - rank.get(b.id)!)
    return [...ranked, ...server.filter((item) => !rank.has(item.id)), ...visible.filter((item) => item.local)]
  })
  const busy = ref(false)
  const steerable = ref(false)
  const sessionStateCursor = createReviewStateCursor()
  const phase = ref<SoloPhase>('')
  const link = ref<SoloLink>('idle')
  const loading = ref(false)
  const historyState = ref<'loading' | 'ready' | 'error'>('loading')
  let latestPageRequest: { promise: Promise<boolean>; controller: AbortController } | undefined
  // A readable first page can still be missing a reply saved before subscribe.
  const historySyncFailures = ref(0)
  let initialRead: AbortController | undefined
  let subscriptionCheck: AbortController | undefined
  const loadError = ref('')
  const actionError = ref('')
  // Retain only the confirmation handler. Draft contents belong to the composer.
  const uncertainSends = new Map<string, { confirm: (id: string) => void; expires: number; timeout: ReturnType<typeof setTimeout> }>()
  let reportedSend = ''
  let receiptTimer: ReturnType<typeof setTimeout> | undefined
  let receiptCheck: AbortController | undefined
  let disconnectedCheck: AbortController | undefined
  // A replacement snapshot can end a stream before a page containing its
  // final reply arrives. Carry its server ID through superseded reads.
  let reconnectThrough = ''
  let echoesClientMessageId = false
  let receiptSequence = 0
  let queueRevision = 0

  let ws: WebSocket | null = null
  let held: any[] | null = null
  const activeId = ref('')
  const confirmedActiveId = ref('')
  const executions = new Map<string, ChatExecution>()
  let disposed = false
  let pollTimer: ReturnType<typeof setTimeout> | undefined
  let stallTimer: ReturnType<typeof setTimeout> | undefined
  let frameCount = 0
  let refetchSeq = 0
  // lastSeq 是缺口检测高水位（含快照）；ackedSeq 仅确认已处理的真实帧，供重连回放。
  let lastSeq = -1
  let ackedSeq = -1
  let streamGeneration: number | undefined
  let streamId: string | undefined
  let resyncs = 0
  let sessionGeneration = 0
  let settingsEpoch = 0
  let settingSequence = 0
  let pendingSettings = 0
  let pendingModels = 0
  let settingsQueue: Promise<void> = Promise.resolve()
  type ModelSettings = Pick<SoloSession, 'currentModelId' | 'currentConfigurationId' | 'currentModelSet' | 'modelNotice' | 'reasoningEffort' | 'reasoningEfforts' | 'serviceTier' | 'serviceTiers' | 'backend' | 'model'>
  let confirmedSettings: ModelSettings | null = null
  const modelChangePending = ref(false)
  // 真实帧按序号和事件类型去重；订阅快照不进入此表，避免吞掉同序号的开场帧。
  const seenSeq = new Map<number, Set<string>>()
  // The local identity survives HTTP, queue acknowledgement and turn_begin.
  // A server identity can be assigned once; repeated text is never a turn id.
  const openSends: LocalSend[] = []
  const knownServerIds = new Set<string>()
  let missingQueuedIds = new Set<string>()
  // A cold subscription can report an empty FIFO before recovery finishes.
  let verifyingWaiters = false
  let persistedHistory: SoloTurn[] = []
  // Saved messages loaded so far, oldest first: the latest page and any older
  // pages the viewer opened.
  let loadedMessages: SoloMessage[] = []
  const hasOlder = ref(false)
  const loadingOlder = ref(false)
  let chatEpoch = 0

  const reconnect = createWsReconnectController({
    connect: () => openWs(),
    shouldReconnect: () => !disposed && !!sessionId.value,
  })

  const status = computed(() => session.value?.status ?? 'starting')
  const closed = computed(() => status.value === 'closed')
  const stopped = computed(() => status.value === 'stopping' || status.value === 'stopped')
  const sessionOpen = computed(() => !!session.value && (status.value === 'starting' || status.value === 'running'))
  // Establish the old message identities before accepting a new send. An old
  // same-text row from a delayed initial read must never acknowledge it.
  const canSend = computed(() => sessionOpen.value && historyState.value === 'ready' && (!workflowVisit || !!workflowVisit()))
  // The platform paused a running sandbox. Sending still works: the server
  // wakes the same sandbox before the turn starts.
  const sandboxPaused = computed(() => status.value === 'running' && !!session.value?.sandbox?.paused)
  const sandboxWaking = ref(false)
  let wakeRequests = 0
  watch(sandboxPaused, (paused) => { if (!paused) sandboxWaking.value = false })
  // An explicit current model wins, including empty (primary). Old sessions
  // omit the flag and keep the opening model.
  const currentModelId = computed(() => {
    const row = session.value
    if (!row) return ''
    if (row.currentModelSet) return row.currentModelId || ''
    return row.initialModelId || ''
  })
  const currentConfigurationId = computed(() => session.value?.currentConfigurationId || session.value?.initialConfigurationId || '')
  const currentReasoningEffort = computed(() => session.value?.reasoningEffort || '')
  const currentServiceTier = computed(() => session.value?.serviceTier || '')
  const activeTurn = computed(() => (activeId.value ? turns.value.find((x) => x.id === `live:${activeId.value}`) ?? null : null))

  function modelSettings(row: SoloSession): ModelSettings {
    return { currentConfigurationId: row.currentConfigurationId, backend: row.backend, model: row.model, currentModelId: row.currentModelId, currentModelSet: row.currentModelSet, modelNotice: row.modelNotice, reasoningEffort: row.reasoningEffort, reasoningEfforts: row.reasoningEfforts ? [...row.reasoningEfforts] : undefined, serviceTier: row.serviceTier, serviceTiers: row.serviceTiers ? [...row.serviceTiers] : undefined }
  }

  function setSession(v: SoloSession) {
    // The embed transport is bound to the preview run ID by its bearer.
    if (!transport.soloChatProtocols && v.id !== sessionId.value) return
    const preserveSelection = pendingSettings > 0 && session.value
    const row = verifyingWaiters ? { ...v, waiting: queued.value.length } : v
    const next = preserveSelection ? { ...row, ...modelSettings(session.value!) } : row
    session.value = next
    steerable.value = next.steerable === true
    if (!preserveSelection) confirmedSettings = modelSettings(v)
    sessions.upsert(next)
    schedulePoll()
  }

  function applyResumeSnapshot(frame: Record<string, any>) {
    if (pendingSettings) return
    const patch: Partial<SoloSession> = {}
    if (typeof frame.status === 'string' && frame.status) {
      patch.status = frame.status as SoloSession['status']
      patch.error = typeof frame.error === 'string' ? frame.error : ''
    }
    if (typeof frame.sandboxId === 'number') patch.sandboxId = frame.sandboxId
    if (typeof frame.currentModelSet === 'boolean') {
      patch.currentModelSet = frame.currentModelSet
      if (typeof frame.currentModelId === 'string') patch.currentModelId = frame.currentModelId
    }
    if (typeof frame.currentConfigurationId === 'string') patch.currentConfigurationId = frame.currentConfigurationId
    if (typeof frame.backend === 'string') patch.backend = frame.backend
    if (typeof frame.reasoningEffort === 'string') patch.reasoningEffort = frame.reasoningEffort
    if (typeof frame.serviceTier === 'string') patch.serviceTier = frame.serviceTier
    if (Array.isArray(frame.serviceTiers)) patch.serviceTiers = frame.serviceTiers.filter((tier: unknown): tier is string => typeof tier === 'string')
    if (typeof frame.modelNotice === 'string') patch.modelNotice = frame.modelNotice
    if (typeof frame.steerable === 'boolean') patch.steerable = frame.steerable
    if (!Object.keys(patch).length) return
    patchSession(patch)
    // Invalidate getSoloSession calls that started before this subscribe snapshot.
    // Otherwise a slower row can setSession over the status and model just applied.
    sessionGeneration++
    if (session.value) confirmedSettings = modelSettings(session.value)
    if (frame.modelNotice) showModelNotice(String(frame.modelNotice), typeof frame.error === 'string' ? frame.error : '')
    if (frame.status === 'closed' || frame.status === 'error') void refetchMessages()
  }

  function patchSession(patch: Partial<SoloSession>) {
    const cur = session.value
    if (!cur) return
    const next = { ...cur, ...patch }
    session.value = next
    if (typeof patch.steerable === 'boolean') steerable.value = patch.steerable
    sessions.upsert(next)
  }

  /** Poll while booting, disconnected, or waiting for a successful history sync. */
  function schedulePoll() {
    if (pollTimer) clearTimeout(pollTimer)
    pollTimer = undefined
    if (disposed) return
    const st = session.value?.status
    const boot = st === 'starting'
    const retrySync = historySyncFailures.value > 0 && historySyncFailures.value <= HISTORY_SYNC_RETRIES
    const catchUp = retrySync || (st === 'running' && (link.value !== 'open' || historyState.value !== 'ready'))
    if (!boot && !catchUp) return
    pollTimer = setTimeout(() => {
      pollTimer = undefined
      if (session.value?.status === 'starting') void refreshSession()
      if (!latestPageRequest && (catchUp || historyState.value === 'error')) void refetchMessages()
      schedulePoll()
    }, SANDBOX_POLL_MS)
  }

  async function refreshSession(controller?: AbortController) {
    const id = sessionId.value
    if (!id || pendingSettings) return
    const generation = sessionGeneration
    const sequence = settingSequence
    try {
      const row = controller
        ? await readWithTimeout(controller, signal => transport.getSoloSession(id, signal))
        : await transport.getSoloSession(id)
      if (generation === sessionGeneration && sequence === settingSequence) setSession(row)
      return row
    } catch {
      schedulePoll()
    }
  }

  function bindSend(send: LocalSend, serverId: string) {
    send.serverId = serverId
    const bound = bindTurnIdentity(turns.value, activeId.value, send)
    turns.value = bound.turns
    activeId.value = bound.activeId
    // Binding a receipt during a history read consumes its own placeholder
    // within the same queue snapshot. New sends and queue frames replace it.
    const index = queued.value.findIndex(row => row.id === send.localId)
    if (index >= 0) queued.value.splice(index, 1)
  }

  function adoptLocalSend(item: SoloQueueItem, source: 'history' | 'snapshot' | 'live') {
    if (!item.id) return
    const clientId = item.clientMessageId
    const recovery = clientId && uncertainSends.get(clientId)
    if (recovery && clientId) {
      clearTimeout(recovery.timeout)
      uncertainSends.delete(clientId)
      if (Date.now() < recovery.expires) recovery.confirm(clientId)
    }
    const send = matchSend(openSends, item, source, !echoesClientMessageId && !knownServerIds.has(item.id))
    knownServerIds.add(item.id)
    if (send && item.clientMessageId === send.localId) send.echoed = true
    if (send && !send.serverId && item.id !== send.localId) bindSend(send, item.id)
    return send
  }

  function forgetSend(send: LocalSend, preserveServer = false) {
    const key = sendKey(send)
    const index = openSends.indexOf(send)
    if (index >= 0) openSends.splice(index, 1)
    missingQueuedIds.delete(key)
    // A rejected POST may have matched an older same-text turn in the snapshot.
    // Keep the actual server turn or queue item, removing only optimistic rows.
    if (preserveServer && send.serverId && send.started) return
    queued.value = queued.value.filter((item) => item.id !== send.localId && (preserveServer || item.id !== key))
    removePlaceholder(key)
  }

  function removePlaceholder(key: string) {
    turns.value = turns.value.filter((turn) => turn.id !== `u:${key}` && turn.id !== `live:${key}`)
    if (activeId.value === key) {
      activeId.value = ''
      phase.value = ''
    }
  }

  function dropQueuedSends() {
    for (const send of [...openSends]) {
      if (!send.started) forgetSend(send)
    }
  }

  // A successful POST can arrive after the last idle frame, e.g. if a second
  // tab already withdrew the message. Give normal queue events a chance first.
  function scheduleReceiptCheck(delay = RECEIPT_CHECK_MS) {
    if (receiptTimer || link.value !== 'open') return
    receiptTimer = setTimeout(() => {
      receiptTimer = undefined
      void checkReceipts(delay)
    }, delay)
  }

  async function readReceiptSession(id: string, controller: AbortController, receipts: Set<string>) {
    const keys = [...receipts].slice(0, 32)
    const row = await readWithTimeout(controller, signal => transport.getSoloSession(id, signal, keys))
    if (!controller.signal.aborted && (transport.soloChatProtocols || row.id === id)) return row
  }

  async function checkReceipts(delay: number) {
    const waiters = new Set<string>()
    if (verifyingWaiters) {
      for (const item of queued.value) {
        if (!item.local && !missingQueuedIds.has(item.id)) waiters.add(item.id)
      }
    }
    const pending = new Set(waiters)
    for (const send of openSends) {
      const id = send.accepted?.userMsgId
      if (id && !send.started && !send.serverId && !missingQueuedIds.has(id)) pending.add(id)
    }
    if (!pending.size || disposed || link.value !== 'open') return
    const id = sessionId.value
    const queue = missingQueuedIds
    const socket = ws
    const current = () => !disposed && queue === missingQueuedIds && socket === ws
    const retry = () => scheduleReceiptCheck(Math.min(delay * 2, STALL_CHECK_MS))
    const controller = new AbortController()
    receiptCheck?.abort()
    receiptCheck = controller
    try {
      const row = await readReceiptSession(id, controller, pending)
      if (!row || !current()) return
      // Older Solo servers omit both turnStates and waiting. Their idle
      // snapshot covers only the server IDs already seen in that FIFO.
      const legacyIdle = !workflowVisit && !row.turnStates && row.busy === false && row.waiting == null
      const resolved = [...pending].filter(key => receiptResolved(row, key, !!workflowVisit) || (legacyIdle && waiters.has(key)))
      if ((verifyingWaiters || row.turnStates || (workflowVisit && row.workflowPendingIds)) && resolved.length < pending.size) retry()
      if (!resolved.length) return
      // A new set ties the absence check to a history read begun after this
      // snapshot. Never include a receipt that arrived while it was in flight.
      missingQueuedIds = new Set([...queue, ...resolved])
      void refetchMessages()
    } catch {
      if (current() && receiptCheck === controller && (verifyingWaiters || workflowVisit || openSends.some(send => send.accepted?.admission))) retry()
    } finally {
      if (receiptCheck === controller) receiptCheck = undefined
    }
  }

  function resetSendRecovery() {
    disconnectedCheck?.abort()
    disconnectedCheck = undefined
    for (const send of uncertainSends.values()) clearTimeout(send.timeout)
    uncertainSends.clear()
    reportedSend = ''
  }

  /**
   * Folds the latest history page into the loaded messages and reports
   * whether it replaced them. Older pages the viewer opened stay while the
   * page starts inside them, and a response older than what is loaded keeps
   * the newer messages it lacks. A page with older messages that starts
   * after everything loaded (more new messages than a page) replaces them.
   */
  function mergeLatestPage(page: SoloMessagePage): boolean {
    const first = page.messages[0]
    const at = first ? loadedMessages.findIndex((m) => m.id === first.id) : -1
    const gap = page.hasMore && at < 0
    const inPage = new Set(page.messages.map((m) => m.id))
    const lastId = page.messages[page.messages.length - 1]?.id
    const last = lastId ? loadedMessages.findIndex((m) => m.id === lastId) : -1
    const older = page.hasMore && at > 0 ? loadedMessages.slice(0, at) : []
    const newer = gap || last < 0 ? [] : loadedMessages.slice(last + 1).filter((m) => !inPage.has(m.id))
    const replaced = gap && loadedMessages.length > 0
    loadedMessages = [...older, ...page.messages, ...newer]
    if (gap || !page.hasMore) hasOlder.value = page.hasMore
    return replaced
  }

  async function loadOlder() {
    const id = sessionId.value
    const epoch = chatEpoch
    const first = loadedMessages[0]
    if (!first || !hasOlder.value || loadingOlder.value) return
    loadingOlder.value = true
    try {
      const page = await run(() => transport.listSoloMessagePage(id, HISTORY_PAGE, first.id))
      if (!page || disposed || epoch !== chatEpoch || id !== sessionId.value || loadedMessages[0]?.id !== first.id) return
      const known = new Set(loadedMessages.map((m) => m.id))
      loadedMessages = [...page.messages.filter((m) => !known.has(m.id)), ...loadedMessages]
      hasOlder.value = page.hasMore
      applyMessages(loadedMessages)
    } finally {
      loadingOlder.value = false
    }
  }

  function applyMessages(messages: SoloMessage[], replace = false, checkMissing?: Set<string>) {
    const previousWaiting = queued.value.length
    const incoming = turnsFromMessages(messages, label, toolFallback())
    // Messages are append-only. A shorter HTTP snapshot must not erase rows
    // already reconciled from an earlier response, unless the loaded pages
    // were replaced.
    if (replace || incoming.length >= persistedHistory.length) persistedHistory = incoming
    for (const turn of persistedHistory) {
      if (turn.role !== 'user' && !turn.contextCommand) continue
      const send = adoptLocalSend({ id: turn.id.slice(2), text: turn.text, images: turn.images || [], annotations: turn.annotations }, 'history')
      if (send) send.started = true
    }
    // A queue item can be removed in another viewer. Confirm its absence
    // against a history read started after the queue frame, since a missing
    // queue item may also have completed while this socket was disconnected.
    if (checkMissing === missingQueuedIds) {
      for (const id of checkMissing) {
        const send = openSends.find(row => (row.serverId ?? row.accepted?.userMsgId) === id)
        if (send && !send.started) forgetSend(send)
      }
      // A waiter from another viewer has no LocalSend to forget.
      if (verifyingWaiters) {
        queued.value = queued.value.filter(item => item.local || !checkMissing.has(item.id))
        verifyingWaiters = queued.value.some(item => !item.local)
      }
      checkMissing.clear()
    }

    renderHistory()
    if (previousWaiting !== queued.value.length) {
      patchSession({ waiting: queued.value.length, busy: busy.value || !!activeId.value || queued.value.length > 0 })
    }
    historyState.value = 'ready'
    schedulePoll()
    if (link.value === 'reconnecting') void checkDisconnectedTurn()
  }

  async function checkDisconnectedTurn() {
    const turn = activeId.value
    const snapshot = queued.value
    // A new send replaces the snapshot. An unacknowledged local send
    // cannot be ruled out by an idle session or by the message history.
    const current = () => link.value === 'reconnecting' && activeId.value === turn && queued.value === snapshot
    // History can consume the last queued receipt between turns while the
    // socket's busy flag still needs an authoritative idle snapshot.
    if (disconnectedCheck || (!turn && !snapshot.length && !busy.value)) return
    // HTTP can acknowledge a send just before the socket loses its first
    // queue frame. Never use this read to settle a later or unconfirmed send.
    const receipts = new Set<string>()
    if (turn && !activeTurn.value?.turnId) return
    const throughTurn = streamHistoryId(activeTurn.value, openSends)
    for (const item of snapshot) {
      const id = item.local ? openSends.find(send => send.localId === item.id)?.accepted?.userMsgId : item.id
      if (!id) return
      receipts.add(id)
    }
    const complete = () => !throughTurn || completedStream(persistedHistory, activeTurn.value)
    const gap = activeTurn.value?.turnId && hasOlder.value && !loadedMessages.some(row => row.id === throughTurn)
    if (!complete() && !gap) return
    const controller = new AbortController()
    disconnectedCheck = controller
    try {
      // A later socket, send or history read can supersede this check.
      const idle = await readReceiptSession(sessionId.value, controller, receipts)
      if (!idle || !current() || idle.busy !== false || idle.waiting !== 0) return
      if ([...receipts].some(key => !receiptResolved(idle, key, !!workflowVisit))) return
      if (snapshot.length || !complete()) {
        // A previously queued turn could have run between the first history
        // read and the idle snapshot. Read again before retiring its receipt.
        const history = refetchMessages(controller, throughTurn)
        const read = refetchSeq
        if (!await history || controller.signal.aborted || read !== refetchSeq || !current() || !complete()) return
        for (const send of [...openSends]) {
          if (send.started) continue
          const id = send.accepted?.userMsgId
          if ((id && receipts.has(id)) || snapshot.some(item => item.id === sendKey(send))) forgetSend(send)
        }
        queued.value = []
        orderOverlay.value = null
      }
      endActive()
      busy.value = false
      patchSession({ busy: false, waiting: 0 })
      renderHistory()
    } catch {
      // Keep the live output until a later history read or socket confirms it.
    } finally {
      if (disconnectedCheck === controller) disconnectedCheck = undefined
    }
  }

  function renderHistory() {
    // An interrupted stream still needs an idle check, even if its only
    // output so far is an attachment.
    const streaming = link.value === 'reconnecting' && busy.value ? activeId.value : confirmedActiveId.value
    const result = reconcileTranscript(persistedHistory, turns.value, openSends, activeId.value, streaming)
    if (result.settled) endActive()
    openSends.splice(0, openSends.length, ...result.pending)
    turns.value = result.turns
  }

  function refetchMessages(controller = new AbortController(), throughTurn = '') {
    // Polling and reconnects must not keep superseding a slow first page.
    if (latestPageRequest && historyState.value !== 'ready') return latestPageRequest.promise
    latestPageRequest?.controller.abort()
    const promise = readLatestPage(controller, reconnectThrough || throughTurn).finally(() => {
      if (latestPageRequest?.controller === controller) latestPageRequest = undefined
    })
    latestPageRequest = { promise, controller }
    return promise
  }

  // Only a successfully applied page can verify a preceding queue snapshot.
  async function readLatestPage(controller: AbortController, throughTurn: string): Promise<boolean> {
    const id = sessionId.value
    const epoch = chatEpoch
    const checkMissing = missingQueuedIds
    const seq = ++refetchSeq
    const current = () => !disposed && epoch === chatEpoch && seq === refetchSeq && id === sessionId.value
    if (historyState.value !== 'ready') historyState.value = 'loading'
    try {
      const page = await readWithTimeout(controller, async signal => {
        let page = await transport.listSoloMessagePage(id, HISTORY_PAGE, undefined, signal)
        // The interrupted turn can fall outside the latest page while
        // the rest of the FIFO drains, even after the socket reopens.
        if (!throughTurn || !page.hasMore) return page
        const pages = [page.messages]
        const cursors = new Set<string>()
        while (page.hasMore && !page.messages.some(row => row.id === throughTurn)) {
          const cursor = page.messages[0]?.id
          if (!cursor || signal.aborted || !current()) break
          cursors.add(cursor)
          page = await transport.listSoloMessagePage(id, HISTORY_PAGE, cursor, signal)
          if (cursors.has(page.messages[0]?.id ?? '')) break
          pages.push(page.messages)
        }
        return { messages: pages.reverse().flat(), hasMore: page.hasMore }
      })
      if (current()) {
        if (!page.hasMore || page.messages.some(row => row.id === reconnectThrough)) reconnectThrough = ''
        historySyncFailures.value = 0
        const replaced = mergeLatestPage(page)
        applyMessages(loadedMessages, replaced, checkMissing)
        return true
      }
    } catch {
      if (current()) {
        if (historyState.value === 'ready') historySyncFailures.value++
        else historyState.value = 'error'
        schedulePoll()
      }
    }
    return false
  }

  /** A turn that woke the sandbox ended: re-read the live paused flag. */
  function settleWaking() {
    if (!sandboxWaking.value || wakeRequests) return
    sandboxWaking.value = false
    if (sandboxPaused.value) void refreshSession()
  }

  function showModelNotice(code: string, fallback = '') {
    if (!code) return
    actionError.value = soloErrorText({ code, message: fallback || code }, t, te, locale.value)
  }

  function endActive(error?: string, interrupted?: boolean) {
    const turn = activeTurn.value
    if (turn) {
      turn.streaming = false
      turn.endedAt = new Date().toISOString()
      if (error) turn.error = error
      if (interrupted) turn.status = 'stopped'
    }
    confirmedActiveId.value = ''
    executions.delete(activeId.value)
    activeId.value = ''
    phase.value = ''
  }

  function applyExecution(frame: any) {
    const id = String(frame.userMsgId || frame.activeItem?.id || activeId.value || '')
    if (!id) return
    if (frame.execution && typeof frame.execution === 'object' && typeof frame.execution.agentName === 'string' && typeof frame.execution.backend === 'string') executions.set(id, { ...frame.execution })
    const execution = executions.get(id)
    if (!execution) return
    const turn = turns.value.find(row => row.id === `live:${id}`)
    if (!turn) return
    turn.execution = execution
    if (execution.startedAt) turn.startedAt = execution.startedAt
  }

  function beginTurn(frame: any, fromSnapshot = false) {
    const item = queueItem(frame.item)
    const id = item.id || String(frame.userMsgId ?? '')
    const send = adoptLocalSend({ ...item, id }, fromSnapshot ? 'snapshot' : 'live')
    // A matching filename and byte count do not identify an opaque server blob.
    const preview = send && (send.accepted || send.echoed) && send.images.some(image => image.data)
    const savedUser = turns.value.find(row => row.id === `u:${id}`)
    const images = preview ? send.images : item.images.length ? item.images : savedUser?.images ?? []
    if (send) send.started = true
    queued.value = queued.value.filter((q) => q.id !== id)
    if (activeId.value && activeId.value !== id) {
      // A delayed handshake can reveal another turn already in progress.
      if (openSends.some(row => !row.started && sendKey(row) === activeId.value)) removePlaceholder(activeId.value)
      else {
        // A reconnect may already be running the next turn. The previous
        // stream can now give way to its complete, persisted answer.
        const completed = fromSnapshot && completedStream(persistedHistory, activeTurn.value)
        endActive()
        if (completed) renderHistory()
      }
    }
    const existing = turns.value.find((x) => x.id === `live:${id}`)
    if (existing) {
      activeId.value = id
      const shown = savedUser
      if (shown && item.images.length) shown.images = images
      // The server copy carries the send-time access check; prefer it over the optimistic one.
      if (shown && item.references?.length) shown.references = item.references
      if (shown && item.annotations?.length) shown.annotations = item.annotations
      if (!shown) {
        const started = existing.startedAt || new Date().toISOString()
        const user = {
          id: `u:${id}`,
          role: 'user' as const,
          text: item.text,
          tools: [],
          steps: [],
          plan: [],
          streaming: false,
          images: images.length ? images : undefined,
          references: item.references,
          annotations: item.annotations,
          createdAt: started,
        }
        const idx = turns.value.findIndex((x) => x.id === existing.id)
        const next = turns.value.slice()
        next.splice(idx < 0 ? next.length : idx, 0, user)
        turns.value = next
      }
      existing.streaming = true
      busy.value = true
      if (!phase.value) phase.value = 'preparing'
      return
    }
    const started = new Date().toISOString()
    activeId.value = id
    // A file delivered mid-turn persists the reply row early. Reopened during
    // that turn, history already holds it; the live turn takes its place.
    const saved = turns.value.find((x) => x.id === `a:reply:${id}`)
    const live = emptyAgentTurn(`live:${id}`, true, started)
    if (saved?.files?.length) live.files = [...saved.files]
    if (saved?.questions?.length) live.questions = saved.questions
    if (saved?.forms?.length) live.forms = saved.forms
    const next = turns.value.filter((x) => x.id !== `u:${id}` && x.id !== `live:${id}` && x !== saved)
    const firstPending = next.findIndex((turn) => openSends.some((row) => !row.started && turn.id === `u:${sendKey(row)}`))
    next.splice(firstPending < 0 ? next.length : firstPending, 0,
      { id: `u:${id}`, role: 'user', text: item.text, tools: [], steps: [], plan: [], streaming: false, images: images.length ? images : undefined, references: item.references ?? savedUser?.references, annotations: item.annotations ?? savedUser?.annotations, createdAt: savedUser?.createdAt || started },
      live,
    )
    turns.value = next
    busy.value = true
    if (!phase.value) phase.value = 'preparing'
  }

  /** Output arrived without turn_begin. Attach it to the transcript's current user turn. */
  function adoptTurnForOutput() {
    const queuedItem = queued.value.find((q) => !q.local) ?? queued.value[0]
    let userId = ''
    for (let i = turns.value.length - 1; i >= 0; i--) {
      const row = turns.value[i]
      if (row?.role === 'user') {
        userId = row.id.startsWith('u:') ? row.id.slice(2) : row.id
        break
      }
    }
    const id = queuedItem?.id || userId
    if (!id) {
      const started = new Date().toISOString()
      const live = emptyAgentTurn('live:pending', true, started)
      turns.value = [...turns.value, live]
      activeId.value = 'pending'
      busy.value = true
      return live
    }
    const existing = turns.value.find((x) => x.id === `live:${id}`)
    if (existing) {
      existing.streaming = true
      activeId.value = id
      busy.value = true
      return existing
    }
    const fromQueue = queuedItem && queuedItem.id === id ? queuedItem : undefined
    const fromUser = turns.value.find((x) => x.id === `u:${id}`)
    beginTurn({
      item: {
        id,
        text: fromQueue?.text || fromUser?.text || '',
        images: fromQueue?.images || fromUser?.images || [],
      },
      userMsgId: id,
    })
    return turns.value.find((x) => x.id === `live:${id}`) ?? null
  }

  function noteSeq(frame: any, subscriptionSnapshot: boolean): 'ok' | 'dup' | 'gap' {
    const seq = frame?.seq
    if (typeof seq !== 'number' || seq < 0) return 'ok'
    // 快照只宣告服务端高水位，不代表其前的真实帧均已处理，也不构成序号缺口。
    if (subscriptionSnapshot) {
      if (seq > lastSeq) lastSeq = seq
      return 'ok'
    }
    const kind = `${String(frame?.type ?? '')}:${String(frame?.event ?? '')}`
    const seenKinds = seenSeq.get(seq)
    if (seenKinds?.has(kind)) return 'dup'
    if (lastSeq >= 0 && seq > lastSeq + 1) {
      if (resyncs >= 3) {
        seenSeq.set(seq, new Set([kind]))
        lastSeq = seq
        return 'ok'
      }
      return 'gap'
    }
    if (seenKinds) seenKinds.add(kind)
    else seenSeq.set(seq, new Set([kind]))
    if (seq === lastSeq + 1 || lastSeq < 0) resyncs = 0
    if (seq > lastSeq) lastSeq = seq
    if (seenSeq.size > 4096) {
      for (const n of seenSeq.keys()) {
        if (n < lastSeq - 2048) seenSeq.delete(n)
      }
    }
    return 'ok'
  }

  function requestResync() {
    if (disposed || resyncs >= 3) return
    resyncs += 1
    resubscribe()
  }

  function resubscribe() {
    closeWs(false)
    link.value = 'reconnecting'
    void refetchMessages()
    schedulePoll()
    reconnect.onClose()
  }

  function scheduleStallCheck() {
    if (stallTimer) clearTimeout(stallTimer)
    stallTimer = undefined
    if (disposed || !busy.value || link.value !== 'open') return
    const frames = frameCount
    stallTimer = setTimeout(() => {
      stallTimer = undefined
      if (frames === frameCount) void checkStall()
      else scheduleStallCheck()
    }, STALL_CHECK_MS)
  }

  async function checkStall() {
    const id = sessionId.value
    const generation = sessionGeneration
    const frames = frameCount
    const sock = ws
    try {
      const row = await transport.getSoloSession(id)
      if (disposed || generation !== sessionGeneration || ws !== sock || frames !== frameCount) return
      if (!row.busy && busy.value) {
        resubscribe()
        return
      }
    } catch {
      /* check again after the next quiet window */
    }
    scheduleStallCheck()
  }

  function applyQueue(frame: any, serverActiveId: string, subscriptionSnapshot: boolean, through: number) {
    queueRevision++
    const serverItems: SoloQueueItem[] = Array.isArray(frame.items) ? frame.items.map(queueItem) : []
    for (const item of serverItems) {
      const send = adoptLocalSend(item, subscriptionSnapshot ? 'snapshot' : 'live')
      if (send && !send.started && activeId.value === item.id) removePlaceholder(item.id)
    }
    if (frame.userMsgId) {
      const send = openSends.find((row) => row.serverId === String(frame.userMsgId))
      if (send) send.started = true
    }
    // The first empty snapshot after reconnect may predate the durable
    // FIFO. Keep previous waiters until their own receipts resolve.
    verifyingWaiters = subscriptionSnapshot && !frame.busy && !serverItems.length && queued.value.some(item => !item.local)
    const merged = mergeQueue(queued.value, openSends, {
      items: verifyingWaiters ? queued.value.filter(item => !item.local) : serverItems,
      active: serverActiveId, busy: !!frame.busy, through: workflowVisit ? 0 : through,
    })
    // A fresh snapshot supersedes the previous check. A different active
    // turn says nothing about an unbound receipt missed while offline.
    receiptCheck?.abort()
    missingQueuedIds = merged.missing
    if (openSends.some(send => (workflowVisit ? send.accepted?.userMsgId : send.accepted?.admission) && !send.serverId && !send.started)) {
      scheduleReceiptCheck()
    }
    queued.value = merged.items
    if (verifyingWaiters) void checkReceipts(RECEIPT_CHECK_MS)
    orderOverlay.value = null
  }

  function onFrame(frame: any, firstFrame: boolean, through: number) {
    frameCount++
    if (!frame || typeof frame !== 'object') return
    // Subscribe 保证首帧是 queue_state 快照；之后的同名帧才是真实流事件。
    const subscriptionSnapshot = firstFrame && frame.type === 'session' && frame.event === 'queue_state'
    if (subscriptionSnapshot) {
      echoesClientMessageId = frame.echoesClientMessageId === true
      sessionStateCursor.reset()
      const nextStream = typeof frame.streamId === 'string' ? frame.streamId : undefined
      const generation = Number.isSafeInteger(frame.sessionGeneration) && frame.sessionGeneration >= 0 ? frame.sessionGeneration : undefined
      if ((streamId && nextStream && nextStream !== streamId) ||
          (generation !== undefined && streamGeneration !== undefined && generation !== streamGeneration)) {
        // A recreated stream can reuse both sequence numbers and generation.
        lastSeq = -1
        ackedSeq = -1
        seenSeq.clear()
        resyncs = 0
      }
      streamId = nextStream
      streamGeneration = generation ?? streamGeneration
    }
    const seqState = noteSeq(frame, subscriptionSnapshot)
    if (seqState === 'dup') return
    if (seqState === 'gap') {
      requestResync()
      return
    }
    const seq = frame.seq
    if (!subscriptionSnapshot && typeof seq === 'number' && seq >= 0 && seq > ackedSeq) ackedSeq = seq
    if (frame.type === 'acp') {
      const turn = activeTurn.value ?? adoptTurnForOutput()
      const send = openSends.find((row) => sendKey(row) === activeId.value)
      if (send) send.started = true
      if (turn) applyAcp(frame.data, turn, label, toolFallback())
      return
    }
    if (frame.type !== 'session') return
    if (!sessionStateCursor.acceptServer(frame)) return
    if (Number.isSafeInteger(frame.sessionGeneration) && frame.sessionGeneration >= 0) streamGeneration = frame.sessionGeneration
    switch (frame.event) {
      case 'queue_state': {
        const serverActiveId = String(frame.activeItem?.id || frame.userMsgId || '')
        if (subscriptionSnapshot) {
          reconnectThrough ||= interruptedStreamId(persistedHistory, activeTurn.value, openSends, serverActiveId)
        }
        if (frame.activeItem) {
          // The active item precedes queued items, including identical prompts.
          // Rebuild it even when replay has no turn_begin after our cursor.
          beginTurn({ item: frame.activeItem }, subscriptionSnapshot)
        }
        applyQueue(frame, serverActiveId, subscriptionSnapshot, through)
        confirmedActiveId.value = frame.busy ? serverActiveId : ''
        busy.value = !!frame.busy
        if (typeof frame.steerable === 'boolean') steerable.value = frame.steerable
        patchSession({ busy: busy.value, waiting: queued.value.length })
        if (subscriptionSnapshot) applyResumeSnapshot(frame)
        applyExecution(frame)
        if (frame.busy && frame.phase) phase.value = frame.phase
        if (!frame.busy && (activeId.value || openSends.length)) {
          if (activeId.value) endActive()
          void refetchMessages()
        } else if (missingQueuedIds.size || (subscriptionSnapshot && reconnectThrough)) void refetchMessages()
        break
      }
      case 'compaction':
        void refetchMessages()
        break
      case 'turn_begin':
        beginTurn(frame)
        confirmedActiveId.value = String(frame.item?.id || frame.userMsgId || '')
        applyExecution(frame)
        patchSession({ busy: true, waiting: queued.value.length })
        break
      case 'phase':
        phase.value = frame.phase || ''
        if (typeof frame.steerable === 'boolean') steerable.value = frame.steerable
        break
      case 'artifact': {
        if (!frame.userMsgId || frame.userMsgId !== activeId.value) break
        const turn = activeTurn.value
        if (turn && frame.userMsgId === activeId.value && frame.file?.artifactId && frame.file?.revision > 0) {
          const files = turn.files ?? []
          if (!files.some(file => file.artifactId === frame.file.artifactId && file.revision === frame.file.revision)) turn.files = [...files, frame.file]
        }
        break
      }
      case 'execution':
        applyExecution(frame)
        break
      case 'turn_done':
      case 'error': {
        applyExecution(frame)
        const error = frame.event === 'error' ? frame.message || t('pages.solo.chat.turnFailed') : undefined
        endActive(error, !!frame.interrupted)
        // A terminal frame can overtake the older cancellation snapshot.
        // Its FIFO supersedes that revision, but cannot retire a late POST.
        if (Array.isArray(frame.items)) applyQueue(frame, '', false, 0)
        // Local rows stay visible until verified, but cannot keep a finished
        // session busy. Older terminal frames may omit the queue snapshot.
        const waiting = frame.waiting ?? frame.items?.length
        busy.value = !!frame.busy || (waiting == null ? queued.value.some(item => !item.local) : waiting > 0)
        patchSession({ busy: busy.value, waiting: queued.value.length })
        void refetchMessages()
        settleWaking()
        break
      }
      case 'model': {
        // Ordinary acknowledgements can arrive before a newer queued choice.
        // A runtime rollback is authoritative and invalidates older HTTP replies.
        if (pendingSettings && !frame.modelNotice) break
        if (frame.modelNotice) {
          settingsEpoch++
          settingSequence++
          pendingSettings = 0
          pendingModels = 0
          modelChangePending.value = false
        }
        const patch: Partial<SoloSession> = { modelNotice: typeof frame.modelNotice === 'string' ? frame.modelNotice : '' }
        if (typeof frame.currentModelId === 'string') { patch.currentModelId = frame.currentModelId; patch.currentModelSet = true }
        if (typeof frame.currentConfigurationId === 'string') patch.currentConfigurationId = frame.currentConfigurationId
        if (typeof frame.backend === 'string') patch.backend = frame.backend
        if (typeof frame.reasoningEffort === 'string') patch.reasoningEffort = frame.reasoningEffort
        if (typeof frame.serviceTier === 'string') patch.serviceTier = frame.serviceTier
        if (Array.isArray(frame.serviceTiers)) patch.serviceTiers = frame.serviceTiers.filter((tier: unknown): tier is string => typeof tier === 'string')
        if (Array.isArray(frame.reasoningEfforts)) patch.reasoningEfforts = frame.reasoningEfforts.filter((value: unknown): value is string => typeof value === 'string')
        patchSession(patch)
        // A saved choice from another tab supersedes metadata reads already in flight.
        sessionGeneration++
        if (session.value) confirmedSettings = modelSettings(session.value)
        if (frame.modelNotice) showModelNotice(String(frame.modelNotice), String(frame.error || ''))
        break
      }
      case 'status': {
        const cur = session.value
        if (cur) {
          patchSession({ status: frame.status, error: frame.error || '', sandboxId: frame.sandboxId || cur.sandboxId })
        }
        void refreshSession()
        // Stop, resume and close append a system notice to the transcript.
        if (frame.status !== 'starting' && frame.status !== 'stopping') void refetchMessages()
        break
      }
    }
  }

  function openWs() {
    closeWs(false)
    const id = sessionId.value
    if (!id || disposed) return
    const initial = link.value === 'idle'
    link.value = initial ? 'connecting' : 'reconnecting'
    const sock = new WebSocket(transport.soloChatWsUrl(id, ackedSeq >= 0 ? ackedSeq : undefined, streamId), transport.soloChatProtocols)
    ws = sock
    held = []
    // Paint saved messages independently of the first socket handshake.
    const openingSession = session.value
    if (initial) void refetchMessages()
    // The first snapshot predates any sends made after open. Held frames
    // must also retain their arrival order relative to HTTP confirmations.
    let subscribedThrough = 0
    const receivedThrough = new WeakMap<object, number>()
    let firstFrame = true
    const receive = (frame: any) => {
      const first = firstFrame
      firstFrame = false
      onFrame(frame, first, first ? subscribedThrough : receivedThrough.get(frame) ?? receiptSequence)
    }
    // A busy subscribe snapshot is followed by the running turn's frames up to
    // its seq. They apply in batches until the first frame past the replay, so
    // a long reply neither re-renders per frame nor types itself out again.
    // A quiet pause shows what has arrived; later replay frames still batch.
    let replayThrough = -1
    let replay: any[] | null = null
    let quietTimer: ReturnType<typeof setTimeout> | undefined
    const flushReplay = (done: boolean) => {
      if (quietTimer) clearTimeout(quietTimer)
      quietTimer = undefined
      const frames = replay
      replay = done ? null : []
      if (ws !== sock || !frames?.length) return
      for (const frame of frames) receive(frame)
      const turn = activeTurn.value
      if (turn) turn.replayBatches = (turn.replayBatches ?? 0) + 1
    }
    const deliver = (frame: any) => {
      const seq = typeof frame?.seq === 'number' ? frame.seq : undefined
      if (firstFrame) {
        receive(frame)
        if (frame?.type === 'session' && frame.event === 'queue_state' && frame.busy && seq !== undefined && seq > ackedSeq) {
          replayThrough = seq
          replay = []
        }
        return
      }
      if (!replay) {
        receive(frame)
        return
      }
      replay.push(frame)
      if (seq === undefined || seq >= replayThrough) {
        flushReplay(true)
        return
      }
      if (quietTimer) clearTimeout(quietTimer)
      quietTimer = setTimeout(() => flushReplay(false), REPLAY_QUIET_MS)
    }
    sock.onopen = async () => {
      if (ws !== sock) return
      disconnectedCheck?.abort()
      disconnectedCheck = undefined
      subscribedThrough = receiptSequence
      reconnect.markOpened()
      link.value = 'open'
      schedulePoll()
      // KeepNone status/model frames are not replayed; refresh the session row
      // and also accept the subscribe snapshot below.
      subscriptionCheck = new AbortController()
      const refreshed = refreshSession(subscriptionCheck)
      if (!initial && historyState.value === 'ready') {
        // We have a baseline. Supersede even a stalled offline poll, and
        // let the new queue snapshot and replay run independently of HTTP.
        void refetchMessages()
      } else {
        // Join whichever read is active at subscribe time, including a retry.
        const sync = subscriptionHistory(initial, latestPageRequest?.promise, openingSession)
        const read = refetchSeq
        await (sync.fetchNow ? refetchMessages() : sync.pending)
        if (ws !== sock) return
        if (!sync.fetchNow && historyState.value === 'ready') {
          // Metadata must not hold up replay. A newer read already covers the gap.
          const verify = (row?: SoloSession) => {
            if (ws === sock && refetchSeq === read && sync.needsRefresh(row)) void refetchMessages()
          }
          if (initial) void refreshed.then(verify)
          else verify()
        }
      }
      const pending = held ?? []
      held = null
      for (const frame of pending) deliver(frame)
    }
    sock.onmessage = (ev) => {
      if (ws !== sock) return
      const frame = parseFrame(ev.data)
      if (frame?.event === 'queue_state') receivedThrough.set(frame, receiptSequence)
      if (held) held.push(frame)
      else deliver(frame)
    }
    sock.onclose = (event) => {
      flushReplay(true)
      if (ws !== sock) return
      detachSocket()
      if (disposed) return
      if (event?.code === 1013 && event.reason === 'cancel failed') actionError.value = t('pages.solo.chat.cancelFailed')
      link.value = 'reconnecting'
      void refetchMessages()
      schedulePoll()
      reconnect.onClose()
    }
  }

  function detachSocket() {
    subscriptionCheck?.abort()
    // A new subscription starts its own receipt checks without inheriting
    // the old socket's in-flight read or retry backoff.
    if (receiptTimer) clearTimeout(receiptTimer)
    receiptTimer = undefined
    receiptCheck?.abort()
    receiptCheck = undefined
    confirmedActiveId.value = ''
    ws = null
    held = null
  }

  function closeWs(intentional = true) {
    const sock = ws
    detachSocket()
    if (intentional) reconnect.markIntentionalClose()
    sock?.close()
  }

  async function load() {
    initialRead?.abort()
    executions.clear()
    if (pollTimer) clearTimeout(pollTimer)
    pollTimer = undefined
    const id = sessionId.value
    chatEpoch++
    const generation = ++sessionGeneration
    settingsEpoch++
    settingSequence++
    pendingSettings = 0
    pendingModels = 0
    confirmedSettings = null
    modelChangePending.value = false
    settingsQueue = Promise.resolve()
    closeWs()
    reconnect.reset()
    sessionStateCursor.reset()
    turns.value = []
    queued.value = []
    orderOverlay.value = null
    withdrawing.value = new Set()
    openSends.splice(0, openSends.length)
    knownServerIds.clear()
    resetSendRecovery()
    receiptSequence = 0
    echoesClientMessageId = false
    missingQueuedIds.clear()
    verifyingWaiters = false
    reconnectThrough = ''
    persistedHistory = []
    loadedMessages = []
    hasOlder.value = false
    loadingOlder.value = false
    latestPageRequest?.controller.abort()
    latestPageRequest = undefined
    historySyncFailures.value = 0
    historyState.value = 'loading'
    busy.value = false
    sandboxWaking.value = false
    phase.value = ''
    activeId.value = ''
    lastSeq = -1
    ackedSeq = -1
    streamGeneration = undefined
    streamId = undefined
    resyncs = 0
    seenSeq.clear()
    link.value = 'idle'
    loadError.value = ''
    actionError.value = ''
    session.value = null
    loading.value = !!id
    if (!id) return
    const controller = new AbortController()
    initialRead = controller
    try {
      const v = await readWithTimeout(controller, signal => transport.getSoloSession(id, signal))
      if (id !== sessionId.value || generation !== sessionGeneration || disposed) return
      setSession(v)
      if (v.modelNotice) showModelNotice(v.modelNotice)
      openWs()
    } catch (e: any) {
      if (!disposed && id === sessionId.value && generation === sessionGeneration) {
        loadError.value = controller.signal.aborted ? t('common.loading.timeout') : String(e?.message || e)
      }
    } finally {
      if (initialRead === controller) initialRead = undefined
      if (id === sessionId.value && generation === sessionGeneration) loading.value = false
    }
  }

  async function send(text: string, images: ClarifyImage[] = [], references: MessageReference[] = [], annotations: ReactAnnotation[] = [], observer?: SoloSendObserver) {
    const id = sessionId.value
    const epoch = chatEpoch
    if (!id || disposed || !canSend.value || (!text.trim() && !images.length && !references.length && !annotations.length)) return false
    // Capture the visit before changing the draft or the optimistic queue.
    // During handoff a headerless request could reach the next Agent.
    const visit = workflowVisit?.()
    if (workflowVisit && !visit) return false
    actionError.value = ''
    const wakes = sandboxPaused.value && !sandboxWaking.value
    if (wakes) sandboxWaking.value = true
    const body = text.trim()
    const refs = references.length ? references : undefined
    const local: SoloQueueItem = { id: newClientMessageId(), text: body, images, references: refs, annotations, local: true }
    const send: LocalSend = { localId: local.id, text: body, images, references, annotations, started: false }
    reportedSend = ''
    openSends.push(send)
    const started = new Date().toISOString()
    // A send behind a running turn stays in the queue until its turn_begin,
    // matching the persisted transcript a reload shows.
    if (!activeId.value && !session.value?.busy) {
      turns.value = [
        ...turns.value,
        {
          id: `u:${local.id}`,
          role: 'user',
          text: body,
          tools: [],
          steps: [],
          plan: [],
          streaming: false,
          images: images.length ? images : undefined,
          references: refs,
          annotations,
          createdAt: started,
        },
        emptyAgentTurn(`live:${local.id}`, true, started),
      ]
      activeId.value = local.id
      if (!phase.value) phase.value = 'preparing'
    }
    queued.value = [...queued.value, local]
    patchSession({ waiting: queued.value.length, busy: true })
    try {
      const input = {
        clientMessageId: local.id, text: body, images,
        ...(refs ? { references: refs.map(toReferenceInput) } : {}),
        ...(annotations.length ? { annotations } : {}),
      }
      const receipt = visit
        ? await transport.sendSoloTurn(id, input, visit)
        : await transport.sendSoloTurn(id, input)
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return false
      send.accepted = { userMsgId: receipt?.userMsgId, sequence: ++receiptSequence, admission: receipt?.admission }
      if (send.serverId || !openSends.includes(send)) return true
      // History may have already painted the user row before HTTP completed.
      if (receipt?.userMsgId && knownServerIds.has(receipt.userMsgId)) {
        bindSend(send, receipt.userMsgId)
        send.started = true
        renderHistory()
      } else if (!receipt?.userMsgId && send.possibleMatch) {
        forgetSend(send)
      } else if (receipt?.userMsgId) {
        if (workflowVisit) {
          const item = queued.value.find(row => row.id === send.localId)
          if (item) item.awaitingDispatch = true
        }
        scheduleReceiptCheck()
      } else return true
      patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 || !!activeId.value })
      return true
    } catch (e: any) {
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return false
      // An echoed ID or a new live item can cover a lost HTTP response.
      const rejected = (e?.status >= 400 && e.status < 500) || e?.code === 'solo_queue_full' || e?.code === 'server_halting'
      if (send.serverId && !rejected) return true
      if (openSends.includes(send)) forgetSend(send, !!send.serverId)
      else if (!rejected) return false
      patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 || !!activeId.value })
      const error = soloErrorText(e, t, te, locale.value)
      const key = send.localId
      if (observer) observer.failed(key, error, !rejected)
      else {
        reportedSend = key
        actionError.value = error
      }
      if (!rejected) {
        const confirm = observer?.confirmed ?? ((id: string) => {
          if (reportedSend === id && actionError.value === error) actionError.value = ''
        })
        uncertainSends.set(key, {
          confirm,
          expires: Date.now() + LATE_RECEIPT_MS,
          timeout: setTimeout(() => uncertainSends.delete(key), LATE_RECEIPT_MS),
        })
      }
      if (wakes && !wakeRequests) sandboxWaking.value = false
      return false
    }
  }

  /**
   * Wakes the paused sandbox of this running session. Resolves to the live row,
   * or undefined when the session changed meanwhile; rejects with the API error.
   */
  async function wake(): Promise<SoloSession | undefined> {
    const id = sessionId.value
    const epoch = chatEpoch
    if (!id || disposed || wakeRequests) return undefined
    actionError.value = ''
    wakeRequests++
    sandboxWaking.value = true
    try {
      const row = await api.wakeSoloSession(id)
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return undefined
      sessionGeneration++
      setSession(row)
      return row
    } finally {
      wakeRequests--
      if (!disposed && epoch === chatEpoch) sandboxWaking.value = false
    }
  }

  async function saveModelSetting(kind: 'model' | 'effort' | 'serviceTier', value: string): Promise<boolean> {
    const id = sessionId.value
    const cur = session.value
    if (!id || !cur || !sessionOpen.value || disposed) return false
    const route = kind === 'model' ? parseModelRoute(value.trim()) : undefined
    const next = route?.modelId ?? value.trim()
    const configurationId = route?.configurationId
    if (kind === 'serviceTier' && next && !cur.serviceTiers?.includes(next)) return false
    if (kind === 'model' ? cur.currentModelSet && (cur.currentModelId || '') === next && (configurationId === undefined || cur.currentConfigurationId === configurationId) : kind === 'effort' ? (cur.reasoningEffort || '') === next : (cur.serviceTier || '') === next) return true
    const generation = sessionGeneration
    const epoch = settingsEpoch
    const sequence = ++settingSequence
    confirmedSettings ||= modelSettings(cur)
    pendingSettings++
    if (kind === 'model') { pendingModels++; modelChangePending.value = true }
    actionError.value = ''
    patchSession(kind === 'model' ? { currentModelId: next, ...(configurationId === undefined ? {} : { currentConfigurationId: configurationId }), currentModelSet: true, reasoningEffort: '', reasoningEfforts: [], serviceTiers: [], modelNotice: '' } : kind === 'effort' ? { reasoningEffort: next, modelNotice: '' } : { serviceTier: next, modelNotice: '' })
    const isCurrentSession = () => !disposed && id === sessionId.value && generation === sessionGeneration && epoch === settingsEpoch
    const latest = () => isCurrentSession() && sequence === settingSequence
    const request = settingsQueue.then(async () => {
      try {
        if (!isCurrentSession()) return false
        if (!sessionOpen.value) {
          if (latest() && confirmedSettings) patchSession(confirmedSettings)
          return false
        }
        let row = kind === 'model' ? configurationId === undefined ? await transport.setSoloSessionModel(id, next) : await transport.setSoloSessionModel(id, next, undefined, configurationId) : kind === 'effort' ? await transport.setSoloSessionReasoningEffort(id, next) : await transport.setSoloSessionServiceTier(id, next)
        if (!isCurrentSession() || row.id !== id) return false
        // A model switch clears an effort the new model does not offer. The
        // selector shows the new model's default in its place.
        if (kind === 'model' && latest() && !row.reasoningEffort?.trim()) {
          const effort = defaultReasoningEffort(listedEfforts(row.reasoningEfforts), row.defaultReasoningEffort)
          if (effort) {
            row = await transport.setSoloSessionReasoningEffort(id, effort)
            if (!isCurrentSession() || row.id !== id) return false
          }
        }
        confirmedSettings = modelSettings(row)
        if (latest()) {
          patchSession(modelSettings(row))
        }
        return true
      } catch (error) {
        if (latest()) {
          if (confirmedSettings) patchSession(confirmedSettings)
          actionError.value = soloErrorText(error, t, te, locale.value)
        }
        return false
      } finally {
        if (isCurrentSession()) {
          pendingSettings = Math.max(0, pendingSettings - 1)
          if (kind === 'model') pendingModels = Math.max(0, pendingModels - 1)
          modelChangePending.value = pendingModels > 0
        }
      }
    })
    // Model, effort and Fast share one queue so rapid updates reach the server
    // in selection order and stale reads cannot undo a newer setting.
    settingsQueue = request.then(() => undefined)
    return request
  }

  function setCurrentModel(modelId: string) { return saveModelSetting('model', modelId) }
  function setCurrentReasoningEffort(effort: string) { return saveModelSetting('effort', effort) }
  function setCurrentServiceTier(serviceTier: string) { return saveModelSetting('serviceTier', serviceTier) }

  const canCancel = computed(() => !workflowVisit || !!(confirmedActiveId.value && workflowVisit()))

  async function cancel() {
    const id = sessionId.value
    const epoch = chatEpoch
    if (!id) return
    if (workflowVisit) {
      // The same socket spans visits. Bind the request to the actual server
      // turn and let queue_state drive busy and pending messages after stop.
      const target = confirmedActiveId.value
      const visit = workflowVisit()
      if (!target || !visit) return
      actionError.value = ''
      try {
        await transport.cancelSoloTurn(id, target, visit)
      } catch (error) {
        if (!disposed && epoch === chatEpoch && id === sessionId.value && confirmedActiveId.value === target && workflowVisit() === visit) {
          actionError.value = soloErrorText(error, t, te, locale.value)
        }
      }
      return
    }
    actionError.value = ''
    try {
      if (!transport.soloChatProtocols && ws?.readyState === WebSocket.OPEN) {
        // Only the subsequent queue_state confirms the stop. A rejected
        // cancellation closes the socket and triggers a fresh subscription.
        ws.send(JSON.stringify({ type: 'cancel' }))
        return
      }
      // A late acknowledgement cannot cancel a newer send or a POST that
      // the server had not yet accepted when the stop was requested.
      const waiting = new Set(queued.value.filter(item => !item.local).map(item => item.id))
      const pending = openSends.filter(send => send.serverId || send.accepted)
      await transport.cancelSoloTurn(id)
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return
      for (const send of pending) {
        if (!send.started && openSends.includes(send)) forgetSend(send)
      }
      queued.value = queued.value.filter(item => !waiting.has(item.id))
      patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 })
    } catch (error) {
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return
      actionError.value = [t('pages.solo.chat.cancelFailed'), soloErrorText(error, t, te, locale.value)].join(' ').trim()
      void refetchMessages()
    }
  }

  /** True only when the server removed the item for this still-current session. */
  async function dropQueued(turnId: string): Promise<boolean> {
    const id = sessionId.value
    const epoch = chatEpoch
    const revision = queueRevision
    // Hide the row only in the view. A late DELETE failure must reveal the
    // latest queue, even if the turn finished or another tab removed it.
    const pending = withdrawing.value
    if (pending.has(turnId)) return false
    pending.add(turnId)
    try {
      await transport.removeSoloQueued(id, turnId)
    } catch {
      // Without a newer snapshot the response may have been lost after commit.
      // Read the server queue again without repeating the DELETE.
      if (!disposed && epoch === chatEpoch && revision === queueRevision && link.value === 'open' &&
          queued.value.some(row => row.id === turnId)) requestResync()
      return false
    } finally {
      pending.delete(turnId)
    }
    if (disposed || epoch !== chatEpoch || id !== sessionId.value) return false
    const send = openSends.find((row) => sendKey(row) === turnId)
    if (send && !send.started) forgetSend(send)
    else queued.value = queued.value.filter(row => row.id !== turnId)
    patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 })
    return true
  }

  async function removeQueued(turnId: string) {
    await dropQueued(turnId)
  }

  /**
   * Handle a queued item now. The server's queue_state and the turn's
   * user_steer frame show the result; a failure leaves the queue as it was.
   * Delivery can last as long as the running turn, so a request cut off on
   * the way back is not an error once the server has taken the item up.
   */
  async function steerQueued(turnId: string) {
    const id = sessionId.value
    const target = queued.value.find((q) => q.id === turnId)
    if (!id || !target || target.local) return
    const epoch = chatEpoch
    await run(() => transport.steerSoloQueued(id, turnId))
    if (!actionError.value || epoch !== chatEpoch) return
    const now = queued.value.find((q) => q.id === turnId)
    if (!now || now.steer) actionError.value = ''
  }

  /**
   * Withdraw a queued item for editing. Returns its content only once the
   * server removed it; an item that already began is never handed back.
   */
  async function takeQueued(turnId: string): Promise<SoloQueueItem | null> {
    const target = queued.value.find((q) => q.id === turnId)
    if (!target || target.local) return null
    const copy: SoloQueueItem = {
      id: target.id,
      text: target.text,
      images: target.images.map((image) => ({ ...image })),
      ...(target.annotations?.length ? { annotations: target.annotations.map(pick => ({ ...pick })) } : {}),
      ...(target.references?.length ? { references: target.references.map((ref) => ({ ...ref })) } : {}),
    }
    return (await dropQueued(turnId)) ? copy : null
  }

  /** Indices are positions in displayQueued; unacknowledged local items never move. */
  async function reorderQueued(fromIndex: number, toIndex: number) {
    const id = sessionId.value
    const epoch = chatEpoch
    const shown = displayQueued.value
    const moved = shown[fromIndex]
    const target = shown[toIndex]
    if (!id || fromIndex === toIndex || !moved || !target || moved.local || target.local) return
    const ids = shown.filter((item) => !item.local).map((item) => item.id)
    const to = ids.indexOf(target.id)
    ids.splice(ids.indexOf(moved.id), 1)
    ids.splice(to, 0, moved.id)
    const seq = ++overlaySeq
    orderOverlay.value = ids
    try {
      await transport.reorderSoloQueue(id, ids)
    } catch {
      // The server order stays authoritative; a newer queue_state may already be shown.
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return
      if (seq === overlaySeq) orderOverlay.value = null
    }
  }

  async function run<T>(fn: () => Promise<T>): Promise<T | undefined> {
    const epoch = chatEpoch
    actionError.value = ''
    try {
      const result = await fn()
      return !disposed && epoch === chatEpoch ? result : undefined
    } catch (e: any) {
      if (!disposed && epoch === chatEpoch) actionError.value = String(e?.message || e)
      return undefined
    }
  }

  async function close() {
    const v = await run(() => api.closeSoloSession(sessionId.value))
    if (v) {
      setSession(v)
      dropQueuedSends()
      endActive()
      queued.value = []
      busy.value = false
      await refetchMessages()
    }
    return !!v
  }

  async function stop() {
    const v = await run(() => api.stopSoloSession(sessionId.value))
    if (v) setSession(v)
    return !!v
  }

  watch(sessionId, () => void load(), { immediate: true })
  watch([busy, link], scheduleStallCheck)

  onBeforeUnmount(() => {
    disposed = true
    initialRead?.abort()
    resetSendRecovery()
    latestPageRequest?.controller.abort()
    if (pollTimer) clearTimeout(pollTimer)
    if (stallTimer) clearTimeout(stallTimer)
    closeWs()
  })

  return {
    session,
    turns,
    queued,
    displayQueued,
    confirmedActiveId: computed(() => confirmedActiveId.value),
    busy,
    steerable,
    phase,
    link,
    loading,
    historyState,
    historySyncFailed: computed(() => historySyncFailures.value > HISTORY_SYNC_RETRIES),
    retryHistory: async () => { await (latestPageRequest?.promise ?? refetchMessages()) },
    loadError,
    actionError,
    status,
    closed,
    stopped,
    canSend,
    sandboxPaused,
    sandboxWaking,
    wake,
    currentModelId,
    currentConfigurationId,
    currentReasoningEffort,
    currentServiceTier,
    modelChangePending,
    load,
    send,
    setCurrentModel,
    setCurrentReasoningEffort,
    setCurrentServiceTier,
    cancel,
    canCancel,
    removeQueued,
    steerQueued,
    takeQueued,
    reorderQueued,
    close,
    stop,
    refreshSession,
    hasOlder,
    loadingOlder,
    loadOlder,
  }
}
