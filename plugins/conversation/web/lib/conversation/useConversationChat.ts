import { settleSubagents } from './subagents'
import type { components } from '@/plugins/api/schemas'
import { parseModelRoute } from '@plugins/agent/web/contracts/modelBindings'
import { computed, onBeforeUnmount, ref, shallowRef, toRaw, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/conversation/web/contracts/client'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import { queueSteerMark, type MessageReference, type ConversationMessage, type ConversationMessagePage, type Conversation } from '@/plugins/api/transport/apiTypes'
import type { ChatExecution, ClarifyImage, PreviewPick } from '@/plugins/api/shared/types'
import { createTurnCancellation } from './turnCancellation'
import { createWsReconnectController } from './wsReconnect'
import { createSessionStateCursor, validSessionFrame } from '../chat/sessionQueue'
import {
  bindTurnIdentity, completedStream, deltaPosition, hasDelivery, matchSend, mergeQueue, receiptResolved, reconcileTranscript,
  savedReplyFor, sendKey, streamHistoryId, interruptedStreamId, subscriptionHistory,
  type LocalSend, type ConversationQueueItem,
} from './conversationMessageSync'
import { newClientMessageId } from '../../contracts/clientMessageId'
import { takeFirstTurn } from '../../contracts/sessionDrafts'
import { applyAcp } from './acpReply'
import { emptyAgentTurn, optimisticTurns, turnsFromMessages, type ConversationTurn } from './acpTurn'
import { conversationErrorText } from '../../contracts/conversationErrors'
import { defaultReasoningEffort, listedEfforts } from './configuredModels'
import { provisionalTitle, useConversations } from '../../contracts/useConversations'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import { hasReferenceSource } from '../../contracts/referenceSources'
import { toReferenceInput } from '../../contracts/referenceTokens'

export type { ConversationQueueItem } from './conversationMessageSync'

export type ConversationSendObserver = {
  clientMessageId?: string
  failed: (id: string, error: string, uncertain: boolean) => void
  confirmed: (id: string) => void
}

type ConversationPhase = '' | 'preparing' | 'running'
type ConversationLink = 'idle' | 'connecting' | 'open' | 'reconnecting'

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

function queueItem(raw: any): ConversationQueueItem {
  const steer = queueSteerMark(raw?.steer)
  return {
    id: String(raw?.id ?? ''),
    ...(raw?.clientMessageId ? { clientMessageId: String(raw.clientMessageId) } : {}),
    text: String(raw?.text ?? ''),
    ...(raw?.sender ? { sender: String(raw.sender) } : {}),
    images: Array.isArray(raw?.images) ? raw.images : [],
    ...(Array.isArray(raw?.annotations) && raw.annotations.length ? { annotations: raw.annotations } : {}),
    ...(Array.isArray(raw?.references) && raw.references.length ? { references: raw.references } : {}),
    ...(steer ? { steer } : {}),
  }
}

/**
 * Live state of one Conversation: transcript from persisted messages plus the
 * active turn streamed over the session WebSocket (which replays the running
 * turn on reconnect, so a dropped socket only pauses the view).
 */
type ConversationChatTransport = Pick<typeof api, 'getConversation' | 'listConversationMessagePage' | 'sendConversationTurn' | 'cancelConversationTurn' | 'conversationChatWsUrl'
  | 'setConversationModel' | 'setConversationReasoningEffort' | 'setConversationServiceTier' | 'removeConversationQueued' | 'steerConversationQueued' | 'reorderConversationQueue' | 'decideConversationReview'> & {
  conversationChatProtocols?: string[]
}

export function useConversationChat(sessionId: Ref<string>, transport: ConversationChatTransport = api) {
  const { t, te, locale } = useI18n()
  const label = (key: string) => {
    const k = `pages.conversation.tools.${key}`
    return te(k) ? t(k) : ''
  }
  const toolFallback = () => t('pages.conversation.toolFallback')
  const sessions = useConversations()
  const projects = useProjects()

  const session = shallowRef<Conversation | null>(null)
  const openingTitle = ref('')
  const openingId = ref('')
  const turns = ref<ConversationTurn[]>([])
  const queued = ref<ConversationQueueItem[]>([])
  const actionReview = shallowRef<components['schemas']['ConversationActionReview']>()
  const decidingReview = ref(false)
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
  // HTTP details have no turn cursor and can arrive after a newer socket frame.
  const supportsSteer = ref(false)
  let phaseThrough = -1
  const sessionStateCursor = createSessionStateCursor()
  const phase = ref<ConversationPhase>('')
  const link = ref<ConversationLink>('idle')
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
  let queueRevision = 0

  let ws: WebSocket | null = null
  let held: any[] | null = null
  const artifactChanges = ref(0)
  const activeId = ref('')
  const confirmedActiveId = ref('')
  const steerable = computed(() => !!confirmedActiveId.value && phase.value === 'running' && supportsSteer.value)
  const stops = createTurnCancellation(
    () => transport.conversationChatProtocols ? null : ws,
    (id, input) => transport.cancelConversationTurn(id, input),
    (error, turnId) => {
      if (confirmedActiveId.value !== turnId) return
      actionError.value = [t('pages.conversation.chat.cancelFailed'), conversationErrorText(error, t, te, locale.value)].join(' ').trim()
      void refetchMessages()
    },
  )
  const executions = new Map<string, ChatExecution>()
  let disposed = false
  let pollTimer: ReturnType<typeof setTimeout> | undefined
  let offlineDetails: AbortController | undefined
  let replayTimer: ReturnType<typeof setTimeout> | undefined
  let stallTimer: ReturnType<typeof setTimeout> | undefined
  let frameCount = 0
  let refetchSeq = 0
  // lastSeq 是缺口检测高水位（含快照）；ackedSeq 仅确认已处理的真实帧，供重连回放。
  let lastSeq = -1
  let ackedSeq = -1
  let streamId: string | undefined
  let resyncs = 0
  let sessionGeneration = 0
  let retryDetails = false
  let settingsEpoch = 0
  let settingSequence = 0
  let pendingSettings = 0
  let pendingModels = 0
  let settingsQueue: Promise<void> = Promise.resolve()
  type ModelSettings = Pick<Conversation, 'currentModelId' | 'currentConfigurationId' | 'reasoningEffort' | 'reasoningEfforts' | 'defaultReasoningEffort' | 'serviceTier' | 'serviceTiers' | 'backend' | 'model'>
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
  let persistedHistory: ConversationTurn[] = []
  // Saved messages loaded so far, oldest first: the latest page and any older
  // pages the viewer opened.
  let loadedMessages: ConversationMessage[] = []
  const hasOlder = ref(false)
  const loadingOlder = ref(false)
  let chatEpoch = 0

  const reconnect = createWsReconnectController({
    connect: () => openWs(),
    shouldReconnect: () => !disposed && !!session.value && !session.value.workspaceDeleted && !closed.value,
  })

  const status = computed(() => session.value?.workspaceDeleted ? 'closed' : session.value?.status ?? 'starting')
  const closed = computed(() => status.value === 'closed')
  const sessionOpen = computed(() => !!session.value && (status.value === 'starting' || status.value === 'running'))
  // Show the conversation context before accepting a new send.
  const canSend = computed(() => !actionReview.value && sessionOpen.value && historyState.value === 'ready')
  // The platform paused a running sandbox. Sending still works: the server
  // wakes the same sandbox before the turn starts.
  const sandboxPaused = computed(() => status.value === 'running' && !!session.value?.sandbox?.paused)
  const sandboxWaking = ref(false)
  let wakeRequests = 0
  watch(sandboxPaused, (paused) => { if (!paused) sandboxWaking.value = false })
  const currentModelId = computed(() => session.value?.currentModelId || '')
  const currentConfigurationId = computed(() => session.value?.currentConfigurationId || '')
  const currentReasoningEffort = computed(() => session.value?.reasoningEffort || '')
  const currentServiceTier = computed(() => session.value?.serviceTier || '')
  const activeTurn = computed(() => (activeId.value ? turns.value.find((x) => x.id === `live:${activeId.value}`) ?? null : null))

  function modelSettings(row: Conversation): ModelSettings {
    return { currentConfigurationId: row.currentConfigurationId, backend: row.backend, model: row.model, currentModelId: row.currentModelId, reasoningEffort: row.reasoningEffort, defaultReasoningEffort: row.defaultReasoningEffort, reasoningEfforts: row.reasoningEfforts ? [...row.reasoningEfforts] : undefined, serviceTier: row.serviceTier, serviceTiers: row.serviceTiers ? [...row.serviceTiers] : undefined }
  }

  function setSession(v: Conversation) {
    if (v.id !== sessionId.value) return
    // A detail read may still carry the create-time agent/date label while
    // the first message is waiting for admission. Only adopt a changed title.
    if (v.title !== session.value?.title || v.workspaceDeleted || v.status === 'closed' || v.status === 'error') openingTitle.value = ''
    const preserveSelection = pendingSettings > 0 && session.value
    const row = verifyingWaiters ? { ...v, waiting: queued.value.length } : v
    const next = preserveSelection ? { ...row, ...modelSettings(session.value!) } : row
    session.value = next
    if ((next.workspaceDeleted || (next.status === 'closed' && link.value === 'reconnecting')) && link.value !== 'idle') {
      closeWs()
      link.value = 'idle'
      endActive()
      busy.value = false
    }
    if (!preserveSelection) confirmedSettings = modelSettings(v)
    sessions.upsert(next)
    schedulePoll()
  }

  function modelPatch(frame: Record<string, unknown>): Partial<Conversation> {
    const patch: Partial<Conversation> = {}
    if (typeof frame.currentModelId === 'string') patch.currentModelId = frame.currentModelId
    if (typeof frame.currentConfigurationId === 'string') patch.currentConfigurationId = frame.currentConfigurationId
    if (typeof frame.backend === 'string') patch.backend = frame.backend
    if (typeof frame.reasoningEffort === 'string') patch.reasoningEffort = frame.reasoningEffort
    if (typeof frame.serviceTier === 'string') patch.serviceTier = frame.serviceTier
    // Go emits null for empty capability lists. Resume snapshots omit those
    // lists, so a change of route must also retire the old model's controls.
    if ((patch.currentModelId !== undefined && patch.currentModelId !== currentModelId.value) ||
        (patch.currentConfigurationId !== undefined && patch.currentConfigurationId !== currentConfigurationId.value)) {
      patch.reasoningEfforts = []
      patch.defaultReasoningEffort = undefined
      patch.serviceTiers = []
    }
    for (const key of ['reasoningEfforts', 'serviceTiers'] as const) {
      const list = frame[key]
      if (list === null) patch[key] = []
      else if (Array.isArray(list)) patch[key] = list.filter((value): value is string => typeof value === 'string')
    }
    if (patch.reasoningEfforts && !patch.reasoningEfforts.includes(session.value?.defaultReasoningEffort || '')) {
      patch.defaultReasoningEffort = undefined
    }
    return patch
  }

  function applyResumeSnapshot(frame: Record<string, any>) {
    // A pending settings write protects the user's selection only. Status
    // and sandbox changes from the subscription still take effect immediately.
    const patch: Partial<Conversation> = pendingSettings ? {} : modelPatch(frame)
    if (typeof frame.status === 'string' && frame.status) {
      patch.status = frame.status as Conversation['status']
      patch.error = typeof frame.error === 'string' ? frame.error : ''
    }
    if (typeof frame.sandboxId === 'number') patch.sandboxId = frame.sandboxId
    if (typeof frame.steerable === 'boolean') patch.steerable = frame.steerable
    if (!Object.keys(patch).length) return
    patchSession(patch)
    if (frame.status === 'closed' || frame.status === 'error') void refetchMessages()
    if (pendingSettings) return
    // Invalidate getConversation calls that started before this subscribe snapshot.
    // Otherwise a slower row can setSession over the status and model just applied.
    sessionGeneration++
    if (session.value) confirmedSettings = modelSettings(session.value)
  }

  function patchSession(patch: Partial<Conversation>) {
    const cur = session.value
    if (!cur) return
    const next = { ...cur, ...patch }
    if (patch.sandboxId !== undefined && cur.sandbox?.id !== patch.sandboxId) next.sandbox = undefined
    session.value = next
    sessions.upsert(next)
  }

  /** Poll while booting, disconnected, or waiting for a successful history sync. */
  function schedulePoll() {
    if (pollTimer) clearTimeout(pollTimer)
    pollTimer = undefined
    if (disposed || !session.value || session.value.workspaceDeleted) return
    const st = session.value.status
    const transitioning = st === 'starting' || st === 'closing'
    const retrySync = historySyncFailures.value > 0 && historySyncFailures.value <= HISTORY_SYNC_RETRIES
    const offline = st === 'running' && link.value !== 'open'
    const catchUp = retrySync || (st === 'running' && historyState.value !== 'ready')
    if (!transitioning && !offline && !catchUp && !retryDetails) return
    pollTimer = setTimeout(() => {
      pollTimer = undefined
      if (offline) void pollOfflineDetails()
      else if (retryDetails) syncSessionDetails()
      else if (transitioning) void refreshSession()
      if (!latestPageRequest && (catchUp || historyState.value === 'error')) void refetchMessages()
      schedulePoll()
    }, SANDBOX_POLL_MS)
  }

  function lifecycleChanged(before: Conversation, row: Conversation) {
    return row.status !== before.status || row.restarts !== before.restarts || row.sandboxId !== before.sandboxId
  }

  // A failed handshake is not a change to the transcript. Probe the small
  // session row instead of downloading the latest page on each attempt.
  async function pollOfflineDetails() {
    const before = session.value
    if (!before || offlineDetails || link.value === 'open') return
    const controller = new AbortController()
    offlineDetails = controller
    try {
      const row = await refreshSession(controller, true)
      if (controller.signal.aborted || !row || row.id !== sessionId.value || disposed) return
      if (lifecycleChanged(before, row) || row.updatedAt !== before.updatedAt || row.lastActiveAt !== before.lastActiveAt ||
          row.busy !== before.busy || row.waiting !== before.waiting) {
        void refetchMessages()
      }
    } finally {
      if (offlineDetails === controller) offlineDetails = undefined
    }
  }

  function cancelOfflineDetails() {
    offlineDetails?.abort()
    offlineDetails = undefined
  }

  async function refreshSession(controller?: AbortController, syncLifecycle = false) {
    const id = sessionId.value
    if (!id || (pendingSettings && !syncLifecycle)) return
    const generation = sessionGeneration
    const sandbox = session.value?.sandbox
    const sequence = settingSequence
    const saving = pendingSettings > 0
    try {
      let row = controller
        ? await readWithTimeout(controller, signal => transport.getConversation(id, signal))
        : await transport.getConversation(id)
      if (!disposed && generation === sessionGeneration && id === sessionId.value) {
        retryDetails = false
        // An open panel can still be polling a pre-save snapshot when the idle policy changes.
        const current = session.value?.sandbox
        if (sandbox && current?.id === sandbox.id && row.sandbox?.id === sandbox.id &&
            current.keepAlive !== sandbox.keepAlive && row.sandbox.keepAlive === sandbox.keepAlive) {
          row = { ...row, sandbox: { ...row.sandbox, keepAlive: current.keepAlive, destroyAt: current.destroyAt } }
        }
        if (syncLifecycle && session.value && (saving || sequence !== settingSequence)) {
          setSession({ ...row, ...modelSettings(session.value) })
        } else if (sequence === settingSequence) setSession(row)
      }
      return row
    } catch (error) {
      if (disposed || controller?.signal.aborted || generation !== sessionGeneration || id !== sessionId.value) return
      const failure = error as { status?: number; code?: string } | undefined
      if (failure?.code === 'session_not_found' || (failure?.status === 404 && !failure.code)) {
        sessionDeleted()
        return
      }
      if (syncLifecycle) retryDetails = true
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

  function adoptLocalSend(item: Pick<ConversationQueueItem, 'id' | 'clientMessageId'>) {
    if (!item.id) return
    const clientId = item.clientMessageId
    const recovery = clientId && uncertainSends.get(clientId)
    if (recovery && clientId) {
      clearTimeout(recovery.timeout)
      uncertainSends.delete(clientId)
      if (Date.now() < recovery.expires) recovery.confirm(clientId)
    }
    const send = matchSend(openSends, item)
    knownServerIds.add(item.id)
    if (send && !send.serverId && item.id !== send.localId) bindSend(send, item.id)
    return send
  }

  function forgetSend(send: LocalSend, preserveServer = false) {
    const key = sendKey(send)
    if (send.receiptId === openingId.value && !send.started) {
      openingTitle.value = ''
      openingId.value = ''
    }
    const index = openSends.indexOf(send)
    if (index >= 0) openSends.splice(index, 1)
    missingQueuedIds.delete(key)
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
    const row = await readWithTimeout(controller, signal => transport.getConversation(id, signal, keys))
    if (!controller.signal.aborted && row.id === id) return row
  }

  async function checkReceipts(delay: number) {
    const pending = new Set<string>()
    if (verifyingWaiters) {
      for (const item of queued.value) {
        if (!item.local && !missingQueuedIds.has(item.id)) pending.add(item.id)
      }
    }
    for (const send of openSends) {
      const id = send.receiptId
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
      const resolved = [...pending].filter(key => receiptResolved(row, key))
      if (resolved.length < pending.size) retry()
      if (!resolved.length) return
      // A new set ties the absence check to a history read begun after this
      // snapshot. Never include a receipt that arrived while it was in flight.
      missingQueuedIds = new Set([...queue, ...resolved])
      void refetchMessages()
    } catch {
      if (current() && receiptCheck === controller) retry()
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
  function mergeLatestPage(page: ConversationMessagePage): boolean {
    const first = page.messages[0]
    const at = first ? loadedMessages.findIndex((m) => m.id === first.id) : -1
    const gap = page.hasMore && at < 0
    const inPage = new Set(page.messages.map((m) => m.id))
    const lastId = page.messages[page.messages.length - 1]?.id
    const last = lastId ? loadedMessages.findIndex((m) => m.id === lastId) : -1
    const older = page.hasMore && at > 0 ? loadedMessages.slice(0, at) : []
    const newer = gap || last < 0 ? [] : loadedMessages.slice(last + 1).filter((m) => !inPage.has(m.id))
    const replaced = gap && loadedMessages.length > 0
    // A read started before commit may still contain the delivery-only row.
    const finals = new Map(loadedMessages.filter(m => m.role === 'assistant' && m.status).map(m => [m.id, m]))
    loadedMessages = [...older, ...page.messages.map(m => m.status ? m : finals.get(m.id) ?? m), ...newer]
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
      const page = await run(() => transport.listConversationMessagePage(id, HISTORY_PAGE, first.id))
      if (!page || disposed || epoch !== chatEpoch || id !== sessionId.value || loadedMessages[0]?.id !== first.id) return
      const known = new Set(loadedMessages.map((m) => m.id))
      loadedMessages = [...page.messages.filter((m) => !known.has(m.id)), ...loadedMessages]
      hasOlder.value = page.hasMore
      applyMessages(loadedMessages)
    } finally {
      loadingOlder.value = false
    }
  }

  function applyMessages(messages: ConversationMessage[], replace = false, checkMissing?: Set<string>) {
    const previousWaiting = queued.value.length
    const incoming = turnsFromMessages(messages, label, toolFallback())
    // Messages are append-only. A shorter HTTP snapshot must not erase rows
    // already reconciled from an earlier response, unless the loaded pages
    // were replaced.
    if (replace || incoming.length >= persistedHistory.length) persistedHistory = incoming
    for (const turn of persistedHistory) {
      if (turn.role !== 'user' && !turn.contextCommand) continue
      const send = adoptLocalSend({ id: turn.id.slice(2) })
      if (send) send.started = true
    }
    // A queue item can be removed in another viewer. Confirm its absence
    // against a history read started after the queue frame, since a missing
    // queue item may also have completed while this socket was disconnected.
    if (checkMissing === missingQueuedIds) {
      for (const id of checkMissing) {
        const send = openSends.find(row => (row.serverId ?? row.receiptId) === id)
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
      const id = item.local ? openSends.find(send => send.localId === item.id)?.receiptId : item.id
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
      if ([...receipts].some(key => !receiptResolved(idle, key))) return
      if (snapshot.length || !complete()) {
        // A previously queued turn could have run between the first history
        // read and the idle snapshot. Read again before retiring its receipt.
        const history = refetchMessages(controller, throughTurn)
        const read = refetchSeq
        if (!await history || controller.signal.aborted || read !== refetchSeq || !current() || !complete()) return
        for (const send of [...openSends]) {
          if (send.started) continue
          const id = send.receiptId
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
        let page = await transport.listConversationMessagePage(id, HISTORY_PAGE, undefined, signal)
        // The interrupted turn can fall outside the latest page while
        // the rest of the FIFO drains, even after the socket reopens.
        if (!throughTurn || !page.hasMore) return page
        const pages = [page.messages]
        const cursors = new Set<string>()
        while (page.hasMore && !page.messages.some(row => row.id === throughTurn)) {
          const cursor = page.messages[0]?.id
          if (!cursor || signal.aborted || !current()) break
          cursors.add(cursor)
          page = await transport.listConversationMessagePage(id, HISTORY_PAGE, cursor, signal)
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
    } catch (error) {
      if (current()) {
        // A dropped socket can miss the terminal deletion event. Only a
        // session-specific error from history confirms that it is gone.
        if ((error as { code?: string } | undefined)?.code === 'session_not_found') {
          sessionDeleted()
          return false
        }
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

  function endActive(error?: string, interrupted?: boolean) {
    const turn = activeTurn.value
    if (turn) {
      turn.streaming = false
      settleSubagents(turn)
      turn.endedAt = new Date().toISOString()
      if (error) turn.error = error
      if (interrupted) turn.status = 'stopped'
    }
    confirmedActiveId.value = ''
    supportsSteer.value = false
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

  function beginTurn(item: ConversationQueueItem, fromSnapshot = false, epoch?: number) {
    const id = item.id
    const send = adoptLocalSend({ id, clientMessageId: item.clientMessageId })
    // A matching filename and byte count do not identify an opaque server blob.
    const preview = send && send.images.some(image => image.data)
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
    const reply = savedReplyFor(persistedHistory, id)
    // History may already include the final result while the opening
    // snapshot and its replay are still in flight.
    if (reply?.finalized && reply.turnId === id && !existing) return
    // Numbered output belongs to the worker operation, across lease changes.
    // An in-process execution has no such cursor and starts a fresh replay.
    const changedOwner = epoch !== undefined && existing?.executionEpoch !== undefined && existing.executionEpoch !== epoch
    const takeover = !existing?.turnSeq && changedOwner
    if (changedOwner || activeId.value !== id) {
      phase.value = 'preparing'
      supportsSteer.value = false
    }
    if (existing && !takeover) {
      if (epoch !== undefined) existing.executionEpoch = epoch
      activeId.value = id
      const shown = savedUser
      if (shown && item.sender) shown.sender = item.sender
      if (shown && item.images.length) shown.images = images
      // The server copy carries the send-time access check; prefer it over the optimistic one.
      if (shown && item.references?.length) shown.references = item.references
      if (shown && item.annotations?.length) shown.annotations = item.annotations
      if (!shown) {
        const started = existing.startedAt || new Date().toISOString()
        const user = {
          id: `u:${id}`,
          role: 'user' as const,
          sender: item.sender,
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
    const started = existing?.startedAt || new Date().toISOString()
    activeId.value = id
    // A file delivered mid-turn persists the reply row early. Reopened during
    // that turn, history already holds it; the live turn takes its place.
    const saved = existing ?? savedReplyFor(turns.value, id)
    const live = emptyAgentTurn(`live:${id}`, true, started)
    live.executionEpoch = epoch
    if (saved?.files?.length) live.files = [...saved.files]
    if (saved?.questions?.length) live.questions = saved.questions
    if (saved?.forms?.length) live.forms = saved.forms
    const next = turns.value.filter((x) => x.id !== `u:${id}` && x.id !== `live:${id}` && x !== saved)
    const firstPending = next.findIndex((turn) => openSends.some((row) => !row.started && turn.id === `u:${sendKey(row)}`))
    next.splice(firstPending < 0 ? next.length : firstPending, 0,
      { id: `u:${id}`, role: 'user', sender: item.sender ?? savedUser?.sender, text: item.text, tools: [], steps: [], plan: [], streaming: false, images: images.length ? images : undefined, references: item.references ?? savedUser?.references, annotations: item.annotations ?? savedUser?.annotations, createdAt: savedUser?.createdAt || started },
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
      id,
      text: fromQueue?.text || fromUser?.text || '',
      images: fromQueue?.images || fromUser?.images || [],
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
      const row = await transport.getConversation(id)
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

  function applyQueue(frame: any, serverActiveId: string, subscriptionSnapshot: boolean) {
    queueRevision++
    const serverItems: ConversationQueueItem[] = Array.isArray(frame.items) ? frame.items.map(queueItem) : []
    for (const item of serverItems) {
      const send = adoptLocalSend(item)
      if (send && item.id === openingId.value && send.images.some(image => image.data)) item.images = send.images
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
      active: serverActiveId, busy: !!frame.busy,
    })
    // A fresh snapshot supersedes the previous check. A different active
    // turn says nothing about an unbound receipt missed while offline.
    receiptCheck?.abort()
    missingQueuedIds = merged.missing
    if (openSends.some(send => send.receiptId && !send.serverId && !send.started)) {
      scheduleReceiptCheck()
    }
    queued.value = merged.items
    if (verifyingWaiters) void checkReceipts(RECEIPT_CHECK_MS)
    orderOverlay.value = null
  }

  // Both stores join in-flight requests. A checkout followed immediately by
  // dispatch must refresh once more if the earlier snapshot is still loading.
  async function refreshAfterChange(store: { loading: Ref<boolean>; refresh: () => Promise<void> }) {
    const epoch = chatEpoch
    if (store.loading.value) await store.refresh()
    if (epoch === chatEpoch && !disposed) await store.refresh()
  }

  function onFrame(frame: any, firstFrame: boolean) {
    frameCount++
    if (!frame || typeof frame !== 'object') return
    // Subscribe 保证首帧是 queue_state 快照；之后的同名帧才是真实流事件。
    const subscriptionSnapshot = firstFrame && frame.type === 'session' && frame.event === 'queue_state'
    if (subscriptionSnapshot) {
      sessionStateCursor.reset()
      if (streamId && frame.streamId !== streamId) {
        // A recreated stream can reuse both sequence numbers and generation.
        lastSeq = -1
        ackedSeq = -1
        seenSeq.clear()
        resyncs = 0
      }
      streamId = frame.streamId
    }
    // Do not record a gapped delta as seen or advance the reconnect cursor
    // past it. The replacement socket must be able to replay this very seq.
    const delta = frame.type === 'acp' ? deltaPosition(activeTurn.value, frame) : undefined
    if (delta === 'gap') {
      requestResync()
      return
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
      if (delta === 'skip') return
      const turn = activeTurn.value ?? adoptTurnForOutput()
      const send = openSends.find((row) => sendKey(row) === activeId.value)
      if (send) send.started = true
      if (turn) {
        applyAcp(frame.data, turn, label, toolFallback())
        turn.turnSeq = frame.turnSeq
      }
      return
    }
    if (frame.type !== 'session') return
    if (!sessionStateCursor.acceptServer(frame)) return
    switch (frame.event) {
      case 'queue_state': {
        actionReview.value = frame.actionReview
        if (frame.sessionDeleted === true) {
          sessionDeleted()
          return
        }
        const serverActiveId = String(frame.activeItem?.id || frame.userMsgId || '')
        if (subscriptionSnapshot) {
          reconnectThrough ||= interruptedStreamId(persistedHistory, activeTurn.value, openSends, serverActiveId)
        }
        if (frame.activeItem) {
          // The active item precedes queued items, including identical prompts.
          // Its turn_begin may precede our cursor or have an older queue revision.
          beginTurn(queueItem(frame.activeItem), subscriptionSnapshot, frame.executionEpoch)
        }
        applyQueue(frame, serverActiveId, subscriptionSnapshot)
        confirmedActiveId.value = frame.busy && activeId.value === serverActiveId ? serverActiveId : ''
        busy.value = !!frame.busy
        if (subscriptionSnapshot) {
          // The snapshot includes the latest phase even if the text replay
          // starts earlier, possibly in a previous ownership epoch.
          phaseThrough = frame.phase && typeof seq === 'number' ? seq : -1
        }
        if (typeof frame.steerable === 'boolean') supportsSteer.value = frame.steerable
        patchSession({ busy: busy.value, waiting: queued.value.length })
        if (subscriptionSnapshot) applyResumeSnapshot(frame)
        if (frame.sessionChanged || (subscriptionSnapshot && typeof frame.title === 'string' && frame.title !== session.value?.title)) {
          syncSessionDetails()
        }
        applyExecution(frame)
        if (frame.busy && frame.phase) phase.value = frame.phase
        if (!frame.busy && (activeId.value || openSends.length)) {
          if (activeId.value) endActive()
          void refetchMessages()
        } else if (frame.historyChanged || missingQueuedIds.size || (subscriptionSnapshot && reconnectThrough)) void refetchMessages()
        break
      }
      case 'turn_begin':
        actionReview.value = undefined
        beginTurn(queueItem(frame.item), false, frame.executionEpoch)
        confirmedActiveId.value = activeId.value === frame.item.id ? activeId.value : ''
        applyExecution(frame)
        patchSession({ busy: true, waiting: queued.value.length })
        break
      case 'phase':
        if (frame.userMsgId && frame.userMsgId !== activeId.value) break
        if (typeof seq === 'number' && seq >= 0 && seq <= phaseThrough) break
        phase.value = frame.phase || ''
        supportsSteer.value = frame.steerable === true
        break
      case 'context_compaction':
        void refetchMessages()
        break
      case 'workspace_changed':
        if (!transport.conversationChatProtocols) {
          void refreshAfterChange(sessions)
          void refreshAfterChange(projects)
        }
        break
      case 'artifact': {
        if (frame.action === 'changed') {
          artifactChanges.value++
          break
        }
        if (!frame.userMsgId || frame.userMsgId !== activeId.value) break
        const turn = activeTurn.value
        if (turn && frame.userMsgId === activeId.value && frame.file?.artifactId && frame.file?.revision > 0) {
          const files = turn.files ?? []
          if (!hasDelivery(files, frame.file)) turn.files = [...files, frame.file]
        }
        break
      }
      case 'execution':
        applyExecution(frame)
        break
      case 'turn_done':
      case 'error': {
        if (frame.userMsgId && confirmedActiveId.value && frame.userMsgId !== confirmedActiveId.value) break
        actionReview.value = frame.actionReview
        applyExecution(frame)
        const error = frame.event === 'error' ? frame.message || t('pages.conversation.chat.turnFailed') : undefined
        endActive(error, !!frame.interrupted)
        // A terminal frame can overtake the older cancellation snapshot.
        // Its FIFO supersedes that revision, but cannot retire a late POST.
        applyQueue(frame, '', false)
        // Optimistic rows stay visible until verified, but cannot keep a
        // finished session busy.
        busy.value = !actionReview.value && (!!frame.busy || queued.value.some(item => !item.local))
        patchSession({ busy: busy.value, waiting: queued.value.length })
        void refetchMessages()
        settleWaking()
        break
      }
      case 'model': {
        // Ordinary acknowledgements can arrive before a newer queued choice.
        if (pendingSettings) break
        patchSession(modelPatch(frame))
        // A saved choice from another tab supersedes metadata reads already in flight.
        sessionGeneration++
        if (session.value) confirmedSettings = modelSettings(session.value)
        break
      }
      case 'status': {
        const cur = session.value
        if (cur) {
          patchSession({ status: frame.status, error: frame.error || '', sandboxId: typeof frame.sandboxId === 'number' ? frame.sandboxId : cur.sandboxId })
        }
        void refreshSession()
        // Reload notices after the status transition completes.
        if (frame.status !== 'starting' && frame.status !== 'closing') void refetchMessages()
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
    const sock = new WebSocket(transport.conversationChatWsUrl(id, ackedSeq >= 0 ? ackedSeq : undefined, streamId), transport.conversationChatProtocols)
    ws = sock
    held = []
    // Paint saved messages independently of the first socket handshake.
    const openingSession = session.value
    if (initial) void refetchMessages()
    let firstFrame = true
    const receive = (frame: any) => {
      if (ws !== sock) return
      const first = firstFrame
      firstFrame = false
      onFrame(frame, first)
    }
    // A busy subscribe snapshot is followed by the running turn's frames up to
    // its seq. They apply in batches until the first frame past the replay, so
    // a long reply neither re-renders per frame nor types itself out again.
    // A quiet pause shows what has arrived; later replay frames still batch.
    let replayThrough = -1
    let replay: any[] | null = null
    const flushReplay = (done: boolean) => {
      if (ws !== sock) return
      if (replayTimer) clearTimeout(replayTimer)
      replayTimer = undefined
      const frames = replay
      replay = done ? null : []
      if (!frames?.length) return
      for (const frame of frames) receive(frame)
      if (ws !== sock) return
      const turn = activeTurn.value
      if (turn) turn.replayBatches = (turn.replayBatches ?? 0) + 1
    }
    const deliver = (frame: any) => {
      // Reject malformed controls before they can advance replay or replace the initial snapshot.
      if (frame?.type !== 'session' && frame?.type !== 'acp') return
      if (frame.type === 'acp' && (frame.data?.op !== 'event' || typeof frame.data.data?.type !== 'string')) return
      if (frame.type === 'session') {
        if (typeof frame.event !== 'string' || !validSessionFrame(frame)) return
        if (firstFrame && frame.event === 'queue_state' && (typeof frame.streamId !== 'string' || !frame.streamId)) return
        if (frame.event === 'turn_begin' && !frame.item?.id) return
      }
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
      if (replayTimer) clearTimeout(replayTimer)
      replayTimer = setTimeout(() => flushReplay(false), REPLAY_QUIET_MS)
    }
    sock.onopen = async () => {
      if (ws !== sock) return
      cancelOfflineDetails()
      disconnectedCheck?.abort()
      disconnectedCheck = undefined
      reconnect.markOpened()
      link.value = 'open'
      if (!initial) artifactChanges.value++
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
          const verify = (row?: Conversation) => {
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
      if (frame?.type === 'cancel_ack') {
        stops.acknowledge(frame)
        return
      }
      if (held) held.push(frame)
      else deliver(frame)
    }
    sock.onclose = (event) => {
      flushReplay(true)
      if (ws !== sock) return
      const failedStop = event?.code === 1013 && event.reason === 'cancel failed' && stops.pending(confirmedActiveId.value)
      detachSocket()
      if (disposed) return
      if (failedStop) actionError.value = t('pages.conversation.chat.cancelFailed')
      if (closed.value) {
        link.value = 'idle'
        return
      }
      if (link.value !== 'reconnecting') {
        link.value = 'reconnecting'
        void refetchMessages()
        schedulePoll()
      }
      reconnect.onClose()
    }
  }

  function detachSocket() {
    subscriptionCheck?.abort()
    if (replayTimer) clearTimeout(replayTimer)
    replayTimer = undefined
    // A new subscription starts its own receipt checks without inheriting
    // the old socket's in-flight read or retry backoff.
    if (receiptTimer) clearTimeout(receiptTimer)
    receiptTimer = undefined
    receiptCheck?.abort()
    receiptCheck = undefined
    confirmedActiveId.value = ''
    supportsSteer.value = false
    phaseThrough = -1
    if (busy.value) phase.value = 'preparing'
    ws = null
    held = null
  }

  function closeWs(intentional = true) {
    const sock = ws
    detachSocket()
    if (intentional) reconnect.markIntentionalClose()
    sock?.close()
  }

  function resetChat() {
    openingTitle.value = ''
    openingId.value = ''
    cancelOfflineDetails()
    stops.reset()
    actionReview.value = undefined
    decidingReview.value = false
    initialRead?.abort()
    executions.clear()
    if (pollTimer) clearTimeout(pollTimer)
    pollTimer = undefined
    retryDetails = false
    chatEpoch++
    sessionGeneration++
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
    streamId = undefined
    resyncs = 0
    seenSeq.clear()
    link.value = 'idle'
    loadError.value = ''
    actionError.value = ''
    session.value = null
    loading.value = false
  }

  function sessionDeleted() {
    const id = sessionId.value
    if (session.value?.id !== id) return
    resetChat()
    loadError.value = t('errors.session_not_found')
    sessions.remove(id)
  }

  async function load() {
    resetChat()
    const id = sessionId.value
    const generation = sessionGeneration
    loading.value = !!id
    if (!id) return
    const controller = new AbortController()
    initialRead = controller
    try {
      // A create response already contains the session. Start history and
      // subscription together, keeping the first send visible across both.
      const first = transport === api ? takeFirstTurn(id) : undefined
      const v = first?.session ?? await readWithTimeout(controller, signal => transport.getConversation(id, signal))
      if (id !== sessionId.value || generation !== sessionGeneration || disposed) return
      setSession(v)
      if (first && sessionOpen.value) {
        // Creation predates the first turn. Keep its local heading until
        // the subscription refreshes the server's initial agent/date label.
        openingTitle.value = provisionalTitle(first.snapshot)
        openingId.value = first.userMsgId
        const { text, images, tokens } = first.snapshot
        openSends.push({ localId: first.id, receiptId: first.userMsgId, images, started: false })
        turns.value = optimisticTurns(first.id, text, images, tokens.map(token => token.ref).filter(hasReferenceSource))
        activeId.value = first.id
        phase.value = 'preparing'
      }
      if (v.workspaceDeleted) {
        void refetchMessages()
      } else {
        openWs()
      }
    } catch (e: any) {
      if (!disposed && id === sessionId.value && generation === sessionGeneration) {
        loadError.value = controller.signal.aborted ? t('common.loading.timeout') : String(e?.message || e)
      }
    } finally {
      if (initialRead === controller) initialRead = undefined
      if (id === sessionId.value && generation === sessionGeneration) loading.value = false
    }
  }

  async function send(text: string, images: ClarifyImage[] = [], references: MessageReference[] = [], annotations: PreviewPick[] = [], observer?: ConversationSendObserver) {
    const id = sessionId.value
    const epoch = chatEpoch
    references = references.filter(hasReferenceSource)
    if (!id || disposed || !canSend.value || (!text.trim() && !images.length && !references.length && !annotations.length)) return false
    actionError.value = ''
    const wakes = sandboxPaused.value && !sandboxWaking.value
    if (wakes) sandboxWaking.value = true
    const refs = references.length ? references : undefined
    const local: ConversationQueueItem = { id: observer?.clientMessageId || newClientMessageId(), text, images, references: refs, annotations, local: true }
    const send: LocalSend = { localId: local.id, images, started: false }
    reportedSend = ''
    openSends.push(send)
    // A send behind a running turn stays in the queue until its turn_begin,
    // matching the persisted transcript a reload shows.
    if (!activeId.value && !session.value?.busy) {
      turns.value = [...turns.value, ...optimisticTurns(local.id, text, images, refs, annotations)]
      activeId.value = local.id
      if (!phase.value) phase.value = 'preparing'
    }
    queued.value = [...queued.value, local]
    patchSession({ waiting: queued.value.length, busy: true })
    try {
      const input = {
        clientMessageId: local.id, text, images,
        ...(refs ? { references: refs.map(toReferenceInput) } : {}),
        ...(annotations.length ? { annotations } : {}),
      }
      const receipt = await transport.sendConversationTurn(id, input)
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return false
      send.receiptId = receipt.userMsgId
      if (send.serverId || !openSends.includes(send)) return true
      // History may have already painted the user row before HTTP completed.
      if (knownServerIds.has(receipt.userMsgId)) {
        bindSend(send, receipt.userMsgId)
        send.started = true
        renderHistory()
      } else {
        if (link.value === 'reconnecting') void refetchMessages()
        else scheduleReceiptCheck()
      }
      patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 || !!activeId.value })
      return true
    } catch (e: any) {
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return false
      // An echoed ID or a new live item can cover a lost HTTP response.
      const rejected = (e?.status >= 400 && e.status < 500) || e?.code === 'conversation_queue_full' || e?.code === 'server_halting'
      if (send.serverId && !rejected) return true
      if (openSends.includes(send)) forgetSend(send, !!send.serverId)
      else if (!rejected) return false
      patchSession({ waiting: queued.value.length, busy: busy.value || queued.value.length > 0 || !!activeId.value })
      const error = conversationErrorText(e, t, te, locale.value)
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

  async function wake() {
    const id = session.value?.sandboxId
    const epoch = chatEpoch
    if (!id || disposed || wakeRequests || !sandboxPaused.value) return
    actionError.value = ''
    wakeRequests++
    sandboxWaking.value = true
    try {
      const view = await sandboxApi.wakeSandbox(id)
      if (disposed || epoch !== chatEpoch || view.id !== id) return
      sessionGeneration++
      sessions.updateSandbox(view, true)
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
    if (kind === 'model' ? (cur.currentModelId || '') === next && (configurationId === undefined || cur.currentConfigurationId === configurationId) : kind === 'effort' ? (cur.reasoningEffort || '') === next : (cur.serviceTier || '') === next) return true
    const epoch = settingsEpoch
    const sequence = ++settingSequence
    confirmedSettings ||= modelSettings(cur)
    pendingSettings++
    if (kind === 'model') { pendingModels++; modelChangePending.value = true }
    actionError.value = ''
    patchSession(kind === 'model' ? { currentModelId: next, ...(configurationId === undefined ? {} : { currentConfigurationId: configurationId }), reasoningEffort: '', reasoningEfforts: [], defaultReasoningEffort: undefined, serviceTiers: [] } : kind === 'effort' ? { reasoningEffort: next } : { serviceTier: next })
    const isCurrentSession = () => !disposed && id === sessionId.value && epoch === settingsEpoch
    const latest = () => isCurrentSession() && sequence === settingSequence
    const request = settingsQueue.then(async () => {
      try {
        if (!isCurrentSession()) return false
        if (!sessionOpen.value) {
          if (latest() && confirmedSettings) patchSession(confirmedSettings)
          return false
        }
        let row = kind === 'model' ? configurationId === undefined ? await transport.setConversationModel(id, next) : await transport.setConversationModel(id, next, undefined, configurationId) : kind === 'effort' ? await transport.setConversationReasoningEffort(id, next) : await transport.setConversationServiceTier(id, next)
        if (!isCurrentSession() || row.id !== id) return false
        // A model switch clears an effort the new model does not offer. The
        // selector shows the new model's default in its place.
        if (kind === 'model' && latest() && !row.reasoningEffort?.trim()) {
          const effort = defaultReasoningEffort(listedEfforts(row.reasoningEfforts), row.defaultReasoningEffort)
          if (effort) {
            row = await transport.setConversationReasoningEffort(id, effort)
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
          actionError.value = conversationErrorText(error, t, te, locale.value)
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


  async function decideReview(choice: components['schemas']['ConversationReviewDecision']['choice']) {
    const turnId = actionReview.value?.turnId
    if (!turnId || decidingReview.value) return
    const epoch = chatEpoch
    decidingReview.value = true
    actionError.value = ''
    try {
      await transport.decideConversationReview(sessionId.value, { turnId, choice })
      // A peer may have won. Only a fresh snapshot can release this view.
      if (!disposed && epoch === chatEpoch && actionReview.value?.turnId === turnId) resubscribe()
    } catch (error) {
      if (!disposed && epoch === chatEpoch) showQueueFailure(error)
    } finally {
      if (epoch === chatEpoch) decidingReview.value = false
    }
  }

  async function cancel() {
    const id = sessionId.value
    const turnId = confirmedActiveId.value
    if (!id || !turnId || actionReview.value) return
    actionError.value = ''
    await stops.request(id, turnId)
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
    actionError.value = ''
    try {
      await transport.removeConversationQueued(id, turnId)
    } catch (error) {
      // Without a newer snapshot the response may have been lost after commit.
      // Read the server queue again without repeating the DELETE.
      if (!disposed && epoch === chatEpoch && revision === queueRevision && queued.value.some(row => row.id === turnId)) {
        showQueueFailure(error)
      }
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
    actionError.value = ''
    try {
      await transport.steerConversationQueued(id, turnId)
    } catch (error) {
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return
      const now = queued.value.find((q) => q.id === turnId)
      if (now && !now.steer) showQueueFailure(error)
    }
  }

  /**
   * Withdraw a queued item for editing. Returns its content only once the
   * server removed it; an item that already began is never handed back.
   */
  async function takeQueued(turnId: string): Promise<ConversationQueueItem | null> {
    const target = queued.value.find((q) => q.id === turnId)
    if (!target || target.local) return null
    const copy: ConversationQueueItem = {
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
    const revision = queueRevision
    actionError.value = ''
    orderOverlay.value = ids
    try {
      await transport.reorderConversationQueue(id, ids)
    } catch (error) {
      // The server order stays authoritative; a newer queue_state may already be shown.
      if (disposed || epoch !== chatEpoch || id !== sessionId.value) return
      if (seq !== overlaySeq || revision !== queueRevision) return
      orderOverlay.value = null
      showQueueFailure(error)
    }
  }

  function showQueueFailure(error: unknown) {
    actionError.value = conversationErrorText(error, t, te, locale.value)
    if (link.value === 'open') requestResync()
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
    const v = await run(() => api.closeConversation(sessionId.value))
    if (v) {
      sessionGeneration++
      setSession(v)
      dropQueuedSends()
      endActive()
      queued.value = []
      busy.value = false
      if (v.status === 'closed') await refetchMessages()
    }
    return !!v
  }

  function syncSessionDetails(checkHistory = false) {
    // Supersede stale detail reads without invalidating an in-flight setting.
    const generation = ++sessionGeneration
    const before = session.value
    retryDetails = false
    void refreshSession(undefined, true).then(row => {
      if (!checkHistory || disposed || generation !== sessionGeneration || !row || !before) return
      // The sidebar may lag behind a confirmed close. Only a change in
      // the authoritative detail row warrants downloading history again.
      if (lifecycleChanged(before, row)) void refetchMessages()
    })
  }

  // The sidebar carries persisted summaries. Only live reads and explicit
  // sandbox actions know whether a running conversation's guest is paused.
  watch(() => sessions.sessions.value.find(row => row.id === sessionId.value), row => {
    let current = session.value
    if (transport.conversationChatProtocols || !current || current.id !== sessionId.value || toRaw(row) === current) return
    // A paged list can omit a live conversation. Confirm deletion by ID.
    if (!row) {
      syncSessionDetails()
      return
    }
    if (current.workspaceDeleted) return
    if (row.workspaceDeleted) {
      sessionGeneration++
      setSession(row)
      return
    }
    if (lifecycleChanged(current, row)) {
      if (Date.parse(row.updatedAt) < Date.parse(current.updatedAt)) return
      syncSessionDetails(true)
      return
    }
    if (!pendingSettings && !(Date.parse(row.updatedAt) < Date.parse(current.updatedAt)) &&
        ((row.currentConfigurationId || '') !== currentConfigurationId.value ||
         (row.currentModelId || '') !== currentModelId.value ||
         (row.reasoningEffort || '') !== currentReasoningEffort.value ||
         (row.serviceTier || '') !== currentServiceTier.value)) {
      syncSessionDetails()
      return
    }
    if (Date.parse(row.updatedAt) >= Date.parse(current.updatedAt) &&
        (row.title !== current.title || row.avatar?.shape !== current.avatar?.shape || row.avatar?.color !== current.avatar?.color)) {
      if (row.title !== current.title) openingTitle.value = ''
      current = { ...current, title: row.title, avatar: row.avatar, updatedAt: row.updatedAt }
      session.value = current
    }
    const summary = row.sandbox
    const live = current.sandbox
    if (!summary || current.sandboxId !== summary.id || toRaw(summary) === live) return
    if (summary.paused !== undefined || summary.containerStatus) {
      session.value = { ...current, sandbox: summary }
    } else if (!live || live.status !== summary.status) {
      syncSessionDetails()
    } else {
      session.value = { ...current, sandbox: { ...summary, paused: live.paused, containerStatus: live.containerStatus, connected: live.connected, destroyAt: live.destroyAt } }
    }
  })

  watch(sessionId, () => void load(), { immediate: true })
  watch([busy, link], scheduleStallCheck)

  onBeforeUnmount(() => {
    disposed = true
    cancelOfflineDetails()
    stops.reset()
    initialRead?.abort()
    resetSendRecovery()
    latestPageRequest?.controller.abort()
    if (pollTimer) clearTimeout(pollTimer)
    if (stallTimer) clearTimeout(stallTimer)
    closeWs()
  })

  return {
    session,
    openingTitle,
    openingId,
    turns,
    queued,
    displayQueued,
    actionReview,
    decidingReview,
    decideReview,
    artifactChanges,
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
    removeQueued,
    steerQueued,
    takeQueued,
    reorderQueued,
    close,
    refreshSession,
    hasOlder,
    loadingOlder,
    loadOlder,
  }
}
