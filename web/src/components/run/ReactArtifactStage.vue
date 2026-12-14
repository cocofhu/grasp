<script setup lang="ts">
import { findGraphNode, isClarifyNode, isPreviewNode, type CapsNode } from '@/lib/shared/clarifyInteractive'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import HtmlPreview from '@/components/ui/HtmlPreview.vue'
import ArtifactPreview from '@/components/run/ArtifactPreview.vue'
import ArtifactVersionSelect from '@/components/ui/ArtifactVersionSelect.vue'
import NovncPreviewPanel from '@/components/run/NovncPreviewPanel.vue'
import AppPreviewPanel from '@/components/run/AppPreviewPanel.vue'
import PublicAppPreviewPanel from '@/components/run/PublicAppPreviewPanel.vue'
import SandboxStageSurface from '@/components/run/SandboxStageSurface.vue'
import SandboxPausedPlaceholder from '@/components/run/SandboxPausedPlaceholder.vue'
import ResourceCardIllustration from '@/components/run/ResourceCardIllustration.vue'
import StageWorkflow from '@/components/run/StageWorkflow.vue'
import { api, type PreviewPort } from '@/lib/api/api'
import { publicGateApi } from '@/lib/inbox/gateShareLink'
import type { PublicPreview } from '@/lib/inbox/gateShareLink'
import { relTime } from '@/lib/shared/format'
import { isAbortError } from '@/lib/run/liveLogRehydrate'
import { useToast } from '@/lib/composables/useToast'
import { useDesktopImage } from '@/lib/composables/useDesktopImage'
import { provideReviewAnnotate, useReviewAnnotate } from '@/lib/inbox/reviewAnnotate'
import { addClarifyAnnotation } from '@/lib/inbox/useClarifyDraft'
import type { AppPreviewPickPayload } from '@/lib/shared/previewPickUrl'
import type { Artifact, ReactAnnotation, Run } from '@/lib/shared/types'
import {
  REACT_STAGE_TAB_GRID,
  REACT_STAGE_TAB_NOVNC,
  clarifyStageRemoteKind,
  artifactFriendlyNameKey,
  artifactKindLabelKey,
  artifactTechnicalDisplayName,
  buildArtifactFingerprintMap,
  buildStageCardThumb,
  clearStageTabUnread,
  closeStagePreviewTab,
  diffArtifactFingerprints,
  findArtifactByName,
  isAutoPinStageNode,
  isVisibleAutoPinArtifact,
  markStageTabUnread,
  openStagePreviewTab,
  previewTabId,
  previewTabName,
  artifactFingerprint,
  canAnnotateStageArtifact,
  expandStageArtifacts,
  isHistoricalStageArtifact,
  isOwnNodeArtifact,
  clearStageOpenState,
  loadStageOpenState,
  parseHistoricalStageArtifact,
  resolveEffectivePreviewPin,
  resolveStageRemoteKind,
  restoreStageOpenState,
  saveStageOpenState,
  shouldActivatePinnedPreview,
  shouldFocusPinnedOrAutoTab,
  stageGridArtifactsForNode,
  wantsTextSummaryThumb,
  type ArtifactFingerprintMap,
  type ReactStageRemoteKind,
  type StageCardThumb,
  type StageTabUnreadKind,
  type ArtifactVersionChoice,
} from '@/lib/run/reactArtifactPreview'
import { useArtifactVersions } from '@/lib/run/useArtifactVersions'
import { registerStageLinks } from '@/lib/run/stageLinks'
import { bootLiveCount } from '@/lib/run/bootRecord'
import { peekConversationDrawer } from '@/lib/chat/conversationDrawer'
import { useArtifactEditor } from '@/lib/run/useArtifactEditor'
import { editReasonKey, isEditableArtifact, resolveRunEditState } from '@/lib/run/artifactEdit'
import type { ArtifactSavedPayload } from '@/lib/run/useArtifactPreview'
import '@/components/run/editor/artifactEditor.css'

const props = withDefaults(
  defineProps<{
    artifacts: Artifact[]
    previewArtifact?: string | null
    runId?: string
    run?: Run | null
    nodeId?: string
    /** Graph node (type + caps snapshot). Fallback: run.nodes lookup by nodeId. */
    node?: CapsNode
    /** When true, ArtifactPreview will not fetch (content already inlined). */
    inlineContent?: boolean
    /** Enable 取点 / 划选 / ⤴ 标注 on the current node's artifacts. */
    annotatable?: boolean
    remoteKind?: ReactStageRemoteKind
    /** Force-hide app / sandbox remote card and tab (artifact-only embed modal). */
    hideAppPreview?: boolean
    token?: string
    /** Public share: the desensitized active preview (null when none). */
    publicPreview?: PublicPreview | null
    publicActive?: boolean
    publicMobile?: boolean
    /** Optional sandbox supplied by a standalone conversation (Solo). */
    sandbox?: { id: number; hasCodeServer?: boolean } | null
    sandboxLoading?: boolean
    /** Solo: the provider paused the sandbox; sandbox tabs show a resume placeholder. */
    sandboxPaused?: boolean
    sandboxWaking?: boolean
    /** Log source for a standalone sandbox without a workflow node. */
    sandboxLogId?: number
    /** Review stage of a non-clarify node: show the app tab once set_preview registers. */
    probeRegisteredPreview?: boolean
    /** Standalone conversations fetch the active preview with their artifacts (null when none). */
    registeredPreview?: PreviewPort | null
    soloSessionId?: string
    /** Logged-in run hosts: allow editing run artifacts from cards and tabs. */
    editable?: boolean
    /** Live conversation busy flag from the host; null when the host has no chat. */
    sessionBusy?: boolean | null
  }>(),
  {
    editable: false,
    sessionBusy: null,
    previewArtifact: '',
    runId: '',
    run: null,
    nodeId: '',
    node: null,
    inlineContent: false,
    annotatable: false,
    hideAppPreview: false,
    token: '',
    publicPreview: null,
    publicActive: true,
    publicMobile: false,
    sandbox: null,
    sandboxLoading: false,
    sandboxPaused: false,
    sandboxWaking: false,
    sandboxLogId: 0,
    probeRegisteredPreview: false,
  },
)

const emit = defineEmits<{
  pick: [payload: AppPreviewPickPayload]
  stagedPick: [payload: AppPreviewPickPayload | null]
  /** Solo: resume a paused sandbox from the stage placeholder. */
  resume: []
}>()

const { t } = useI18n()
const toast = useToast()
const parentAnnotate = useReviewAnnotate()

function stageAnnotation(ann: ReactAnnotation) {
  if (!props.annotatable) return
  if (parentAnnotate) {
    parentAnnotate.annotate(ann)
    return
  }
  if (!props.runId || !props.nodeId) return
  if (addClarifyAnnotation(props.runId, props.nodeId, ann) === 'duplicate') {
    toast.warn(t('pages.reviewComposer.alreadyAdded'))
  }
}

provideReviewAnnotate({
  get enabled() {
    if (!props.annotatable) return false
    if (parentAnnotate) return parentAnnotate.enabled
    return !!props.runId && !!props.nodeId
  },
  annotate: (ann) => stageAnnotation(ann),
})

const initialOpen = restoreStageOpenState(
  loadStageOpenState(props.runId, props.nodeId),
  (props.artifacts || []).map((a) => a.name),
)
/** Default to workflow artifacts grid (no standalone preview chrome Tab). */
const activeTab = ref(initialOpen?.activeTab || REACT_STAGE_TAB_GRID)
type ResourceView = 'home' | 'ide' | 'terminal' | 'browser' | 'computer' | 'log' | 'app'
const resourceView = ref<ResourceView>('home')
const artifactView = ref('home')
function seedDrawerViews(tab: string) {
  if (tab === 'ide' || tab === 'terminal' || tab === 'browser' || tab === 'computer' || tab === 'log') resourceView.value = tab
  else if (tab === REACT_STAGE_TAB_NOVNC) resourceView.value = 'app'
  else {
    const name = previewTabName(tab)
    if (name) artifactView.value = name
  }
}
seedDrawerViews(activeTab.value)
/** True after the user picks a grid tab, card, preview tab, or noVNC — auto-open must not steal focus.
 *  Also set when session open-state restore succeeds so pin auto-activate loses to refresh restore. */
const userMoved = ref(!!initialOpen)
const openNames = ref<string[]>(initialOpen?.openNames || [])
/** Session-local 「新 / 已更新」 marks on non-active preview tabs. */
const tabUnread = ref<Record<string, StageTabUnreadKind>>({})
/** Seeded fingerprint map for clarify auto-pin; null until first observe. */
const autoPinFingerprints = ref<ArtifactFingerprintMap | null>(null)
const summaryThumbs = ref<Record<string, StageCardThumb>>({})
const novncOpen = ref(!!initialOpen?.novncOpen)
const fixedOpen = ref<string[]>([...(initialOpen?.fixedOpen || [])])
const fixedMounted = ref<Record<string, boolean>>({})
/** Split drawer only: the 「新页签」 placeholder tab is open and shows the home cards. */
const newTabOpen = ref(false)
/** Latest chat link to open in a new tab of the sandbox browser; seq repeats the same url. */
const browserOpenRequest = ref<{ url: string; seq: number } | null>(null)
let browserOpenSeq = 0
for (const id of fixedOpen.value) fixedMounted.value[id] = true
const sandboxView = ref<{ id: number; hasCodeServer?: boolean } | null>(null)
const sandboxLoadingState = ref(false)
const sandboxId = computed(() => {
  const id = sandboxView.value?.id
  if (typeof id === 'number' && Number.isFinite(id) && id > 0) return id
  const n = Number(id)
  return Number.isFinite(n) && n > 0 ? n : null
})
/** Desktop image: a 电脑 tab shows the whole desktop in place of the browser tab. */
const { desktopImage } = useDesktopImage(() => sandboxId.value, {
  enabled: () => !props.token,
  refreshKey: () => bootLiveCount(props.runId, props.nodeId),
  onBrowser: () => {
    removeFixed('computer')
    fixedMounted.value = { ...fixedMounted.value, computer: false }
  },
})
let summaryThumbGen = 0
let summaryThumbAbort: AbortController | null = null
const summaryThumbFp: Record<string, string> = {}
const selectedVersionIndex = ref<Record<string, number>>({})
const versions = useArtifactVersions()

const resolvedRemoteKind = computed(() =>
  resolveStageRemoteKind({
    remoteKind: props.remoteKind,
    runId: props.runId,
    nodeId: props.nodeId,
    inlineContent: props.inlineContent,
  }),
)
const stageNode = computed(() => findGraphNode(props.run?.nodes, props.nodeId) || null)
const resolvedNode = computed<CapsNode>(() => props.node || stageNode.value)
const clarifyPreview = computed(() => isClarifyNode(resolvedNode.value) && isPreviewNode(resolvedNode.value))

/** Clarify with set_preview, or a review stage that opts in: silent probe for set_preview registrations. */
const REGISTERED_PREVIEW_POLL_MS = 2500
const previewRegistered = ref(false)
let previewProbeTimer: ReturnType<typeof setInterval> | null = null
let previewProbeAbort: AbortController | null = null
let previewProbeGen = 0
const probesRegisteredPreview = computed(() => clarifyPreview.value || props.probeRegisteredPreview)

function stopRegisteredPreviewProbe() {
  if (previewProbeTimer) {
    clearInterval(previewProbeTimer)
    previewProbeTimer = null
  }
  previewProbeAbort?.abort()
  previewProbeAbort = null
  previewProbeGen++
}

async function pollRegisteredPreview() {
  if (!probesRegisteredPreview.value) return
  const rid = String(props.runId || '').trim()
  const nid = String(props.nodeId || '').trim()
  if (!rid || !nid) {
    previewRegistered.value = false
    return
  }
  previewProbeAbort?.abort()
  const gen = ++previewProbeGen
  previewProbeAbort = new AbortController()
  try {
    const r = await api.nodePreview(rid, nid, { signal: previewProbeAbort.signal })
    if (gen !== previewProbeGen) return
    previewRegistered.value = r.preview != null
  } catch (e) {
    if (gen !== previewProbeGen || isAbortError(e)) return
    // Keep last known registration on transient errors.
  }
}

watch(
  () => `${probesRegisteredPreview.value}|${props.runId}|${props.nodeId}|${props.hideAppPreview}`,
  () => {
    stopRegisteredPreviewProbe()
    previewRegistered.value = false
    if (props.hideAppPreview) return
    if (!probesRegisteredPreview.value) return
    void pollRegisteredPreview()
    previewProbeTimer = setInterval(() => void pollRegisteredPreview(), REGISTERED_PREVIEW_POLL_MS)
  },
  { immediate: true },
)

const effectiveRemoteKind = computed(() => {
  if (props.hideAppPreview) return 'off'
  if (props.registeredPreview) return 'app'
  if (clarifyPreview.value) {
    if (resolvedRemoteKind.value === 'public') return props.publicPreview ? 'public' : 'off'
    return clarifyStageRemoteKind(previewRegistered.value)
  }
  if (props.probeRegisteredPreview && previewRegistered.value && resolvedRemoteKind.value !== 'public') return 'app'
  return resolvedRemoteKind.value
})

const stageArtifacts = computed(() => expandStageArtifacts(props.artifacts, props.run, stageNode.value))
const effectivePin = computed(() =>
  resolveEffectivePreviewPin({
    previewArtifact: props.previewArtifact,
    artifacts: stageArtifacts.value,
    node: resolvedNode.value,
    nodeId: props.nodeId,
  }),
)
const autoPinEnabled = computed(() => isAutoPinStageNode(resolvedNode.value))
const gridArtifacts = computed(() => {
  const artifacts = stageGridArtifactsForNode(
    stageArtifacts.value,
    props.run,
    effectivePin.value,
    resolvedNode.value,
  )
  if (props.registeredPreview === undefined || !effectivePin.value) return artifacts
  const pinned = artifacts.find((a) => a.name === effectivePin.value)
  return pinned ? [pinned, ...artifacts.filter((a) => a !== pinned)] : artifacts
})
const showingNovnc = computed(() => activeTab.value === REACT_STAGE_TAB_NOVNC)
/** Artifact-only embed keeps the grid free of sandbox and app cards. */
const showFixedCards = computed(() => !props.hideAppPreview)
const showAppCard = computed(
  () =>
    showFixedCards.value &&
    (effectiveRemoteKind.value === 'app' || effectiveRemoteKind.value === 'public'),
)
const showGridCards = computed(() => showFixedCards.value || gridArtifacts.value.length > 0)
/** Fixed resources are visible and this run has no workflow artifact cards yet. */
const showNoArtifactHint = computed(
  () => showFixedCards.value && gridArtifacts.value.length === 0,
)
const fixedCards = computed(() => {
  if (!showFixedCards.value) return []
  const cards: { id: string; icon: string; title: string; meta: string }[] = [
    {
      id: 'ide',
      icon: 'stage-ide',
      title: t('pages.reactArtifactStage.fixedIdeTitle'),
      meta: t('pages.reactArtifactStage.fixedIdeMeta'),
    },
    {
      id: 'terminal',
      icon: 'stage-terminal',
      title: t('pages.reactArtifactStage.fixedTerminalTitle'),
      meta: t('pages.reactArtifactStage.fixedTerminalMeta'),
    },
  ]
  if (!desktopImage.value) {
    cards.push({
      id: 'browser',
      icon: 'stage-browser',
      title: t('pages.reactArtifactStage.fixedBrowserTitle'),
      meta: t('pages.reactArtifactStage.novncCardMeta'),
    })
  } else {
    cards.push({
      id: 'computer',
      icon: 'monitor',
      title: t('pages.reactArtifactStage.fixedComputerTitle'),
      meta: t('pages.reactArtifactStage.computerCardMeta'),
    })
  }
  if (showAppCard.value) {
    cards.push({
      id: 'app',
      icon: 'globe',
      title: t('pages.reactArtifactStage.appCardTitle'),
      meta: t('pages.reactArtifactStage.appCardMeta'),
    })
  }
  cards.push({
    id: 'log',
    icon: 'stage-log',
    title: t('pages.reactArtifactStage.fixedLogTitle'),
    meta: t('pages.reactArtifactStage.fixedLogMeta'),
  })
  return cards
})
const fixedTabsBeforeApp = computed(() =>
  (['ide', 'terminal', 'browser', 'computer'] as const).filter(
    (id) => fixedOpen.value.includes(id) && (id === 'computer' ? desktopImage.value : id !== 'browser' || !desktopImage.value),
  ),
)
/** The desktop image's 电脑 tab replaces the browser tab: it shows the same Chromium. */
const browserPanel = computed<'browser' | 'computer'>(() => (desktopImage.value ? 'computer' : 'browser'))
const fixedTabsAfterApp = computed(() =>
  (['log'] as const).filter((id) => fixedOpen.value.includes(id)),
)

function fixedTabLabel(id: string): string {
  if (id === 'ide') return t('pages.reactArtifactStage.fixedIdeTitle')
  if (id === 'terminal') return t('pages.reactArtifactStage.fixedTerminalTitle')
  if (id === 'browser') return t('pages.reactArtifactStage.fixedBrowserTitle')
  if (id === 'computer') return t('pages.reactArtifactStage.fixedComputerTitle')
  if (id === 'log') return t('pages.reactArtifactStage.fixedLogTitle')
  return id
}
function fixedTabIcon(id: string): string {
  if (id === 'ide') return 'stage-ide'
  if (id === 'terminal') return 'stage-terminal'
  if (id === 'browser') return 'stage-browser'
  if (id === 'computer') return 'monitor'
  if (id === 'log') return 'stage-log'
  return 'doc'
}

function artifactAnnotatable(a: Artifact | null): boolean {
  if (!a) return false
  const sel = selectedVersion(a)
  if (sel && !sel.latest) return false
  return canAnnotateStageArtifact(!!props.annotatable, a, props.nodeId)
}

const artifactEditor = useArtifactEditor(() => props.runId)
const stageEditState = computed(() =>
  resolveRunEditState(props.run, props.sessionBusy ?? artifactEditor.sessionBusy.value),
)
const stageEditReason = computed(() =>
  stageEditState.value.editable ? '' : t(editReasonKey(stageEditState.value.reason)),
)
/** Name whose preview should open straight into edit mode (card quick edit). */
const quickEditName = ref('')
const flashChipNames = ref<Record<string, boolean>>({})

function stageArtifactEditable(a: Artifact | null | undefined): boolean {
  if (!props.editable || !a || props.token || !props.runId) return false
  const sel = selectedVersion(a)
  if (sel && !sel.latest) return false
  return isEditableArtifact(a)
}

function tabDirty(name: string): boolean {
  return props.editable && artifactEditor.isDirty(name)
}

/** Leaving a tab or version drops its draft; ask first when it has edits. */
function releaseDraft(name: string): boolean {
  if (!props.editable || !artifactEditor.draft(name)) return true
  if (!artifactEditor.confirmLeave([name])) return false
  artifactEditor.discard(name)
  return true
}

function quickEdit(a: Artifact) {
  if (!stageEditState.value.editable || !stageArtifactEditable(a)) return
  markUserMoved()
  newTabOpen.value = false
  quickEditName.value = a.name
  activatePreview(a.name)
}

watch(
  () => artifactEditor.focusRequest.value?.seq,
  (seq) => {
    const name = artifactEditor.focusRequest.value?.name
    if (!seq || !name || !props.editable) return
    const a = artifactByName(name)
    if (a) quickEdit(a)
  },
)

function onPreviewEditStart(name: string) {
  if (quickEditName.value === name) quickEditName.value = ''
}

function onArtifactSaved(p: ArtifactSavedPayload) {
  if (p.name in selectedVersionIndex.value) {
    const next = { ...selectedVersionIndex.value }
    delete next[p.name]
    selectedVersionIndex.value = next
  }
  const a = artifactByName(p.name)
  if (a?.id) void versions.ensureVersions(a.id, undefined, true)
  if (!p.changed) return
  flashChipNames.value = { ...flashChipNames.value, [p.name]: true }
  setTimeout(() => {
    const next = { ...flashChipNames.value }
    delete next[p.name]
    flashChipNames.value = next
  }, 1300)
}

function cardReadonly(a: Artifact): boolean {
  return props.editable ? !stageArtifactEditable(a) : artifactReadonly(a)
}

function artifactReadonly(a: Artifact): boolean {
  const sel = selectedVersion(a)
  if (sel && !sel.latest) return true
  return !isOwnNodeArtifact(a, props.nodeId) || isHistoricalStageArtifact(a)
}

function artifactTitle(a: Artifact | null | undefined): string {
  if (!a) return ''
  const friendlyKey = artifactFriendlyNameKey(a.name)
  if (friendlyKey) return t(friendlyKey)
  const hist = parseHistoricalStageArtifact(a)
  if (!hist) return a.name
  return a.name.replace(/#iter-\d+$/, '') || a.name
}

function versionChoices(a: Artifact): ArtifactVersionChoice[] {
  return versions.choicesFor(a)
}

function showVersionChip(a: Artifact): boolean {
  return versionChoices(a).length >= 2
}

function selectedVersion(a: Artifact): ArtifactVersionChoice | null {
  const choices = versionChoices(a)
  if (!choices.length) return null
  const picked = selectedVersionIndex.value[a.name]
  return choices.find((c) => c.index === picked) || choices[choices.length - 1]
}

function versionChipLabel(choice: ArtifactVersionChoice): string {
  if (choice.latest) return t('pages.reactArtifactStage.versionChipLatest', { n: choice.index })
  return t('pages.reactArtifactStage.versionChip', { n: choice.index })
}

function currentChipLabel(a: Artifact): string {
  const sel = selectedVersion(a)
  return sel ? versionChipLabel(sel) : ''
}

function resolvedArtifact(a: Artifact | null): Artifact | null {
  if (!a) return null
  return versions.resolveVersionedArtifact(a, selectedVersion(a))
}

async function selectVersion(a: Artifact, choice: ArtifactVersionChoice) {
  if (!choice.available) return
  if (!choice.latest && !releaseDraft(a.name)) return
  if (!choice.latest) {
    try {
      await versions.ensureVersionContent(a.id, choice.revision)
    } catch {
      return
    }
  }
  selectedVersionIndex.value = { ...selectedVersionIndex.value, [a.name]: choice.index }
  activatePreview(a.name)
}

const kindIcon: Record<string, string> = {
  html: 'dashboard',
  json: 'doc',
  markdown: 'doc',
  yaml: 'doc',
  image: 'artifact',
  text: 'doc',
}

function metaLine(a: Artifact): string {
  return t('pages.reactArtifactStage.metaNameKindTime', {
    name: artifactTechnicalDisplayName(a.name),
    kind: t(artifactKindLabelKey(a.kind)),
    time: relTime(a.updatedAt || a.createdAt),
  })
}

function textThumb(a: Artifact): { title: string; summary: string } | null {
  const thumb = summaryThumbs.value[a.id]
  return thumb?.kind === 'text' ? thumb : null
}

function htmlThumbContent(a: Artifact): string | null {
  const thumb = summaryThumbs.value[a.id]
  return thumb?.kind === 'html' ? thumb.html : null
}

function persistOpenState() {
  saveStageOpenState(props.runId, props.nodeId, {
    openNames: openNames.value,
    activeTab: activeTab.value,
    novncOpen: novncOpen.value,
    fixedOpen: fixedOpen.value,
  })
}

function applyRestoredOpenState(runId: string, nodeId: string, names: string[]) {
  const restored = restoreStageOpenState(loadStageOpenState(runId, nodeId), names)
  if (!restored) return false
  openNames.value = restored.openNames
  activeTab.value = restored.activeTab
  novncOpen.value = restored.novncOpen
  fixedOpen.value = [...(restored.fixedOpen || [])]
  const mounted = { ...fixedMounted.value }
  for (const id of fixedOpen.value) mounted[id] = true
  fixedMounted.value = mounted
  userMoved.value = true
  return true
}

function artifactByName(name: string): Artifact | null {
  return findArtifactByName(stageArtifacts.value, name)
}

function markUserMoved() {
  userMoved.value = true
}

function activatePreview(name: string) {
  const art = findArtifactByName(stageArtifacts.value, name)
  if (!art) return
  openNames.value = openStagePreviewTab(openNames.value, art.name)
  artifactView.value = art.name
  if (splitActive.value && drawerMode.value === 'resources') return
  activeTab.value = previewTabId(art.name)
  tabUnread.value = clearStageTabUnread(tabUnread.value, art.name)
}

function ensurePreviewTab(name: string, unread?: StageTabUnreadKind) {
  const art = findArtifactByName(stageArtifacts.value, name)
  if (!art) return
  openNames.value = openStagePreviewTab(openNames.value, art.name)
  if (unread && previewTabName(activeTab.value) !== art.name) {
    tabUnread.value = markStageTabUnread(tabUnread.value, art.name, unread)
  }
}

function openArtifact(a: Artifact) {
  markUserMoved()
  // Picking a card from the new tab's home replaces the 「新页签」 placeholder.
  newTabOpen.value = false
  activatePreview(a.name)
}

function selectGridTab() {
  markUserMoved()
  activeTab.value = REACT_STAGE_TAB_GRID
}

/** Split drawer: open a blank 「新页签」 next to the existing tabs and show the home cards in it. */
function openNewTab() {
  markUserMoved()
  newTabOpen.value = true
  activeTab.value = REACT_STAGE_TAB_GRID
}

function closeNewTab() {
  markUserMoved()
  newTabOpen.value = false
  const ids = splitModeTabIds()
  activeTab.value = ids[ids.length - 1] ?? REACT_STAGE_TAB_GRID
}

/** Open tabs of the current split drawer mode, in display order. */
function splitModeTabIds(): string[] {
  if (drawerMode.value === 'artifacts') return openNames.value.map((n) => previewTabId(n))
  if (drawerMode.value !== 'resources') return []
  const ids: string[] = [...fixedTabsBeforeApp.value]
  if (novncOpen.value && showAppCard.value) ids.push(REACT_STAGE_TAB_NOVNC)
  return [...ids, ...fixedTabsAfterApp.value]
}

/** Split drawer close: move to a neighbor tab of the same mode, else back home. */
function closeSplitTab(closedId: string, before: string[]) {
  const wasActive = activeTab.value === closedId
  if (wasActive) activeTab.value = neighborTab(closedId, before)
}

function selectPreviewTab(name: string) {
  markUserMoved()
  activeTab.value = previewTabId(name)
  tabUnread.value = clearStageTabUnread(tabUnread.value, name)
}

function tabUnreadKind(name: string): StageTabUnreadKind | null {
  return tabUnread.value[name] || null
}

const FIXED_PANEL_IDS = ['ide', 'terminal', 'browser', 'computer', 'log'] as const
type FixedPanelId = (typeof FIXED_PANEL_IDS)[number]

function isFixedPanel(id: string): id is FixedPanelId {
  return (FIXED_PANEL_IDS as readonly string[]).includes(id)
}

function closableTabIds(opts?: { includeApp?: boolean; names?: string[] }): string[] {
  const names = opts?.names || openNames.value
  const ids = names.map((n) => previewTabId(n))
  for (const id of ['ide', 'terminal', 'browser', 'computer'] as const) {
    if (fixedOpen.value.includes(id)) ids.push(id)
  }
  if (opts?.includeApp || (novncOpen.value && showAppCard.value)) ids.push(REACT_STAGE_TAB_NOVNC)
  if (fixedOpen.value.includes('log')) ids.push('log')
  return ids
}

function neighborTab(closedId: string, ids: string[]): string {
  const remaining = ids.filter((id) => id !== closedId)
  if (!remaining.length) return REACT_STAGE_TAB_GRID
  const i = ids.indexOf(closedId)
  if (i < 0) return remaining[remaining.length - 1]
  return remaining[Math.min(Math.max(i, 0), remaining.length - 1)] ?? REACT_STAGE_TAB_GRID
}

function closePreview(name: string) {
  if (!releaseDraft(name)) return
  markUserMoved()
  if (splitActive.value) {
    const before = splitModeTabIds()
    openNames.value = closeStagePreviewTab(openNames.value, name)
    closeSplitTab(previewTabId(name), before)
    return
  }
  const closedId = previewTabId(name)
  const before = closableTabIds()
  const wasActive = previewTabName(activeTab.value) === name
  openNames.value = closeStagePreviewTab(openNames.value, name)
  if (wasActive) activeTab.value = neighborTab(closedId, before)
}

function openFixed(id: FixedPanelId) {
  markUserMoved()
  fixedMounted.value = { ...fixedMounted.value, [id]: true }
  if (!fixedOpen.value.includes(id)) fixedOpen.value = [...fixedOpen.value, id]
  activeTab.value = id
}

function openAppTab() {
  if (!showAppCard.value) return
  markUserMoved()
  novncOpen.value = true
  activeTab.value = REACT_STAGE_TAB_NOVNC
}

function onFixedCard(id: string) {
  newTabOpen.value = false
  if (id === 'app') {
    openAppTab()
    return
  }
  if (isFixedPanel(id)) openFixed(id)
}

function selectFixedTab(id: string) {
  markUserMoved()
  activeTab.value = id
}

function selectNovncTab() {
  markUserMoved()
  activeTab.value = REACT_STAGE_TAB_NOVNC
}

function closeFixed(id: string) {
  if (!isFixedPanel(id)) return
  markUserMoved()
  removeFixed(id)
}

watch(desktopImage, (desktop) => {
  if (!desktop) return
  const wasActive = activeTab.value === 'browser'
  if (!wasActive && !fixedOpen.value.includes('browser')) return
  fixedOpen.value = [...new Set([...fixedOpen.value.filter((x) => x !== 'browser'), 'computer'])]
  fixedMounted.value = { ...fixedMounted.value, browser: false, computer: true }
  if (wasActive) activeTab.value = 'computer'
})

function removeFixed(id: FixedPanelId) {
  if (!fixedOpen.value.includes(id)) return
  if (splitActive.value) {
    const before = splitModeTabIds()
    fixedOpen.value = fixedOpen.value.filter((x) => x !== id)
    closeSplitTab(id, before)
    return
  }
  const before = closableTabIds()
  const wasActive = activeTab.value === id
  fixedOpen.value = fixedOpen.value.filter((x) => x !== id)
  if (wasActive) activeTab.value = neighborTab(id, before)
}

function closeNovnc() {
  markUserMoved()
  if (splitActive.value) {
    const before = splitModeTabIds()
    novncOpen.value = false
    closeSplitTab(REACT_STAGE_TAB_NOVNC, before)
    return
  }
  const before = closableTabIds({ includeApp: true })
  const wasActive = activeTab.value === REACT_STAGE_TAB_NOVNC
  novncOpen.value = false
  if (wasActive) activeTab.value = neighborTab(REACT_STAGE_TAB_NOVNC, before)
}

function resetSplitHome() {
  newTabOpen.value = false
  openNames.value = []
  activeTab.value = REACT_STAGE_TAB_GRID
  novncOpen.value = false
  fixedOpen.value = []
  fixedMounted.value = {}
  userMoved.value = false
  tabUnread.value = {}
  resourceView.value = 'home'
  artifactView.value = 'home'
  autoPinFingerprints.value = null
}

function syncDrawerMode(next: 'resources' | 'artifacts') {
  newTabOpen.value = false
  if (next === 'resources') {
    const view = resourceView.value
    if (view === 'home' || (view === 'app' && !showAppCard.value)) {
      resourceView.value = 'home'
      activeTab.value = REACT_STAGE_TAB_GRID
      return
    }
    if (view === 'app') {
      novncOpen.value = true
      activeTab.value = REACT_STAGE_TAB_NOVNC
      return
    }
    fixedMounted.value = { ...fixedMounted.value, [view]: true }
    if (!fixedOpen.value.includes(view)) fixedOpen.value = [...fixedOpen.value, view]
    activeTab.value = view
    return
  }
  const name = artifactView.value
  if (!name || name === 'home' || !artifactByName(name)) {
    artifactView.value = 'home'
    activeTab.value = REACT_STAGE_TAB_GRID
    return
  }
  activatePreview(name)
}

function onRemotePick(payload: AppPreviewPickPayload) {
  emit('pick', payload)
}

const showingGrid = computed(() => activeTab.value === REACT_STAGE_TAB_GRID)
const activePreviewName = computed(() => previewTabName(activeTab.value))
const drawer = computed(() => peekConversationDrawer(props.runId))
const splitActive = computed(() => !!drawer.value?.split && !props.hideAppPreview)
const drawerMode = computed(() => (splitActive.value ? drawer.value?.mode ?? null : null))
const showResourceCards = computed(() => showFixedCards.value && (!splitActive.value || drawerMode.value === 'resources'))
const showArtifactCards = computed(() => !splitActive.value || drawerMode.value === 'artifacts')
const showWorkflow = computed(
  () => splitActive.value && drawerMode.value === 'artifacts' && showingGrid.value && (props.run?.nodes?.length || 0) > 0,
)
const showSplitArtifactEmpty = computed(
  () => splitActive.value && drawerMode.value === 'artifacts' && showingGrid.value && gridArtifacts.value.length === 0,
)
const showNewTab = computed(() => splitActive.value && newTabOpen.value)
const showStageTabs = computed(
  () => !splitActive.value || activeTab.value !== REACT_STAGE_TAB_GRID || newTabOpen.value,
)
const displayedPreviewNames = computed(() => {
  if (!splitActive.value) return openNames.value
  return drawerMode.value === 'artifacts' ? openNames.value : []
})
const displayedFixedBefore = computed(() => {
  if (!splitActive.value) return fixedTabsBeforeApp.value
  return drawerMode.value === 'resources' ? fixedTabsBeforeApp.value : []
})
const displayedNovnc = computed(() => {
  if (!novncOpen.value || !showAppCard.value) return false
  if (!splitActive.value) return true
  return drawerMode.value === 'resources'
})
const displayedFixedAfter = computed(() => {
  if (!splitActive.value) return fixedTabsAfterApp.value
  return drawerMode.value === 'resources' ? fixedTabsAfterApp.value : []
})

watch(
  () => {
    const arts = stageArtifacts.value
    return [effectivePin.value, arts.map((a) => a.name)] as const
  },
  ([pin, names], prev) => {
    const nameSet = new Set(names)
    const kept = openNames.value.filter((n) => nameSet.has(n))
    if (kept.length !== openNames.value.length) {
      const gone = openNames.value.find((n) => !nameSet.has(n))
      if (gone && previewTabName(activeTab.value) === gone) {
        const before = closableTabIds({ names: openNames.value })
        activeTab.value = neighborTab(previewTabId(gone), before)
      }
      openNames.value = kept
      const nextUnread = { ...tabUnread.value }
      for (const key of Object.keys(nextUnread)) {
        if (!nameSet.has(key)) delete nextUnread[key]
      }
      tabUnread.value = nextUnread
    }
    const pinName = String(pin || '').trim()
    if (!pinName || !nameSet.has(pinName)) return
    // Detect pin/appearance events without letting userMoved suppress the signal.
    const pinEvent = shouldActivatePinnedPreview(
      pinName,
      names,
      prev?.[0],
      prev?.[1] !== undefined ? [...prev[1]] : undefined,
      false,
    )
    if (!pinEvent) return
    // Keep split homes in place. Standalone explicit pins can open inside an
    // already visible artifact drawer.
    if (splitActive.value && (props.registeredPreview === undefined || drawerMode.value !== 'artifacts')) return
    const canFocus = shouldFocusPinnedOrAutoTab({
      userMoved: userMoved.value,
      activeTab: activeTab.value,
    })
    if (canFocus) {
      activatePreview(pinName)
      return
    }
    // Mid-session only: never re-open a restored-closed pin on first paint.
    if (prev !== undefined) {
      ensurePreviewTab(pinName, 'new')
    }
  },
  { immediate: true },
)

/** Clarify: auto-pin visible own-node artifacts on create/overwrite. */
watch(
  () => {
    if (!autoPinEnabled.value) return 'off'
    const own = String(props.nodeId || '').trim()
    const fps = stageArtifacts.value
      .filter(
        (a) =>
          isVisibleAutoPinArtifact(a, stageArtifacts.value, props.run) &&
          isOwnNodeArtifact(a, own || undefined),
      )
      .map((a) => `${a.name}\0${artifactFingerprint(a)}`)
      .join('\n')
    return `${props.runId}\0${props.nodeId}\0${fps}`
  },
  (key, prevKey) => {
    if (!autoPinEnabled.value) {
      autoPinFingerprints.value = null
      return
    }
    const own = String(props.nodeId || '').trim()
    const visible = stageArtifacts.value.filter(
      (a) =>
        isVisibleAutoPinArtifact(a, stageArtifacts.value, props.run) &&
        isOwnNodeArtifact(a, own || undefined),
    )
    const nextMap = buildArtifactFingerprintMap(visible)
    const scope = key.split('\0').slice(0, 2).join('\0')
    const prevScope = prevKey ? prevKey.split('\0').slice(0, 2).join('\0') : ''
    const prevMap = autoPinFingerprints.value
    autoPinFingerprints.value = nextMap
    // First observation or run/node switch: seed only (do not open every existing product).
    if (!prevMap || scope !== prevScope) return
    const { created, updated } = diffArtifactFingerprints(prevMap, nextMap)
    if (!created.length && !updated.length) return
    if (splitActive.value) return

    const pinName = String(effectivePin.value || '').trim()
    const changed = [...created, ...updated]
    for (const name of created) {
      ensurePreviewTab(name, 'new')
    }
    for (const name of updated) {
      ensurePreviewTab(name, 'updated')
    }

    const canFocus = shouldFocusPinnedOrAutoTab({
      userMoved: userMoved.value,
      activeTab: activeTab.value,
      onlyIdle: true,
    })
    if (!canFocus) return
    // Prefer explicit set_artifact_preview pin when it is among this batch.
    const focusName =
      (pinName && changed.includes(pinName) ? pinName : '') ||
      changed[changed.length - 1] ||
      ''
    if (focusName) activatePreview(focusName)
  },
  { immediate: true },
)

watch(
  () =>
    !showArtifactCards.value ? null : gridArtifacts.value
      .filter((a) => a.kind === 'html' || a.kind === 'json' || wantsTextSummaryThumb(a))
      .map((a) => artifactFingerprint(a))
      .join('|'),
  async (fingerprint) => {
    const gen = ++summaryThumbGen
    summaryThumbAbort?.abort()
    if (fingerprint === null) return
    const ac = new AbortController()
    summaryThumbAbort = ac
    const thumbArts = gridArtifacts.value.filter(
      (a) => a.kind === 'html' || a.kind === 'json' || wantsTextSummaryThumb(a),
    )
    const next: Record<string, StageCardThumb> = {}
    for (const a of thumbArts) {
      const fp = artifactFingerprint(a)
      let content: string | undefined
      if (typeof a.content === 'string') {
        content = a.content
        summaryThumbFp[a.id] = fp
      } else if (props.inlineContent) {
        continue
      } else if (summaryThumbFp[a.id] === fp && summaryThumbs.value[a.id] !== undefined) {
        next[a.id] = summaryThumbs.value[a.id]
        continue
      } else {
        try {
          const full = props.token
            ? await publicGateApi.artifactContent(props.token, a.name, ac.signal)
            : await api.artifactContent(a.id, { signal: ac.signal })
          if (gen !== summaryThumbGen) return
          content = full.content ?? ''
          summaryThumbFp[a.id] = fp
        } catch (e) {
          if (isAbortError(e) || gen !== summaryThumbGen) return
          if (summaryThumbs.value[a.id] !== undefined) next[a.id] = summaryThumbs.value[a.id]
          continue
        }
      }
      const thumb = buildStageCardThumb(a, content)
      if (thumb) next[a.id] = thumb
    }
    if (gen !== summaryThumbGen) return
    for (const id of Object.keys(summaryThumbFp)) {
      if (!thumbArts.some((a) => a.id === id)) delete summaryThumbFp[id]
    }
    summaryThumbs.value = next
  },
  { immediate: true },
)

watch(
  [openNames, activeTab, novncOpen, fixedOpen, () => props.runId, () => props.nodeId],
  () => {
    persistOpenState()
  },
  { deep: true },
)

watch(
  () => `${props.runId}|${props.nodeId}`,
  (key, prev) => {
    if (!prev || key === prev) return
    if (splitActive.value) {
      const [oldRun, oldNode] = prev.split('|')
      clearStageOpenState(oldRun, oldNode)
      clearStageOpenState(props.runId, props.nodeId)
      resetSplitHome()
      return
    }
    const rid = String(props.runId || '').trim()
    const nid = String(props.nodeId || '').trim()
    if (!rid || !nid) {
      openNames.value = []
      activeTab.value = REACT_STAGE_TAB_GRID
      novncOpen.value = false
      fixedOpen.value = []
      fixedMounted.value = {}
      userMoved.value = false
      tabUnread.value = {}
      autoPinFingerprints.value = null
      return
    }
    if (
      !applyRestoredOpenState(
        rid,
        nid,
        stageArtifacts.value.map((a) => a.name),
      )
    ) {
      openNames.value = []
      activeTab.value = REACT_STAGE_TAB_GRID
      novncOpen.value = false
      fixedOpen.value = []
      fixedMounted.value = {}
      userMoved.value = false
      tabUnread.value = {}
    }
    autoPinFingerprints.value = null
  },
)

watch(
  () => effectiveRemoteKind.value,
  (kind) => {
    if (kind !== 'app' && kind !== 'public') {
      if (!novncOpen.value) return
      const before = closableTabIds({ includeApp: true })
      const wasActive = activeTab.value === REACT_STAGE_TAB_NOVNC
      novncOpen.value = false
      if (wasActive) {
        activeTab.value = splitActive.value ? REACT_STAGE_TAB_GRID : neighborTab(REACT_STAGE_TAB_NOVNC, before)
      }
      return
    }
    // Split drawer opens the app tab only from its card.
    if (splitActive.value) return
    // Show the app tab once a preview is registered; never steal focus after the user moved.
    novncOpen.value = true
    if (userMoved.value) return
    if (activeTab.value === REACT_STAGE_TAB_GRID) {
      activeTab.value = REACT_STAGE_TAB_NOVNC
    }
  },
  { immediate: true },
)

watch(activeTab, (tab) => {
  if (!splitActive.value) return
  if (tab === 'ide' || tab === 'terminal' || tab === 'browser' || tab === 'computer' || tab === 'log') {
    resourceView.value = tab
    return
  }
  if (tab === REACT_STAGE_TAB_NOVNC) {
    resourceView.value = 'app'
    return
  }
  const name = previewTabName(tab)
  if (name) {
    artifactView.value = name
    return
  }
  if (tab !== REACT_STAGE_TAB_GRID) return
  if (drawerMode.value === 'resources') resourceView.value = 'home'
  else if (drawerMode.value === 'artifacts') artifactView.value = 'home'
})
watch(drawerMode, (mode, prev) => {
  if (!splitActive.value || !mode || mode === prev) return
  syncDrawerMode(mode)
})
watch(
  () => drawer.value?.resetEpoch ?? 0,
  (epoch, prev) => {
    if (!splitActive.value || prev == null || epoch === prev) return
    clearStageOpenState(props.runId, props.nodeId)
    resetSplitHome()
  },
)
onMounted(() => {
  const mode = drawerMode.value
  if (splitActive.value && (mode === 'resources' || mode === 'artifacts')) syncDrawerMode(mode)
})

let sandboxGen = 0
watch(
  () => `${props.runId}|${props.nodeId}|${props.hideAppPreview ? 1 : 0}|${props.sandbox?.id || 0}|${props.sandbox?.hasCodeServer ? 1 : 0}|${props.sandboxLoading ? 1 : 0}`,
  async () => {
    const gen = ++sandboxGen
    sandboxView.value = null
    sandboxLoadingState.value = !!props.sandboxLoading
    if (props.hideAppPreview) {
      sandboxLoadingState.value = false
      return
    }
    if (props.sandbox) {
      sandboxView.value = props.sandbox
      sandboxLoadingState.value = false
      return
    }
    if (props.registeredPreview !== undefined) return
    const rid = String(props.runId || '').trim()
    const nid = String(props.nodeId || '').trim()
    if (!rid || !nid) return
    sandboxLoadingState.value = true
    try {
      const sbx = await api.getRunNodeSandbox(rid, nid)
      if (gen !== sandboxGen) return
      // null is confirmed absence: leave the stage empty, do not open a desktop.
      sandboxView.value = sbx
    } catch (e) {
      if (gen !== sandboxGen || isAbortError(e)) return
      sandboxView.value = null
    } finally {
      if (gen === sandboxGen) sandboxLoadingState.value = false
    }
  },
  { immediate: true },
)

// A workflow node sandbox can be rebuilt without any push to this page. Re-resolve
// it quietly on chat turns, lost connections and while a sandbox tab has none.
const SANDBOX_BUSY_REFRESH_MS = 3_000
const SANDBOX_POLL_MS = 5_000
const SANDBOX_POLL_LIMIT_MS = 120_000
const SANDBOX_TABS = new Set(['ide', 'terminal', 'browser', 'computer', 'log'])
const nodeSandboxRefreshable = computed(
  () =>
    !props.hideAppPreview &&
    !props.sandbox &&
    props.registeredPreview === undefined &&
    !!String(props.runId || '').trim() &&
    !!String(props.nodeId || '').trim(),
)
let nodeSandboxRefreshing = false
async function refreshNodeSandbox() {
  if (!nodeSandboxRefreshable.value || sandboxLoadingState.value || nodeSandboxRefreshing) return
  const gen = sandboxGen
  const rid = String(props.runId).trim()
  const nid = String(props.nodeId).trim()
  nodeSandboxRefreshing = true
  try {
    const sbx = await api.getRunNodeSandbox(rid, nid)
    if (gen !== sandboxGen) return
    const cur = sandboxView.value
    if ((cur?.id || 0) !== (sbx?.id || 0) || !!cur?.hasCodeServer !== !!sbx?.hasCodeServer) sandboxView.value = sbx
  } catch {
    // Keep the current sandbox; the next trigger reads again.
  } finally {
    nodeSandboxRefreshing = false
  }
}

const stageSessionBusy = computed(() => !!(props.sessionBusy ?? artifactEditor.sessionBusy.value))
let busyRefreshTimer: ReturnType<typeof setTimeout> | undefined
watch(stageSessionBusy, (busy) => {
  if (busyRefreshTimer) clearTimeout(busyRefreshTimer)
  busyRefreshTimer = undefined
  if (!nodeSandboxRefreshable.value) return
  if (!busy) {
    void refreshNodeSandbox()
    return
  }
  busyRefreshTimer = setTimeout(() => {
    busyRefreshTimer = undefined
    void refreshNodeSandbox()
  }, SANDBOX_BUSY_REFRESH_MS)
})

function onSandboxLost() {
  void refreshNodeSandbox()
}

const sandboxPollWanted = computed(
  () => nodeSandboxRefreshable.value && SANDBOX_TABS.has(activeTab.value) && !sandboxView.value && !sandboxLoadingState.value,
)
let sandboxPollTimer: ReturnType<typeof setInterval> | undefined
function stopSandboxPoll() {
  if (sandboxPollTimer) clearInterval(sandboxPollTimer)
  sandboxPollTimer = undefined
}
watch(sandboxPollWanted, (wanted) => {
  stopSandboxPoll()
  if (!wanted) return
  const started = Date.now()
  sandboxPollTimer = setInterval(() => {
    if (Date.now() - started > SANDBOX_POLL_LIMIT_MS) {
      stopSandboxPoll()
      return
    }
    if (document.visibilityState !== 'visible') return
    void refreshNodeSandbox()
  }, SANDBOX_POLL_MS)
}, { immediate: true })
function onStageVisibility() {
  if (document.visibilityState === 'visible' && sandboxPollWanted.value) void refreshNodeSandbox()
}
onMounted(() => document.addEventListener('visibilitychange', onStageVisibility))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', onStageVisibility)
  stopSandboxPoll()
  if (busyRefreshTimer) clearTimeout(busyRefreshTimer)
})

// A split drawer stays mounted while hidden. Avoid a request per artifact
// until its cards are opened, and reuse the list across drawer toggles.
let loadedRevisions = ''
watch(
  () => showArtifactCards.value ? stageArtifacts.value.map((a) => `${a.id}:${a.revision ?? ''}`).join('|') : null,
  (revisions) => {
    if (revisions === null || revisions === loadedRevisions) return
    loadedRevisions = revisions
    for (const a of stageArtifacts.value) {
      if (a.id) void versions.ensureVersions(a.id, undefined, true)
    }
  },
  { immediate: true },
)

watch(
  () =>
    stageArtifacts.value
      .map((a) => `${a.name}:${versionChoices(a).map((c) => `${c.index}:${c.available ? '1' : '0'}`).join(',')}`)
      .join('|'),
  () => {
    const next = { ...selectedVersionIndex.value }
    let changed = false
    for (const a of stageArtifacts.value) {
      const choices = versionChoices(a)
      if (choices.length < 2) continue
      const current = next[a.name]
      if (!choices.some((c) => c.index === current && c.available)) {
        next[a.name] = choices[choices.length - 1].index
        changed = true
      }
    }
    if (changed) selectedVersionIndex.value = next
  },
)

watch(
  () => props.runId,
  (runId, _, onCleanup) => {
    if (!runId) return
    onCleanup(
      registerStageLinks(runId, {
        hasArtifact: (name) => !!artifactByName(name),
        openArtifact: (name) => {
          markUserMoved()
          activatePreview(name)
        },
        canOpenPreview: () => showAppCard.value || effectiveRemoteKind.value === 'sandbox',
        openPreview: () => {
          if (showAppCard.value) {
            openAppTab()
            return
          }
          if (effectiveRemoteKind.value === 'sandbox') openFixed(browserPanel.value)
        },
        openUrl: (url) => {
          if (!showFixedCards.value || (!sandboxId.value && !sandboxLoadingState.value)) return false
          openFixed(browserPanel.value)
          browserOpenRequest.value = { url, seq: ++browserOpenSeq }
          return true
        },
      }),
    )
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  stopRegisteredPreviewProbe()
  summaryThumbGen++
  summaryThumbAbort?.abort()
})
</script>

<template>
  <div class="artifact-stage-surface flex h-full min-h-0 flex-col bg-base" data-testid="react-artifact-stage" :data-drawer-mode="splitActive ? (drawerMode || 'closed') : undefined">
    <div
      v-show="showStageTabs"
      class="artifact-stage-tabs flex shrink-0 items-center gap-1.5 overflow-x-auto border-b border-line px-3 py-2 max-md:px-1.5 max-md:py-1"
      data-testid="react-artifact-tabs"
      role="tablist"
    >
      <button
        v-if="!splitActive"
        type="button"
        role="tab"
        class="inline-flex max-w-[220px] items-center gap-2 rounded-lg px-3 py-1.5 text-[13px] transition max-md:px-2 max-md:py-0.5 max-md:text-[11px]"
        :class="
          showingGrid
            ? 'bg-elevated text-txt'
            : 'text-txt3 hover:text-txt2'
        "
        :aria-selected="showingGrid ? 'true' : 'false'"
        data-testid="react-artifact-tab-grid"
        @click="selectGridTab"
      >
        <Icon name="dashboard" :size="15" />
        <span class="truncate">{{ t('pages.reactArtifactStage.workflowTab') }}</span>
      </button>
      <div
        v-for="name in displayedPreviewNames"
        :key="name"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="
          activePreviewName === name
            ? 'bg-elevated text-txt'
            : 'text-txt3 hover:text-txt2'
        "
      >
        <button
          type="button"
          role="tab"
          class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="activePreviewName === name ? 'true' : 'false'"
          :data-testid="'react-artifact-tab-' + name"
          @click="selectPreviewTab(name)"
        >
          <Icon :name="kindIcon[artifactByName(name)?.kind || ''] || 'doc'" :size="15" />
          <span class="truncate">{{ artifactTitle(artifactByName(name)) }}</span>
          <span
            v-if="tabUnreadKind(name)"
            class="shrink-0 rounded border border-line px-1 py-px text-[10px] leading-none text-txt2"
            :data-testid="'react-artifact-tab-unread-' + name"
            :data-unread="tabUnreadKind(name)"
          >{{
            tabUnreadKind(name) === 'new'
              ? t('pages.reactArtifactStage.tabBadgeNew')
              : t('pages.reactArtifactStage.tabBadgeUpdated')
          }}</span>
        </button>
        <button
          type="button"
          class="react-tab-close mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :class="{ 'is-dirty': tabDirty(name) }"
          :aria-label="tabDirty(name) ? `${t('pages.reactArtifactStage.closeTab')} · ${t('pages.artifactEditor.dirtyTab')}` : t('pages.reactArtifactStage.closeTab')"
          :title="tabDirty(name) ? t('pages.artifactEditor.dirtyTab') : t('pages.reactArtifactStage.closeTab')"
          :data-testid="'react-artifact-tab-close-' + name"
          @click.stop="closePreview(name)"
        >
          <span
            v-if="tabDirty(name)"
            class="ed-dirty-dot react-tab-close__dot"
            aria-hidden="true"
            :data-testid="'react-artifact-tab-dirty-' + name"
          />
          <Icon name="close" :size="13" class="react-tab-close__x" />
        </button>
      </div>
      <div
        v-for="id in displayedFixedBefore"
        :key="id"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="
          activeTab === id
            ? 'bg-elevated text-txt'
            : 'text-txt3 hover:text-txt2'
        "
      >
        <button
          type="button"
          role="tab"
          class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="activeTab === id ? 'true' : 'false'"
          :data-testid="'react-artifact-tab-' + id"
          @click="selectFixedTab(id)"
        >
          <Icon :name="fixedTabIcon(id)" :size="15" />
          <span class="truncate">{{ fixedTabLabel(id) }}</span>
        </button>
        <button
          type="button"
          class="mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :aria-label="t('pages.reactArtifactStage.closeTab')"
          :title="t('pages.reactArtifactStage.closeTab')"
          :data-testid="'react-artifact-tab-close-' + id"
          @click.stop="closeFixed(id)"
        >
          <Icon name="close" :size="13" />
        </button>
      </div>
      <div
        v-if="displayedNovnc"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="
          showingNovnc
            ? 'bg-elevated text-txt'
            : 'text-txt3 hover:text-txt2'
        "
      >
        <button
          type="button"
          role="tab"
          class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="showingNovnc ? 'true' : 'false'"
          data-testid="react-artifact-tab-novnc"
          @click="selectNovncTab"
        >
          <Icon name="globe" :size="15" />
          <span class="truncate">{{ t('pages.reactArtifactStage.appTab') }}</span>
        </button>
        <button
          type="button"
          class="mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :aria-label="t('pages.reactArtifactStage.closeTab')"
          :title="t('pages.reactArtifactStage.closeTab')"
          data-testid="react-artifact-tab-close-novnc"
          @click.stop="closeNovnc"
        >
          <Icon name="close" :size="13" />
        </button>
      </div>
      <div
        v-for="id in displayedFixedAfter"
        :key="id"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="
          activeTab === id
            ? 'bg-elevated text-txt'
            : 'text-txt3 hover:text-txt2'
        "
      >
        <button
          type="button"
          role="tab"
          class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="activeTab === id ? 'true' : 'false'"
          :data-testid="'react-artifact-tab-' + id"
          @click="selectFixedTab(id)"
        >
          <Icon :name="fixedTabIcon(id)" :size="15" />
          <span class="truncate">{{ fixedTabLabel(id) }}</span>
        </button>
        <button
          type="button"
          class="mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :aria-label="t('pages.reactArtifactStage.closeTab')"
          :title="t('pages.reactArtifactStage.closeTab')"
          :data-testid="'react-artifact-tab-close-' + id"
          @click.stop="closeFixed(id)"
        >
          <Icon name="close" :size="13" />
        </button>
      </div>
      <div
        v-if="showNewTab"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="showingGrid ? 'bg-elevated text-txt' : 'text-txt3 hover:text-txt2'"
      >
        <button
          type="button"
          role="tab"
          class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="showingGrid ? 'true' : 'false'"
          data-testid="react-artifact-tab-newtab"
          @click="selectGridTab"
        >
          <Icon name="dashboard" :size="15" />
          <span class="truncate">{{ t('pages.reactArtifactStage.newTab') }}</span>
        </button>
        <button
          type="button"
          class="mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :aria-label="t('pages.reactArtifactStage.closeTab')"
          :title="t('pages.reactArtifactStage.closeTab')"
          data-testid="react-artifact-tab-close-newtab"
          @click.stop="closeNewTab"
        >
          <Icon name="close" :size="13" />
        </button>
      </div>
      <button
        v-if="splitActive && showStageTabs && !showNewTab"
        type="button"
        class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-txt3 transition hover:bg-elevated hover:text-txt"
        :aria-label="t('pages.reactArtifactStage.newTab')"
        :title="t('pages.reactArtifactStage.newTab')"
        data-testid="react-artifact-tab-new"
        @click="openNewTab"
      >
        <Icon name="plus" :size="15" />
      </button>
    </div>

    <div v-show="showingGrid" class="min-h-0 flex-1 overflow-x-hidden overflow-y-auto p-4" data-testid="react-artifact-grid">
      <div
        v-if="!showGridCards"
        class="flex h-full min-h-[160px] flex-col items-center justify-center text-center text-[12px] text-txt3"
        data-testid="react-artifact-grid-empty"
      >
        <Icon name="artifact" :size="26" class="mb-2 opacity-40" />
        {{ t('pages.reactArtifactStage.gridEmpty') }}
      </div>
      <template v-else>
      <StageWorkflow v-if="showWorkflow" :run="run" :current-node-id="nodeId" />
      <p
        v-if="showSplitArtifactEmpty"
        class="py-6 text-center text-[12px] text-txt3"
        data-testid="react-artifact-split-empty"
      >{{ t('pages.reactArtifactStage.gridEmpty') }}</p>
      <div
        v-if="(showResourceCards && fixedCards.length) || (showArtifactCards && gridArtifacts.length)"
        class="grid grid-cols-[repeat(auto-fill,minmax(176px,1fr))] gap-3"
      >
        <template v-if="showResourceCards">
        <button
          v-for="card in fixedCards"
          :key="card.id"
          type="button"
          class="artifact-card artifact-resource-card overflow-hidden rounded-lg border border-line bg-accent-dim/40 text-left transition hover:border-line-strong"
          :data-testid="'react-artifact-card-' + card.id"
          @click="onFixedCard(card.id)"
        >
          <div class="artifact-card-cover relative flex h-[110px] items-center justify-center overflow-hidden bg-accent-dim/70">
            <span
              class="absolute left-2 top-2 z-[1] rounded-[4px] bg-accent-dim px-[5px] py-[3px] text-[10px] font-semibold leading-none text-accent"
              data-testid="react-artifact-kind-badge"
            >{{ t('pages.reactArtifactStage.resourceBadge') }}</span>
            <ResourceCardIllustration :kind="card.id" />
          </div>
          <div class="px-2.5 py-2">
            <div class="artifact-card-title truncate text-[12px] font-medium text-txt">{{ card.title }}</div>
            <div class="artifact-card-meta mt-0.5 truncate text-[11px] text-txt3">{{ card.meta }}</div>
          </div>
        </button>
        </template>
        <template v-if="showArtifactCards">
        <div
          v-for="a in gridArtifacts"
          :key="a.id"
          role="button"
          tabindex="0"
          class="artifact-card artifact-file-card overflow-hidden rounded-lg border border-line bg-surface text-left transition hover:border-line-strong"
          :data-testid="'react-artifact-card-' + a.name"
          @click="openArtifact(a)"
          @keydown.enter.prevent="openArtifact(a)"
        >
          <div class="artifact-card-cover relative h-[110px] overflow-hidden bg-elevated">
            <span
              class="absolute left-2 top-2 z-[1] rounded-[4px] bg-ok/15 px-[5px] py-[3px] text-[10px] font-semibold leading-none text-ok"
              data-testid="react-artifact-kind-badge"
            >{{ t('pages.reactArtifactStage.artifactBadge') }}</span>
            <span class="artifact-paper-corner" aria-hidden="true" />
            <button
              v-if="stageArtifactEditable(a)"
              type="button"
              class="artifact-card-edit"
              :class="{ 'is-blocked': !stageEditState.editable }"
              :aria-label="t('pages.artifactEditor.cardEdit', { name: artifactTitle(a) })"
              :aria-disabled="!stageEditState.editable ? 'true' : undefined"
              :title="stageEditReason || t('pages.artifactEditor.cardEdit', { name: artifactTitle(a) })"
              :data-testid="'react-artifact-card-edit-' + a.name"
              @click.stop="quickEdit(a)"
              @keydown.enter.stop
              @keydown.space.stop
            >
              <Icon name="edit" :size="14" aria-hidden="true" />
            </button>
            <div
              v-if="textThumb(a)"
              class="artifact-card-summary pointer-events-none h-full overflow-hidden border-b border-line px-3 pb-2 pt-7"
              data-testid="react-artifact-card-summary"
            >
              <div
                v-if="textThumb(a)?.title"
                class="line-clamp-2 text-[12px] font-semibold leading-snug text-txt"
              >{{ textThumb(a)?.title }}</div>
              <div
                v-if="textThumb(a)?.summary"
                class="mt-1.5 line-clamp-4 text-[11px] leading-snug text-txt2"
              >{{ textThumb(a)?.summary }}</div>
            </div>
            <div
              v-else-if="htmlThumbContent(a)"
              class="pointer-events-none h-full w-full"
              inert
            >
              <HtmlPreview :html="htmlThumbContent(a) || ''" mode="demo" :enlargeable="false" />
            </div>
            <div v-else class="flex h-full items-center justify-center text-txt3">
              <Icon :name="kindIcon[a.kind] || 'artifact'" :size="28" class="opacity-50" />
            </div>
          </div>
          <div class="px-2.5 py-2">
            <div class="flex items-center gap-1.5">
              <div class="artifact-card-title min-w-0 truncate text-[12px] font-medium text-txt" :title="artifactTitle(a)">{{ artifactTitle(a) }}</div>
              <span
                v-if="cardReadonly(a)"
                class="shrink-0 rounded border border-line px-1 py-px text-[10px] text-txt3"
                data-testid="react-artifact-card-readonly"
              >{{ t('pages.reactArtifactStage.readonlyBadge') }}</span>
            </div>
            <div class="mt-0.5 flex items-center justify-between gap-1">
              <div class="artifact-card-meta min-w-0 truncate text-[11px] text-txt3">{{ metaLine(a) }}</div>
              <ArtifactVersionSelect
                v-if="showVersionChip(a)"
                :choices="versionChoices(a)"
                :selected-index="selectedVersion(a)?.index"
                :current-label="currentChipLabel(a)"
                :menu-aria-label="t('pages.reactArtifactStage.versionMenu')"
                chip-test-id="react-artifact-version-chip"
                :button-test-id="'react-artifact-version-chip-btn-' + a.name"
                menu-test-id="react-artifact-version-menu"
                option-test-id-prefix="react-artifact-version-option-v"
                :label-for="versionChipLabel"
                :class="{ 'ed-chip-flash': flashChipNames[a.name] }"
                @select="selectVersion(a, $event)"
              />
            </div>
          </div>
        </div>
        </template>
      </div>
      <div
        v-if="showNoArtifactHint && !splitActive"
        class="mt-4 rounded-lg border border-dashed border-line px-3 py-[22px] text-center"
        data-testid="react-artifact-grid-empty-hint"
      >
        <div class="text-[12px] font-semibold text-txt2">{{ t('pages.reactArtifactStage.workflowTab') }}</div>
        <p class="mt-1.5 text-[12px] text-txt3">{{ t('pages.reactArtifactStage.gridEmpty') }}</p>
      </div>
      </template>
    </div>

    <div
      v-for="name in openNames"
      v-show="activePreviewName === name"
      :key="name"
      class="flex min-h-0 flex-1 flex-col"
      :data-testid="'react-artifact-preview-' + name"
    >
      <ArtifactPreview
        v-if="resolvedArtifact(artifactByName(name))"
        :artifact="resolvedArtifact(artifactByName(name))"
        :artifacts="stageArtifacts"
        :run-id="runId"
        hide-delete
        hide-version-chip
        hide-file-row
        :share-token="token"
        :annotatable="artifactAnnotatable(artifactByName(name))"
        :preview-active="activePreviewName === name"
        :editable="stageArtifactEditable(artifactByName(name))"
        :edit-state="stageEditState"
        :start-in-edit="quickEditName === name"
        class="min-h-0 flex-1"
        @saved="onArtifactSaved"
        @edit-start="onPreviewEditStart"
      />
    </div>

    <div
      v-if="fixedMounted.ide"
      v-show="activeTab === 'ide'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-ide"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <SandboxStageSurface
        v-else
        kind="ide"
        :sandbox="sandboxView"
        :loading="sandboxLoadingState"
        :active="activeTab === 'ide'"
        class="min-h-0 flex-1"
        @lost="onSandboxLost"
      />
    </div>
    <div
      v-if="fixedMounted.terminal"
      v-show="activeTab === 'terminal'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-terminal"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <SandboxStageSurface
        v-else
        kind="terminal"
        :sandbox="sandboxView"
        :loading="sandboxLoadingState"
        :active="activeTab === 'terminal'"
        class="min-h-0 flex-1"
        @lost="onSandboxLost"
      />
    </div>
    <div
      v-if="fixedMounted.browser"
      v-show="activeTab === 'browser'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-browser"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <NovncPreviewPanel
        v-else-if="sandboxId"
        :key="sandboxId"
        :sandbox-id="sandboxId"
        console
        fill
        :inspectable="annotatable"
        :open-request="desktopImage ? null : browserOpenRequest"
        @open-sent="browserOpenRequest = null"
        @pick="onRemotePick"
      />
      <div
        v-else
        class="flex h-full flex-col items-center justify-center p-6 text-center text-[12px] text-txt3"
        data-testid="react-artifact-browser-missing"
      >
        <Icon name="globe" :size="26" class="mb-2 opacity-40" />
        {{ sandboxLoadingState ? t('pages.appPreview.loading') : t('pages.reactArtifactStage.novncMissing') }}
      </div>
    </div>
    <div
      v-if="fixedMounted.computer"
      v-show="activeTab === 'computer'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-computer"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <NovncPreviewPanel
        v-else-if="sandboxId"
        :key="sandboxId"
        :sandbox-id="sandboxId"
        console
        computer
        fill
        :inspectable="annotatable"
        :open-request="desktopImage ? browserOpenRequest : null"
        @open-sent="browserOpenRequest = null"
        @pick="onRemotePick"
      />
      <div
        v-else
        class="flex h-full flex-col items-center justify-center p-6 text-center text-[12px] text-txt3"
        data-testid="react-artifact-computer-missing"
      >
        <Icon name="monitor" :size="26" class="mb-2 opacity-40" />
        {{ sandboxLoadingState ? t('pages.appPreview.loading') : t('pages.reactArtifactStage.novncMissing') }}
      </div>
    </div>
    <div
      v-if="novncOpen && showAppCard"
      v-show="showingNovnc"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-novnc"
    >
      <AppPreviewPanel
        v-if="effectiveRemoteKind === 'app'"
        :run-id="runId"
        :node-id="nodeId"
        :registered-preview="registeredPreview"
        :solo-session-id="soloSessionId"
        :resident-sandbox-id="sandboxId"
        fill
        :show-feedback="false"
        @pick="onRemotePick"
        @staged-pick="emit('stagedPick', $event)"
      />
      <PublicAppPreviewPanel
        v-else-if="effectiveRemoteKind === 'public'"
        :token="token"
        :preview="publicPreview"
        :active="publicActive"
        :mobile="publicMobile"
        fill
        @pick="onRemotePick"
        @staged-pick="emit('stagedPick', $event)"
      />
    </div>
    <div
      v-if="fixedMounted.log"
      v-show="activeTab === 'log'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-log"
    >
      <SandboxStageSurface
        kind="log"
        :sandbox="sandboxView"
        :sandbox-id="sandboxLogId"
        :run-id="runId"
        :node-id="nodeId"
        :loading="sandboxLoadingState"
        :active="activeTab === 'log'"
        class="min-h-0 flex-1"
      />
    </div>
  </div>
</template>

<style scoped>
.artifact-card-edit {
  position: absolute;
  right: 8px;
  bottom: 8px;
  z-index: 2;
  display: inline-flex;
  width: 28px;
  height: 28px;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--ra-line);
  border-radius: 8px;
  background: var(--ra-surface);
  color: var(--ra-ink);
  box-shadow: 0 2px 6px var(--ra-shadow);
  opacity: 0;
  transform: translateY(2px);
  transition: opacity .15s ease, transform .15s var(--ra-ease);
}
.artifact-card:hover .artifact-card-edit,
.artifact-card:focus-within .artifact-card-edit,
.artifact-card-edit:focus-visible {
  opacity: 1;
  transform: none;
}
.artifact-card-edit:hover:not(.is-blocked),
.artifact-card-edit:focus-visible {
  border-color: var(--ra-accent);
  color: var(--ra-accent);
  outline: none;
}
.artifact-card-edit.is-blocked {
  cursor: not-allowed;
  color: var(--ra-muted);
}
@media (hover: none) {
  .artifact-card-edit { opacity: 1; transform: none; }
}
@media (prefers-reduced-motion: reduce) {
  .artifact-card-edit { transition: none; transform: none; }
}
.react-tab-close.is-dirty .react-tab-close__x { display: none; }
.react-tab-close.is-dirty:hover .react-tab-close__x,
.react-tab-close.is-dirty:focus-visible .react-tab-close__x { display: inline-block; }
.react-tab-close.is-dirty:hover .react-tab-close__dot,
.react-tab-close.is-dirty:focus-visible .react-tab-close__dot { display: none; }
.artifact-stage-surface {
  --ra-bg: light-dark(#f8f9fc, #181a21);
  --ra-surface: light-dark(#fff, #242630);
  --ra-cover: light-dark(#f4f4fa, #292b38);
  --ra-ink: light-dark(#262934, #eeeff6);
  --ra-muted: light-dark(#7c8193, #a5abbd);
  --ra-line: light-dark(#e5e8f0, #3b3f4e);
  --ra-accent: light-dark(#7b67da, #b3a3ef);
  --ra-green: light-dark(#4a9271, #88c6a6);
  --ra-specular: light-dark(#ffffffdf, #ffffff15);
  --ra-shadow: light-dark(#27334d0b, #00000026);
  --ra-shadow-deep: light-dark(#27334d13, #00000040);
  --ra-fx: .7;
  --ra-glow: color-mix(in srgb, var(--ra-accent) calc(var(--ra-fx) * 16%), transparent);
  --ra-ease: cubic-bezier(.22, 1, .36, 1);
  background: var(--ra-bg);
}
.artifact-stage-tabs { border-color: var(--ra-line); }
.artifact-stage-tabs > button, .artifact-stage-tabs > div { color: var(--ra-muted); }
.artifact-stage-tabs > .bg-elevated {
  color: var(--ra-ink);
  background: var(--ra-surface);
  box-shadow: inset 0 0 0 1px var(--ra-line), 0 1px 2px var(--ra-shadow);
}
.artifact-card {
  --ra-card-hover: 0;
  border-color: var(--ra-line);
  background: var(--ra-surface);
  box-shadow: inset 0 1px 0 var(--ra-specular), 0 2px 3px var(--ra-shadow);
  transition: transform 350ms var(--ra-ease), box-shadow 350ms var(--ra-ease), border-color 220ms;
}
.artifact-card:is(:hover, :focus-visible) {
  --ra-card-hover: 1;
  transform: translateY(-2px);
  border-color: color-mix(in srgb, var(--ra-accent) 30%, var(--ra-line));
  box-shadow: inset 0 1px 0 var(--ra-specular), 0 3px 5px var(--ra-shadow), 0 10px 20px var(--ra-shadow-deep);
}
.artifact-card:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--ra-accent) 55%, transparent);
  outline-offset: 3px;
}
.artifact-card-cover {
  background: radial-gradient(ellipse at 50% 110%, var(--ra-glow), transparent 70%), linear-gradient(145deg, var(--ra-surface), var(--ra-cover));
  box-shadow: inset 0 -1px 0 color-mix(in srgb, var(--ra-line) 65%, transparent);
}
.artifact-card-title { color: var(--ra-ink); }
.artifact-card-meta { color: var(--ra-muted); }
.artifact-card [data-testid="react-artifact-kind-badge"] {
  border: 1px solid color-mix(in srgb, var(--ra-accent) 9%, transparent);
  color: var(--ra-accent);
  background: color-mix(in srgb, var(--ra-accent) 9%, var(--ra-surface));
}
.artifact-file-card [data-testid="react-artifact-kind-badge"] {
  border-color: color-mix(in srgb, var(--ra-green) 10%, transparent);
  color: var(--ra-green);
  background: color-mix(in srgb, var(--ra-green) 9%, var(--ra-surface));
}
.artifact-card-summary { border-color: var(--ra-line); }
.artifact-card-summary .text-txt { color: var(--ra-ink); }
.artifact-card-summary .text-txt2 { color: var(--ra-muted); }
.artifact-paper-corner {
  position: absolute;
  top: 0;
  right: 0;
  z-index: 1;
  width: 18px;
  height: 18px;
  border-left: 1px solid var(--ra-line);
  border-bottom: 1px solid var(--ra-line);
  border-radius: 0 0 0 5px;
  background: linear-gradient(45deg, var(--ra-surface) 45%, var(--ra-cover) 52%);
  transform-origin: 100% 0;
  transition: transform 500ms var(--ra-ease), box-shadow 500ms;
  pointer-events: none;
}
.artifact-file-card:is(:hover, :focus-visible) .artifact-paper-corner {
  transform: rotate(4deg) scale(1.1);
  box-shadow: -2px 3px 4px var(--ra-shadow);
}
.artifact-resource-card:is(:hover, :focus-visible) :deep(.resource-terminal-cursor) {
  animation: resource-cursor 650ms steps(1) 2;
}
@keyframes resource-cursor {
  0%, 49% { opacity: 1; }
  50%, 100% { opacity: 0; }
}
@media (prefers-reduced-motion: reduce) {
  .artifact-card, .artifact-paper-corner { transition: none; }
  .artifact-card:is(:hover, :focus-visible),
  .artifact-file-card:is(:hover, :focus-visible) .artifact-paper-corner { transform: none; }
  .artifact-resource-card :deep(.resource-terminal-cursor) { animation: none !important; }
}
</style>
