<script setup lang="ts">
import ArtifactFileAttachments from '@/components/chat/ArtifactFileAttachments.vue'
import ChatFileAttachment from '@/components/chat/ChatFileAttachment.vue'
import ConversationToolbarWidgets from '@/components/chat/ConversationToolbarWidgets.vue'
import { sandboxInfoToolbarEntry } from '@/components/sandbox/sandboxInfoToolbar'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowReactive, toRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import LazyMedia from '@/components/ui/LazyMedia.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import AgentTimeline from '@/components/run/AgentTimeline.vue'
import ChatUserMessage from '@/components/run/ChatUserMessage.vue'
import ThinkingBusyCue from '@/components/run/ThinkingBusyCue.vue'
import ReactArtifactStage from '@/components/run/ReactArtifactStage.vue'
import ComposerPrimaryAction from '@/components/run/ComposerPrimaryAction.vue'
import ClarifyQuestionDeck from '@/components/run/ClarifyQuestionDeck.vue'
import ClarifyFormCard from '@/components/run/ClarifyFormCard.vue'
import ClarifyDemoWindow from '@/components/run/ClarifyDemoWindow.vue'
import type { soloEmbedClient } from '@/lib/solo/soloEmbedClient'
import { appendPreviewPick, readPreviewMessage, type AppPreviewPickPayload } from '@/lib/shared/previewPickUrl'
import ReviewShell from '@/components/run/ReviewShell.vue'
import { useChatTailScroll } from '@/lib/chat/chatScroll'
import { resolveComposerWidgets, type ConversationToolbarContext } from '@/lib/chat/conversationToolbarRegistry'
import ChatComposer from '@/components/chat/ChatComposer.vue'
import ContextCommandNotice from '@/components/chat/ContextCommandNotice.vue'
import { useChatComposerDraft } from '@/lib/chat/useChatComposerDraft'
import ChatMessageRail from '@/components/chat/ChatMessageRail.vue'
import PendingSendQueuePanel, { type PendingQueueRow } from '@/components/run/PendingSendQueuePanel.vue'
import SoloStartupCard from './SoloStartupCard.vue'
import SoloLimitModal from './SoloLimitModal.vue'
import SoloModelSelect from './SoloModelSelect.vue'
import type { SandboxAction } from '@/lib/sandbox/sandboxDisplayState'
import ReferenceChip from './ReferenceChip.vue'
import { api } from '@/lib/api/api'
import { githubRepoOf } from '@/lib/solo/referenceDisplay'
import { inlineReferences, referenceLabel } from '@/lib/solo/referenceTokens'
import { attachmentDisplayName, isImageAttachment } from '@/lib/shared/attachments'
import type { ClarifyImage, ReactAnnotation, ReactQuestion } from '@/lib/shared/types'
import { chatImageSrc } from '@/lib/shared/compositeText'
import { lastMessageText } from '@/lib/chat/messagePreview'
import { useChatImagePreview } from '@/lib/composables/useChatImagePreview'
import { useToast } from '@/lib/composables/useToast'
import { partsOf } from '@/lib/run/acpReply'
import { useFormDraft, useQuestionDeck } from '@/lib/inbox/clarifyAnswers'
import { useSoloChat } from '@/lib/solo/useSoloChat'
import { compactStates } from '@/lib/solo/acpTurn'
import { modelRouteValue } from '@/lib/agent/modelBindings'
import { useSessionModelCatalog } from '@/lib/solo/useSessionModelCatalog'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { sessionRepos } from '@/lib/solo/sessionRepos'
import { isSandboxLimitError, soloErrorText } from '@/lib/solo/soloErrors'
import type { SoloResources } from '@/lib/api/apiTypes'
import type { MessageReference } from '@/lib/api/apiTypes'
import { formatBytes, relTime } from '@/lib/shared/format'

import type { TurnGroup, TurnPresentation } from './turnPresentation'

const props = defineProps<{ sessionId: string; embedded?: ReturnType<typeof soloEmbedClient>; presentation?: TurnPresentation }>()
const emit = defineEmits<{ back: []; ready: [] }>()
const { t, te, locale } = useI18n()
const router = useRouter()
const store = useSoloSessions()
const toast = useToast()
const chat = useSoloChat(toRef(props, 'sessionId'), props.embedded, props.presentation ? () => props.presentation?.revision : undefined)
const { historyState, historySyncFailed } = chat
const { session, turns, queued, displayQueued, busy, phase, link, loading, loadError, actionError, status, closed, stopped, canSend, sandboxPaused, sandboxWaking, currentModelId, currentReasoningEffort, currentServiceTier, modelChangePending, setCurrentModel, setCurrentReasoningEffort, setCurrentServiceTier, hasOlder, loadingOlder } = chat
const steerable = computed(() => busy.value && chat.steerable.value)
/** The turn still waits for its sandbox; the server defers steering until it runs. */
const steerPending = computed(() => busy.value && phase.value === 'preparing')
const modelCatalog = useSessionModelCatalog(computed(() => session.value?.agentName || ''), props.embedded?.modelCatalog)
const modelChoices = modelCatalog.choices
const modelCatalogReady = modelCatalog.ready
const modelCatalogBlocked = modelCatalog.blocked
const currentGroup = computed(() => session.value?.currentConfigurationId || session.value?.initialConfigurationId || modelCatalog.defaultConfigurationId?.value || '')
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
    choices = [...choices, { id: selectedId, name: currentModelId.value || session.value?.model || t('pages.solo.modelSelect.placeholder'), hint: currentModelId.value, vendor: '', backend: false, unavailable: selectionInvalid.value }]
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
    toast.show(t('pages.solo.modelSelect.fastModeNextTurn'))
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
  return chatImageSrc(image)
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
const moreOpen = ref(false)
const limitOpen = ref(false)
const closing = ref(false)
const restarting = ref(false)
const confirmStop = ref(false)
const stopping = ref(false)
const resuming = ref(false)
const backupSummary = computed(() => {
  const v = session.value
  if (!v?.backupAt) return ''
  return t('pages.solo.stoppedBar.backup', { time: relTime(v.backupAt), size: formatBytes(v.backupSize || 0) })
})
const resources = ref<SoloResources>()

watch(session, (s) => { if (s && !props.embedded) store.upsert(s) })
watch(canSend, (ready) => { if (ready) emit('ready') })

const title = computed(() => session.value?.title || t('pages.solo.untitled'))
const editTargets = computed(() => {
  const seen = new Set<string>()
  const out: { id: string; name: string }[] = []
  for (const repo of repos.value) {
    const id = repo.projectId?.trim()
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

const turnGroups = computed<TurnGroup[]>(() =>
  props.presentation?.groups(turns.value) ?? [{ id: 'chat', rows: turns.value }],
)
const compactions = computed(() => compactStates(turns.value))
watch(() => props.presentation?.revision, (revision) => {
  if (revision) void chat.refreshSession()
})

// --- message rail: one tick per user turn, previewing the last agent reply ----
const messageRailItems = computed(() => {
  const rows = turnGroups.value.flatMap(group => group.rows)
  return rows.flatMap((turn, index) => {
    if (turn.role !== 'user') return []
    let preview = ''
    for (let i = index + 1; i < rows.length && rows[i]!.role !== 'user'; i++) {
      const reply = rows[i]!
      if (reply.role !== 'agent') continue
      // A folded group can contain automated replies without a user bubble.
      if (props.presentation && reply.turnId && 'u:' + reply.turnId !== turn.id) break
      const text = lastMessageText(reply.steps, reply.text)
      if (text.trim()) preview = text
    }
    const message = readPreviewMessage(turn.text, turn.annotations)
    const title = message.text || turn.images?.map((im, ii) => attachmentDisplayName(im, ii)).join(', ')
      || message.annotations.map(pick => pick.label || pick.selector).join(', ')
    return [{ id: turn.id, title, preview }]
  })
})
function onMessageNavigate(id: string) {
  followBottom.value = false
  if (!props.presentation?.expand) return
  const group = turnGroups.value.find(group => group.collapsed && group.rows.some(row => row.id === id))
  if (group) props.presentation.expand(group.id)
}
watch(
  () => props.sessionId,
  () => {
    clearAttachments()
    attachmentController = new AbortController()
    closeChatImagePreview()
    readingAnchor = undefined
    followBottom.value = true
    failedDrafts.clear()
    mention.clear()
    attach.clearAttachments()
    picks.value = []
    scrollDown(true)
  },
)

watch(
  [() => props.sessionId, () => session.value?.artifactRunId, status],
  ([id, runId, currentStatus], _, onCleanup) => {
    if (resources.value?.runId !== runId) resources.value = undefined
    if (!runId || props.embedded) return
    const controller = new AbortController()
    let loading = false
    async function refresh() {
      if (loading) return
      loading = true
      try {
        const next = await api.getSoloResources(id, controller.signal)
        if (!controller.signal.aborted && next.runId === runId) resources.value = next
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

// An empty composer can also be the result of an edit or of a second send.
// Only the revision cleared by this attempt belongs to its failure handler.
let draftRevision = 0
let restored: { id: string; revision: number } | undefined
watch([() => props.sessionId, input, mention.refs, () => attach.attachments.value.slice(), () => picks.value.slice()], () => {
  draftRevision++
  restored = undefined
}, { flush: 'sync' })

function clearComposer() {
  mention.clear()
  attach.clearAttachments()
  picks.value = []
}

// A failed send may belong to an older edit. Keep the original token positions,
// attachments and preview picks until the user retrieves it or the server confirms it.
type FailedDraft = { id: string; title: string; error: string; uncertain: boolean; restore?: () => void }
const failedDrafts = shallowReactive(new Map<string, FailedDraft>())
const composerOccupied = computed(() => !!input.value || canSubmit.value)

function recoverDraft(id: string) {
  const failure = failedDrafts.get(id)
  if (!failure?.restore || composerOccupied.value) return
  failure.restore()
  failedDrafts.set(id, { ...failure, restore: undefined })
  restored = { id, revision: draftRevision }
  void nextTick(() => textareaComponent.value?.resize())
}

function confirmDraft(id: string) {
  failedDrafts.delete(id)
  if (restored?.id === id && restored.revision === draftRevision) clearComposer()
}

function addPick(payload: AppPreviewPickPayload) {
  appendPreviewPick(picks.value, payload, 8)
}
defineExpose({ addPick })

async function send() {
  const text = input.value.trim()
  const images = attach.attachments.value.slice()
  const refs = mention.refs.value
  const selected = picks.value
  if (!canSubmit.value || !canSend.value || selectionInvalid.value) return
  if (attach.blockSendIfOversized(images)) return
  const restoreText = mention.snapshot()
  const restore = () => {
    restoreText()
    attach.attachments.value = images
    picks.value = selected
  }
  for (const [id, failed] of failedDrafts) {
    if (!failed.restore) failedDrafts.delete(id)
  }
  clearComposer()
  followBottom.value = true
  const revision = draftRevision
  const ok = await chat.send(text, images, refs, selected, {
    failed(id, error, uncertain) {
      const title = text || images[0]?.name || refs[0]?.title || selected[0]?.label || t('pages.solo.chat.unsent')
      failedDrafts.set(id, { id, title, error, uncertain, restore })
      if (revision === draftRevision) recoverDraft(id)
    },
    confirmed: confirmDraft,
  })
  if (!ok && revision === draftRevision) restore()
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
const askQuestions = computed(() => askTurn.value?.questions ?? [])
const askForms = computed(() => askTurn.value?.forms ?? [])
const askDeck = useQuestionDeck(askQuestions)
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
  displayQueued.value.map((q) => ({ id: q.id, ...readPreviewMessage(q.text, q.annotations), images: q.images, locked: !!q.local, steer: q.steer })),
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
    // The item is already off the server queue, so keep anything typed during removal too.
    const itemMessage = readPreviewMessage(item.text, item.annotations)
    const draft = input.value.trim()
    const text = [itemMessage.text, draft].filter(Boolean).join('\n')
    picks.value = [...itemMessage.annotations, ...picks.value].slice(0, 8)
    mention.load(text, [...(item.references || []), ...mention.refs.value])
    attach.attachments.value = [...item.images, ...attach.attachments.value]
    void nextTick(() => textareaComponent.value?.resize())
  } finally {
    editingQueued = false
  }
}

async function doClose() {
  closing.value = true
  const ok = await chat.close()
  closing.value = false
  if (ok) confirmClose.value = false
}

async function pushThenStay() {
  confirmClose.value = false
  mention.clear()
  await chat.send(t('pages.solo.close.pushPrompt'))
  scrollDown(true)
}

async function doRestart() {
  restarting.value = true
  actionError.value = ''
  try {
    const v = await api.restartSoloSession(props.sessionId)
    store.upsert(v)
    await chat.load()
  } catch (e) {
    if (isSandboxLimitError(e)) {
      limitOpen.value = true
      void store.refresh()
    } else actionError.value = soloErrorText(e, t, te, locale.value)
  } finally {
    restarting.value = false
  }
}

async function doStop() {
  stopping.value = true
  const ok = await chat.stop()
  stopping.value = false
  if (ok) confirmStop.value = false
}

const savingSandboxSession = ref('')
async function doWake() {
  if (sandboxWaking.value) return
  const id = props.sessionId
  savingSandboxSession.value = ''
  try {
    const v = await chat.wake()
    if (v) store.upsert(v)
  } catch (e) {
    if ((e as { code?: string } | null)?.code === 'pause_pending') {
      savingSandboxSession.value = id
    } else if (isSandboxLimitError(e)) {
      limitOpen.value = true
      void store.refresh()
    } else actionError.value = soloErrorText(e, t, te, locale.value)
  }
}
const keepAliveSaving = ref(false)
const pendingSandboxAction = computed<SandboxAction>(() => {
  if (stopping.value) return 'stop'
  if (resuming.value) return 'resume'
  if (restarting.value) return 'restart'
  return sandboxWaking.value ? 'wake' : null
})

function onSandboxAction(action: Exclude<SandboxAction, null>) {
  if (action === 'stop') confirmStop.value = true
  else if (action === 'wake') void doWake()
  else if (action === 'resume') void doResume()
  else void doRestart()
}

async function setKeepAlive(value: boolean) {
  keepAliveSaving.value = true
  actionError.value = ''
  try {
    store.upsert(await api.setSoloKeepAlive(props.sessionId, value))
    await chat.refreshSession()
  } catch (e) {
    actionError.value = soloErrorText(e, t, te, locale.value)
  } finally {
    keepAliveSaving.value = false
  }
}

const toolbar = computed<ConversationToolbarContext>(() => ({
  surface: 'solo',
  widgets: [sandboxInfoToolbarEntry],
  workspace: !embedded && repos.value.length ? {
    target: { kind: 'solo', id: props.sessionId },
    revision: status.value + ':' + sandboxId.value + ':' + (latestChangeTurn.value || ''),
  } : undefined,
  sandboxInfo: session.value ? {
    session: session.value,
    busy: busy.value,
    queued: queued.value.length,
    paused: sandboxPaused.value,
    waking: sandboxWaking.value,
    readonly: !!embedded,
    pending: pendingSandboxAction.value,
    keepAliveSaving: keepAliveSaving.value,
    onAction: onSandboxAction,
    onKeepAlive: setKeepAlive,
    onRefresh: () => chat.refreshSession(),
  } : undefined,
}))

const composerWidgets = computed(() => resolveComposerWidgets({
  surface: 'solo',
  workspace: !embedded && repos.value.length && latestChangeTurn.value ? {
    target: { kind: 'solo', id: props.sessionId, turnId: latestChangeTurn.value },
  } : undefined,
}))

function onLimitFreed() {
  limitOpen.value = false
  if (stopped.value) void doResume()
  else if (sandboxPaused.value) void doWake()
  else void doRestart()
}

async function doResume() {
  resuming.value = true
  actionError.value = ''
  try {
    store.upsert(await api.resumeSoloSession(props.sessionId))
    await chat.load()
  } catch (e) {
    if (isSandboxLimitError(e)) {
      limitOpen.value = true
      void store.refresh()
    } else actionError.value = soloErrorText(e, t, te, locale.value)
  } finally {
    resuming.value = false
  }
}

async function doDelete() {
  confirmDelete.value = false
  try {
    await api.deleteSoloSession(props.sessionId)
    store.remove(props.sessionId)
    void router.push('/dashboard')
  } catch (e) {
    actionError.value = soloErrorText(e, t, te, locale.value)
  }
}

function onDocPointer(e: Event) {
  const el = e.target as HTMLElement
  if (moreOpen.value && !el.closest?.('[data-solo-more]')) moreOpen.value = false
}
onMounted(() => document.addEventListener('pointerdown', onDocPointer))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocPointer))

function turnInterrupted(turn: { status?: string; error?: string; streaming: boolean }) {
  return !turn.streaming && (turn.status === 'stopped' || turn.status === 'failed' || !!turn.error)
}
</script>

<template>
  <div class="chat-pane solo-pane flex min-h-0 min-w-0 flex-1 flex-col" data-testid="solo-session-pane">
    <div v-if="loading && !session" class="flex flex-1 items-center justify-center gap-2 text-sm text-txt2" role="status">
      <Icon name="spinner" :size="18" />{{ t('common.loading.inProgress') }}
    </div>
    <div v-else-if="loadError" class="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
      <Icon name="alert" :size="22" class="text-err" />
      <p class="solo-error-text text-[13px] text-txt2">{{ loadError }}</p>
      <AppButton size="sm" @click="chat.load()">{{ t('common.buttons.retry') }}</AppButton>
    </div>

    <ReviewShell
      v-else-if="session"
      :scope-key="`solo:${props.sessionId}:${session.artifactRunId || 'pending'}`"
      :run-id="session.artifactRunId || ''"
      :run-name="title"
      :toolbar="toolbar"
      :chat-only="!!embedded"
      split-drawer
      remember-artifact-panel
      :panel-memory-key="`solo:${props.sessionId}`"
      class="solo-workspace min-h-0 min-w-0 flex-1"
    >
      <template #stage>
        <ReactArtifactStage
          :artifacts="resources?.artifacts || []"
          :preview-artifact="resources?.previewArtifact"
          :registered-preview="status === 'running' ? resources?.preview ?? null : null"
          :solo-session-id="props.sessionId"
          :run-id="session.artifactRunId || ''"
          node-id="solo"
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
      <div v-if="link === 'reconnecting'" class="solo-banner" role="status">
        <Icon name="spinner" :size="12" />{{ t('pages.solo.link.reconnecting') }}
      </div>

      <!-- transcript -->
      <div class="relative flex min-h-0 flex-1 flex-col">
      <ChatMessageRail
        :items="messageRailItems"
        :track-mounted-only="!!presentation?.expand"
        :scroller="scroller"
        :scope-key="`solo:${props.sessionId}`"
        :has-more="hasOlder"
        :loading-earlier="loadingOlder"
        @navigate="onMessageNavigate"
        @load-earlier="showOlder"
      />
      <div
        ref="scroller"
        class="chat-pane-transcript scroll-area min-h-0 flex-1 overflow-y-auto"
        data-testid="solo-transcript"
        :aria-busy="historyState === 'loading'"
        @scroll.passive="onTranscriptScroll"
        @load.capture="onTranscriptLoad"
      >
        <div
          v-if="historyState === 'loading' && !turns.length && !showStartup && status !== 'error'"
          class="flex h-full items-center justify-center gap-2 text-sm text-txt2"
          role="status"
          data-testid="solo-history-loading"
        >
          <Icon name="spinner" :size="16" />{{ t('pages.solo.chat.loadingHistory') }}
        </div>
        <div ref="transcriptColumn" class="chat-pane-column space-y-6">
          <div v-if="historyState === 'error'" class="flex items-center justify-center gap-2 text-sm text-txt2" role="alert" data-testid="solo-history-error">
            <Icon name="alert" :size="16" class="text-err" />{{ t('pages.solo.chat.historyFailed') }}
            <AppButton size="sm" @click="chat.retryHistory()">{{ t('common.buttons.retry') }}</AppButton>
          </div>
          <div v-if="hasOlder" class="flex justify-center">
            <AppButton size="sm" variant="ghost" icon="arrow-up" :loading="loadingOlder" data-testid="solo-load-older" @click="showOlder">
              {{ t(loadingOlder ? 'pages.chatNavigation.loadingEarlier' : 'pages.chatNavigation.loadEarlier') }}
            </AppButton>
          </div>
          <SoloStartupCard v-if="showStartup" :session="session" />

          <div v-if="status === 'error'" class="solo-errcard" data-testid="solo-error-card">
            <div class="flex items-start gap-2">
              <Icon name="alert" :size="15" class="mt-0.5 shrink-0 text-err" />
              <div class="min-w-0 flex-1">
                <div class="text-[13px] font-medium text-txt">{{ t('pages.solo.errorCard.title') }}</div>
                <p class="solo-error-text mt-1 whitespace-pre-wrap text-[12px] text-txt2">{{ session.error || t('pages.solo.errorCard.unknown') }}</p>
              </div>
            </div>
            <div v-if="!embedded" class="mt-3 flex flex-wrap gap-2">
              <AppButton size="sm" variant="primary" icon="refresh" :loading="restarting" @click="doRestart">{{ t('pages.solo.errorCard.retry') }}</AppButton>
              <RouterLink v-if="sandboxId" :to="`/sandboxes/${sandboxId}/console`" class="solo-error-link">
                <Icon name="terminal" :size="14" />{{ t('pages.solo.errorCard.logs') }}
              </RouterLink>
              <RouterLink
                v-for="target in editTargets"
                :key="target.id"
                :to="`/settings/projects?edit=${target.id}`"
                class="solo-error-link"
                :data-testid="`solo-error-edit-${target.id}`"
              >
                <Icon name="settings" :size="14" />
                {{ editTargets.length > 1 && target.name ? t('pages.solo.errorCard.editRepo', { name: target.name }) : t('pages.solo.errorCard.edit') }}
              </RouterLink>
            </div>
          </div>

          <template v-for="group in turnGroups" :key="group.id">
            <slot v-if="group.label" name="turn-group" :group="group" />
            <template v-for="turn in (group.collapsed ? [] : group.rows)" :key="turn.id">
            <ContextCommandNotice
              v-if="turn.contextCommand"
              :command="turn.contextCommand"
              :compact-state="compactions.get(turn.id)"
              :compaction="turn.compaction"
            />
            <div v-else-if="turn.role === 'system'" class="solo-system">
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
                <div v-if="asideReferences(turn).length" class="flex flex-wrap justify-end gap-1.5" data-testid="solo-turn-references">
                  <ReferenceChip v-for="r in asideReferences(turn)" :key="r.id || r.target" :reference="r" :default-repo="defaultRepo" link />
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
                message-test-id="solo-agent-message"
              />
              <ArtifactFileAttachments :files="turn.files" />
              <div v-if="turn.id === askTurn?.id" class="space-y-3" data-testid="solo-ask-card">
                <ClarifyQuestionDeck v-if="askQuestions.length" :deck="askDeck" :busy="askBusy" @submit="submitAskChoices" @enlarge="openAskDemo" />
                <ClarifyFormCard v-if="askForms.length" :forms="askForms" :draft="askDraft" :busy="askBusy" @submit="submitAskForms" />
              </div>
              <div v-if="turn.plan.length" class="border-l border-line/70 pl-3 text-[12px] leading-6">
                <div class="chat-meta mb-1">{{ t('pages.solo.chat.plan') }}</div>
                <div v-for="(p, pi) in turn.plan" :key="pi" class="flex items-center gap-2 text-txt2">
                  <Icon :name="p.status === 'completed' ? 'check' : 'clock'" :size="13" :class="p.status === 'completed' ? 'text-ok' : 'text-txt3'" />
                  <span :class="p.status === 'completed' ? 'text-txt3 line-through' : ''">{{ p.content }}</span>
                </div>
              </div>
              <div
                v-if="turn.streaming"
                class="chat-meta grasp-status-host solo-agent-activity flex items-center"
                data-testid="solo-agent-activity"
                role="status"
              >
                <ThinkingBusyCue :label="phase === 'preparing' && !turn.steps.length ? t('pages.solo.phase.preparing') : t('pages.solo.phase.running')" />
              </div>
              <div v-if="turn.status === 'stopped' && !turn.streaming" class="chat-meta">{{ t('pages.solo.chat.stopped') }}</div>
              <div v-else-if="turn.error || turn.status === 'failed'" class="solo-error-text rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err">
                {{ turn.error || t('pages.solo.chat.turnFailed') }}
              </div>
            </div>
            </template>
          </template>
        </div>
      </div>

      <div v-if="historySyncFailed" class="flex shrink-0 items-center justify-center gap-2 py-2 text-sm text-txt2" role="alert" data-testid="solo-history-sync-error">
        <Icon name="alert" :size="16" class="text-err" />{{ t('pages.solo.chat.historySyncFailed') }}
        <AppButton size="sm" @click="chat.retryHistory()">{{ t('common.buttons.retry') }}</AppButton>
      </div>

      <div v-if="failedDrafts.size" class="chat-pane-composer max-h-32 shrink-0 overflow-y-auto pt-2">
        <div class="chat-pane-column space-y-2">
          <div v-for="failure in failedDrafts.values()" :key="failure.id" class="flex min-w-0 items-center gap-2" data-testid="solo-send-failure">
            <div class="min-w-0 flex-1">
              <p class="truncate text-[12px] text-txt2" :title="failure.title">{{ failure.title }}</p>
              <p class="solo-error-text text-[12px] text-err" role="alert">
                <span v-if="failure.uncertain">{{ t('pages.solo.chat.sendUnconfirmed') }} </span>
                <span>{{ failure.error }}</span>
              </p>
            </div>
            <AppButton
              v-if="failure.restore"
              size="sm"
              variant="outline"
              data-testid="solo-recover-draft"
              :disabled="composerOccupied"
              @click="recoverDraft(failure.id)"
            >{{ t(composerOccupied ? 'pages.solo.chat.recoverWhenEmpty' : 'pages.solo.chat.recover') }}</AppButton>
            <button type="button" class="shrink-0 p-2 text-txt3" :aria-label="t('common.buttons.close')" @click="failedDrafts.delete(failure.id)">
              <Icon name="close" :size="14" />
            </button>
          </div>
        </div>
      </div>

      <!-- queue -->
      <div v-if="displayQueued.length && !closed" class="chat-pane-composer shrink-0 pt-3" data-testid="solo-queue">
        <div class="chat-pane-column">
          <PendingSendQueuePanel
            :items="queueRows"
            panel-test-id="solo-queue-panel"
            :steerable="steerable && !steerPending"
            :steer-pending="steerPending"
            @steer="steerQueued"
            @cancel="cancelQueued"
            @edit="editQueued"
            @reorder="(from: number, to: number) => chat.reorderQueued(from, to)"
          >
            <template #row-extra="{ index }">
              <span v-if="displayQueued[index]?.awaitingDispatch" class="shrink-0 text-[11px] text-txt3">
                {{ t('pages.solo.chat.awaitingDispatch') }}
              </span>
              <span v-if="displayQueued[index]?.references?.length" class="flex shrink-0 gap-1">
                <ReferenceChip v-for="r in displayQueued[index]!.references" :key="r.target" :reference="r" :default-repo="defaultRepo" />
              </span>
            </template>
          </PendingSendQueuePanel>
        </div>
      </div>
      </div>

      <!-- composer / closed bar -->
      <div v-if="closed" class="chat-pane-composer py-3" data-testid="solo-closed-bar">
        <div class="chat-pane-column solo-closed">
          <Icon name="lock" :size="15" class="mt-0.5 shrink-0 text-txt3" />
          <p class="min-w-0 flex-1 text-[12.5px] leading-relaxed text-txt2">{{ t('pages.solo.closedBar.text') }}</p>
          <AppButton v-if="!embedded" size="sm" variant="primary" icon="refresh" :loading="restarting" @click="doRestart">{{ t('pages.solo.closedBar.restart') }}</AppButton>
        </div>
      </div>
      <div v-else-if="stopped" class="chat-pane-composer py-3" data-testid="solo-stopped-bar">
        <div class="chat-pane-column">
          <p v-if="actionError" class="solo-error-text mb-2 text-[12px] text-err" role="alert">{{ actionError }}</p>
          <div class="solo-closed">
            <Icon :name="status === 'stopping' ? 'spinner' : 'stop'" :size="15" class="mt-0.5 shrink-0 text-txt3" />
            <div class="min-w-0 flex-1 text-[12.5px] leading-relaxed text-txt2">
              <p>{{ status === 'stopping' ? t('pages.solo.stoppedBar.stopping') : t('pages.solo.stoppedBar.text') }}</p>
              <p v-if="status === 'stopped' && session.error" class="solo-error-text mt-1 text-[12px] text-err" data-testid="solo-stopped-error">{{ session.error }}</p>
              <p v-else-if="status === 'stopped' && backupSummary" class="mt-1 text-[11.5px] text-txt3">{{ backupSummary }}</p>
            </div>
            <AppButton
              v-if="!embedded && status === 'stopped'"
              size="sm"
              variant="primary"
              icon="play"
              :loading="resuming"
              data-testid="solo-resume"
              @click="doResume"
            >{{ t('pages.solo.stoppedBar.resume') }}</AppButton>
          </div>
        </div>
      </div>
      <div v-else class="chat-pane-composer shrink-0 py-3">
        <div class="chat-pane-column">
          <p v-if="actionError" class="solo-error-text mb-2 text-[12px] text-err" role="alert">{{ actionError }}</p>
          <p v-if="sandboxPaused && savingSandboxSession === props.sessionId" class="mb-2 text-[12px] text-txt2" role="status">{{ t('pages.solo.pausedStage.saving') }}</p>
          <p v-if="selectionInvalid && canSend" class="mb-2 text-[12px] text-warn" role="status" data-testid="solo-model-invalid-notice">{{ t('pages.solo.modelSelect.unavailableSelection') }}</p>
          <p v-if="modelCatalogBlocked && canSend" class="mb-2 text-[12px] text-txt2" role="status" data-testid="solo-model-catalog-notice">{{ t('pages.solo.modelSelect.catalogFailed') }}</p>
          <component :is="widget.component" v-for="widget in composerWidgets" :key="widget.id" v-bind="widget.props" />
          <ChatComposer
            :draft="draft"
            :command-skills="session.skills || []"
            :picks="picks"
            :placeholder="t('pages.solo.chat.placeholder', { agent: presentation?.agentLabel || session.agentName })"
            :scope="{ sessionId: props.sessionId }"
            :scoped-search="embedded?.searchSoloReferences"
            :disabled="!canSend"
            test-prefix="solo"
            pick-test-id="solo-preview-pick"
            @send="send"
            @remove-pick="picks.splice($event, 1)"
            @preview="openChatImagePreview"
          >
            <template #model>
              <SoloModelSelect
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
              <span v-if="status === 'starting'" class="truncate text-[11.5px] text-txt3">{{ t('pages.solo.chat.waitingSandbox') }}</span>
              <template v-if="!embedded && status === 'running'">
                <button
                  v-if="sandboxPaused"
                  type="button"
                  class="solo-stop-env"
                  :disabled="sandboxWaking"
                  :title="t('pages.solo.wake.hint')"
                  :aria-label="sandboxWaking ? t('pages.solo.wake.waking') : t('pages.solo.wake.action')"
                  data-testid="solo-wake-sandbox"
                  @click="doWake"
                >
                  <Icon :name="sandboxWaking ? 'spinner' : 'play'" :size="12" /><span class="solo-stop-env-label">{{ sandboxWaking ? t('pages.solo.wake.waking') : t('pages.solo.wake.action') }}</span>
                </button>
                <button
                  v-else
                  type="button"
                  class="solo-stop-env solo-stop-env--stop"
                  :disabled="busy || queued.length > 0"
                  :title="busy || queued.length ? t('pages.solo.stop.busy') : t('pages.solo.stop.hint')"
                  :aria-label="t('pages.solo.stop.action')"
                  data-testid="solo-stop-sandbox"
                  @click="confirmStop = true"
                >
                  <Icon name="stop" :size="12" /><span class="solo-stop-env-label">{{ t('pages.solo.stop.action') }}</span>
                </button>
              </template>
            </template>
            <template #actions>
              <ComposerPrimaryAction
                v-if="busy || (!presentation && !embedded && queued.some(item => !item.local))"
                kind="stop"
                :label="t('pages.solo.chat.stop')"
                testid="solo-stop"
                :disabled="!!presentation && !chat.canCancel.value"
                @click="chat.cancel()"
              />
              <ComposerPrimaryAction
                kind="send"
                :disabled="!canSend || selectionInvalid || !canSubmit"
                :label="t('pages.solo.chat.send')"
                testid="solo-send"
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
      <AppModal :open="confirmStop" :title="t('pages.solo.stop.title')" :width="440" close-on-esc @close="confirmStop = false">
        <div class="space-y-2 text-[13px] text-txt2" data-testid="solo-stop-modal">
          <p>{{ t('pages.solo.stop.body') }}</p>
        </div>
        <template #footer>
          <AppButton variant="ghost" @click="confirmStop = false">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="primary" icon="stop" :loading="stopping" data-testid="solo-stop-confirm" @click="doStop">{{ t('pages.solo.stop.confirm') }}</AppButton>
        </template>
      </AppModal>

      <AppModal :open="confirmClose" :title="t('pages.solo.close.title')" :width="460" close-on-esc @close="confirmClose = false">
        <div class="space-y-3 text-[13px] text-txt2" data-testid="solo-close-modal">
          <div class="flex items-start gap-2 rounded-md border border-warn/30 bg-warn/10 px-3 py-2 text-[12px] text-warn">
            <Icon name="alert" :size="14" class="mt-0.5 shrink-0" />
            <span>{{ t('pages.solo.close.body') }}</span>
          </div>
          <p v-if="busy">{{ t('pages.solo.close.busy') }}</p>
          <button
            v-if="repos.length && status === 'running'"
            type="button"
            class="solo-push-hint"
            data-testid="solo-close-push"
            @click="pushThenStay"
          >
            <Icon name="git" :size="15" class="shrink-0 text-accent" />
            <span class="min-w-0 flex-1 text-left">
              <span class="block font-medium text-txt">{{ t('pages.solo.close.pushFirst') }}</span>
              <span class="block text-[11.5px] text-txt3">{{ t('pages.solo.close.pushFirstHint') }}</span>
            </span>
            <Icon name="chevron-right" :size="14" class="shrink-0 text-txt3" />
          </button>
        </div>
        <template #footer>
          <AppButton variant="ghost" @click="confirmClose = false">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="danger" icon="stop" :loading="closing" data-testid="solo-close-confirm" @click="doClose">{{ t('pages.solo.close.confirm') }}</AppButton>
        </template>
      </AppModal>

      <AppModal :open="confirmDelete" :title="t('pages.solo.delete.title')" :width="420" close-on-esc @close="confirmDelete = false">
        <p class="text-[13px] text-txt2">{{ closed ? t('pages.solo.delete.body') : t('pages.solo.delete.bodyActive') }}</p>
        <template #footer>
          <AppButton variant="ghost" @click="confirmDelete = false">{{ t('common.buttons.cancel') }}</AppButton>
          <AppButton variant="danger" icon="trash" data-testid="solo-delete-confirm" @click="doDelete">{{ t('pages.solo.delete.confirm') }}</AppButton>
        </template>
      </AppModal>

      <SoloLimitModal :open="limitOpen" @close="limitOpen = false" @freed="onLimitFreed" />
      <ChatImagePreviewModal :open="!!imagePreview" :src="imagePreview?.src || ''" :label="imagePreview?.label || ''" @close="closeChatImagePreview" />
      </template>
    </ReviewShell>
  </div>
</template>

<style scoped>
/* Same metrics as the process rows above: the 12px lamp centres on their 16px glyph
   column (2px inset) and the copy starts on their text edge (2 + 12 + 12 = 26px). */
.solo-agent-activity { padding-inline: 2px; }
.solo-agent-activity :deep(.thinking-busy) { gap: 12px; font-size: 14px; line-height: 32px; }
.solo-pane {
}
.solo-workspace {
  background: rgb(var(--c-surface));
}
/* Provider errors can contain long URLs or request IDs without spaces. */
.solo-error-text {
  overflow-wrap: anywhere;
}
.solo-error-link {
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
.solo-error-link:hover {
  border-color: rgb(var(--c-accent) / .35);
  color: rgb(var(--c-txt));
}
.solo-banner {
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
.solo-errcard {
  border: 1px solid rgb(var(--c-err) / 0.3);
  border-radius: 14px;
  background: rgb(var(--c-err) / 0.05);
  padding: 14px 16px;
}
.solo-system {
  display: flex;
  align-items: center;
  gap: 10px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.solo-system::before,
.solo-system::after {
  height: 1px;
  flex: 1;
  background: rgb(var(--c-line));
  content: '';
}
.solo-stop-env {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  gap: 4px;
  border-radius: 6px;
  padding: 2px 6px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.solo-stop-env:hover:not(:disabled) {
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt));
}
.solo-stop-env:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}
@container chat-pane (max-width: 480px) {
  .solo-stop-env {
    min-width: 36px;
    min-height: 36px;
    justify-content: center;
  }
  .solo-stop-env-label {
    display: none;
  }
}
@media (max-width: 767px) {
  .solo-stop-env--stop {
    display: none;
  }
}
.solo-closed {
  display: flex;
  align-items: center;
  gap: 10px;
  border: 1px dashed rgb(var(--c-line));
  border-radius: 12px;
  padding: 12px 14px;
}
.solo-push-hint {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 10px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 10px;
  padding: 10px 12px;
  transition: border-color 0.15s ease, background 0.15s ease;
}
.solo-push-hint:hover {
  border-color: rgb(var(--c-accent) / 0.4);
  background: rgb(var(--c-accent) / 0.05);
}
</style>
