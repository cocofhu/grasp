<script setup lang="ts">
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'

import ConversationActions from '@plugins/projects/web/contracts/ConversationActions.vue'
import OptionsMenu from '@plugins/projects/web/contracts/OptionsMenu.vue'
import { useDraftDelivery } from '../../lib/conversation/useDraftDelivery'
import { getFeatures } from '@/plugins/api/features'
import ChatFileAttachment from '@/components/ui/ChatFileAttachment.vue'
import { sandboxInfoToolbarEntry } from '@plugins/sandbox/web/contracts/sandboxInfoToolbar'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowReactive, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import LazyMedia from '@/components/ui/LazyMedia.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import AgentTimeline from './AgentTimeline.vue'
import ChatUserMessage from './ChatUserMessage.vue'
import ThinkingBusyCue from './ThinkingBusyCue.vue'
import ConversationStage from './ConversationStage.vue'
import ComposerPrimaryAction from './ComposerPrimaryAction.vue'
import ClarifyQuestionDeck from './ClarifyQuestionDeck.vue'
import ClarifyFormCard from './ClarifyFormCard.vue'
import ClarifyDemoWindow from './ClarifyDemoWindow.vue'
import type { conversationEmbedClient } from '../../lib/conversation/conversationEmbedClient'
import { appendPreviewPick, type AppPreviewPickPayload } from '../../contracts/previewPickUrl'
import SideChatCard from './SideChatCard.vue'
import SideChatTabs from './SideChatTabs.vue'
import SideChatDraft from './SideChatDraft.vue'
import { discardChatDrafts } from '../../contracts/sessionDrafts'
import { draftTab, useSideChats } from '../../lib/conversation/useSideChats'
import ReviewShell from './ReviewShell.vue'
import { useChatTailScroll } from '../../lib/chat/chatScroll'
import { resolveComposerWidgets, type ConversationToolbarContext } from '../../contracts/conversationToolbarRegistry'
import ChatComposer from '../chat/ChatComposer.vue'
import ContextCommandNotice from '../chat/ContextCommandNotice.vue'
import { useChatComposerDraft } from '../../lib/chat/useChatComposerDraft'
import ChatMessageRail from '../chat/ChatMessageRail.vue'
import ActionReviewPanel from './ActionReviewPanel.vue'
import PendingSendQueuePanel, { type PendingQueueRow } from './PendingSendQueuePanel.vue'
import ConversationStartupCard from './ConversationStartupCard.vue'
import ConversationLimitModal from './ConversationLimitModal.vue'
import ConversationModelSelect from './ConversationModelSelect.vue'
import type { SandboxAction } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import ReferenceChipHost from './ReferenceChipHost.vue'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import { githubRepoOf } from '../../contracts/referenceDisplay'
import { inlineReferences, MAX_REFERENCES, referenceLabel, referenceTargetKey } from '../../contracts/referenceTokens'
import { attachmentDisplayName, isImageAttachment } from '@/plugins/api/shared/attachments'
import type { ClarifyImage, ReactAnnotation, ReactQuestion } from '@/plugins/api/shared/types'
import { imgSrc } from '@/plugins/api/shared/imageSource'
import { lastMessageText } from '../../lib/chat/messagePreview'
import { useChatImagePreview } from '@/plugins/api/composables/useChatImagePreview'
import { useToast } from '@/plugins/api/composables/useToast'
import { partsOf } from '../../lib/conversation/acpReply'
import { useFormDraft, useQuestionDeck } from '../../lib/inbox/clarifyAnswers'
import { useConversationChat } from '../../lib/conversation/useConversationChat'
import { modelRouteValue } from '@plugins/agent/web/contracts/modelBindings'
import { useSessionModelCatalog } from '../../lib/conversation/useSessionModelCatalog'
import { useConversations } from '../../contracts/useConversations'
import { sessionRepos } from '../../contracts/sessionRepos'
import { isSandboxLimitError, conversationErrorText } from '../../contracts/conversationErrors'
import type { ConversationResources } from '@/plugins/api/transport/apiTypes'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import { formatBytes, relTime } from '@/plugins/api/shared/format'


const props = defineProps<{ sessionId: string; side?: boolean; sideId?: string; embedded?: ReturnType<typeof conversationEmbedClient> }>()
const emit = defineEmits<{ back: []; ready: []; selectSide: [id: string] }>()
const { t, te, locale } = useI18n()
const router = useRouter()
const store = useConversations()
const toast = useToast()
const chat = useConversationChat(toRef(props, 'sessionId'), props.embedded)
const { historyState, historySyncFailed } = chat
const { actionReview, decidingReview, session, turns, queued, displayQueued, busy, phase, link, loading, loadError, actionError, status, closed, canSend, sandboxPaused, sandboxWaking, currentModelId, currentReasoningEffort, currentServiceTier, modelChangePending, setCurrentModel, setCurrentReasoningEffort, setCurrentServiceTier, hasOlder, loadingOlder } = chat
const sides = useSideChats(
  computed(() => props.side || props.embedded ? null : session.value),
  store.sessions,
  () => props.sideId,
  id => emit('selectSide', id),
)
const historyOnly = computed(() => !!session.value?.workspaceDeleted)
const concurrentEdits = computed(() => {
  const current = session.value
  return !props.embedded && busy.value && !!current?.spaceId && store.active.value.some(
    row => row.id !== current.id && row.projectId === current.projectId && row.spaceId === current.spaceId && row.busy,
  )
})
const steerable = computed(() => busy.value && chat.steerable.value)
/** The turn still waits for its sandbox; the server defers steering until it runs. */
const steerPending = computed(() => busy.value && phase.value === 'preparing')
const modelCatalog = useSessionModelCatalog(computed(() => historyOnly.value ? '' : session.value?.agentName || ''), props.embedded?.modelCatalog)
const modelChoices = modelCatalog.choices
const modelCatalogReady = modelCatalog.ready
const modelCatalogBlocked = modelCatalog.blocked
const currentGroup = computed(() => session.value?.currentConfigurationId || modelCatalog.defaultConfigurationId.value || '')
const currentSelection = computed(() => {
  const raw = currentModelId.value
  const group = currentGroup.value
  const choices = modelChoices.value
  const selected = choices.find(choice => (!group || choice.configurationId === group) && ((choice.modelId ?? choice.id) === raw || !raw))
  if (selected) return selected.id
  return group && choices.length ? modelRouteValue(group, raw) : raw
})
const selectionInvalid = computed(() => {
  if (!modelCatalog.configLoaded.value) return false
  if (modelCatalog.modelInConfiguration(currentModelId.value, currentGroup.value) === false) return true
  const selected = modelChoices.value.find(choice => choice.id === currentSelection.value)
  if (selected?.unavailable) return true
  if (!modelCatalog.catalogConfirmed.value) return false
  return !selected || selected.unavailable
})
const shownModels = computed(() => {
  let choices = modelChoices.value
  const selectedId = currentSelection.value
  if (!choices.some(choice => choice.id === selectedId) && selectedId) {
    choices = [...choices, { id: selectedId, name: currentModelId.value || session.value?.model || t('pages.conversation.modelSelect.placeholder'), hint: currentModelId.value, vendor: '', backend: false, unavailable: selectionInvalid.value }]
  }
  const row = session.value
  if (!row) return choices
  return choices.map(choice => choice.id === selectedId ? {
    ...choice,
    ...(row.reasoningEffort === undefined ? {} : { efforts: modelChangePending.value ? [] : row.reasoningEfforts || [] }),
    ...(row.serviceTiers === undefined ? {} : { serviceTiers: modelChangePending.value ? [] : row.serviceTiers || [] }),
  } : choice)
})
function chooseSessionModel(value: string) {
  const choice = modelChoices.value.find(choice => choice.id === value) || (!value ? modelChoices.value[0] : undefined)
  const grouped = modelChoices.value.some(choice => choice.id.startsWith('@group:'))
  const changesGroup = !!choice?.configurationId && !!currentGroup.value && choice.configurationId !== currentGroup.value
  return setCurrentModel(choice?.configurationId && (grouped || changesGroup) ? modelRouteValue(choice.configurationId, choice.modelId || '') : value)
}
async function chooseSessionServiceTier(value: string) {
  const sessionId = props.sessionId
  const saved = await setCurrentServiceTier(value)
  if (saved && sessionId === props.sessionId && currentServiceTier.value === value) {
    toast.show(t('pages.conversation.modelSelect.fastModeNextTurn'))
  }
}
const repos = computed(() => sessionRepos(session.value))
const latestChangeTurn = computed(() => turns.value.filter(turn => turn.role === 'agent' && !turn.streaming && !!turn.turnId).at(-1)?.turnId)
const defaultRepo = computed(() => githubRepoOf(repos.value[0]?.repoUrl))
const draft = useChatComposerDraft(defaultRepo)
const { input, attach, mention, textareaComponent } = draft
const { preview: imagePreview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()

// A preview iframe may not have the login cookie. Fetch only attachments belonging
// to this session's messages with the drawer's existing bearer.
const embedded = props.embedded
const attachmentURLs = shallowReactive(new Map<string, string>())
const attachmentRequests = shallowReactive(new Set<string>())
let attachmentController = new AbortController()
function clearAttachments() {
  attachmentController.abort()
  attachmentRequests.clear()
  for (const url of attachmentURLs.values()) URL.revokeObjectURL(url)
  attachmentURLs.clear()
}
onBeforeUnmount(clearAttachments)
async function loadAttachment(turnId: string, image: ClarifyImage) {
  const ref = image.ref
  if (!embedded || !turnId.startsWith('u:') || !ref?.startsWith('blob:') || attachmentRequests.has(ref) || attachmentURLs.has(ref)) return
  const { signal } = attachmentController
  attachmentRequests.add(ref)
  try {
    const blob = await embedded.attachment(turnId.slice(2), ref.slice(5), signal)
    if (!signal.aborted) attachmentURLs.set(ref, URL.createObjectURL(blob))
  } catch {
    // Leave the attachment available for a manual retry.
  } finally {
    if (!signal.aborted) attachmentRequests.delete(ref)
  }
}
function transcriptImageSrc(image: ClarifyImage) {
  if (embedded && image.ref?.startsWith('blob:')) return attachmentURLs.get(image.ref) || ''
  return imgSrc(image)
}

const { scroller, followBottom, onScroll, scrollDown } = useChatTailScroll()
const transcriptColumn = ref<HTMLElement | null>(null)
let readingAnchor: { node: Node; target: Element | Range; offset: number } | undefined

// A single Markdown paragraph can span several screens and include images
// on either side of the visible line. Anchor the character at the reading line.
function rememberReadingPosition(el: HTMLElement) {
  const rows = transcriptColumn.value?.children
  if (!rows?.length) return
  const view = el.getBoundingClientRect()
  const x = view.left + view.width / 2
  const y = view.top + Math.min(80, view.height * .2)
  const caret = document.caretPositionFromPoint?.(x, y)
  const range = caret ? document.createRange() : document.caretRangeFromPoint?.(x, y)
  if (caret && range) {
    range.setStart(caret.offsetNode, caret.offset)
    range.collapse(true)
  }
  if (range && range.startContainer.nodeType === Node.TEXT_NODE && el.contains(range.startContainer)) {
    const rect = range.getBoundingClientRect()
    if (rect.height && rect.bottom > view.top && rect.top < view.bottom) {
      return { node: range.startContainer, target: range, offset: rect.top - view.top }
    }
  }

  // In a gap or a non-text block fall back to the nearest message boundary.
  let start = 0
  let end = rows.length
  while (start < end) {
    const mid = (start + end) >>> 1
    if (rows[mid]!.getBoundingClientRect().top < view.top) start = mid + 1
    else end = mid
  }
  let node = rows.item(start)
  if (!node || node.getBoundingClientRect().top >= view.bottom) {
    node = document.elementFromPoint(view.left + view.width / 2, view.top + 16)
  }
  if (node && el.contains(node)) return { node, target: node, offset: node.getBoundingClientRect().top - view.top }
}

function onTranscriptLoad(event: Event) {
  if (followBottom.value) return scrollDown()
  const el = scroller.value
  if (!el || !readingAnchor || !(event.target instanceof HTMLImageElement)) return
  const { node, target, offset } = readingAnchor
  if (!el.contains(node) || !(event.target.compareDocumentPosition(node) & Node.DOCUMENT_POSITION_FOLLOWING)) return
  el.scrollTop += target.getBoundingClientRect().top - el.getBoundingClientRect().top - offset
}

/** Loads an older history page and keeps what the viewer was reading in place. */
async function showOlder() {
  const el = scroller.value
  const fromBottom = el ? el.scrollHeight - el.scrollTop : 0
  await chat.loadOlder()
  await nextTick()
  if (el) el.scrollTop = el.scrollHeight - fromBottom
}

// Distance from the top of a scrolled-up transcript at which the next older
// page starts loading.
const OLDER_PAGE_THRESHOLD = 400

function onTranscriptScroll() {
  onScroll()
  const el = scroller.value
  readingAnchor = el && !followBottom.value ? rememberReadingPosition(el) : undefined
  if (!el || followBottom.value || !hasOlder.value || loadingOlder.value) return
  if (el.scrollTop <= OLDER_PAGE_THRESHOLD) void showOlder()
}

const confirmClose = ref(false)
const confirmDelete = ref(false)
const deleting = ref(false)
const conversationActions = {
  close: () => { confirmClose.value = true },
  remove: () => { confirmDelete.value = true },
}
const moreOpen = ref(false)
const limitOpen = ref(false)
const closePending = ref(false)
const closing = computed(() => status.value === 'closing')
const restarting = ref(false)
const backupSummary = computed(() => {
  const v = session.value
  if (!v?.backupAt) return ''
  return t('pages.conversation.closedBar.backup', { time: relTime(v.backupAt), size: formatBytes(v.backupSize || 0) })
})
const resources = ref<ConversationResources>()

watch(session, (s) => { if (s && !props.embedded) store.upsert(s) })
watch(canSend, (ready) => { if (ready) emit('ready') })

const title = computed(() => session.value?.title || t('pages.conversation.untitled'))
const editTargets = computed(() => {
  const seen = new Set<string>()
  const out: { id: string; name: string }[] = []
  for (const repo of repos.value) {
    const id = repo.repositoryId?.trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push({ id, name: repo.name })
  }
  return out
})
const sandboxId = computed(() => session.value?.sandboxId || session.value?.sandbox?.id || 0)
const sandboxResource = computed(() => {
  const source = session.value?.sandbox
  const id = Number(source?.id || session.value?.sandboxId || 0)
  return id > 0 ? { id, hasCodeServer: source?.hasCodeServer } : null
})
const sandboxResourceLoading = computed(() => status.value === 'starting' && !sandboxResource.value)
const showStartup = computed(() => status.value === 'starting' && !!session.value)

// --- transcript scroll ----------------------------------------------------
watch(turns, () => scrollDown(), { deep: true })

// --- message rail: one tick per user turn, previewing the last agent reply ----
const messageRailItems = computed(() => {
  const rows = turns.value
  return rows.flatMap((turn, index) => {
    if (turn.role !== 'user') return []
    let preview = ''
    for (let i = index + 1; i < rows.length && rows[i]!.role !== 'user'; i++) {
      const reply = rows[i]!
      if (reply.role !== 'agent') continue
      // A folded group can contain automated replies without a user bubble.
      const text = lastMessageText(reply.steps, reply.text)
      if (text.trim()) preview = text
    }
    const title = turn.text || turn.images?.map((im, ii) => attachmentDisplayName(im, ii)).join(', ')
      || (turn.annotations || []).map(pick => pick.label || pick.selector).join(', ')
    return [{ id: turn.id, title, preview }]
  })
})
function onMessageNavigate() {
  followBottom.value = false
}
watch(
  () => props.sessionId,
  () => {
    clearAttachments()
    attachmentController = new AbortController()
    closeChatImagePreview()
    readingAnchor = undefined
    followBottom.value = true
    scrollDown(true)
  },
)

watch(
  [() => props.sessionId, () => session.value?.id, status],
  ([id, loadedId, currentStatus], _, onCleanup) => {
    if (resources.value?.sessionId !== id) resources.value = undefined
    if (!id || loadedId !== id || props.embedded || props.side) return
    const controller = new AbortController()
    let loading = false
    async function refresh() {
      if (loading) return
      loading = true
      try {
        const next = await conversationApi.getConversationResources(id, controller.signal)
        if (!controller.signal.aborted && next.sessionId === id) resources.value = next
      } catch {
        // Keep the last successful read across transient polling failures.
      } finally {
        loading = false
      }
    }
    void refresh()
    const timer = currentStatus === 'closed' ? undefined : window.setInterval(refresh, 2500)
    onCleanup(() => {
      controller.abort()
      window.clearInterval(timer)
    })
  },
  { immediate: true },
)

// --- composer ---------------------------------------------------------------
// --- @ references -------------------------------------------------------------
/** References whose `@label` is not in the text; the bubble shows the rest in place. */
function asideReferences(turn: { text?: string; references?: MessageReference[] }) {
  const refs = turn.references || []
  if (!refs.length || !turn.text) return refs
  return inlineReferences(turn.text, refs, (r) => referenceLabel(r, defaultRepo.value)).rest
}
const picks = ref<ReactAnnotation[]>([])
const canSubmit = computed(() => !!input.value.trim() || !!attach.attachments.value.length || !!mention.refs.value.length || !!picks.value.length)

const delivery = useDraftDelivery(toRef(props, 'sessionId'), draft, picks, chat, !!embedded)
const { failed: failedDrafts, occupied: composerOccupied, blocked: deliveryBlocked } = delivery

function addPick(payload: AppPreviewPickPayload) {
  appendPreviewPick(picks.value, payload, 8)
}
defineExpose({ addPick })

async function send() {
  if (!canSubmit.value || !canSend.value || selectionInvalid.value || deliveryBlocked.value) return
  followBottom.value = true
  await delivery.submit()
  scrollDown(true)
}

// --- ask_question / ask_form ------------------------------------------------
/** The latest reply, when it ended with questions and nothing was sent after it. */
const askTurn = computed(() => {
  const rows = turns.value
  let index = rows.length - 1
  while (rows[index]?.contextCommand === 'compact') index--
  const last = rows[index]
  return last?.role === 'agent' && !last.streaming && (last.questions?.length || last.forms?.length) && !queued.value.length ? last : null
})
const askDeck = useQuestionDeck(computed(() => askTurn.value?.questions ?? []), computed(() => askTurn.value?.id))
const askForms = computed(() => askTurn.value?.forms ?? [])
const askQuestions = askDeck.questions
const askDraft = useFormDraft(askForms)
const askBusy = computed(() => !canSend.value || selectionInvalid.value)
async function answerAsk(text: string) {
  if (askBusy.value) return
  followBottom.value = true
  await chat.send(text)
  scrollDown(true)
}
function submitAskChoices() {
  if (askBusy.value || !askDeck.someAnswered.value) return
  const text = askDeck.summary(t('pages.clarify.choicePrefix'))
  askDeck.reset()
  void answerAsk(text)
}
const askDemoFocus = ref<{ questionId: string; optionId: string } | null>(null)
const askDemo = computed(() => {
  const focus = askDemoFocus.value
  if (!focus) return null
  const option = askQuestions.value.find(q => q.id === focus.questionId)?.options.find(o => o.id === focus.optionId)
  return option?.demoHtml?.trim() ? { ...focus, label: option.label, html: option.demoHtml } : null
})
function openAskDemo(question: ReactQuestion, optionId: string) {
  askDemoFocus.value = { questionId: question.id, optionId }
}
watch(() => `${askTurn.value?.id ?? ''}@${askDeck.step.value}`, () => { askDemoFocus.value = null })
function submitAskForms() {
  if (askBusy.value || !askDraft.filled.value) return
  const text = askDraft.summary(t('pages.clarify.formPrefix'))
  askDraft.reset()
  void answerAsk(text)
}

// --- queue ------------------------------------------------------------------
const queueRows = computed<PendingQueueRow[]>(() =>
  displayQueued.value.map((q) => ({ id: q.id, text: q.text, annotations: q.annotations || [], images: q.images, locked: !!q.local, steer: q.steer })),
)

function cancelQueued(index: number) {
  const item = displayQueued.value[index]
  if (item && !item.local) void chat.removeQueued(item.id)
}

function steerQueued(index: number) {
  const item = displayQueued.value[index]
  if (item && !item.local) void chat.steerQueued(item.id)
}

let editingQueued = false
/** Withdraw a queued message into the composer; an unsent draft is queued first. */
async function editQueued(index: number) {
  const target = displayQueued.value[index]
  if (!target || target.local || editingQueued) return
  editingQueued = true
  try {
    if (canSubmit.value) {
      await send()
      // A failed send restores its draft; a draft typed meanwhile stays with its author.
      if (canSubmit.value) return
    }
    if (!queued.value.some((q) => q.id === target.id)) return
    const item = await chat.takeQueued(target.id)
    if (!item) return
    // The server has removed the item. Preserve a second draft before any
    // reference deduplication or limits could silently change its contents.
    const refs = item.references || []
    if (composerOccupied.value && (refs.length + mention.refs.value.length > MAX_REFERENCES ||
      refs.some(ref => mention.targets.value.includes(referenceTargetKey(ref))) ||
      (item.annotations?.length ?? 0) + picks.value.length > 8)) {
      delivery.setAside()
    }
    const draft = input.value.trim()
    const text = [item.text, draft].filter(Boolean).join('\n')
    picks.value = [...(item.annotations || []), ...picks.value].slice(0, 8)
    mention.load(text, [...refs, ...mention.refs.value])
    attach.attachments.value = [...item.images, ...attach.attachments.value]
    void nextTick(() => textareaComponent.value?.resize())
  } finally {
    editingQueued = false
  }
}

async function doClose() {
  closePending.value = true
  const ok = await chat.close()
  closePending.value = false
  if (ok) confirmClose.value = false
}

async function doRestart() {
  if (historyOnly.value) return
  restarting.value = true
  actionError.value = ''
  try {
    const v = await conversationApi.restartConversation(props.sessionId)
    store.upsert(v)
    await chat.load()
  } catch (e) {
    if (isSandboxLimitError(e)) {
      limitOpen.value = true
      void store.refresh()
    } else actionError.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    restarting.value = false
  }
}

const savingSandboxSession = ref('')
async function doWake() {
  if (sandboxWaking.value) return
  const id = props.sessionId
  savingSandboxSession.value = ''
  try {
    await chat.wake()
  } catch (e) {
    if ((e as { code?: string } | null)?.code === 'pause_pending') {
      savingSandboxSession.value = id
    } else if (isSandboxLimitError(e)) {
      limitOpen.value = true
      void store.refresh()
    } else actionError.value = conversationErrorText(e, t, te, locale.value)
  }
}
const keepAliveSaving = ref(false)
const pendingSandboxAction = computed<SandboxAction>(() => {
  if (restarting.value) return 'restart'
  return sandboxWaking.value ? 'wake' : null
})

function onSandboxAction(action: Exclude<SandboxAction, null>) {
  if (action === 'wake') void doWake()
  else void doRestart()
}

async function setKeepAlive(value: boolean) {
  const id = session.value?.sandboxId
  if (!id || keepAliveSaving.value || status.value !== 'running') return
  keepAliveSaving.value = true
  actionError.value = ''
  try {
    const view = await sandboxApi.setSandboxKeepAlive(id, value)
    if (view.id === id) store.updateSandbox(view)
  } catch (e) {
    actionError.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    keepAliveSaving.value = false
  }
}

const toolbar = computed<ConversationToolbarContext>(() => ({
  surface: 'conversation',
  widgets: historyOnly.value ? [] : [sandboxInfoToolbarEntry],
  workspace: !embedded && repos.value.length ? {
    target: { kind: 'conversation', id: props.sessionId },
    revision: historyOnly.value ? 'archived' : status.value + ':' + sandboxId.value + ':' + (latestChangeTurn.value || ''),
  } : undefined,
  sandboxInfo: session.value && !historyOnly.value ? {
    loadTask: conversationApi.getConversationTaskInfo,
    session: session.value,
    busy: busy.value,
    queued: queued.value.length,
    paused: sandboxPaused.value,
    waking: sandboxWaking.value,
    readonly: !!embedded,
    conversationActions: embedded ? undefined : conversationActions,
    pending: pendingSandboxAction.value,
    keepAliveSaving: keepAliveSaving.value,
    onAction: onSandboxAction,
    onKeepAlive: setKeepAlive,
    onRefresh: () => chat.refreshSession(),
  } : undefined,
}))

const composerWidgets = computed(() => resolveComposerWidgets(toolbar.value))

function onLimitFreed() {
  limitOpen.value = false
  if (sandboxPaused.value) void doWake()
  else void doRestart()
}

async function doDelete() {
  if (deleting.value) return
  deleting.value = true
  const id = props.sessionId
  const route = router.currentRoute.value
  try {
    const { deletedSessionIds } = await conversationApi.deleteConversation(id)
    if (props.side) emit('back')
    else if (router.currentRoute.value === route) await router.replace('/dashboard')
    store.remove(deletedSessionIds)
    await nextTick()
    discardChatDrafts(deletedSessionIds)
  } catch (e) {
    actionError.value = conversationErrorText(e, t, te, locale.value)
    void store.refresh()
  } finally {
    confirmDelete.value = false
    deleting.value = false
  }
}

function onDocPointer(e: Event) {
  const el = e.target as HTMLElement
  if (moreOpen.value && !el.closest?.('[data-conversation-more]')) moreOpen.value = false
}
onMounted(() => document.addEventListener('pointerdown', onDocPointer))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocPointer))

function turnInterrupted(turn: { status?: string; error?: string; streaming: boolean }) {
  return !turn.streaming && (turn.status === 'stopped' || turn.status === 'failed' || !!turn.error)
}
const featurePlugins = getFeatures()
</script>

<template>
  <div class="chat-pane conversation-pane flex min-h-0 min-w-0 flex-1 flex-col" data-testid="conversation-session-pane">
    <div v-if="loading && !session" class="flex flex-1 items-center justify-center gap-2 text-sm text-txt2" role="status">
      <Icon name="spinner" :size="18" />{{ t('common.loading.inProgress') }}
    </div>
    <div v-else-if="loadError" class="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
      <Icon name="alert" :size="22" class="text-err" />
      <p class="conversation-error-text text-[13px] text-txt2">{{ loadError }}</p>
      <textarea v-if="input" readonly :value="input" :aria-label="t('pages.conversation.chat.unsent')" rows="4" class="w-full max-w-lg rounded-lg border border-line bg-transparent p-3 text-sm text-txt" />
      <AppButton size="sm" @click="chat.load()">{{ t('common.buttons.retry') }}</AppButton>
    </div>

    <ReviewShell
      v-else-if="session"
      :scope-key="`conversation:${props.sessionId}`"
      :session-id="props.sessionId"
      :session-name="title"
      :artifacts="resources?.artifacts"
      :toolbar="toolbar"
      :chat-only="!!embedded || historyOnly || side"
      :nested="side"
      :side-chat="!!sides.active.value"
      @leave-side="sides.home"
      split-drawer
      remember-artifact-panel
      :panel-memory-key="`conversation:${props.sessionId}`"
      class="conversation-workspace min-h-0 min-w-0 flex-1"
    >
      <template v-if="session.avatar && !side" #session-icon>
        <SessionAvatarIcon v-if="embedded || historyOnly" :avatar="session.avatar" :size="22" />
        <button
          v-else type="button" data-testid="edit-session-avatar"
          class="-mx-1 grid size-8 shrink-0 place-items-center rounded-lg hover:bg-elevated"
          :aria-label="t('projects.avatar.edit')" :title="t('projects.avatar.edit')"
          @click="store.avatarTarget.value = session"
        >
          <SessionAvatarIcon :avatar="session.avatar" :size="23" />
        </button>
      </template>
      <template v-if="!embedded && !side" #actions>
        <SideChatCard :chats="sides" />

        <!-- The changes widget reads saved snapshots without a live sandbox. -->
        <OptionsMenu v-if="historyOnly" :key="session.id" v-slot="{ close }" test-id="conversation-options">
          <ConversationActions :session="session" v-on="conversationActions" @dismiss="close(false)" />
        </OptionsMenu>
      </template>
      <template #side-chat="{ compact, expanded, expand, openLink }">
        <section class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden" data-testid="side-chat-drawer" @click="openLink">
          <SideChatTabs :chats="sides" :compact="compact" :expanded="expanded" @expand="expand" />
          <SideChatDraft
            v-if="sides.active.value === draftTab"
            :parent="session"
            @created="sides.created"
          />
          <ConversationPane
            v-else-if="sides.active.value"
            :key="sides.active.value"
            :session-id="sides.active.value"
            side
            @back="sides.close(sides.active.value)"
          />
        </section>
      </template>
      <template #stage>
        <ConversationStage
          :work-dir="session.workDir"
          :artifacts="resources?.artifacts || []"
          :preview-artifact="resources?.previewArtifact"
          :registered-preview="status === 'running' ? resources?.preview ?? null : null"
          :session-id="props.sessionId"
          :sandbox="sandboxResource"
          :sandbox-loading="sandboxResourceLoading"
          :sandbox-paused="!embedded && sandboxPaused"
          :sandbox-waking="sandboxWaking"
          :sandbox-log-id="sandboxId"
          class="min-h-0 flex-1"
          @resume="doWake"
        />
      </template>

      <template #sidebar>
      <div v-if="link === 'reconnecting'" class="conversation-banner" role="status">
        <Icon name="spinner" :size="12" />{{ t('pages.conversation.link.reconnecting') }}
      </div>

      <!-- transcript -->
      <div class="relative flex min-h-0 flex-1 flex-col">
      <ChatMessageRail
        :items="messageRailItems"
        :scroller="scroller"
        :scope-key="`conversation:${props.sessionId}`"
        :has-more="hasOlder"
        :loading-earlier="loadingOlder"
        @navigate="onMessageNavigate"
        @load-earlier="showOlder"
      />
      <div
        ref="scroller"
        class="chat-pane-transcript scroll-area min-h-0 flex-1 overflow-y-auto"
        data-testid="conversation-transcript"
        :aria-busy="historyState === 'loading'"
        @scroll.passive="onTranscriptScroll"
        @load.capture="onTranscriptLoad"
      >
        <div
          v-if="historyState === 'loading' && !turns.length && !showStartup && status !== 'error'"
          class="flex h-full items-center justify-center gap-2 text-sm text-txt2"
          role="status"
          data-testid="conversation-history-loading"
        >
          <Icon name="spinner" :size="16" />{{ t('pages.conversation.chat.loadingHistory') }}
        </div>
        <div ref="transcriptColumn" class="chat-pane-column space-y-6">
          <div v-if="historyState === 'error'" class="flex items-center justify-center gap-2 text-sm text-txt2" role="alert" data-testid="conversation-history-error">
            <Icon name="alert" :size="16" class="text-err" />{{ t('pages.conversation.chat.historyFailed') }}
            <AppButton size="sm" @click="chat.retryHistory()">{{ t('common.buttons.retry') }}</AppButton>
          </div>
          <div v-if="hasOlder" class="flex justify-center">
            <AppButton size="sm" variant="ghost" icon="arrow-up" :loading="loadingOlder" data-testid="conversation-load-older" @click="showOlder">
              {{ t(loadingOlder ? 'pages.chatNavigation.loadingEarlier' : 'pages.chatNavigation.loadEarlier') }}
            </AppButton>
          </div>
          <ConversationStartupCard v-if="showStartup" :session="session" />

          <div v-if="status === 'error'" class="conversation-errcard" data-testid="conversation-error-card">
            <div class="flex items-start gap-2">
              <Icon name="alert" :size="15" class="mt-0.5 shrink-0 text-err" />
              <div class="min-w-0 flex-1">
                <div class="text-[13px] font-medium text-txt">{{ t('pages.conversation.errorCard.title') }}</div>
                <p class="conversation-error-text mt-1 whitespace-pre-wrap text-[12px] text-txt2">{{ session.error || t('pages.conversation.errorCard.unknown') }}</p>
              </div>
            </div>
            <div v-if="!embedded" class="mt-3 flex flex-wrap gap-2">
              <AppButton size="sm" variant="primary" icon="refresh" :loading="restarting" @click="doRestart">{{ t('pages.conversation.errorCard.retry') }}</AppButton>
              <RouterLink v-if="sandboxId" :to="`/sandboxes/${sandboxId}/console`" class="conversation-error-link">
                <Icon name="terminal" :size="14" />{{ t('pages.conversation.errorCard.logs') }}
              </RouterLink>
              <RouterLink
                v-for="target in editTargets"
                :key="target.id"
                :to="`/settings/repositories?edit=${target.id}`"
                class="conversation-error-link"
                :data-testid="`conversation-error-edit-${target.id}`"
              >
                <Icon name="settings" :size="14" />
                {{ editTargets.length > 1 && target.name ? t('pages.conversation.errorCard.editRepo', { name: target.name }) : t('pages.conversation.errorCard.edit') }}
              </RouterLink>
            </div>
          </div>

            <template v-for="turn in turns" :key="turn.id">
            <ContextCommandNotice v-if="turn.contextCommand" :command="turn.contextCommand" />
            <div v-else-if="turn.role === 'system'" class="conversation-system">
              <span>{{ turn.text }}</span>
            </div>
            <div v-else-if="turn.role === 'user'" class="flex justify-end" :data-chat-message-id="turn.id">
              <div class="min-w-0 max-w-[88%] space-y-1.5">
                <div v-if="turn.images?.length" class="flex flex-wrap justify-end gap-1.5">
                  <template v-for="(im, ii) in turn.images" :key="`${ii}:${im.ref || ''}`">
                    <LazyMedia
                      v-if="isImageAttachment(im) && im.readState !== 'reading'"
                      placeholder-class="h-20 w-20 rounded-md bg-elevated"
                      @visible="loadAttachment(turn.id, im)"
                    >
                      <button
                        v-if="embedded && im.ref?.startsWith('blob:') && !attachmentURLs.has(im.ref)"
                        type="button"
                        class="flex h-20 w-20 items-center justify-center rounded-md border border-line text-xs text-txt2"
                        :disabled="attachmentRequests.has(im.ref)"
                        :aria-label="attachmentDisplayName(im, ii)"
                        @click="loadAttachment(turn.id, im)"
                      >
                        <Icon v-if="attachmentRequests.has(im.ref)" name="spinner" :size="16" />
                        <span v-else>{{ t('common.chatImage.retry') }}</span>
                      </button>
                      <ChatImageThumb
                        v-else
                        lazy
                        mode="previewable"
                        size="md"
                        thumb-class="rounded-md"
                        :src="transcriptImageSrc(im)"
                        :label="attachmentDisplayName(im, ii)"
                        :alt="attachmentDisplayName(im, ii)"
                        @preview="openChatImagePreview(transcriptImageSrc(im), attachmentDisplayName(im, ii))"
                      />
                    </LazyMedia>
                    <ChatFileAttachment
                      v-else
                      :attachment="im"
                      :src="transcriptImageSrc(im)"
                      :loading="!!im.ref && attachmentRequests.has(im.ref)"
                      @open="loadAttachment(turn.id, im)"
                    />
                  </template>
                </div>
                <div v-if="asideReferences(turn).length" class="flex flex-wrap justify-end gap-1.5" data-testid="conversation-turn-references">
                  <ReferenceChipHost v-for="r in asideReferences(turn)" :key="r.id || r.target" :reference="r" :default-repo="defaultRepo" link />
                </div>
                <ChatUserMessage v-if="turn.text || turn.annotations?.length" :text="turn.text" :annotations="turn.annotations" :created-at="turn.createdAt" :references="turn.references" :default-repo="defaultRepo" />
              </div>
            </div>
            <div v-else class="min-w-0 space-y-3">
              <AgentTimeline
                v-if="turn.steps.length || !turn.streaming"
                :parts="partsOf(turn)"
                :streaming="turn.streaming"
                :replay-batches="turn.replayBatches"
                :completed="!turn.streaming && !turnInterrupted(turn)"
                :interrupted="turnInterrupted(turn)"
                :started-at="turn.startedAt"
                :ended-at="turn.endedAt"
                :metadata="turn"
                quiet-thought
                message-test-id="conversation-agent-message"
              />
              <template v-if="turn.files?.length">
                <!-- Loading the optional component can resize already rendered history. -->
                <component :is="featurePlugins.artifacts.fileAttachments" v-if="featurePlugins.artifacts" :files="turn.files" @vue:mounted="scrollDown()" />
                <ul v-else class="text-xs text-txt2" data-testid="historical-file-names">
                  <li v-for="(file, index) in turn.files" :key="index" class="break-all">{{ file.name }}</li>
                </ul>
              </template>
              <div v-if="!historyOnly && turn.id === askTurn?.id" class="space-y-3" data-testid="conversation-ask-card">
                <ClarifyQuestionDeck v-if="askQuestions.length" :deck="askDeck" :busy="askBusy" @submit="submitAskChoices" @enlarge="openAskDemo" />
                <ClarifyFormCard v-if="askForms.length" :forms="askForms" :draft="askDraft" :busy="askBusy" @submit="submitAskForms" />
              </div>
              <div v-if="turn.plan.length" class="border-l border-line/70 pl-3 text-[12px] leading-6">
                <div class="chat-meta mb-1">{{ t('pages.conversation.chat.plan') }}</div>
                <div v-for="(p, pi) in turn.plan" :key="pi" class="flex items-center gap-2 text-txt2">
                  <Icon :name="p.status === 'completed' ? 'check' : 'clock'" :size="13" :class="p.status === 'completed' ? 'text-ok' : 'text-txt3'" />
                  <span :class="p.status === 'completed' ? 'text-txt3 line-through' : ''">{{ p.content }}</span>
                </div>
              </div>
              <div
                v-if="turn.streaming && link === 'open'"
                class="chat-meta grasp-status-host conversation-agent-activity flex items-center"
                data-testid="conversation-agent-activity"
                role="status"
              >
                <ThinkingBusyCue :label="phase === 'preparing' && !turn.steps.length ? t('pages.conversation.phase.preparing') : t('pages.conversation.phase.running')" />
              </div>
              <div v-if="turn.status === 'stopped' && !turn.streaming" class="chat-meta">{{ t('pages.conversation.chat.stopped') }}</div>
              <div v-else-if="turn.error || turn.status === 'failed'" class="conversation-error-text rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err">
                {{ turn.error || t('pages.conversation.chat.turnFailed') }}
              </div>
            </div>
            </template>
        </div>
      </div>

      <div v-if="historySyncFailed" class="flex shrink-0 items-center justify-center gap-2 py-2 text-sm text-txt2" role="alert" data-testid="conversation-history-sync-error">
        <Icon name="alert" :size="16" class="text-err" />{{ t('pages.conversation.chat.historySyncFailed') }}
        <AppButton size="sm" @click="chat.retryHistory()">{{ t('common.buttons.retry') }}</AppButton>
      </div>

      <div v-if="!historyOnly && delivery.sendError.value" class="chat-pane-composer shrink-0 pt-2">
        <p class="chat-pane-column conversation-error-text text-[12px] text-err" role="alert">{{ delivery.sendError.value }}</p>
      </div>
      <div v-if="!historyOnly && failedDrafts.length" class="chat-pane-composer max-h-32 shrink-0 overflow-y-auto pt-2">
        <div class="chat-pane-column space-y-2">
          <div v-for="failure in failedDrafts" :key="failure.id" class="flex min-w-0 items-center gap-2" data-testid="conversation-send-failure">
            <div class="min-w-0 flex-1">
              <p class="truncate text-[12px] text-txt2" :title="delivery.title(failure.draft)">{{ delivery.title(failure.draft) }}</p>
              <p class="conversation-error-text text-[12px] text-err" role="alert">
                <span v-if="failure.unknown">{{ t('pages.conversation.chat.sendUnconfirmed') }} </span>
                <span>{{ failure.error }}</span>
              </p>
            </div>
            <AppButton v-if="failure.unknown && !embedded" size="sm" variant="outline" :loading="delivery.checking.value.has(failure.id)" @click="delivery.check(failure.id)">{{ t('projects.check') }}</AppButton>
            <AppButton
              v-if="!failure.unknown || embedded"
              size="sm"
              variant="outline"
              data-testid="conversation-recover-draft"
              :disabled="composerOccupied"
              @click="delivery.recover(failure.id)"
            >{{ t(composerOccupied ? 'pages.conversation.chat.recoverWhenEmpty' : 'pages.conversation.chat.recover') }}</AppButton>
            <button v-if="!failure.unknown || embedded" type="button" class="shrink-0 p-2 text-txt3" :aria-label="t('common.buttons.close')" @click="delivery.dismiss(failure.id)">
              <Icon name="close" :size="14" />
            </button>
          </div>
        </div>
      </div>

      <!-- queue -->
      <div v-if="displayQueued.length && !closed && !closing" class="chat-pane-composer shrink-0 pt-3" data-testid="conversation-queue">
        <div class="chat-pane-column">
          <PendingSendQueuePanel
            :items="queueRows"
            :readonly="!!actionReview"
            panel-test-id="conversation-queue-panel"
            :steerable="steerable && !steerPending"
            :steer-pending="steerPending"
            @steer="steerQueued"
            @cancel="cancelQueued"
            @edit="editQueued"
            @reorder="(from: number, to: number) => chat.reorderQueued(from, to)"
          >
            <template #row-extra="{ index }">
              <span v-if="displayQueued[index]?.references?.length" class="flex shrink-0 gap-1">
                <ReferenceChipHost v-for="r in displayQueued[index]!.references" :key="r.target" :reference="r" :default-repo="defaultRepo" />
              </span>
            </template>
          </PendingSendQueuePanel>
        </div>
      </div>
      </div>

      <!-- composer / closed bar -->
      <div v-if="actionReview && !historyOnly" class="chat-pane-composer shrink-0 py-3">
        <div class="chat-pane-column">
          <p v-if="actionError" class="conversation-error-text mb-2 text-[12px] text-err" role="alert">{{ actionError }}</p>
          <ActionReviewPanel :review="actionReview" :deciding="decidingReview" @decide="chat.decideReview" />
        </div>
      </div>
      <div v-else-if="closed || closing || historyOnly" class="chat-pane-composer py-3" data-testid="conversation-closed-bar">
        <p v-if="actionError" class="chat-pane-column conversation-error-text mb-2 text-[12px] text-err" role="alert">{{ actionError }}</p>
        <div class="chat-pane-column conversation-closed">
          <Icon :name="closing ? 'spinner' : 'lock'" :size="15" class="mt-0.5 shrink-0 text-txt3" />
          <div class="min-w-0 flex-1 text-[12.5px] leading-relaxed text-txt2">
            <p>{{ t(historyOnly ? 'pages.conversation.closedBar.workspaceDeleted' : closing ? 'pages.conversation.closedBar.closing' : 'pages.conversation.closedBar.text') }}</p>
            <p v-if="!historyOnly && session.error" class="conversation-error-text mt-1 text-[12px] text-err" data-testid="conversation-closed-error">{{ session.error }}</p>
            <p v-else-if="!historyOnly && closed && backupSummary" class="mt-1 text-[11.5px] text-txt3">{{ backupSummary }}</p>
          </div>
          <AppButton v-if="!embedded && !historyOnly && closed" size="sm" variant="primary" icon="refresh" :loading="restarting" data-testid="conversation-restart" @click="doRestart">{{ t('pages.conversation.closedBar.restart') }}</AppButton>
        </div>
      </div>
      <div v-else class="chat-pane-composer shrink-0 py-3">
        <div class="chat-pane-column">
          <p v-if="concurrentEdits" role="status" class="mb-2 text-xs text-warn" data-testid="shared-files-warning">{{ t('projects.sharedWarning') }}</p>
          <p v-if="actionError" class="conversation-error-text mb-2 text-[12px] text-err" role="alert">{{ actionError }}</p>
          <p v-if="sandboxPaused && savingSandboxSession === props.sessionId" class="mb-2 text-[12px] text-txt2" role="status">{{ t('pages.conversation.pausedStage.saving') }}</p>
          <p v-if="selectionInvalid && canSend" class="mb-2 text-[12px] text-warn" role="status" data-testid="conversation-model-invalid-notice">{{ t('pages.conversation.modelSelect.unavailableSelection') }}</p>
          <p v-if="modelCatalogBlocked && canSend" class="mb-2 text-[12px] text-txt2" role="status" data-testid="conversation-model-catalog-notice">{{ t('pages.conversation.modelSelect.catalogFailed') }}</p>
          <component :is="widget.component" v-for="widget in composerWidgets" :key="widget.id" v-bind="widget.props" />
          <ChatComposer
            :draft="draft"
            :command-skills="session.skills || []"
            :picks="picks"
            :placeholder="t('pages.conversation.chat.placeholder', { agent: session.agentName })"
            :scope="{ sessionId: props.sessionId }"
            :scoped-search="embedded?.scopedSearch"
            :disabled="!canSend"
            test-prefix="conversation"
            pick-test-id="conversation-preview-pick"
            @send="send"
            @remove-pick="picks.splice($event, 1)"
            @preview="openChatImagePreview"
          >
            <template #model>
              <ConversationModelSelect
                class="min-w-0"
                flat
                :model-value="currentSelection"
                :reasoning-effort="currentReasoningEffort"
                :service-tier="currentServiceTier"
                :models="shownModels"
                :disabled="!canSend || !modelCatalogReady"
                :empty-as-label="modelCatalogReady && !modelChoices.length"
                @update:model-value="chooseSessionModel"
                @update:reasoning-effort="setCurrentReasoningEffort"
                @update:service-tier="chooseSessionServiceTier"
              />
              <span v-if="status === 'starting'" class="truncate text-[11.5px] text-txt3">{{ t('pages.conversation.chat.waitingSandbox') }}</span>
              <template v-if="!embedded && status === 'running'">
                <button
                  v-if="sandboxPaused"
                  type="button"
                  class="conversation-wake-env"
                  :disabled="sandboxWaking"
                  :title="t('pages.conversation.wake.hint')"
                  :aria-label="sandboxWaking ? t('pages.conversation.wake.waking') : t('pages.conversation.wake.action')"
                  data-testid="conversation-wake-sandbox"
                  @click="doWake"
                >
                  <Icon :name="sandboxWaking ? 'spinner' : 'play'" :size="12" /><span class="conversation-wake-env-label">{{ sandboxWaking ? t('pages.conversation.wake.waking') : t('pages.conversation.wake.action') }}</span>
                </button>
              </template>
            </template>
            <template #actions>
              <ComposerPrimaryAction
                v-if="busy || (!embedded && queued.some(item => !item.local))"
                kind="stop"
                :label="t('pages.conversation.chat.stop')"
                testid="conversation-stop"
                @click="chat.cancel()"
              />
              <ComposerPrimaryAction
                kind="send"
                :disabled="!canSend || selectionInvalid || !canSubmit || deliveryBlocked"
                :label="t('pages.conversation.chat.send')"
                testid="conversation-send"
                @click="send"
              />
            </template>
          </ChatComposer>
        </div>
      </div>

      <ClarifyDemoWindow
        v-if="askDemo"
        :title="`${t('common.htmlPreview.enlargeTitle')} · ${askDemo.label}`"
        :label="askDemo.label"
        :html="askDemo.html"
        :option-id="askDemo.optionId"
        :highlighted="askDeck.isSelected(askDemo.questionId, askDemo.optionId)"
        @close="askDemoFocus = null"
      />
      <AppModal :open="confirmClose" :title="t('pages.conversation.close.title')" :width="460" close-on-esc @close="confirmClose = false">
        <div class="space-y-3 text-[13px] text-txt2" data-testid="conversation-close-modal">
          <div class="flex items-start gap-2 rounded-md border border-warn/30 bg-warn/10 px-3 py-2 text-[12px] text-warn">
            <Icon name="alert" :size="14" class="mt-0.5 shrink-0" />
            <span>{{ t('pages.conversation.close.body') }}</span>
          </div>
          <p v-if="busy">{{ t('pages.conversation.close.busy') }}</p>
        </div>
        <template #footer>
          <AppButton variant="ghost" @click="confirmClose = false">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="danger" icon="stop" :loading="closePending" data-testid="conversation-close-confirm" @click="doClose">{{ t('pages.conversation.close.confirm') }}</AppButton>
        </template>
      </AppModal>

      <AppModal :open="confirmDelete" :title="t('pages.conversation.delete.title')" :width="420" :close-on-esc="!deleting" @close="!deleting && (confirmDelete = false)">
        <div v-if="!side" class="text-[13px]" data-testid="conversation-delete-sides">
          <p class="text-err">{{ t('pages.conversation.delete.sideWarning') }}</p>
          <p class="mt-2 text-txt2">{{ t('pages.conversation.delete.sideEffects') }}</p>
        </div>
        <p v-else class="text-[13px] text-txt2">{{ closed ? t('pages.conversation.delete.body') : t('pages.conversation.delete.bodyActive') }}</p>
        <template #footer>
          <AppButton variant="ghost" :disabled="deleting" @click="confirmDelete = false">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="danger" icon="trash" :loading="deleting" data-testid="conversation-delete-confirm" @click="doDelete">{{ t('pages.conversation.delete.confirm') }}</AppButton>
        </template>
      </AppModal>

      <ConversationLimitModal :open="limitOpen" @close="limitOpen = false" @freed="onLimitFreed" />
      <ChatImagePreviewModal :open="!!imagePreview" :src="imagePreview?.src || ''" :label="imagePreview?.label || ''" @close="closeChatImagePreview" />
      </template>
    </ReviewShell>
  </div>
</template>

<style scoped>
/* Same metrics as the process rows above: the 12px lamp centres on their 16px glyph
   column (2px inset) and the copy starts on their text edge (2 + 12 + 12 = 26px). */
.conversation-agent-activity { padding-inline: 2px; }
.conversation-agent-activity :deep(.thinking-busy) { gap: 12px; font-size: 14px; line-height: 32px; }
.conversation-pane {
}
.conversation-workspace {
  background: rgb(var(--c-surface));
}
/* Provider errors can contain long URLs or request IDs without spaces. */
.conversation-error-text {
  overflow-wrap: anywhere;
}
.conversation-error-link {
  display: inline-flex;
  min-height: 30px;
  align-items: center;
  gap: 5px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  padding: 0 9px;
  color: rgb(var(--c-txt2));
  font-size: 12px;
}
.conversation-error-link:hover {
  border-color: rgb(var(--c-accent) / .35);
  color: rgb(var(--c-txt));
}
.conversation-banner {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  border-bottom: 1px solid rgb(var(--c-warn) / 0.3);
  background: rgb(var(--c-warn) / 0.08);
  padding: 4px 12px;
  color: rgb(var(--c-warn));
  font-size: 11.5px;
}
.conversation-errcard {
  border: 1px solid rgb(var(--c-err) / 0.3);
  border-radius: 14px;
  background: rgb(var(--c-err) / 0.05);
  padding: 14px 16px;
}
.conversation-system {
  display: flex;
  align-items: center;
  gap: 10px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.conversation-system::before,
.conversation-system::after {
  height: 1px;
  flex: 1;
  background: rgb(var(--c-line));
  content: '';
}
.conversation-wake-env {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  border-radius: 6px;
  padding: 2px 6px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.conversation-wake-env:hover:not(:disabled) {
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt));
}
.conversation-wake-env:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}
@container chat-pane (max-width: 480px) {
  .conversation-wake-env {
    min-width: 36px;
    min-height: 36px;
    justify-content: center;
  }
  .conversation-wake-env-label {
    display: none;
  }
}
.conversation-closed {
  display: flex;
  align-items: center;
  gap: 10px;
  border: 1px dashed rgb(var(--c-line));
  border-radius: 12px;
  padding: 12px 14px;
}
</style>

<style>
/* The desktop sidebar starts at 14px. The conversation page starts at 12px. */
.conversation-pane .conversation-heading {
  color: rgb(var(--c-txt));
  font-size: 15px;
  line-height: 22px;
  gap: 10px;
}
@media (min-width: 768px) {
  .conversation-pane .conversation-toolbar {
    margin-top: 2px;
    min-height: 64px;
    padding-top: 5px; /* Balance the 1px bottom border. */
  }
  .conversation-pane .conversation-heading > button { margin-inline: -2px; }
  .conversation-pane .conversation-heading .session-avatar { width: 28px; height: 28px; }
}
@media (max-width: 767px) {
  .conversation-pane .conversation-toolbar { padding-inline: 0; gap: 4px; }
  .conversation-pane .conversation-nav { margin: 0; }
  .conversation-pane .conversation-heading { font-size: 14px; line-height: 20px; gap: 6px; }
}
/* Give the toolbar the outer gutter, keeping the transcript and composer inset. */
@media (max-width: 345px) {
  .workspace-shell-content:has(.conversation-pane .conversation-nav) { padding-inline: 4px; }
  .conversation-pane .conversation-toolbar:has(.conversation-nav) + .conversation-body { margin-inline: 12px; }
}
@container chat-pane (max-width: 640px) {
  .conversation-pane .conversation-heading > .truncate {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    white-space: normal;
    overflow-wrap: anywhere;
    text-wrap: balance;
  }
}
</style>
