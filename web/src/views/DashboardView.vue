<script setup lang="ts">
import AttachmentDropZone from '@/components/chat/AttachmentDropZone.vue'
import ChatFileAttachment from '@/components/chat/ChatFileAttachment.vue'
import ChatAttachmentDetails from '@/components/chat/ChatAttachmentDetails.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import HomeYumeCharacter from '@/components/dashboard/HomeYumeCharacter.vue'
import HomeWorkflowSelect from '@/components/dashboard/HomeWorkflowSelect.vue'
import HomePrioritySelect from '@/components/dashboard/HomePrioritySelect.vue'
import Icon from '@/components/ui/Icon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import ChatImageThumb from '@/components/ui/ChatImageThumb.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import HomeCreateBaselineModal from '@/components/dashboard/HomeCreateBaselineModal.vue'
import { api } from '@/lib/api/api'
import { useToast } from '@/lib/composables/useToast'
import { openRetryOnboarding } from '@/lib/onboarding/firstInstall'
import { missingOnboardingNames, onboardingAgentsReady } from '@/lib/onboarding/onboardingWizard'
import type { AppLocale } from '@/lib/shared/loadLocaleMessages'
import RunLaunchModal from '@/components/workflow/RunLaunchModal.vue'
import { useChatImagePreview } from '@/lib/composables/useChatImagePreview'
import { useHomeApproveChat } from '@/lib/run/useHomeApproveChat'
import { useBrandSettings } from '@/lib/composables/useBrandSettings'
import { attachmentDisplayName, isImageAttachment } from '@/lib/shared/attachments'
import { imgSrc } from '@/lib/shared/compositeText'
import { textareaCaretRect } from '@/lib/shared/textareaCaret'
import type { Workflow } from '@/lib/shared/types'
import HomeModeSwitch from '@/components/dashboard/HomeModeSwitch.vue'
import SoloAgentSelect from '@/components/solo/SoloAgentSelect.vue'
import SoloProjectSelect from '@/components/solo/SoloProjectSelect.vue'
import SoloModelSelect from '@/components/solo/SoloModelSelect.vue'
import HomeSoloPanel from '@/components/solo/HomeSoloPanel.vue'
import ProjectDrawer from '@/components/solo/ProjectDrawer.vue'
import SoloLimitModal from '@/components/solo/SoloLimitModal.vue'
import { soloPrefs, type HomeMode } from '@/lib/solo/soloPrefs'
import { useSoloLauncher } from '@/lib/solo/useSoloLauncher'
import ReferencePicker from '@/components/solo/ReferencePicker.vue'
import ReferenceChip from '@/components/solo/ReferenceChip.vue'
import ReferencePlusMenu from '@/components/solo/ReferencePlusMenu.vue'
import { useReferenceComposer } from '@/lib/solo/useReferenceComposer'
import { githubRepoOf } from '@/lib/solo/referenceDisplay'
import type { ReferenceScope, ReferenceTab } from '@/lib/solo/useReferenceSearch'
import type { MessageReference } from '@/lib/api/apiTypes'
import { blockedReferenceDrop } from '@/lib/solo/referenceDrag'

const { preview: imagePreview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()

const router = useRouter()
const { t, tm, locale } = useI18n()
const toast = useToast()
const {
  homeWorkflows,
  unpublishedHomeWorkflows,
  selected,
  selectedId,
  launchPriority,
  showLaunchModel,
  launchModelId,
  launchServiceTier,
  launchReasoningEffort,
  launchModelChoices,
  launchModelForModal,
  selectLaunchModel,
  selectLaunchEffort,
  selectLaunchServiceTier,
  draft,
  sending,
  hidingWorkflowId,
  canSend,
  loading,
  loadError,
  launchOpen,
  launchTarget,
  launchTitle,
  launchFirstMessage,
  runFields,
  runInputs,
  runImages,
  draftRestored,
  attachments,
  fileInput,
  attachNotice,
  blockSendIfOversized,
  addFiles,
  onPickFiles,
  onPaste,
  removeAttachment,
  load,
  reloadAfterCreate,
  selectWorkflow,
  selectPriority,
  hideWorkflowFromHome,
  send,
  closeLaunch,
  onLaunchStarted,
} = useHomeApproveChat()

// plan g1.1 — hero copy reads the brand「首页副标题」setting; blank/whitespace
// (useBrandSettings trims to '') falls back to the locale default sentence.
const { homeSubtitle } = useBrandSettings()
const heroCopy = computed(() => homeSubtitle.value || t('pages.dashboard.heroSubtitle'))

const homeMode = ref<HomeMode>(soloPrefs.homeMode())
const solo = useSoloLauncher()
const soloAgents = solo.agents
const soloProjects = solo.projects
const soloAgentName = solo.agentName
const soloProjectIds = solo.projectIds
const soloBranches = solo.branches
const soloInitialModelId = solo.initialModelId
const soloReasoningEffort = solo.reasoningEffort
const soloServiceTier = solo.serviceTier
const soloModelChoices = solo.modelChoices
const soloLimitOpen = solo.limitOpen
const projectDrawerOpen = ref(false)
let soloLoaded = false

function ensureSoloLoaded() {
  if (soloLoaded) return
  soloLoaded = true
  void solo.load()
}

watch(homeMode, (m) => {
  soloPrefs.setHomeMode(m)
  if (m === 'solo') ensureSoloLoaded()
  solo.error.value = ''
})

const composerBusy = computed(() => (homeMode.value === 'solo' ? solo.creating.value : sending.value))
const composerCanSend = computed(() => (homeMode.value === 'solo' ? solo.canStart.value : canSend.value))
const typingTick = ref(0)
const cheerTick = ref(0)

async function submitComposer() {
  if (blockSendIfOversized()) return
  if (composerCanSend.value && !composerBusy.value) cheerTick.value++
  if (homeMode.value !== 'solo') {
    await send(mention.refs.value)
    return
  }
  const started = await solo.start(draft.value, attachments.value.map((im) => ({ ...im })), '', mention.refs.value)
  if (started) {
    mention.clear()
    attachments.value = []
  }
}

function onProjectSaved(p: Parameters<typeof solo.onProjectSaved>[0]) {
  projectDrawerOpen.value = false
  solo.onProjectSaved(p)
}

const composerFocused = ref(false)
const composing = ref(false)
const textareaRef = ref<HTMLTextAreaElement | null>(null)

// @ references. Solo searches the picked agent and repositories; workflow
// mode searches the selected workflow's default repos and clarify Agent.
const soloMode = computed(() => homeMode.value === 'solo')
const workflowId = computed(() => selected.value?.id || '')
const mentionEnabled = computed(() => soloMode.value || !!workflowId.value)
const mentionDefaultRepo = computed(() =>
  soloMode.value ? githubRepoOf(soloProjects.value.find((p) => p.id === soloProjectIds.value[0])?.repoUrl) : '',
)
const mention = useReferenceComposer({ input: draft, textarea: textareaRef, composing, defaultRepo: mentionDefaultRepo, enabled: mentionEnabled })
const mentionPicker = mention.picker
const mentionScope = computed<ReferenceScope>(() =>
  soloMode.value ? { agent: soloAgentName.value, projects: soloProjectIds.value } : { workflowId: workflowId.value },
)
const dropReference = (ref: MessageReference) => blockedReferenceDrop(ref, mentionScope.value) ?? mention.insert(ref)
const plusOpen = ref(false)
// References are validated against the scope they were picked in, so a
// switch keeps the text and drops the references.
watch([homeMode, workflowId], () => {
  mention.trigger.value = null
  if (mention.tokens.value.length) mention.set(draft.value, [])
  plusOpen.value = false
})

// The composer form clips its overflow, so both popovers live outside it: the
// "+" menu is pinned under the button, the @ picker next to the typed @, like
// an IDE completion popup.
const composerBox = ref<HTMLElement | null>(null)
const plusButton = ref<HTMLElement | null>(null)
const plusAnchor = ref({ top: 0, left: 0 })
const mentionStyle = ref<Record<string, string> | null>(null)
const mentionPlacement = ref<'up' | 'down'>('down')
const MENTION_WIDTH = 530
/** Picker height used to decide whether it fits below the caret line. */
const MENTION_HEIGHT = 330
let popAnchorObserver: ResizeObserver | null = null

function measurePlusAnchor() {
  const box = composerBox.value?.getBoundingClientRect()
  const plus = plusButton.value?.getBoundingClientRect()
  if (!box || !plus) return
  plusAnchor.value = { top: plus.bottom - box.top, left: plus.left - box.left }
}

function measureMentionAnchor() {
  const at = mention.trigger.value
  const el = textareaRef.value
  const boxEl = composerBox.value
  if (!at || !el || !boxEl) return
  const box = boxEl.getBoundingClientRect()
  const field = el.getBoundingClientRect()
  const caret = textareaCaretRect(el, at.start)
  const lineTop = Math.max(field.top, Math.min(field.bottom, field.top + caret.top))
  const lineBottom = Math.min(field.bottom, lineTop + caret.height)
  const width = Math.min(MENTION_WIDTH, box.width)
  const left = Math.max(0, Math.min(field.left + caret.left - 10 - box.left, box.width - width))
  const vv = window.visualViewport
  const viewTop = vv?.offsetTop ?? 0
  const viewBottom = viewTop + (vv?.height ?? window.innerHeight)
  const below = viewBottom - lineBottom
  const up = below < MENTION_HEIGHT && lineTop - viewTop > below
  mentionPlacement.value = up ? 'up' : 'down'
  mentionStyle.value = {
    left: `${left}px`,
    right: 'auto',
    width: `${width}px`,
    top: up ? 'auto' : `${lineBottom - box.top + 4}px`,
    bottom: up ? `${box.bottom - lineTop + 4}px` : 'auto',
  }
}

function measurePopAnchors() {
  measurePlusAnchor()
  measureMentionAnchor()
}

function onPlus() {
  measurePlusAnchor()
  if (mentionEnabled.value) plusOpen.value = !plusOpen.value
  else openFilePicker()
}

watch(
  () => mentionEnabled.value && mention.trigger.value ? mention.trigger.value.start : -1,
  (start, prev) => {
    if (start < 0) return
    measureMentionAnchor()
    // On a phone the keyboard covers the lower half; bring a newly opened picker into view.
    if (prev === -1) void nextTick(() => composerBox.value?.querySelector('[data-testid="solo-reference-picker"]')?.scrollIntoView?.({ block: 'nearest' }))
  },
  { flush: 'post' },
)

function plusPickFiles() {
  plusOpen.value = false
  openFilePicker()
}

function plusReference(tab: ReferenceTab) {
  plusOpen.value = false
  mention.open(tab)
}

function onComposerPaste(e: ClipboardEvent) {
  onPaste(e)
  mention.onPaste(e)
}

function onComposerKeyup(e: KeyboardEvent) {
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight' || e.key === 'Home' || e.key === 'End') mention.updateTrigger()
}
const homeContentEl = ref<HTMLDivElement | null>(null)
const homeBrandBlockEl = ref<HTMLDivElement | null>(null)
const homeModeTopInset = ref<number | null>(null)
const overflowScroll = ref(false)
const workflowCardsEl = ref<HTMLDivElement | null>(null)
const workflowCanScrollPrev = ref(false)
const workflowCanScrollNext = ref(false)
const workflowFadeLeft = ref(false)
const workflowFadeRight = ref(false)
const workflowOverflows = ref(false)
let workflowStripObserver: ResizeObserver | null = null
/** First successful load reveal for the home workflow rail (plan g1 / g2.2). */
const workflowRailRevealed = ref(false)
const phVisible = ref('')
const phCursor = ref(false)
let phTimer: ReturnType<typeof setTimeout> | null = null
let phHoldTimer: ReturnType<typeof setTimeout> | null = null
const createBaselineOpen = ref(false)
const onboardingGateOpen = ref(false)
const onboardingGateMissing = ref<string[]>([])
const workflowMenuOpen = ref(false)
const workflowMenuX = ref(0)
const workflowMenuY = ref(0)
const workflowMenuTarget = ref<Workflow | null>(null)
let longPressTimer: ReturnType<typeof setTimeout> | null = null
let longPressStart: { x: number; y: number } | null = null
let suppressNextCardClick = false

const WORKFLOW_MENU_WIDTH = 168
const WORKFLOW_MENU_HEIGHT = 70
const WORKFLOW_MENU_MARGIN = 8
const LONG_PRESS_MS = 500
const LONG_PRESS_MOVE_PX = 10

const placeholderLines = computed(() => {
  const raw = tm(homeMode.value === 'solo' ? 'pages.solo.home.placeholders' : 'pages.dashboard.placeholders') as unknown
  if (Array.isArray(raw) && raw.length > 0) {
    const lines = raw.filter((s): s is string => typeof s === 'string' && s.trim().length > 0)
    if (lines.length > 0) return lines
  }
  const single = String(t('pages.dashboard.placeholder')).trim()
  return single ? [single] : []
})
const placeholderPrimary = computed(() => placeholderLines.value[0] ?? '')
const showPhTypewriter = computed(() => !draft.value.trim() && !composerFocused.value)

function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function clearPhTimers() {
  if (phTimer != null) {
    clearTimeout(phTimer)
    phTimer = null
  }
  if (phHoldTimer != null) {
    clearTimeout(phHoldTimer)
    phHoldTimer = null
  }
}

/** g1.2 — idle placeholder typewriter (type → hold → delete → next line → repeat). */
function runPlaceholderTypewriter() {
  clearPhTimers()
  const lines = placeholderLines.value
  if (!showPhTypewriter.value) {
    phVisible.value = ''
    phCursor.value = false
    return
  }
  const first = lines[0] ?? ''
  if (prefersReducedMotion()) {
    phVisible.value = first
    phCursor.value = true
    return
  }
  phVisible.value = ''
  phCursor.value = true
  let li = 0
  let i = 0
  let deleting = false
  const tick = () => {
    if (!showPhTypewriter.value) return
    const full = lines[li] ?? ''
    if (!full) return
    if (!deleting) {
      i += 1
      phVisible.value = full.slice(0, i)
      if (i >= full.length) {
        phHoldTimer = setTimeout(() => {
          deleting = true
          tick()
        }, 1800)
        return
      }
      phTimer = setTimeout(tick, 70)
      return
    }
    i -= 1
    phVisible.value = full.slice(0, Math.max(0, i))
    if (i <= 0) {
      deleting = false
      li = (li + 1) % lines.length
      phTimer = setTimeout(tick, 400)
      return
    }
    phTimer = setTimeout(tick, 32)
  }
  phTimer = setTimeout(tick, 80)
}

function autoGrow() {
  const el = textareaRef.value
  if (!el) return
  el.style.height = 'auto'
  const h = Math.min(Math.max(el.scrollHeight, 88), 200)
  el.style.height = `${h}px`
  overflowScroll.value = el.scrollHeight > 200
}

function onTextInput() {
  autoGrow()
  typingTick.value++
  mention.updateTrigger()
  if (mention.trigger.value) void nextTick(measureMentionAnchor)
}

function onComposerKeydown(e: KeyboardEvent) {
  if (mention.onKeydown(e)) return
  // plan g1.1 — Ctrl/⌘+Enter sends; bare Enter / Shift+Enter insert newline
  if (e.key !== 'Enter') return
  if (composing.value || e.isComposing || e.keyCode === 229) return
  if (!(e.ctrlKey || e.metaKey)) return
  e.preventDefault()
  void submitComposer()
}

function onComposerFocus() {
  composerFocused.value = true
}

function onComposerBlur() {
  composerFocused.value = false
  mention.trigger.value = null
}

function goEditWorkflow(id: string) {
  void router.push(`/workflows/${id}/edit`)
}

function uiOnboardingLang(): AppLocale {
  return String(locale.value).toLowerCase().startsWith('en') ? 'en' : 'zh-CN'
}

function closeOnboardingGate() {
  onboardingGateOpen.value = false
}

function finishOnboardingFromGate() {
  onboardingGateOpen.value = false
  openRetryOnboarding()
}

/** Home baseline create stops until one canonical quartet exists. */
async function ensureOnboardingAgents(): Promise<boolean> {
  try {
    const agents = await api.listAgents()
    const names = (agents || []).map((agent) => agent.name || '')
    if (onboardingAgentsReady(names)) return true
    onboardingGateMissing.value = missingOnboardingNames(names, uiOnboardingLang())
    onboardingGateOpen.value = true
    return false
  } catch (cause: unknown) {
    toast.error(cause instanceof Error ? cause.message : String(cause))
    return false
  }
}

async function openCreateBaseline(e?: Event) {
  e?.preventDefault()
  e?.stopPropagation()
  closeWorkflowMenu()
  clearLongPress()
  if (!(await ensureOnboardingAgents())) return
  createBaselineOpen.value = true
}

/** plan g2.1 — HomeWorkflowSelect create footer → same baseline modal as rail card */
function onCreateFromSelect() {
  openCreateBaseline()
}

async function onBaselineCreated(payload?: { id?: string }) {
  createBaselineOpen.value = false
  await reloadAfterCreate(payload?.id)
}

function closeWorkflowMenu() {
  workflowMenuOpen.value = false
  workflowMenuTarget.value = null
}

function positionWorkflowMenu(x: number, y: number) {
  const maxX = Math.max(WORKFLOW_MENU_MARGIN, window.innerWidth - WORKFLOW_MENU_WIDTH - WORKFLOW_MENU_MARGIN)
  const maxY = Math.max(WORKFLOW_MENU_MARGIN, window.innerHeight - WORKFLOW_MENU_HEIGHT - WORKFLOW_MENU_MARGIN)
  workflowMenuX.value = Math.min(Math.max(WORKFLOW_MENU_MARGIN, x), maxX)
  workflowMenuY.value = Math.min(Math.max(WORKFLOW_MENU_MARGIN, y), maxY)
}

function openWorkflowMenu(workflow: Workflow, x: number, y: number) {
  workflowMenuTarget.value = workflow
  positionWorkflowMenu(x, y)
  workflowMenuOpen.value = true
}

function onWorkflowContextMenu(e: MouseEvent, workflow: Workflow) {
  e.preventDefault()
  e.stopPropagation()
  clearLongPress()
  openWorkflowMenu(workflow, e.clientX, e.clientY)
}

function onWorkflowMore(e: MouseEvent, workflow: Workflow) {
  e.stopPropagation()
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  openWorkflowMenu(workflow, rect.right, rect.bottom + 4)
}

function clearLongPress() {
  if (longPressTimer != null) {
    clearTimeout(longPressTimer)
    longPressTimer = null
  }
  longPressStart = null
}

function onWorkflowPointerDown(e: PointerEvent, workflow: Workflow) {
  if (e.pointerType !== 'touch') return
  clearLongPress()
  longPressStart = { x: e.clientX, y: e.clientY }
  longPressTimer = setTimeout(() => {
    longPressTimer = null
    suppressNextCardClick = true
    openWorkflowMenu(workflow, e.clientX, e.clientY)
  }, LONG_PRESS_MS)
}

function onWorkflowPointerMove(e: PointerEvent) {
  if (!longPressStart) return
  if (
    Math.hypot(e.clientX - longPressStart.x, e.clientY - longPressStart.y)
    > LONG_PRESS_MOVE_PX
  ) {
    clearLongPress()
  }
}

function onWorkflowCardClick(id: string) {
  clearLongPress()
  if (suppressNextCardClick) {
    suppressNextCardClick = false
    return
  }
  selectWorkflow(id)
}

async function hideMenuWorkflow() {
  const target = workflowMenuTarget.value
  if (!target) return
  closeWorkflowMenu()
  await hideWorkflowFromHome(target)
}

function editMenuWorkflow() {
  const target = workflowMenuTarget.value
  if (!target) return
  closeWorkflowMenu()
  void router.push(`/workflows/${target.id}/edit`)
}

function onWindowPointerDown(e: PointerEvent) {
  if (workflowMenuOpen.value) closeWorkflowMenu()
  if (plusOpen.value && !(e.target as HTMLElement | null)?.closest?.('[data-home-plus]')) plusOpen.value = false
}

function onWindowKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') closeWorkflowMenu()
}

function onComposerSubmit(e: Event) {
  e.preventDefault()
  void submitComposer()
}

const WORKFLOW_SCROLL_EPS = 2
/** plan g1.1 — keep past this threshold counts as a hold and scrolls to the rail end. */
const WORKFLOW_NAV_HOLD_MS = 400

let workflowNavHoldTimer: ReturnType<typeof setTimeout> | null = null
let workflowNavGestureSeq = 0
/** Direction of an in-flight scroll-to-edge; cleared once that end is reached. plan g1.2 */
let workflowEdgeDir: number | null = null

function workflowCardStep(): number {
  const rail = workflowCardsEl.value
  if (!rail) return 204
  const card = rail.querySelector('.home-shell__card')
  if (!card) return 204
  const styles = getComputedStyle(rail)
  const gap = parseFloat(styles.columnGap || styles.gap || '12') || 12
  return card.getBoundingClientRect().width + gap
}

function syncWorkflowNav() {
  const rail = workflowCardsEl.value
  if (!rail) {
    workflowCanScrollPrev.value = false
    workflowCanScrollNext.value = false
    workflowFadeLeft.value = false
    workflowFadeRight.value = false
    workflowOverflows.value = false
    return
  }
  const max = Math.max(0, rail.scrollWidth - rail.clientWidth)
  const left = rail.scrollLeft
  const atStart = left <= WORKFLOW_SCROLL_EPS
  const atEnd = left >= max - WORKFLOW_SCROLL_EPS
  const overflow = max > WORKFLOW_SCROLL_EPS
  workflowOverflows.value = overflow
  workflowCanScrollPrev.value = overflow && !atStart
  workflowCanScrollNext.value = overflow && !atEnd
  workflowFadeLeft.value = overflow && !atStart
  workflowFadeRight.value = overflow && !atEnd
  if (workflowEdgeDir != null) {
    if ((workflowEdgeDir < 0 && atStart) || (workflowEdgeDir > 0 && atEnd)) {
      workflowEdgeDir = null
    }
  }
}

function scrollWorkflowByDir(dir: number) {
  const rail = workflowCardsEl.value
  if (!rail) return
  const delta = workflowCardStep() * dir
  if (prefersReducedMotion()) {
    rail.classList.add('home-workflow-rail--instant')
    rail.scrollLeft += delta
    requestAnimationFrame(() => rail.classList.remove('home-workflow-rail--instant'))
  } else {
    rail.scrollBy({ left: delta, behavior: 'smooth' })
  }
}

function clearWorkflowNavHold() {
  if (workflowNavHoldTimer != null) {
    clearTimeout(workflowNavHoldTimer)
    workflowNavHoldTimer = null
  }
}

/** plan g1.2 — assigning scrollLeft stops an in-flight smooth scroll at the current offset. */
function stopWorkflowSmoothScroll() {
  const rail = workflowCardsEl.value
  workflowEdgeDir = null
  if (!rail) return
  const left = rail.scrollLeft
  rail.classList.add('home-workflow-rail--instant')
  rail.scrollLeft = left
  requestAnimationFrame(() => rail.classList.remove('home-workflow-rail--instant'))
}

/** plan g1.2 — left end is 0; right end is scrollWidth − clientWidth. */
function scrollWorkflowToEdge(dir: number) {
  const rail = workflowCardsEl.value
  if (!rail) return
  const max = Math.max(0, rail.scrollWidth - rail.clientWidth)
  const target = dir < 0 ? 0 : max
  workflowEdgeDir = dir
  if (prefersReducedMotion()) {
    rail.classList.add('home-workflow-rail--instant')
    rail.scrollLeft = target
    requestAnimationFrame(() => rail.classList.remove('home-workflow-rail--instant'))
  } else {
    rail.scrollTo({ left: target, behavior: 'smooth' })
  }
}

function onWorkflowNavPointerDown(e: PointerEvent, dir: number) {
  if (e.button != null && e.button !== 0) return
  const el = e.currentTarget as HTMLButtonElement | null
  if (!el || el.disabled) return

  if (workflowEdgeDir != null && workflowEdgeDir !== dir) {
    stopWorkflowSmoothScroll()
  }

  clearWorkflowNavHold()
  const token = String(++workflowNavGestureSeq)
  el.dataset.workflowNavGesture = token
  delete el.dataset.workflowNavBlockClick

  if (typeof el.setPointerCapture === 'function' && Number.isFinite(e.pointerId)) {
    try {
      el.setPointerCapture(e.pointerId)
    } catch {
      /* pointer already released */
    }
  }

  workflowNavHoldTimer = setTimeout(() => {
    workflowNavHoldTimer = null
    if (el.dataset.workflowNavGesture !== token) return
    // plan g1.1 — swallow the click that follows this press so it does not step again
    el.dataset.workflowNavBlockClick = token
    scrollWorkflowToEdge(dir)
  }, WORKFLOW_NAV_HOLD_MS)
}

function releaseWorkflowNavPointer(e: PointerEvent) {
  const el = e.currentTarget as HTMLElement | null
  clearWorkflowNavHold()
  if (!el || !Number.isFinite(e.pointerId) || typeof el.releasePointerCapture !== 'function') return
  try {
    if (typeof el.hasPointerCapture === 'function' && !el.hasPointerCapture(e.pointerId)) return
    el.releasePointerCapture(e.pointerId)
  } catch {
    /* already released */
  }
}

function onWorkflowNavPointerUp(e: PointerEvent) {
  releaseWorkflowNavPointer(e)
}

function onWorkflowNavPointerCancel(e: PointerEvent) {
  releaseWorkflowNavPointer(e)
}

function onWorkflowNavClick(e: MouseEvent, dir: number) {
  const el = e.currentTarget as HTMLButtonElement | null
  if (!el || el.disabled) return
  if (
    el.dataset.workflowNavBlockClick
    && el.dataset.workflowNavBlockClick === el.dataset.workflowNavGesture
  ) {
    delete el.dataset.workflowNavBlockClick
    return
  }
  scrollWorkflowByDir(dir)
}

function onWorkflowWheel(e: WheelEvent) {
  closeWorkflowMenu()
  const rail = workflowCardsEl.value
  if (!rail) return
  if (Math.abs(e.deltaY) > Math.abs(e.deltaX) && !e.shiftKey) return
  const dx = e.shiftKey ? e.deltaY : e.deltaX
  if (!dx) return
  e.preventDefault()
  rail.scrollLeft += dx
}

function bindWorkflowStripObserver() {
  if (typeof ResizeObserver === 'undefined') return
  workflowStripObserver?.disconnect()
  workflowStripObserver = null
  if (!workflowCardsEl.value) return
  workflowStripObserver = new ResizeObserver(() => syncWorkflowNav())
  workflowStripObserver.observe(workflowCardsEl.value)
}

function openFilePicker() {
  fileInput.value?.click()
}

watch(draft, () => nextTick(autoGrow))
watch(showPhTypewriter, () => runPlaceholderTypewriter(), { immediate: true })
watch(placeholderLines, () => {
  if (showPhTypewriter.value) runPlaceholderTypewriter()
})

watch(
  () => homeWorkflows.value.length,
  () => nextTick(() => {
    syncWorkflowNav()
    bindWorkflowStripObserver()
  }),
)

// plan g1.2 — loading true→false with no error: reveal rail on that update (no post-success wait)
watch(loading, (now, prev) => {
  if (prev === true && now === false && !loadError.value) {
    workflowRailRevealed.value = true
  }
})

function onWorkflowEnterAnimationEnd(e: AnimationEvent) {
  if (e.target !== e.currentTarget) return
  syncWorkflowNav()
}

/** Keep the hero's top position stable while switching the mode-specific tail. */
function lockHomeModeTopInset() {
  const content = homeContentEl.value
  const brand = homeBrandBlockEl.value
  if (!content || !brand) return
  const inset =
    brand.getBoundingClientRect().top
    - content.getBoundingClientRect().top
    + content.scrollTop
  if (Number.isFinite(inset) && inset >= 0) homeModeTopInset.value = inset
}

function onHomeResize() {
  homeModeTopInset.value = null
  syncWorkflowNav()
}

watch(homeMode, () => {
  lockHomeModeTopInset()
})

// Attachments intentionally use the existing flexible inset budget so the first
// thumbnail row can fit without introducing a page scrollbar.
watch(
  () => attachments.value.length,
  () => {
    homeModeTopInset.value = null
  },
)

onMounted(() => {
  if (homeMode.value === 'solo') ensureSoloLoaded()
  nextTick(() => {
    autoGrow()
    syncWorkflowNav()
    bindWorkflowStripObserver()
  })
  window.addEventListener('resize', onHomeResize)
  window.visualViewport?.addEventListener('resize', measureMentionAnchor)
  window.visualViewport?.addEventListener('scroll', measureMentionAnchor)
  window.addEventListener('pointerdown', onWindowPointerDown)
  window.addEventListener('keydown', onWindowKeydown)
  window.addEventListener('scroll', closeWorkflowMenu, true)
  measurePopAnchors()
  if (typeof ResizeObserver !== 'undefined' && composerBox.value) {
    popAnchorObserver = new ResizeObserver(measurePopAnchors)
    popAnchorObserver.observe(composerBox.value)
  }
})

onBeforeUnmount(() => {
  popAnchorObserver?.disconnect()
  popAnchorObserver = null
  clearPhTimers()
  clearLongPress()
  clearWorkflowNavHold()
  workflowStripObserver?.disconnect()
  workflowStripObserver = null
  window.removeEventListener('resize', onHomeResize)
  window.visualViewport?.removeEventListener('resize', measureMentionAnchor)
  window.visualViewport?.removeEventListener('scroll', measureMentionAnchor)
  window.removeEventListener('pointerdown', onWindowPointerDown)
  window.removeEventListener('keydown', onWindowKeydown)
  window.removeEventListener('scroll', closeWorkflowMenu, true)
})
</script>

<template>
  <div data-testid="dashboard-view" class="home-shell relative flex h-full min-h-0 flex-col">
    <div
      ref="homeContentEl"
      class="home-shell__content relative z-[1] mx-auto flex w-full max-w-3xl min-h-0 flex-1 flex-col items-center justify-start overflow-x-hidden overflow-y-auto px-4"
      :class="{ 'home-shell__content--mode-locked': homeModeTopInset != null }"
      :style="homeModeTopInset != null ? { '--home-mode-top-inset': `${homeModeTopInset}px` } : undefined"
    >
      <div ref="homeBrandBlockEl" class="home-brand-block" data-testid="home-brand-block">
        <HomeYumeCharacter :attentive="composerFocused" :typing-tick="typingTick" :cheer-tick="cheerTick" />
        <p class="home-hero-copy" data-testid="home-hero-copy">{{ heroCopy }}</p>
      </div>

      <AttachmentDropZone class="home-composer-wrap w-full" :disabled="composerBusy" :accept-reference="dropReference" @files="addFiles">
        <div class="mb-3 flex justify-center">
          <HomeModeSwitch v-model="homeMode" />
        </div>
        <p
          v-if="homeMode === 'solo' && solo.error.value"
          class="mb-2 rounded border border-err/40 bg-err/10 px-3 py-1.5 text-[12px] text-err"
          data-testid="home-solo-error"
          role="alert"
        >
          {{ solo.error.value }}
        </p>
        <p
          v-if="attachNotice"
          class="mb-2 rounded border border-err/40 bg-err/10 px-3 py-1.5 text-[12px] text-err"
          data-testid="home-attach-notice"
          role="alert"
        >
          {{ attachNotice.text }}
        </p>
        <div
          v-if="attachments.length"
          class="mb-2 flex w-full min-w-0 flex-wrap gap-2 pr-1.5 pt-1.5"
          data-testid="home-attach-chips"
        >
          <div v-for="(im, ii) in attachments" :key="ii" class="relative">
            <ChatImageThumb
              v-if="isImageAttachment(im) && im.readState !== 'reading'"
              mode="previewable"
              size="sm"
              thumb-class="rounded"
              :src="imgSrc(im)"
              :label="attachmentDisplayName(im, ii)"
              :alt="attachmentDisplayName(im, ii)"
              test-id="home-draft-image-thumb"
              @preview="openChatImagePreview(imgSrc(im), attachmentDisplayName(im, ii))"
            />
            <ChatFileAttachment v-else :attachment="im" compact data-testid="home-pending-file-chip" />
            <ChatAttachmentDetails v-if="isImageAttachment(im) && im.readState !== 'reading'" :attachment="im" :index="ii" />
            <button
              type="button"
              class="absolute -right-1.5 -top-1.5 flex h-4 w-4 items-center justify-center rounded pending-attach-remove"
              data-testid="home-attach-remove"
              @click.stop="removeAttachment(ii)"
              :aria-label="t('common.attachments.remove', { name: attachmentDisplayName(im, ii) })"
            >
              <Icon name="close" :size="9" />
            </button>
          </div>
        </div>
        <TransitionGroup
          v-if="mentionEnabled && mention.tokens.value.length"
          tag="div"
          name="ref-chip"
          class="mb-2 flex w-full min-w-0 flex-wrap gap-1.5"
          data-testid="home-reference-chips"
        >
          <ReferenceChip
            v-for="(tk, ti) in mention.tokens.value"
            :key="tk.ref.target"
            :reference="tk.ref"
            :default-repo="mentionDefaultRepo"
            removable
            @remove="mention.drop(ti)"
          />
        </TransitionGroup>
        <div ref="composerBox" class="relative w-full">
        <Transition name="ref-pop">
          <ReferencePicker
            v-if="mentionEnabled && mention.trigger.value"
            ref="mentionPicker"
            :placement="mentionPlacement"
            :style="mentionStyle ?? undefined"
            :scope="mentionScope"
            :query="mention.trigger.value.query"
            :taken="mention.targets.value"
            :full="mention.full.value"
            :initial-tab="mention.pickerTab.value"
            @pick="mention.pick"
          />
        </Transition>
        <div
          class="absolute h-0 w-0"
          :style="{ top: `${plusAnchor.top}px`, left: `${plusAnchor.left}px` }"
          data-home-plus
        >
          <ReferencePlusMenu :open="plusOpen" placement="down" test-prefix="home-plus" @upload="plusPickFiles" @reference="plusReference" />
        </div>
        <form
          class="home-composer flex w-full flex-col overflow-hidden border"
          data-testid="home-composer"
          @submit="onComposerSubmit"
        >
          <input
            ref="fileInput"
            type="file"
            multiple
            class="hidden"
            data-testid="home-composer-file"
            @change="onPickFiles"
          />
          <div class="home-composer__field relative px-4 pb-3 pt-4">
            <label class="sr-only" for="home-composer-input">{{ placeholderPrimary }}</label>
            <textarea
              id="home-composer-input"
              ref="textareaRef"
              v-model="draft"
              class="home-composer__input w-full min-w-0 resize-none bg-transparent text-[15px] text-txt outline-none"
              :class="overflowScroll ? 'scroll-area max-h-[200px] overflow-y-auto' : 'overflow-y-hidden'"
              data-testid="home-composer-input"
              rows="3"
              :disabled="composerBusy"
              autocomplete="off"
              @input="onTextInput"
              @scroll="mention.trigger.value && measureMentionAnchor()"
              @keydown="onComposerKeydown"
              @compositionstart="composing = true"
              @compositionend="composing = false; mention.updateTrigger()"
              @paste="onComposerPaste"
              @click="mention.updateTrigger"
              @keyup="onComposerKeyup"
              @focus="onComposerFocus"
              @blur="onComposerBlur"
            />
            <span
              v-if="showPhTypewriter"
              class="home-composer__ph pointer-events-none absolute left-4 top-4 text-[15px] text-txt3"
              data-testid="home-composer-placeholder"
              aria-hidden="true"
            >
              {{ phVisible }}<span
                v-if="phCursor"
                class="home-composer__ph-cursor"
                data-testid="home-composer-ph-cursor"
              />
            </span>
          </div>
          <div class="home-composer__toolbar flex flex-wrap items-center gap-2 border-t px-3 py-2.5">
            <button
              ref="plusButton"
              type="button"
              class="home-composer__plus flex h-8 w-8 shrink-0 items-center justify-center border text-txt2 hover:text-txt disabled:opacity-40"
              :disabled="composerBusy"
              :title="t('pages.clarify.addImage')"
              data-testid="home-composer-plus"
              data-home-plus
              :aria-haspopup="mentionEnabled ? 'menu' : undefined"
              :aria-expanded="mentionEnabled ? plusOpen : undefined"
              @click="onPlus"
            >
              <Icon name="plus" :size="16" />
            </button>
            <Transition name="home-mode-controls" mode="out-in">
              <div v-if="homeMode === 'workflow'" key="workflow" class="home-mode-controls flex min-w-0 flex-wrap items-center gap-2">
                <label class="sr-only" for="home-workflow-select">{{ t('pages.dashboard.pickWorkflow') }}</label>
                <HomeWorkflowSelect
                  :workflows="homeWorkflows"
                  :model-value="selectedId"
                  :disabled="sending"
                  @update:model-value="selectWorkflow"
                  @create="onCreateFromSelect"
                />
                <SoloModelSelect
                  v-if="showLaunchModel"
                  :model-value="launchModelId"
                  :reasoning-effort="launchReasoningEffort"
                  :service-tier="launchServiceTier"
                  :models="launchModelChoices"
                  :disabled="sending"
                  @update:model-value="selectLaunchModel"
                  @update:reasoning-effort="selectLaunchEffort"
                  @update:service-tier="selectLaunchServiceTier"
                />
                <HomePrioritySelect
                  :model-value="launchPriority"
                  :disabled="!homeWorkflows.length || sending"
                  @update:model-value="selectPriority"
                />
              </div>
              <div v-else key="solo" class="home-mode-controls flex min-w-0 flex-wrap items-center gap-2">
                <SoloAgentSelect
                  v-model="soloAgentName"
                  :agents="soloAgents"
                  :loading="solo.loading.value"
                  :disabled="solo.creating.value"
                />
                <SoloProjectSelect
                  v-model="soloProjectIds"
                  :branches="soloBranches"
                  :projects="soloProjects"
                  :loading="solo.loading.value"
                  :disabled="solo.creating.value"
                  @update:branch="solo.setProjectBranch"
                  @create="projectDrawerOpen = true"
                />
                <SoloModelSelect
                  v-model="soloInitialModelId"
                  v-model:reasoning-effort="soloReasoningEffort"
                  v-model:service-tier="soloServiceTier"
                  :models="soloModelChoices"
                  :disabled="solo.creating.value"
                />
              </div>
            </Transition>
            <div class="flex-1" />
            <button
              type="submit"
              class="home-composer__send flex h-8 w-8 shrink-0 items-center justify-center text-base disabled:opacity-[0.28]"
              data-testid="home-composer-send"
              :disabled="composerBusy || !composerCanSend"
              :aria-label="homeMode === 'solo' ? t('pages.solo.home.start') : t('pages.dashboard.send')"
              :title="t('pages.dashboard.sendShortcut')"
            >
              <Icon v-if="composerBusy && homeMode === 'solo'" name="spinner" :size="15" />
              <Icon v-else name="arrow-up" :size="16" />
            </button>
          </div>
        </form>
        </div>
      </AttachmentDropZone>

      <Transition name="home-mode-tail" mode="out-in">
        <HomeSoloPanel
          v-if="homeMode === 'solo'"
          key="solo"
          :projects="soloProjects"
          :project-ids="soloProjectIds"
          @toggle-project="solo.toggleProject"
          @new-project="projectDrawerOpen = true"
        />

        <div v-else key="workflow" class="home-mode-tail home-mode-tail--workflow w-full">
          <div
            v-if="loadError"
            class="mt-6 flex w-full flex-wrap items-center justify-between gap-2 rounded border border-err/40 bg-err/10 px-3 py-2 text-[13px] text-err"
            data-testid="dashboard-load-error"
          >
            <span>{{ t('pages.board.loadFailed') }}</span>
            <button
              type="button"
              class="rounded-md border border-err/40 px-2.5 py-1 text-xs text-err hover:bg-err/10"
              data-testid="dashboard-retry"
              @click="load()"
            >
              {{ t('pages.board.retry') }}
            </button>
          </div>

          <!-- plan g1: wait blank (no loading copy); reveal whole rail+add together on first success -->
          <div
            v-else-if="workflowRailRevealed"
            class="home-workflow-enter home-workflow-enter--ready w-full"
            data-testid="home-workflow-enter"
            @animationend="onWorkflowEnterAnimationEnd"
          >
        <div
          v-if="!homeWorkflows.length && unpublishedHomeWorkflows.length"
          class="mt-10 text-center"
          data-testid="home-workflows-empty"
        >
          <p class="text-sm text-txt3" data-testid="home-workflows-unpublished">
            {{ t('pages.dashboard.unpublishedWorkflows', { name: unpublishedHomeWorkflows[0]!.name }) }}
          </p>
          <button
            type="button"
            class="mt-3 rounded-md border border-line px-3 py-1.5 text-[13px] text-txt2 hover:bg-elevated"
            data-testid="home-go-publish"
            @click="goEditWorkflow(unpublishedHomeWorkflows[0]!.id)"
          >
            {{ t('pages.dashboard.goPublish') }}
          </button>
        </div>

        <div
          class="home-workflow-rail-wrap w-full"
          :class="{
            'mt-10': homeWorkflows.length > 0 || !unpublishedHomeWorkflows.length,
            'mt-4': homeWorkflows.length === 0 && unpublishedHomeWorkflows.length > 0,
            'home-workflow-rail-wrap--has-left': workflowFadeLeft,
            'home-workflow-rail-wrap--has-right': workflowFadeRight,
          }"
          data-testid="home-workflow-rail-wrap"
        >
          <button
            type="button"
            class="home-workflow-nav home-workflow-nav--prev"
            data-testid="home-workflow-scroll-prev"
            :disabled="!workflowCanScrollPrev"
            :aria-label="t('pages.dashboard.scrollLeft')"
            :title="t('pages.dashboard.scrollLeft')"
            @pointerdown="onWorkflowNavPointerDown($event, -1)"
            @pointerup="onWorkflowNavPointerUp"
            @pointercancel="onWorkflowNavPointerCancel"
            @click="onWorkflowNavClick($event, -1)"
            @contextmenu.prevent
          >
            <Icon name="chevron-left" :size="16" />
          </button>
          <div class="home-workflow-fade home-workflow-fade--left" aria-hidden="true" />
          <div class="home-workflow-fade home-workflow-fade--right" aria-hidden="true" />

          <div
            ref="workflowCardsEl"
            class="home-workflow-rail flex w-full gap-3 pb-1"
            :class="{ 'home-workflow-rail--overflow': workflowOverflows }"
            data-testid="home-workflow-cards"
            tabindex="0"
            role="list"
            @scroll.passive="syncWorkflowNav"
            @wheel="onWorkflowWheel"
          >
            <div
              v-for="(p, index) in homeWorkflows"
              :key="p.id"
              tabindex="0"
              role="listitem"
              class="home-shell__card w-48 shrink-0 overflow-hidden rounded-lg border border-line p-0 text-left"
              :class="p.id === selected?.id ? 'home-shell__card--selected' : 'hover:border-line-strong'"
              :data-testid="`home-workflow-card-${p.id}`"
              @click="onWorkflowCardClick(p.id)"
              @keydown.enter.space.prevent="selectWorkflow(p.id)"
              @contextmenu="onWorkflowContextMenu($event, p)"
              @pointerdown="onWorkflowPointerDown($event, p)"
              @pointermove="onWorkflowPointerMove"
              @pointerup="clearLongPress"
              @pointercancel="clearLongPress"
              @pointerleave="clearLongPress"
            >
              <button
                type="button"
                class="home-workflow-more absolute right-2 top-2 z-[1] flex h-7 w-7 items-center justify-center rounded-lg text-txt2"
                :aria-label="t('pages.dashboard.workflowMenu.more')"
                :title="t('pages.dashboard.workflowMenu.more')"
                :data-testid="`home-workflow-more-${p.id}`"
                @click="onWorkflowMore($event, p)"
              >
                <Icon name="more" :size="16" />
              </button>
              <div class="home-shell__card-top flex h-20 items-center justify-center">
                <svg class="home-workflow-art" viewBox="0 0 218 84" aria-hidden="true" focusable="false">
                  <path class="home-workflow-art__link" d="M54 42H87M131 42H164" />
                  <path class="home-workflow-art__beam" d="M54 42H87M131 42H164" />
                  <g class="home-workflow-art__node">
                    <rect class="home-workflow-art__back" x="25" y="30" width="31" height="32" rx="6" />
                    <rect class="home-workflow-art__paper" x="22" y="26" width="32" height="32" rx="6" />
                    <path class="home-workflow-art__detail" d="M30 36h14M30 42h10M30 48h12" />
                  </g>
                  <g class="home-workflow-art__node home-workflow-art__node--middle">
                    <rect class="home-workflow-art__back" x="90" y="25" width="43" height="42" rx="12" />
                    <rect class="home-workflow-art__core" x="87" y="20" width="44" height="44" rx="12" />
                  </g>
                  <g class="home-workflow-art__node home-workflow-art__node--last">
                    <rect class="home-workflow-art__back" x="167" y="30" width="31" height="32" rx="6" />
                    <rect class="home-workflow-art__paper" x="164" y="26" width="32" height="32" rx="6" />
                    <path class="home-workflow-art__detail" d="M172 36h14M172 42h10M172 48h12" />
                  </g>
                </svg>
                <span class="home-workflow-art__mark" aria-hidden="true">
                  <Icon :name="['server', 'artifact', 'workflow'][index % 3]" :size="14" />
                </span>
              </div>
              <div class="px-3 py-2.5">
                <div
                  class="truncate text-[13px] font-medium text-txt"
                  :title="p.name"
                  data-testid="home-workflow-card-name"
                >{{ p.name }}</div>
                <div
                  class="mt-0.5 line-clamp-2 text-[11px] text-txt3"
                  :title="p.description || t('pages.dashboard.cardFallback')"
                >
                  {{ p.description || t('pages.dashboard.cardFallback') }}
                </div>
              </div>
            </div>
            <button
              type="button"
              role="listitem"
              class="home-shell__card home-shell__card--add w-48 shrink-0"
              data-testid="home-new-workflow"
              @click="openCreateBaseline"
              @contextmenu.prevent
              @pointerdown.stop
            >
              <span class="home-shell__card-plus" aria-hidden="true">
                <Icon name="plus" :size="16" />
              </span>
              <span class="home-shell__card-add-label">{{ t('pages.dashboard.create.addCard') }}</span>
            </button>
          </div>

          <button
            type="button"
            class="home-workflow-nav home-workflow-nav--next"
            data-testid="home-workflow-scroll-next"
            :disabled="!workflowCanScrollNext"
            :aria-label="t('pages.dashboard.scrollRight')"
            :title="t('pages.dashboard.scrollRight')"
            @pointerdown="onWorkflowNavPointerDown($event, 1)"
            @pointerup="onWorkflowNavPointerUp"
            @pointercancel="onWorkflowNavPointerCancel"
            @click="onWorkflowNavClick($event, 1)"
            @contextmenu.prevent
          >
            <Icon name="chevron-right" :size="16" />
          </button>
          </div>
        </div>
        </div>
      </Transition>
    </div>

    <ProjectDrawer :open="projectDrawerOpen" @close="projectDrawerOpen = false" @saved="onProjectSaved" />
    <SoloLimitModal :open="soloLimitOpen" @close="soloLimitOpen = false" />

    <Teleport to="body">
      <div
        v-if="workflowMenuOpen && workflowMenuTarget"
        class="home-workflow-menu fixed z-[9999] min-w-[168px] rounded-lg border border-line bg-elevated py-1 shadow-card"
        role="menu"
        data-testid="home-workflow-menu"
        :style="{ left: workflowMenuX + 'px', top: workflowMenuY + 'px' }"
        @pointerdown.stop
        @click.stop
      >
        <button
          type="button"
          class="home-workflow-menu__item"
          role="menuitem"
          data-testid="home-workflow-menu-hide"
          :disabled="hidingWorkflowId === workflowMenuTarget.id"
          @click="hideMenuWorkflow"
        >
          <Icon name="eye-off" :size="14" aria-hidden="true" />
          <span>{{ t('pages.dashboard.workflowMenu.hide') }}</span>
        </button>
        <button
          type="button"
          class="home-workflow-menu__item"
          role="menuitem"
          data-testid="home-workflow-menu-edit"
          @click="editMenuWorkflow"
        >
          <Icon name="edit" :size="14" aria-hidden="true" />
          <span>{{ t('pages.dashboard.workflowMenu.edit') }}</span>
        </button>
      </div>
    </Teleport>

    <HomeCreateBaselineModal
      :open="createBaselineOpen"
      @close="createBaselineOpen = false"
      @created="onBaselineCreated"
    />

    <AppModal
      :open="onboardingGateOpen"
      :title="t('pages.workspace.newWorkflow.agentsRequiredTitle')"
      :width="440"
      close-on-esc
      data-testid="home-onboarding-agents-gate"
      @close="closeOnboardingGate"
    >
      <p class="text-[13px] leading-relaxed text-txt2" data-testid="home-onboarding-agents-gate-body">
        {{ t('pages.workspace.newWorkflow.agentsRequired', { missing: onboardingGateMissing.join(t('pages.onboarding.team.listSep')) }) }}
      </p>
      <template #footer>
        <AppButton variant="ghost" data-testid="home-onboarding-agents-gate-dismiss" @click="closeOnboardingGate">
          {{ t('common.buttons.cancel') }}
        </AppButton>
        <AppButton variant="primary" data-testid="home-onboarding-agents-gate-open" @click="finishOnboardingFromGate">
          {{ t('pages.workspace.newWorkflow.goOnboarding') }}
        </AppButton>
      </template>
    </AppModal>

    <RunLaunchModal
      :open="launchOpen"
      :workflow-id="launchTarget?.id || ''"
      :workflow-name="launchTarget?.name || ''"
      :fields="runFields"
      :run-inputs="runInputs"
      :run-images="runImages"
      :draft-restored="draftRestored"
      :run-title="launchTitle"
      :first-message="launchFirstMessage"
      :initial-priority="launchPriority"
      :launch-model="launchModelForModal"
      published-snapshot
      @close="closeLaunch()"
      @stayed="closeLaunch()"
      @started="onLaunchStarted($event)"
    />

    <ChatImagePreviewModal
      :open="!!imagePreview"
      :src="imagePreview?.src || ''"
      :label="imagePreview?.label || ''"
      test-id-prefix="home-image-preview"
      @close="closeChatImagePreview"
    />
  </div>
</template>

<style scoped>
/* Inherit the app palette so the home canvas and surrounding shell stay continuous. */
.home-shell {
  isolation: isolate;
  --home-shadow: 0 0 0 / 0.18;
  --home-highlight: 255 255 255 / 0.04;
}

html.light .home-shell {
  --home-shadow: 0 0 0 / 0.045;
  --home-highlight: 255 255 255 / 0.9;
}

/* Top and bottom insets shrink before the column scrolls. Top: basis 120px,
   floor 48px. Bottom: basis 40px, floor 0. The 112px of slack absorbs exactly
   one image-chip row (56px thumb + ~36px name/size details + 6px pt-1.5 + 8px
   mb-2 ≈ 111px). A second chip row or the attach notice still scrolls;
   re-check this budget if the chip thumb or details size changes.
   The 520px breakpoint below uses a 4.25rem basis. Its floor is 36px so the
   ear that rises ~30px above the 240×200 crop at float-high plus jump-high
   stays inside this scrolling column. */
.home-shell__content {
  scrollbar-width: none;
}

.home-shell__content::after {
  content: '';
  width: 100%;
  flex: 0 1 40px;
  min-height: 0;
}

.home-shell__content::-webkit-scrollbar {
  display: none;
  width: 0;
  height: 0;
}

.home-shell__content::before {
  content: '';
  width: 100%;
  flex: 0 1 120px;
  min-height: 48px;
}

/* Mode-specific controls and panels can have very different heights. Freeze
   the current inset for that switch so the hero stays anchored in place. */
.home-shell__content.home-shell__content--mode-locked::before {
  flex: 0 0 var(--home-mode-top-inset);
  min-height: var(--home-mode-top-inset);
}

/* brand: fill LOCKED — cropped yume + copy; no wordmark / logo-mark */
.home-brand-block {
  --yume-w: 240px;
  --yume-h: 200px;
  display: flex;
  flex-direction: column;
  align-items: center;
  flex-shrink: 0;
  width: 100%;
}

/* plan g1.3 — whole-sentence unified color/weight; no .em split highlight */
.home-hero-copy {
  margin-top: 6px; /* after crop; optical ~4-6px */
  max-width: 100%;
  font-size: 17px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: rgb(var(--c-txt));
  text-align: center;
  line-height: 1.45;
  overflow-wrap: anywhere;
  word-break: break-word;
  position: relative;
  z-index: 1;
}

/* plan g1.1 — shell/hero composer 16px; overflow+bg+radius same layer */
.home-composer {
  border-color: rgb(var(--c-line));
  background: rgb(var(--c-surface));
  border-radius: 16px;
  overflow: hidden;
  box-shadow:
    inset 0 1px 0 rgb(var(--home-highlight)),
    0 2px 3px rgb(var(--home-shadow)),
    0 10px 28px rgb(var(--home-shadow));
  transition:
    border-color 0.22s ease,
    box-shadow 0.22s ease;
}

.home-composer:hover {
  border-color: rgb(var(--c-line-strong));
}

.home-composer:focus-within {
  border-color: rgb(var(--c-accent) / 0.65);
  box-shadow: 0 0 0 3px rgb(var(--c-accent) / 0.07), 0 6px 22px rgb(var(--home-shadow));
}

.home-composer__toolbar {
  border-color: rgb(var(--c-line) / 0.55);
  background: color-mix(in srgb, rgb(var(--c-base)) 35%, rgb(var(--c-surface)));
}

html.light .home-composer__toolbar {
  background: rgb(var(--c-surface));
}

.home-mode-controls {
  flex: 0 1 auto;
}

.home-mode-controls-enter-active,
.home-mode-controls-leave-active {
  transition: opacity 0.18s ease, transform 0.18s var(--ease-out-expo);
}

.home-mode-controls-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.home-mode-controls-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.home-mode-tail-enter-active,
.home-mode-tail-leave-active {
  transition: opacity 0.24s ease, transform 0.24s var(--ease-out-expo);
}

.home-mode-tail-enter-from {
  opacity: 0;
  transform: translateY(8px);
}

.home-mode-tail-leave-to {
  opacity: 0;
  transform: translateY(-5px);
}

.home-composer__input {
  min-height: 88px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
}

.home-composer__ph {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  word-break: break-word;
  line-height: 1.55;
}

.home-composer__ph-cursor {
  display: inline-block;
  width: 1.5px;
  height: 1.05em;
  margin-left: 1px;
  vertical-align: -2px;
  background: rgb(var(--c-accent));
  animation: home-ph-caret 1s steps(1) infinite;
}

.home-composer__plus {
  border-color: rgb(var(--c-line));
  background: rgb(var(--c-surface));
  border-radius: 8px;
  box-shadow: inset 0 1px 0 rgb(var(--home-highlight)), 0 1px 2px rgb(var(--home-shadow));
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.home-composer__plus:hover:not(:disabled) {
  border-color: rgb(var(--c-line-strong));
  color: rgb(var(--c-txt));
  background: rgb(var(--c-accent) / 0.04);
}

.home-composer__send {
  background: linear-gradient(155deg, rgb(var(--c-accent) / 0.85), rgb(var(--c-accent)));
  color: rgb(var(--c-base));
  border-radius: 8px;
  box-shadow: inset 0 1px 0 rgb(var(--home-highlight)), 0 2px 4px rgb(var(--home-shadow));
  transition: transform 0.16s ease, box-shadow 0.2s ease;
}

.home-composer__send:hover:not(:disabled) {
  transform: translateY(-1px);
}

.home-composer__send:active:not(:disabled) {
  transform: scale(0.96);
}

html.light .home-composer__send {
  background: linear-gradient(155deg, rgb(var(--c-accent) / 0.85), rgb(var(--c-accent)));
  color: #fff;
}

.home-composer__send:disabled {
  background: rgb(var(--c-txt3));
  box-shadow: none;
}

html.light .home-composer__send:disabled {
  background: rgb(var(--c-line-strong));
}

/* Card role 12px; selected = accent inset border */
.home-shell__card {
  position: relative;
  background: rgb(var(--c-surface));
  border-radius: 12px;
  box-shadow: 0 1px 2px rgb(var(--home-shadow));
  transition: transform 0.3s var(--ease-out-expo), border-color 0.22s ease, box-shadow 0.3s ease;
  cursor: pointer;
  user-select: none;
  -webkit-touch-callout: none;
}

.home-shell__card:not(.home-shell__card--add):hover {
  transform: translateY(-2px);
  border-color: rgb(var(--c-accent) / 0.28);
  box-shadow: 0 3px 5px rgb(var(--home-shadow)), 0 9px 18px rgb(var(--home-shadow));
}

.home-shell__card:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / 0.5);
  outline-offset: 2px;
}

.home-shell__card--selected,
.home-shell__card.home-shell__card--selected:hover {
  border-color: rgb(var(--c-accent) / 0.65);
  box-shadow: 0 1px 0 rgb(var(--c-accent) / 0.75), 0 3px 8px rgb(var(--home-shadow));
}

.home-shell__card--add {
  min-height: 148px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  border: 1.5px dashed rgb(var(--c-accent) / 0.45);
  background: linear-gradient(180deg, rgb(var(--c-accent) / 0.08), rgb(var(--c-surface)));
  cursor: pointer;
  user-select: none;
  transition:
    transform 0.2s cubic-bezier(0.16, 1, 0.3, 1),
    box-shadow 0.2s cubic-bezier(0.16, 1, 0.3, 1),
    border-color 0.2s ease;
}
.home-shell__card--add:hover {
  border-color: rgb(var(--c-accent));
  transform: translateY(-3px);
  box-shadow: 0 12px 24px rgb(var(--c-txt) / 0.1);
}
.home-shell__card--add:active {
  transform: translateY(0) scale(0.98);
}
.home-shell__card-plus {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  background: rgb(var(--c-accent));
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: transform 0.24s cubic-bezier(0.16, 1, 0.3, 1);
}
.home-shell__card-plus > svg {
  display: block;
}
.home-shell__card--add:hover .home-shell__card-plus {
  transform: rotate(90deg) scale(1.06);
}
.home-shell__card--add:active .home-shell__card-plus {
  transform: rotate(90deg) scale(0.94);
}
.home-shell__card-add-label {
  font-size: 12px;
  color: rgb(var(--c-accent));
  font-weight: 600;
}

.home-shell__card-top {
  position: relative;
  background: linear-gradient(155deg, rgb(var(--c-surface)), rgb(var(--c-elevated)));
  border-bottom: 1px solid rgb(var(--c-line) / 0.55);
}

.home-shell__card--selected .home-shell__card-top {
  background: linear-gradient(155deg, rgb(var(--c-surface)), rgb(var(--c-accent) / 0.055));
}

.home-workflow-more {
  border: 1px solid rgb(var(--c-line) / 0.65);
  border-radius: 50%;
  background: rgb(var(--c-surface));
  box-shadow: 0 1px 2px rgb(var(--home-shadow));
  transition: background-color 0.18s ease, color 0.18s ease;
}

.home-workflow-more:hover,
.home-workflow-more:focus-visible {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-overlay));
  outline: none;
}

.home-workflow-menu__item {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  border: 0;
  background: transparent;
  padding: 7px 14px;
  color: rgb(var(--c-txt2));
  font-size: 12px;
  text-align: left;
}

.home-workflow-menu__item:hover,
.home-workflow-menu__item:focus-visible {
  color: rgb(var(--c-txt));
  background: rgb(var(--c-overlay));
  outline: none;
}

.home-workflow-menu__item svg {
  flex-shrink: 0;
  color: rgb(var(--c-txt3));
}

html.light .home-shell__card-top {
  background: rgb(var(--c-surface));
}

html.light .home-shell__card--selected .home-shell__card-top {
  background: linear-gradient(155deg, rgb(var(--c-surface)), rgb(var(--c-accent) / 0.055));
}

.home-workflow-art {
  width: 150px;
  height: 58px;
  overflow: visible;
}

.home-workflow-art__link,
.home-workflow-art__beam {
  fill: none;
  stroke: rgb(var(--c-line));
  stroke-width: 1.5;
}

.home-workflow-art__beam {
  stroke: rgb(var(--c-accent));
  stroke-dasharray: 24 110;
  stroke-dashoffset: 30;
  opacity: 0;
}

.home-workflow-art__back {
  fill: rgb(var(--c-line));
  opacity: 0.45;
}

.home-workflow-art__paper,
.home-workflow-art__core {
  fill: rgb(var(--c-surface));
  stroke: rgb(var(--c-line));
  stroke-width: 1;
  filter: drop-shadow(0 2px 2px rgb(var(--home-shadow)));
}

.home-workflow-art__detail {
  fill: none;
  stroke: rgb(var(--c-txt3));
  stroke-width: 1.5;
  stroke-linecap: round;
  opacity: 0.4;
}

.home-workflow-art__mark {
  position: absolute;
  display: grid;
  place-items: center;
  inset: 0;
  color: rgb(var(--c-txt3));
  pointer-events: none;
}

.home-shell__card--selected .home-workflow-art__core {
  fill: rgb(var(--c-accent));
  stroke: rgb(var(--c-accent) / 0.6);
}

.home-shell__card--selected .home-workflow-art__mark {
  color: rgb(var(--c-surface));
}

.home-workflow-art__node,
.home-workflow-art__mark {
  transition: transform 0.45s var(--ease-out-expo), color 0.2s ease;
}

.home-shell__card:hover .home-workflow-art__node,
.home-shell__card:focus-within .home-workflow-art__node {
  transform: translateY(-2px);
}

.home-shell__card:hover .home-workflow-art__node--middle,
.home-shell__card:focus-within .home-workflow-art__node--middle {
  transform: translateY(-5px);
  transition-delay: 0.07s;
}

.home-shell__card:hover .home-workflow-art__node--last,
.home-shell__card:focus-within .home-workflow-art__node--last {
  transition-delay: 0.14s;
}

.home-shell__card:hover .home-workflow-art__mark,
.home-shell__card:focus-within .home-workflow-art__mark {
  transform: translateY(-3px);
  transition-delay: 0.07s;
}

.home-shell__card:hover .home-workflow-art__beam,
.home-shell__card:focus-within .home-workflow-art__beam {
  animation: home-workflow-beam 800ms ease-out 1;
}

@keyframes home-workflow-beam {
  0% { stroke-dashoffset: 30; opacity: 0; }
  15%, 80% { opacity: 0.6; }
  100% { stroke-dashoffset: -115; opacity: 0; }
}

/* g2 — workflow rail: hidden scrollbar + edge arrows (aligned to page.html demo) */
.home-workflow-rail-wrap {
  position: relative;
}

/* plan g1.2 / g1.3 — whole-rail enter: 420ms opacity + translateY, no per-card delay */
.home-workflow-enter {
  opacity: 0;
  transform: translateY(10px);
  pointer-events: none;
}

.home-workflow-enter--ready {
  animation: home-workflow-rail-enter 420ms cubic-bezier(0.16, 1, 0.3, 1) forwards;
  pointer-events: auto;
}

@keyframes home-workflow-rail-enter {
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

.home-workflow-rail {
  justify-content: center;
  overflow-x: auto;
  overflow-y: hidden;
  scroll-behavior: smooth;
  padding: 4px 2px 8px;
  -webkit-overflow-scrolling: touch;
  overscroll-behavior-x: contain;
  scrollbar-width: none;
  -ms-overflow-style: none;
}

.home-workflow-rail--overflow {
  justify-content: flex-start;
}

.home-workflow-rail::-webkit-scrollbar {
  width: 0;
  height: 0;
  display: none;
  background: transparent;
}

.home-workflow-rail--instant {
  scroll-behavior: auto;
}

.home-workflow-nav {
  position: absolute;
  top: 50%;
  transform: translateY(calc(-50% - 4px));
  z-index: 2;
  width: 36px;
  height: 36px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  background: rgb(var(--c-surface));
  box-shadow: inset 0 1px 0 rgb(var(--home-highlight)), 0 3px 10px rgb(var(--home-shadow));
  backdrop-filter: blur(6px);
  color: rgb(var(--c-txt2));
  display: grid;
  place-items: center;
  cursor: pointer;
  padding: 0;
  user-select: none;
  -webkit-user-select: none;
  -webkit-touch-callout: none;
  transition:
    opacity 0.2s ease,
    color 0.15s ease,
    border-color 0.15s ease,
    background-color 0.15s ease;
}

.home-workflow-nav:hover:not(:disabled) {
  color: rgb(var(--c-txt));
  border-color: rgb(var(--c-line-strong));
  background: rgb(var(--c-surface));
}

.home-workflow-nav:disabled {
  opacity: 0;
  pointer-events: none;
}

.home-workflow-nav--prev {
  left: -6px;
}

.home-workflow-nav--next {
  right: -6px;
}

.home-workflow-fade {
  pointer-events: none;
  position: absolute;
  top: 0;
  bottom: 8px;
  width: 28px;
  z-index: 1;
  opacity: 0;
  transition: opacity 0.2s ease;
}

.home-workflow-fade--left {
  left: 0;
  background: linear-gradient(90deg, rgb(var(--c-surface)), transparent);
}

.home-workflow-fade--right {
  right: 0;
  background: linear-gradient(270deg, rgb(var(--c-surface)), transparent);
}

.home-workflow-rail-wrap--has-left .home-workflow-fade--left,
.home-workflow-rail-wrap--has-right .home-workflow-fade--right {
  opacity: 1;
}

@keyframes home-ph-caret {
  0%,
  49% {
    opacity: 1;
  }
  50%,
  100% {
    opacity: 0;
  }
}

/* g1.3 / g2.3 — prefers-reduced-motion */
@media (prefers-reduced-motion: reduce) {
  .home-composer,
  .home-composer__plus,
  .home-mode-controls,
  .home-mode-tail,
  .home-shell__card,
  .home-workflow-more,
  .home-workflow-art__node,
  .home-workflow-art__mark {
    transition: none;
  }

  .home-shell__card:not(.home-shell__card--add):hover,
  .home-shell__card:hover .home-workflow-art__node,
  .home-shell__card:focus-within .home-workflow-art__node,
  .home-shell__card:hover .home-workflow-art__mark,
  .home-shell__card:focus-within .home-workflow-art__mark {
    transform: none;
  }

  .home-shell__card:hover .home-workflow-art__beam,
  .home-shell__card:focus-within .home-workflow-art__beam {
    animation: none;
  }

  .home-composer__ph-cursor {
    animation: none;
    opacity: 1;
  }

  .home-mode-controls-enter-active,
  .home-mode-controls-leave-active,
  .home-mode-tail-enter-active,
  .home-mode-tail-leave-active {
    transition: none;
  }

  .home-workflow-rail {
    scroll-behavior: auto;
  }

  .home-workflow-enter,
  .home-workflow-enter--ready {
    animation: none !important;
    opacity: 1 !important;
    transform: none !important;
    pointer-events: auto;
  }

  .home-shell__card--add,
  .home-shell__card--add:hover,
  .home-shell__card--add:active,
  .home-shell__card--add:hover .home-shell__card-plus,
  .home-shell__card--add:active .home-shell__card-plus {
    transform: none;
  }

  /* Match :hover/:active:not(:disabled) so none wins over the 1px lift and press scale. */
  .home-composer__send,
  .home-composer__send:hover:not(:disabled),
  .home-composer__send:active:not(:disabled) {
    transform: none;
    transition: none;
  }
}

/* fill LOCKED: copy to composer 22px; yume 240x200 */
.home-composer-wrap {
  margin-top: 22px;
}

@media (max-width: 640px) {
  .home-workflow-nav--prev {
    left: 0;
  }

  .home-workflow-nav--next {
    right: 0;
  }
}

@media (max-width: 520px) {
  .home-shell__content::after {
    flex-basis: 2.5rem;
  }

  .home-shell__content::before {
    flex-basis: 4.25rem;
    /* Covers the ~30px ear above the crop when float and jump both peak. */
    min-height: 36px;
  }
}

</style>
