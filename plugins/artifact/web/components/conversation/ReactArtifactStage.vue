<script setup lang="ts">
import { computed, inject, nextTick, ref, watch, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import HtmlPreview from '@/components/ui/HtmlPreview.vue'
import { sidebarKey, type SidebarStage, type StageTab } from '@plugins/conversation/web/contracts/sidebar'
import ArtifactSourcePicker from './ArtifactSourcePicker.vue'
import ArtifactCardThumbnail from './ArtifactCardThumbnail.vue'
import SidebarLauncher from './SidebarLauncher.vue'
import ArtifactPreview from './ArtifactPreview.vue'
import ArtifactVersionSelect from '../ui/ArtifactVersionSelect.vue'
import {
  AppPreviewPanel,
  FileTypeIcon,
  SandboxStageSurface,
  SandboxPausedPlaceholder,
  ResourceCardIllustration,
  registerStageLinks,
  peekConversationDrawer,
} from '@plugins/conversation/web/contracts/artifact-host'
import { api, type PreviewPort } from '../../lib/api/api'
import { fileBadge, sizeLabel } from '@/plugins/api/shared/artifactBadge'
import { relTime } from '@/plugins/api/shared/format'
import { DESKTOP_IMAGE_RETRY_MS, useDesktopImage } from '@plugins/sandbox/web/contracts/useDesktopImage'
import type { UnavailableSandbox } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import type { AppPreviewPickPayload } from '@plugins/conversation/web/contracts/previewPickUrl'
import type { ArtifactPin } from '@/plugins/api/transport/apiTypes'
import type { Artifact } from '@/plugins/api/shared/types'
import {
  REACT_STAGE_TAB_GRID,
  REACT_STAGE_TAB_NOVNC,
  artifactKey,
  artifactRevision,
  isIncoming,
  artifactKindLabelKey,
  buildStageCardThumb,
  clearStageTabUnread,
  closeStagePreviewTab,
  findArtifactByName,
  markStageTabUnread,
  openStagePreviewTab,
  previewTabId,
  previewTabArtifactId,
  artifactFingerprint,
  loadStageOpenState,
  resolveEffectivePreviewPin,
  resolveStageRemoteKind,
  restoreStageOpenState,
  saveStageOpenState,
  shouldActivatePinnedPreview,
  shouldFocusPinnedOrAutoTab,
  wantsTextSummaryThumb,
  type ReactStageRemoteKind,
  type StageCardThumb,
  type StageTabUnreadKind,
  type ArtifactVersionChoice,
} from '../../lib/conversation/reactArtifactPreview'
import { useArtifactGrid } from '../../lib/conversation/useArtifactGrid'
import { useArtifactVersions } from '../../lib/conversation/useArtifactVersions'

const props = withDefaults(
  defineProps<{
    artifacts: Artifact[]
    resourcesReady?: boolean
    previewArtifact?: ArtifactPin | null
    sessionId?: string
    shared?: boolean
    workDir?: string
    /** When true, ArtifactPreview will not fetch (content already inlined). */
    inlineContent?: boolean
    remoteKind?: ReactStageRemoteKind
    /** Force-hide app / sandbox remote card and tab (artifact-only embed modal). */
    hideAppPreview?: boolean
    /** Optional sandbox supplied by a standalone conversation (Conversation). */
    sandbox?: { id: number; hasCodeServer?: boolean } | null
    sandboxUnavailable?: UnavailableSandbox
    sandboxLoading?: boolean
    /** Conversation: the provider paused the sandbox; sandbox tabs show a resume placeholder. */
    sandboxPaused?: boolean
    sandboxWaking?: boolean
    /** Sandbox that owns the logs. */
    sandboxLogId?: number
    /** Standalone conversations fetch the active preview with their artifacts (null when none). */
    registeredPreview?: PreviewPort | null
  }>(),
  {
    previewArtifact: null,
    resourcesReady: true,
    sessionId: '',
    inlineContent: false,
    hideAppPreview: false,
    sandbox: null,
    sandboxLoading: false,
    sandboxPaused: false,
    sandboxWaking: false,
    sandboxLogId: 0,
  },
)

const emit = defineEmits<{
  pick: [payload: AppPreviewPickPayload]
  stagedPick: [payload: AppPreviewPickPayload | null]
  /** Conversation: resume a paused sandbox from the stage placeholder. */
  resume: []
}>()

const { t } = useI18n()

const sidebar = inject(sidebarKey, null)
const saved = loadStageOpenState(props.sessionId)
const dismissedPin = ref(saved?.dismissedPin)
const listPin = ref(saved?.listPin)
const initialOpen = restoreStageOpenState(
  saved,
  (props.artifacts || []).map(artifactKey),
)
/** Default to session artifacts grid (no standalone preview chrome Tab). */
const activeTab = ref(initialOpen?.activeTab || REACT_STAGE_TAB_GRID)
/** True after the user picks a grid tab, card, preview tab, or noVNC — auto-open must not steal focus.
 *  Also set when session open-state restore succeeds so pin auto-activate loses to refresh restore. */
const userMoved = ref(!!initialOpen)
const openIds = ref<string[]>(initialOpen?.openIds || [])
/** Session-local 「新 / 已更新」 marks on non-active preview tabs. */
const tabUnread = ref<Record<string, StageTabUnreadKind>>({})
type CachedSummary = { fingerprint: string; thumb: StageCardThumb | { kind: 'loading' } | null }
const summaryThumbs = ref<Record<string, CachedSummary>>({})
const novncOpen = ref(!!initialOpen?.novncOpen)
const fixedOpen = ref<string[]>([...(initialOpen?.fixedOpen || [])])
const fixedMounted = ref<Record<string, boolean>>({})
// Blank tabs share the grid, but each owns its search and source filter.
let launcherSeq = 0
function createLauncher() {
  return { id: `grid:${++launcherSeq}`, query: '', source: '' }
}
type LauncherTab = ReturnType<typeof createLauncher>
const currentLauncher = ref(createLauncher())
const launcherTabs = ref<LauncherTab[]>([])
const newTabOpen = computed(() => launcherTabs.value.length > 0)
/** Latest chat link to open in a new tab of the sandbox browser; seq repeats the same url. */
const browserOpenRequest = ref<{ url: string; seq: number } | null>(null)
let browserOpenSeq = 0
for (const id of fixedOpen.value) fixedMounted.value[id] = true
const sandboxView = computed(() => props.hideAppPreview ? null : props.sandbox)
const sandboxLoadingState = computed(() => !props.hideAppPreview && props.sandboxLoading)
const sandboxId = computed(() => {
  const id = sandboxView.value?.id
  if (typeof id === 'number' && Number.isFinite(id) && id > 0) return id
  const n = Number(id)
  return Number.isFinite(n) && n > 0 ? n : null
})
/** Desktop image: a 电脑 tab shows the whole desktop in place of the browser tab. */
const { desktopImage, pending: desktopPending, panel: NovncPreviewPanel } = useDesktopImage(() => sandboxId.value, {
  rememberMode: true,
})
const selectedVersionIndex = ref<Record<string, number>>({})
const versions = useArtifactVersions()

const resolvedRemoteKind = computed(() =>
  resolveStageRemoteKind({
    remoteKind: props.remoteKind,
    sessionId: props.sessionId,
    inlineContent: props.inlineContent,
  }),
)
const effectiveRemoteKind = computed(() => {
  if (props.hideAppPreview) return 'off'
  if (props.registeredPreview) return 'app'
  if (!NovncPreviewPanel && resolvedRemoteKind.value === 'sandbox') return 'off'
  return resolvedRemoteKind.value
})

const stageArtifacts = computed(() => [...new Map(props.artifacts.map(a => [artifactKey(a), a])).values()])
const byKey = computed(() => new Map(stageArtifacts.value.map(a => [artifactKey(a), a])))
const gridSession = computed(() =>
  !props.inlineContent && stageArtifacts.value.some(a => a.local || isIncoming(a)) ? props.sessionId : '',
)
function readSession(a: Artifact) {
  return a.local || isIncoming(a) ? props.sessionId : ''
}
const duplicateNames = computed(() => {
  const seen = new Set<string>()
  const duplicates = new Set<string>()
  for (const a of stageArtifacts.value) {
    if (seen.has(a.name)) duplicates.add(a.name)
    seen.add(a.name)
  }
  return duplicates
})
const effectivePin = computed(() =>
  resolveEffectivePreviewPin({
    previewArtifact: props.previewArtifact,
    artifacts: stageArtifacts.value,
  }),
)
const pinTarget = computed(() => {
  const pin = effectivePin.value
  if (!pin) return
  const matches = stageArtifacts.value.filter(a => a.id === pin.artifactId)
  return matches.find(a => artifactRevision(a) === pin.revision) ??
    matches.find(a => a.local) ?? matches.find(a => !isIncoming(a))
})
const showingNovnc = computed(() => activeTab.value === REACT_STAGE_TAB_NOVNC)
/** Artifact-only embed keeps the grid free of sandbox and app cards. */
const showFixedCards = computed(() => !props.hideAppPreview)
const showAppCard = computed(
  () =>
    showFixedCards.value &&
    effectiveRemoteKind.value === 'app',
)
const showGridCards = computed(() => showFixedCards.value || stageArtifacts.value.length > 0)
/** Fixed resources are visible and this session has no artifact cards yet. */
const showNoArtifactHint = computed(
  () => showFixedCards.value && stageArtifacts.value.length === 0,
)
const waitingForDesktop = computed(() => {
  if (!NovncPreviewPanel || !showFixedCards.value) return false
  if (sandboxId.value) return desktopPending.value
  const kind = props.sandboxUnavailable?.kind
  return sandboxLoadingState.value || kind === 'preparing' || kind === 'waking'
})
const fixedCards = computed(() => {
  if (!showFixedCards.value) return []
  const cards: { id: string; icon: string; title: string; meta: string }[] = [
    {
      id: 'ide',
      icon: 'stage-ide',
      title: t('pages.sandboxStage.fixedIdeTitle'),
      meta: t('pages.reactArtifactStage.fixedIdeMeta'),
    },
    {
      id: 'terminal',
      icon: 'stage-terminal',
      title: t('pages.sandboxStage.fixedTerminalTitle'),
      meta: t('pages.reactArtifactStage.fixedTerminalMeta'),
    },
  ]
  if (NovncPreviewPanel && !waitingForDesktop.value) {
    cards.push(desktopImage.value ? {
      id: 'computer',
      icon: 'monitor',
      title: t('pages.sandboxStage.fixedComputerTitle'),
      meta: t('pages.reactArtifactStage.computerCardMeta'),
    } : {
      id: 'browser',
      icon: 'stage-browser',
      title: t('pages.sandboxStage.fixedBrowserTitle'),
      meta: t('pages.reactArtifactStage.novncCardMeta'),
    })
  }
  if (showAppCard.value) {
    cards.push({
      id: 'app',
      icon: 'globe',
      title: t('pages.sandboxStage.appCardTitle'),
      meta: t('pages.reactArtifactStage.appCardMeta'),
    })
  }
  cards.push({
    id: 'log',
    icon: 'stage-log',
    title: t('pages.sandboxStage.fixedLogTitle'),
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
  if (id === 'ide') return t('pages.sandboxStage.fixedIdeTitle')
  if (id === 'terminal') return t('pages.sandboxStage.fixedTerminalTitle')
  if (id === 'browser') return t('pages.sandboxStage.fixedBrowserTitle')
  if (id === 'computer') return t('pages.sandboxStage.fixedComputerTitle')
  if (id === 'log') return t('pages.sandboxStage.fixedLogTitle')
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

function artifactReadonly(a: Artifact): boolean {
  if (isIncoming(a)) return true
  const sel = selectedVersion(a)
  return !!sel && !sel.latest
}

function artifactTitle(a: Artifact | null | undefined): string {
  if (!a) return ''
  if (duplicateNames.value.has(a.name)) return `${a.name} · ${a.id}`
  return a.name
}

function versionChoices(a: Artifact): ArtifactVersionChoice[] {
  if (!isIncoming(a)) return versions.choicesFor(a)
  // The producer's latest version may not be readable in this chat.
  return stageArtifacts.value.filter(row => row.id === a.id).map(row => ({
    revision: artifactRevision(row), index: artifactRevision(row), latest: false, available: true,
  })).sort((x, y) => x.revision - y.revision)
}

function showVersionChip(a: Artifact): boolean {
  return versionChoices(a).length >= 2
}

function pinnedRevision(a: Artifact) {
  return pinTarget.value === a ? effectivePin.value?.revision : undefined
}

function fixedRevision(a: Artifact) {
  if (isIncoming(a)) return artifactRevision(a)
  const selected = selectedVersionIndex.value[artifactKey(a)]
  return selected === undefined ? pinnedRevision(a) : selected === a.revision ? undefined : selected
}

function selectedVersion(a: Artifact): ArtifactVersionChoice | null {
  const choices = versionChoices(a)
  if (!choices.length) return null
  const picked = isIncoming(a) ? artifactRevision(a) : selectedVersionIndex.value[artifactKey(a)] ?? pinnedRevision(a)
  if (!picked) return choices[choices.length - 1]
  return choices.find((c) => c.revision === picked) ?? { index: picked, revision: picked, latest: false, available: true }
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
  if (isIncoming(a)) return a
  if (pinnedRevision(a) && selectedVersionIndex.value[artifactKey(a)] === undefined) {
    const snapshot = pinnedSnapshot.value
    return snapshot?.id === a.id && snapshot.revision === pinnedRevision(a) ? snapshot : null
  }
  return versions.resolveVersionedArtifact(a, selectedVersion(a))
}

async function selectVersion(a: Artifact, choice: ArtifactVersionChoice) {
  if (!choice.available) return
  const exact = byKey.value.get(artifactKey({ id: a.id, revision: choice.revision }))
  if (isIncoming(a) || (exact && exact !== a)) {
    if (exact) openArtifact(exact)
    return
  }
  if (!choice.latest && !readSession(a)) {
    try {
      await versions.ensureVersionContent(a.id, choice.revision)
    } catch {
      return
    }
  }
  selectedVersionIndex.value = { ...selectedVersionIndex.value, [artifactKey(a)]: choice.index }
  openArtifact(a)
}

const kindIcon: Record<string, string> = {
  html: 'dashboard',
  json: 'doc',
  markdown: 'doc',
  yaml: 'doc',
  image: 'artifact',
  text: 'doc',
}

function metaLine(file: Artifact | null): string {
  if (!file) return ''
  if (compactList.value) return t(artifactKindLabelKey(file.kind))
  const time = relTime(file.updatedAt || file.createdAt)
  if (splitActive.value) return [sizeLabel(file.sizeBytes), time].filter(Boolean).join(' · ')
  return t('pages.reactArtifactStage.metaNameKindTime', {
    name: file.name, kind: t(artifactKindLabelKey(file.kind)), time,
  })
}

function persistOpenState() {
  saveStageOpenState(props.sessionId, {
    openIds: openIds.value,
    activeTab: activeTab.value,
    novncOpen: novncOpen.value,
    fixedOpen: fixedOpen.value,
    dismissedPin: dismissedPin.value,
    listPin: listPin.value,
  })
}

function applyRestoredOpenState(sessionId: string, ids: string[]) {
  const restored = restoreStageOpenState(loadStageOpenState(sessionId), ids)
  if (!restored) return false
  openIds.value = restored.openIds
  activeTab.value = restored.activeTab
  novncOpen.value = restored.novncOpen
  fixedOpen.value = [...(restored.fixedOpen || [])]
  const mounted = { ...fixedMounted.value }
  for (const id of fixedOpen.value) mounted[id] = true
  fixedMounted.value = mounted
  userMoved.value = true
  return true
}

function markUserMoved() {
  userMoved.value = true
}

function activatePreview(id: string) {
  if (!byKey.value.has(id)) return
  openIds.value = openStagePreviewTab(openIds.value, id)
  if (pinTarget.value && id === artifactKey(pinTarget.value)) dismissedPin.value = undefined
  activeTab.value = previewTabId(id)
  tabUnread.value = clearStageTabUnread(tabUnread.value, id)
}

function ensurePreviewTab(id: string, unread?: StageTabUnreadKind) {
  if (!byKey.value.has(id)) return
  openIds.value = openStagePreviewTab(openIds.value, id)
  if (unread && previewTabArtifactId(activeTab.value) !== id) {
    tabUnread.value = markStageTabUnread(tabUnread.value, id, unread)
  }
}

function openArtifact(a: Artifact) {
  markUserMoved()
  leaveLauncher()
  activatePreview(artifactKey(a))
}

function selectGridTab() {
  markUserMoved()
  activeTab.value = REACT_STAGE_TAB_GRID
}

const launcher = ref<InstanceType<typeof SidebarLauncher>>()
function selectLauncher(tab: LauncherTab) {
  currentLauncher.value = tab
  selectGridTab()
}

function openNewTab() {
  leaveLauncher()
  selectLauncher(createLauncher())
  launcherTabs.value.push(currentLauncher.value)
  void nextTick(() => {
    if (!window.matchMedia?.('(pointer: coarse)').matches) launcher.value?.focus()
  })
}

function removeLauncher(tab: LauncherTab) {
  const index = launcherTabs.value.indexOf(tab)
  if (index >= 0) launcherTabs.value.splice(index, 1)
  if (currentLauncher.value === tab) {
    currentLauncher.value = launcherTabs.value[index] ?? launcherTabs.value.at(-1) ?? createLauncher()
  }
}

function leaveLauncher() {
  if (!splitActive.value || !showingGrid.value) return
  // The sidebar's first search page is implicit until another tab opens.
  // The standalone drawer still uses a single, replaceable placeholder.
  if (!sidebar) removeLauncher(currentLauncher.value)
  else if (!newTabOpen.value) launcherTabs.value.push(currentLauncher.value)
}

function closeNewTab(tab: LauncherTab) {
  markUserMoved()
  const selected = showingGrid.value && currentLauncher.value === tab
  removeLauncher(tab)
  if (!selected || newTabOpen.value) return
  const ids = closableTabIds()
  activeTab.value = ids[ids.length - 1] ?? REACT_STAGE_TAB_GRID
}

function selectPreviewTab(id: string) {
  markUserMoved()
  activeTab.value = previewTabId(id)
  tabUnread.value = clearStageTabUnread(tabUnread.value, id)
}

function unreadBadge(id: string) {
  const kind = tabUnread.value[id]
  if (!kind) return
  const label = t(kind === 'new' ? 'pages.reactArtifactStage.tabBadgeNew' : 'pages.reactArtifactStage.tabBadgeUpdated')
  return { kind, label }
}

const FIXED_PANEL_IDS = ['ide', 'terminal', 'browser', 'computer', 'log'] as const
type FixedPanelId = (typeof FIXED_PANEL_IDS)[number]

function isFixedPanel(id: string): id is FixedPanelId {
  return (FIXED_PANEL_IDS as readonly string[]).includes(id)
}

function closableTabIds(opts?: { includeApp?: boolean }): string[] {
  const ids = openIds.value.map((n) => previewTabId(n))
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

function closePreview(id: string) {
  markUserMoved()
  if (pinTarget.value && id === artifactKey(pinTarget.value)) dismissedPin.value = effectivePin.value ?? undefined
  const closedId = previewTabId(id)
  const before = closableTabIds()
  const wasActive = previewTabArtifactId(activeTab.value) === id
  openIds.value = closeStagePreviewTab(openIds.value, id)
  if (wasActive) activeTab.value = neighborTab(closedId, before)
}

function openFixed(id: FixedPanelId) {
  markUserMoved()
  leaveLauncher()
  fixedMounted.value = { ...fixedMounted.value, [id]: true }
  if (!fixedOpen.value.includes(id)) fixedOpen.value = [...fixedOpen.value, id]
  activeTab.value = id
}

function openAppTab() {
  if (!showAppCard.value) return
  markUserMoved()
  leaveLauncher()
  novncOpen.value = true
  activeTab.value = REACT_STAGE_TAB_NOVNC
}

function onFixedCard(id: string) {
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

// A recheck can correct a remembered mode after the user has opened the panel.
watch([browserPanel, desktopPending, sandboxId], ([panel, pending, id]) => {
  if (!NovncPreviewPanel || !id || pending) return
  const other = panel === 'computer' ? 'browser' : 'computer'
  const wasActive = activeTab.value === other
  if (!wasActive && !fixedOpen.value.includes(other)) return
  fixedOpen.value = [...new Set([...fixedOpen.value.filter(x => x !== other), panel])]
  fixedMounted.value = { ...fixedMounted.value, [other]: false, [panel]: true }
  if (wasActive) activeTab.value = panel
}, { immediate: true })

function removeFixed(id: FixedPanelId) {
  if (!fixedOpen.value.includes(id)) return
  const before = closableTabIds()
  const wasActive = activeTab.value === id
  fixedOpen.value = fixedOpen.value.filter((x) => x !== id)
  if (wasActive) activeTab.value = neighborTab(id, before)
}

function closeNovnc() {
  markUserMoved()
  const before = closableTabIds({ includeApp: true })
  const wasActive = activeTab.value === REACT_STAGE_TAB_NOVNC
  novncOpen.value = false
  if (wasActive) activeTab.value = neighborTab(REACT_STAGE_TAB_NOVNC, before)
}

function resetSplitHome() {
  openIds.value = []
  activeTab.value = REACT_STAGE_TAB_GRID
  novncOpen.value = false
  fixedOpen.value = []
  fixedMounted.value = {}
  userMoved.value = false
  tabUnread.value = {}
}

function onRemotePick(payload: AppPreviewPickPayload) {
  emit('pick', payload)
}

const showingGrid = computed(() => activeTab.value === REACT_STAGE_TAB_GRID)
const activePreviewId = computed(() => previewTabArtifactId(activeTab.value))
const drawer = computed(() => peekConversationDrawer(props.sessionId))
const splitActive = computed(() => !!drawer.value?.split && !props.hideAppPreview)
const drawerMode = computed(() => (splitActive.value ? drawer.value?.mode ?? null : null))

// The drawer stays mounted when closed. Give the visible grid one retry
// interval, then keep the other tools available even if the user returns.
const slowDesktop = ref(false)
const loadingTools = computed(() => waitingForDesktop.value && !slowDesktop.value)
watch(
  [waitingForDesktop, () => showingGrid.value && (!splitActive.value || !!drawerMode.value)],
  ([waiting, visible], _, onCleanup) => {
    if (!waiting) slowDesktop.value = false
    if (!waiting || !visible || slowDesktop.value) return
    const timer = setTimeout(() => { slowDesktop.value = true }, DESKTOP_IMAGE_RETRY_MS)
    onCleanup(() => clearTimeout(timer))
  },
  { immediate: true },
)

const showResourceCards = computed(() => showFixedCards.value && !splitActive.value)
const showArtifactCards = computed(() => !splitActive.value || !!drawerMode.value)
const listView = ref(true)
const compactList = computed(() => splitActive.value && listView.value)
const cardLayout = computed(() => {
  if (compactList.value) return { grid: 'file-list', card: 'file-row', caption: 'min-w-0 flex-1' }
  if (splitActive.value) return { grid: 'file-gallery', card: 'artifact-file-card gallery-card', caption: 'gallery-caption' }
  return {
    grid: 'grid grid-cols-[repeat(auto-fill,minmax(176px,1fr))] gap-3',
    card: 'artifact-card artifact-file-card rounded-lg border border-line bg-surface transition hover:border-line-strong',
    caption: 'px-2.5 py-2',
  }
})
const listTarget = computed(() => {
  if (!splitActive.value || listPin.value === undefined) return pinTarget.value
  return byKey.value.get(listPin.value)
})
function toggleListPin(a: Artifact) {
  listPin.value = listTarget.value === a ? '' : artifactKey(a)
}
// File arrivals can enable server-side search without changing the conversation.
watch([() => props.sessionId, () => drawer.value?.resetEpoch ?? 0], () => {
  launcherTabs.value = []
  currentLauncher.value = createLauncher()
})
// Keep browser destinations out of artifact search requests.
const search = computed(() => {
  const query = currentLauncher.value.query
  return splitActive.value && /^https?:\/\//i.test(query.trim()) ? '' : query
})
const source = computed(() => gridSession.value ? currentLauncher.value.source : '')
const { items, filtered, cursor, loading, failed, load } = useArtifactGrid(stageArtifacts, gridSession, showArtifactCards, search, source)
const gridArtifacts = computed(() => {
  const pin = listTarget.value
  if (splitActive.value && !gridSession.value && search.value.trim()) {
    const query = search.value.trim().toLowerCase()
    return items.value.filter(a => (a.name + ' ' + a.id).toLowerCase().includes(query))
  }
  if (!pin || filtered.value || (!splitActive.value && props.registeredPreview === undefined)) return items.value
  return [pin, ...items.value.filter(a => a !== pin)]
})
const showSplitArtifactEmpty = computed(
  () => splitActive.value && !!drawerMode.value && showingGrid.value && !filtered.value && stageArtifacts.value.length === 0,
)
const openPreviews = computed(() => openIds.value.flatMap((id) => byKey.value.get(id) ?? []))
const stageTabs = computed(() => {
  const tabs: StageTab[] = openPreviews.value.map(a => {
    const key = artifactKey(a)
    const revision = fixedRevision(a) ?? artifactRevision(a)
    return {
      // Owned editors follow the head in place. Shared revisions have distinct tabs.
      id: isIncoming(a) ? previewTabId(key) : `artifact:${a.id}`, artifactId: a.id, revision,
      name: a.name, label: `${artifactTitle(a)} · v${revision}`, icon: kindIcon[a.kind] || 'doc',
      selected: activePreviewId.value === key, unread: unreadBadge(key),
      select: () => selectPreviewTab(key), close: () => closePreview(key),
    }
  })
  function fixed(id: string) {
    tabs.push({
      id, name: id, label: fixedTabLabel(id), icon: fixedTabIcon(id), selected: activeTab.value === id,
      select: () => selectFixedTab(id), close: () => closeFixed(id),
    })
  }
  fixedTabsBeforeApp.value.forEach(fixed)
  if (novncOpen.value && showAppCard.value) tabs.push({
    id: REACT_STAGE_TAB_NOVNC, name: 'novnc', label: t('pages.reactArtifactStage.appTab'), icon: 'globe',
    selected: showingNovnc.value, select: selectNovncTab, close: closeNovnc,
  })
  fixedTabsAfterApp.value.forEach(fixed)
  if (splitActive.value) {
    const pages = !newTabOpen.value && sidebar && showingGrid.value && drawerMode.value
      ? [currentLauncher.value] : launcherTabs.value
    for (const page of pages) tabs.push({
      id: page.id, name: 'newtab', placeholder: true, icon: 'plus',
      label: t(sidebar ? 'pages.conversationWorkspace.newTab' : 'pages.reactArtifactStage.newTab'),
      selected: showingGrid.value && currentLauncher.value === page,
      select: () => selectLauncher(page),
      close: () => closeNewTab(page),
    })
  }
  return tabs
})
const stage: SidebarStage = { get tabs() { return stageTabs.value }, newTab: openNewTab }
watchEffect(onCleanup => {
  if (!sidebar || !splitActive.value) return
  sidebar.stage.value = stage
  onCleanup(() => { if (sidebar.stage.value === stage) sidebar.stage.value = undefined })
})

watch(
  () => {
    const arts = stageArtifacts.value
    return [effectivePin.value, arts.map(artifactKey), byKey.value, props.resourcesReady] as const
  },
  ([pin, ids], prev) => {
    if (!props.resourcesReady) return
    const idSet = new Set(ids)
    // Only an owned head can follow an overwrite. Never replace a revoked
    // version with a sibling revision that happens to have the same ID.
    const prior = prev?.[2]
    if (prior) {
      openIds.value = openIds.value.map(key => {
        const old = prior.get(key)
        if (idSet.has(key) || !old || isIncoming(old)) return key
        const head = stageArtifacts.value.find(a => a.id === old.id && !isIncoming(a))
        if (!head) return key
        const next = artifactKey(head)
        if (activeTab.value === previewTabId(key)) activeTab.value = previewTabId(next)
        if (listPin.value === key) listPin.value = next
        return next
      })
    }
    const kept = openIds.value.filter((n) => idSet.has(n))
    if (kept.length !== openIds.value.length) {
      const activeId = previewTabArtifactId(activeTab.value)
      if (activeId && !idSet.has(activeId)) {
        activeTab.value = neighborTab(previewTabId(activeId), closableTabIds().filter((tab) => {
          const id = previewTabArtifactId(tab)
          return !id || id === activeId || idSet.has(id)
        }))
      }
      openIds.value = kept
      const nextUnread = { ...tabUnread.value }
      for (const key of Object.keys(nextUnread)) {
        if (!idSet.has(key)) delete nextUnread[key]
      }
      tabUnread.value = nextUnread
    }
    // An empty first paint is not a revocation. Once the snapshot arrives,
    // a changed server pin supersedes both dismissals and local ordering.
    if (!pin) {
      if (prev?.[0]) dismissedPin.value = undefined
      return
    }
    if (!shouldActivatePinnedPreview(pin, dismissedPin.value)) return
    if (prev?.[3] && !shouldActivatePinnedPreview(pin, prev[0])) return
    dismissedPin.value = undefined
    if (prev?.[0]) listPin.value = undefined
    if (!pinTarget.value) return
    const pinKey = artifactKey(pinTarget.value)
    delete selectedVersionIndex.value[pinKey]
    // A background update must not open a hidden drawer.
    if (splitActive.value && (props.registeredPreview === undefined || !drawerMode.value)) return
    const canFocus = shouldFocusPinnedOrAutoTab({
      userMoved: userMoved.value,
      activeTab: activeTab.value,
    })
    if (canFocus && !newTabOpen.value) {
      activatePreview(pinKey)
      return
    }
    // Mid-session only: never re-open a restored-closed pin on first paint.
    if (prev !== undefined) {
      ensurePreviewTab(pinKey, 'new')
    }
  },
  { immediate: true },
)

const pinnedSnapshot = ref<Artifact | null>(null)
const pinLoadError = ref(false)
watch(
  [() => effectivePin.value?.artifactId, () => effectivePin.value?.revision, showArtifactCards, () => pinTarget.value?.revision],
  async ([id, revision, visible], _, onCleanup) => {
    if (pinnedSnapshot.value?.id !== id || pinnedSnapshot.value?.revision !== revision) {
      pinnedSnapshot.value = null
    }
    if (!visible || !id || !revision || pinnedSnapshot.value) return
    const a = pinTarget.value
    if (!a) return
    const controller = new AbortController()
    onCleanup(() => controller.abort())
    pinLoadError.value = false
    try {
      const snapshot = await versions.loadRevision(a, revision, controller.signal, readSession(a))
      if (!controller.signal.aborted) pinnedSnapshot.value = snapshot
    } catch {
      if (!controller.signal.aborted) pinLoadError.value = true
    }
  },
  { immediate: true },
)
// Keep row identity across view changes, but always preview the selected revision.
const resolvedRows = computed(() => gridArtifacts.value.map(a => ({ a, file: resolvedArtifact(a) })))
const gridCards = computed(() => resolvedRows.value.map(({ a, file }) => ({
  a, file, thumb: !compactList.value && file ? summaryThumbs.value[artifactKey(file)]?.thumb : null,
})))
const summaryArtifacts = computed(() => resolvedRows.value
  .flatMap(({ file }) => file && wantsTextSummaryThumb(file) ? [file] : []))

function summaryFingerprint(a: Artifact) {
  return JSON.stringify([readSession(a), props.inlineContent, artifactFingerprint(a)])
}

watch(
  () => !showArtifactCards.value || compactList.value ? null : summaryArtifacts.value.map(summaryFingerprint).join('|'),
  async (fingerprint, _, onCleanup) => {
    if (fingerprint === null) return
    const ac = new AbortController()
    onCleanup(() => ac.abort())
    const next: Record<string, CachedSummary> = {}
    const pending: Artifact[] = []
    for (const a of summaryArtifacts.value) {
      const fp = summaryFingerprint(a)
      const key = artifactKey(a)
      const cached = summaryThumbs.value[key]
      if (typeof a.content === 'string') {
        next[key] = { fingerprint: fp, thumb: buildStageCardThumb(a, a.content) }
      } else if (cached?.fingerprint === fp && cached.thumb && cached.thumb.kind !== 'loading') {
        next[key] = cached
      } else if (!props.inlineContent) {
        next[key] = { fingerprint: fp, thumb: { kind: 'loading' } }
        pending.push(a)
      }
    }
    summaryThumbs.value = next
    // Keep requests sequential, but reveal each summary as soon as it arrives.
    for (const a of pending) {
      const session = readSession(a)
      const entry = summaryThumbs.value[artifactKey(a)]
      try {
        const content = session
          ? await api.sessionArtifactText(session, a.id, artifactRevision(a), ac.signal)
          : (await api.artifactContent(a.id, { signal: ac.signal })).content
        if (ac.signal.aborted) return
        entry.thumb = buildStageCardThumb(a, content)
      } catch {
        if (ac.signal.aborted) return
        entry.thumb = null
      }
    }
  },
  { immediate: true },
)

watch(
  [openIds, activeTab, novncOpen, fixedOpen, dismissedPin, listPin],
  () => {
    persistOpenState()
  },
  { deep: true },
)

watch(
  () => props.sessionId,
  (key, prev) => {
    if (key === prev) return
    const next = loadStageOpenState(key)
    dismissedPin.value = next?.dismissedPin
    listPin.value = next?.listPin
    if (splitActive.value) {
      resetSplitHome()
      return
    }
    const rid = String(props.sessionId || '').trim()
    if (!rid) {
      openIds.value = []
      activeTab.value = REACT_STAGE_TAB_GRID
      novncOpen.value = false
      fixedOpen.value = []
      fixedMounted.value = {}
      userMoved.value = false
      tabUnread.value = {}
      return
    }
    if (
      !applyRestoredOpenState(
        rid,
        stageArtifacts.value.map(artifactKey),
      )
    ) {
      openIds.value = []
      activeTab.value = REACT_STAGE_TAB_GRID
      novncOpen.value = false
      fixedOpen.value = []
      fixedMounted.value = {}
      userMoved.value = false
      tabUnread.value = {}
    }
  },
)

watch(
  () => effectiveRemoteKind.value,
  (kind) => {
    if (kind !== 'app') {
      if (!novncOpen.value) return
      const before = closableTabIds({ includeApp: true })
      const wasActive = activeTab.value === REACT_STAGE_TAB_NOVNC
      novncOpen.value = false
      if (wasActive) {
        activeTab.value = neighborTab(REACT_STAGE_TAB_NOVNC, before)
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

watch(
  () => drawer.value?.resetEpoch ?? 0,
  (epoch, prev) => {
    if (!splitActive.value || prev == null || epoch === prev) return
    resetSplitHome()
  },
)
// A split drawer stays mounted while hidden. Avoid a request per artifact
// until its cards are opened, and reuse the list across drawer toggles.
// Embedded drawers only list current revisions. Their credential cannot read main-site history.
let loadedRevisions = ''
watch(
  () => !props.inlineContent && showArtifactCards.value ? gridArtifacts.value.filter(a => !isIncoming(a)).map(artifactKey).join('|') : null,
  (revisions) => {
    if (revisions === null || revisions === loadedRevisions) return
    loadedRevisions = revisions
    for (const a of gridArtifacts.value) {
      if (a.id && !isIncoming(a)) void versions.ensureVersions(a, readSession(a))
    }
  },
  { immediate: true },
)

watch(
  () => props.sessionId,
  (sessionId, _, onCleanup) => {
    if (!sessionId) return
    onCleanup(
      registerStageLinks(sessionId, {
        hasArtifact: (name) => !!findArtifactByName(stageArtifacts.value, name),
        openArtifact: (name) => {
          const a = findArtifactByName(stageArtifacts.value, name)
          if (a) openArtifact(a)
        },
        canOpenPreview: () => showAppCard.value || effectiveRemoteKind.value === 'sandbox',
        openPreview: () => {
          if (showAppCard.value) {
            openAppTab()
            return
          }
          if (effectiveRemoteKind.value === 'sandbox') openFixed(browserPanel.value)
        },
        openUrl: openBrowserUrl,
      }),
    )
  },
  { immediate: true },
)

const canOpenUrl = computed(() => !!NovncPreviewPanel && showFixedCards.value && !!(sandboxId.value || sandboxLoadingState.value))
function openBrowserUrl(url: string) {
  if (!canOpenUrl.value) return false
  openFixed(browserPanel.value)
  browserOpenRequest.value = { url, seq: ++browserOpenSeq }
  return true
}
</script>

<template>
  <div class="artifact-stage-surface flex h-full min-h-0 flex-col bg-base" data-testid="react-artifact-stage" :data-drawer-mode="splitActive ? (drawerMode || 'closed') : undefined">
    <div
      v-if="!splitActive || !sidebar"
      v-show="!splitActive || stageTabs.length"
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
        <span class="truncate">{{ t('pages.reactArtifactStage.libraryTab') }}</span>
      </button>
      <div v-for="tab in stageTabs" :key="tab.id" :data-artifact-id="tab.artifactId" :data-revision="tab.revision"
        class="group inline-flex max-w-[240px] items-center gap-1 rounded-lg text-[13px] transition max-md:text-[11px]"
        :class="tab.selected ? 'bg-elevated text-txt' : 'text-txt3 hover:text-txt2'">
        <button type="button" role="tab" class="inline-flex min-w-0 items-center gap-2 py-1.5 pl-3 pr-1"
          :aria-selected="tab.selected" :data-testid="'react-artifact-tab-' + tab.name" @click="tab.select">
          <Icon :name="tab.icon" :size="15" />
          <span class="truncate">{{ tab.label }}</span>
          <span v-if="tab.unread" class="shrink-0 rounded border border-line px-1 py-px text-[10px] leading-none text-txt2"
            :data-testid="'react-artifact-tab-unread-' + tab.name" :data-unread="tab.unread.kind">
            {{ tab.unread.label }}
          </span>
        </button>
        <button type="button" class="react-tab-close mr-1.5 inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-txt3 hover:bg-overlay hover:text-txt"
          :aria-label="t('pages.reactArtifactStage.closeTab')" :title="t('pages.reactArtifactStage.closeTab')"
          :data-testid="'react-artifact-tab-close-' + tab.name" @click.stop="tab.close">
          <Icon name="close" :size="13" class="react-tab-close__x" />
        </button>
      </div>
      <button
        v-if="splitActive && !newTabOpen"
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

    <div v-show="showingGrid" class="min-h-0 flex-1 overflow-x-hidden overflow-y-auto p-4" :class="{ 'sidebar-home': splitActive }" data-testid="react-artifact-grid">
      <div :class="{ 'sidebar-inner': splitActive }">
      <SidebarLauncher v-if="splitActive" ref="launcher" v-model:search="currentLauncher.query" v-model:source="currentLauncher.source" v-model:list="listView"
        :tools="fixedCards" :loading="loadingTools" :can-open-url="canOpenUrl"
        :count="filtered ? gridArtifacts.length : stageArtifacts.length" :has-sources="!!gridSession"
        @open="onFixedCard" @url="openBrowserUrl" @first="gridArtifacts[0] && openArtifact(gridArtifacts[0])" />
      <div
        v-if="!showGridCards"
        class="flex h-full min-h-[160px] flex-col items-center justify-center text-center text-[12px] text-txt3"
        data-testid="react-artifact-grid-empty"
      >
        <Icon name="artifact" :size="26" class="mb-2 opacity-40" />
        {{ t('pages.reactArtifactStage.gridEmpty') }}
      </div>
      <template v-else>
      <div v-if="!splitActive && showArtifactCards && gridSession" class="mb-3 flex flex-wrap items-center gap-2">
        <input
          v-model="currentLauncher.query" type="search" data-testid="artifact-grid-search"
          :placeholder="t('pages.reactArtifactStage.search')" :aria-label="t('pages.reactArtifactStage.search')"
          class="h-9 min-w-0 flex-1 rounded-lg border border-line bg-surface px-3 text-[13px] text-txt"
        />
        <ArtifactSourcePicker v-model="currentLauncher.source" />
      </div>
      <p v-if="showArtifactCards && filtered && !gridArtifacts.length && !failed && !loading"
        class="py-6 text-center text-[12px] text-txt3">{{ t('pages.reactArtifactStage.noResults') }}</p>
      <p
        v-if="showSplitArtifactEmpty"
        class="py-6 text-center text-[12px] text-txt3"
        data-testid="react-artifact-split-empty"
      >{{ t('pages.reactArtifactStage.gridEmpty') }}</p>
      <div
        v-if="(showResourceCards && fixedCards.length) || (showArtifactCards && gridArtifacts.length)"
        :class="cardLayout.grid"
      >
        <template v-if="showResourceCards && loadingTools">
          <div v-for="n in fixedCards.length + 1" :key="n" class="app-skeleton__block h-[163px] rounded-lg"
            aria-hidden="true" data-testid="resource-card-skeleton" />
        </template>
        <template v-else-if="showResourceCards">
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
          v-for="{ a, file, thumb } in gridCards"
          :key="artifactKey(a)"
          role="button"
          tabindex="0"
          class="relative overflow-hidden text-left"
          :class="cardLayout.card"
          :data-artifact-id="a.id" :data-revision="artifactRevision(a)"
          :data-testid="'react-artifact-card-' + a.name"
          @click="openArtifact(a)"
          @keydown.enter.self.prevent="openArtifact(a)"
          @keydown.space.self.prevent="openArtifact(a)"
        >
          <button v-if="splitActive" class="file-pin" type="button" :aria-pressed="listTarget === a"
            :aria-label="t(listTarget === a ? 'pages.reactArtifactStage.unpin' : 'pages.reactArtifactStage.pin', { name: a.name })"
            @click.stop="toggleListPin(a)"><Icon name="pin" :size="14" /></button>
          <div class="relative" :class="compactList ? 'file-row-cover' : 'artifact-card-cover h-[110px] overflow-hidden bg-elevated'">
            <template v-if="!splitActive">
              <span
                class="absolute left-2 top-2 z-[1] rounded-[4px] bg-ok/15 px-[5px] py-[3px] text-[10px] font-semibold leading-none text-ok"
                data-testid="react-artifact-kind-badge"
              >{{ t('pages.reactArtifactStage.artifactBadge') }}</span>
              <span class="artifact-paper-corner" aria-hidden="true" />
            </template>
            <div
              v-if="thumb?.kind === 'text'"
              class="artifact-card-summary pointer-events-none h-full overflow-hidden border-b border-line px-3 pb-2 pt-7"
              data-testid="react-artifact-card-summary"
            >
              <div
                v-if="thumb.title"
                class="line-clamp-2 text-[12px] font-semibold leading-snug text-txt"
              >{{ thumb.title }}</div>
              <div
                v-if="thumb.summary"
                class="mt-1.5 line-clamp-4 text-[11px] leading-snug text-txt2"
              >{{ thumb.summary }}</div>
            </div>
            <div
              v-else-if="thumb?.kind === 'html'"
              class="pointer-events-none h-full w-full"
              inert
            >
              <HtmlPreview :html="thumb.html" mode="demo" :enlargeable="false" />
            </div>
            <ArtifactCardThumbnail v-else
              :file="splitActive && !inlineContent ? file : null"
              :read-session="readSession(a)"
              :compact="compactList"
              :pending="thumb?.kind === 'loading' || (!file && !pinLoadError)"
            >
              <div class="flex h-full items-center justify-center text-txt3">
                <FileTypeIcon v-if="splitActive" v-bind="fileBadge(file ?? a)" :class="{ 'h-[51px] w-[42px]': !compactList }" />
                <Icon v-else :name="kindIcon[a.kind] || 'artifact'" :size="28" class="opacity-50" />
              </div>
            </ArtifactCardThumbnail>
          </div>
          <div :class="cardLayout.caption">
            <div class="flex items-center gap-1.5">
              <div class="artifact-card-title min-w-0 truncate text-[12px] font-medium text-txt" :title="artifactTitle(a)">{{ artifactTitle(a) }}</div>
              <span
                v-if="artifactReadonly(a)"
                class="shrink-0 rounded border border-line px-1 py-px text-[10px] text-txt3"
                data-testid="react-artifact-card-readonly"
              >{{ t('pages.reactArtifactStage.readonlyBadge') }}</span>
            </div>
            <div class="mt-0.5 flex items-center gap-1" :class="{ 'justify-between': !compactList }">
              <div class="artifact-card-meta min-w-0 truncate text-[11px] text-txt3">
                {{ metaLine(file) }}
              </div>
              <span v-if="compactList" class="text-txt3">·</span>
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
                @select="selectVersion(a, $event)"
              />
              <span v-else-if="compactList || !splitActive || isIncoming(a) || (fixedRevision(a) ?? artifactRevision(a)) > 1"
                class="shrink-0 text-[11px] text-txt2">v{{ fixedRevision(a) ?? artifactRevision(a) }}</span>
              <span v-if="compactList" class="truncate text-[11px] text-txt3" data-testid="artifact-card-source" :title="a.sessionId">
                · {{ isIncoming(a) ? t(a.shared ? 'pages.reactArtifactStage.shared' : 'pages.reactArtifactStage.referenced') : relTime(a.updatedAt || a.createdAt) }}
              </span>
            </div>
            <div v-if="!compactList && (!splitActive || a.shared || a.referenced)" class="mt-1 flex flex-wrap items-center gap-x-1.5 text-[11px] text-txt2" data-testid="artifact-card-source">
              <span v-if="a === listTarget" class="font-medium text-accent">{{ t('pages.reactArtifactStage.pinned') }}</span>
              <span v-if="!isIncoming(a)">{{ t('pages.reactArtifactStage.local') }}</span>
              <span v-if="a.shared">{{ t('pages.reactArtifactStage.shared') }}</span>
              <span v-if="a.referenced">{{ t('pages.reactArtifactStage.referenced') }}</span>
              <span v-if="isIncoming(a)" class="min-w-0 truncate" :title="a.sessionId">{{ a.sessionId }}</span>
            </div>
          </div>
        </div>
        </template>
      </div>
      <button v-if="showArtifactCards && (cursor || failed || loading)" type="button" data-testid="artifact-grid-more"
        class="mt-3 w-full rounded-lg border border-line px-3 py-2 text-[13px] text-txt2 hover:bg-elevated" :disabled="loading" @click="load">
        {{ t(loading ? 'pages.artifactPreview.loading' : failed ? 'pages.reactArtifactStage.retry' : 'pages.reactArtifactStage.loadMore') }}
      </button>
      <div
        v-if="showNoArtifactHint && !splitActive"
        class="mt-4 rounded-lg border border-dashed border-line px-3 py-[22px] text-center"
        data-testid="react-artifact-grid-empty-hint"
      >
        <div class="text-[12px] font-semibold text-txt2">{{ t('pages.reactArtifactStage.libraryTab') }}</div>
        <p class="mt-1.5 text-[12px] text-txt3">{{ t('pages.reactArtifactStage.gridEmpty') }}</p>
      </div>
      </template>
      </div>
    </div>

    <div
      v-for="a in openPreviews"
      v-show="activePreviewId === artifactKey(a)"
      :key="isIncoming(a) ? artifactKey(a) : a.id"
      :data-artifact-id="a.id" :data-revision="artifactRevision(a)"
      class="flex min-h-0 flex-1 flex-col"
      :data-testid="'react-artifact-preview-' + a.name"
    >
      <!-- A pin can take a round trip to resolve. Hide the previous revision
           without destroying this tab's editor until the tab or session closes. -->
      <KeepAlive :key="sessionId">
        <ArtifactPreview
          v-if="resolvedArtifact(a)"
          :artifact="resolvedArtifact(a)"
          :fixed-revision="fixedRevision(a)"
          :read-session="readSession(a)"
          :read-only="inlineContent || hideAppPreview || isIncoming(a)"
          hide-delete
          hide-version-chip
          hide-file-row
          :preview-active="activePreviewId === artifactKey(a)"
          class="min-h-0 flex-1"
        />
        <div v-else class="p-4 text-sm text-txt3">
          {{ t(pinLoadError ? 'pages.artifactPreview.loadFailed' : 'pages.artifactPreview.loading') }}
        </div>
      </KeepAlive>
    </div>

    <div
      v-if="fixedOpen.includes('ide')"
      v-show="activeTab === 'ide'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-ide"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <SandboxStageSurface
        v-else
        kind="ide"
        :work-dir="workDir"
        :sandbox="sandboxView"
        :loading="sandboxLoadingState"
        :active="activeTab === 'ide'"
        class="min-h-0 flex-1"
      />
    </div>
    <div
      v-if="fixedOpen.includes('terminal')"
      v-show="activeTab === 'terminal'"
      class="flex min-h-0 flex-1 flex-col"
      data-testid="react-artifact-preview-terminal"
    >
      <SandboxPausedPlaceholder v-if="sandboxPaused" :waking="sandboxWaking" class="min-h-0 flex-1" @resume="emit('resume')" />
      <SandboxStageSurface
        v-else
        kind="terminal"
        :session-id="sessionId"
        :sandbox="sandboxView"
        :sandbox-unavailable="sandboxUnavailable"
        :loading="sandboxLoadingState"
        :active="activeTab === 'terminal'"
        class="min-h-0 flex-1"
      />
    </div>
    <div
      v-if="NovncPreviewPanel && fixedMounted.browser"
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
        {{ sandboxLoadingState ? t('pages.appPreview.loading') : t('pages.sandboxStage.novncMissing') }}
      </div>
    </div>
    <div
      v-if="NovncPreviewPanel && fixedMounted.computer"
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
        {{ sandboxLoadingState ? t('pages.appPreview.loading') : t('pages.sandboxStage.novncMissing') }}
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
        :session-id="sessionId"
        :shared="shared"
        :registered-preview="registeredPreview"
        :resident-sandbox-id="sandboxId"
        :sandbox-unavailable="sandboxUnavailable"
        :sandbox-paused="sandboxPaused"
        :sandbox-waking="sandboxWaking"
        fill
        @resume="emit('resume')"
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
        :session-id="sessionId"
        :loading="sandboxLoadingState"
        :active="activeTab === 'log'"
        class="min-h-0 flex-1"
      />
    </div>
  </div>
</template>

<style scoped>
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
.sidebar-home { container-type: inline-size; background: rgb(var(--c-surface)); }
.sidebar-inner { max-width: 720px; margin: 0 auto; padding: clamp(6px, 4cqi, 30px) clamp(0px, 4cqi, 28px); }
.file-gallery {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px 14px;
  padding-top: 4px;
}
@container (max-width: 580px) {
  .file-gallery { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px 12px; }
}
@container (max-width: 310px) {
  .file-gallery { grid-template-columns: minmax(0, 1fr); }
}
.gallery-card { align-self: start; cursor: pointer; border-radius: 10px; }
.gallery-caption { padding: 8px 2px 0; }
.gallery-card .artifact-card-cover {
  height: auto;
  aspect-ratio: 16 / 10;
  border-radius: 10px;
  background: rgb(var(--c-txt) / .04);
  box-shadow: none;
}
.gallery-card .artifact-card-cover::after {
  content: '';
  position: absolute;
  inset: 0;
  pointer-events: none;
  border-radius: inherit;
  border: 1px solid rgb(var(--c-txt) / .09);
}
.gallery-card .artifact-card-title { color: rgb(var(--c-txt)); font-size: 13px; line-height: 18px; }
.gallery-card .artifact-card-meta { color: light-dark(rgb(var(--c-txt3) / .9), rgb(var(--c-txt2))); line-height: 16px; }
.gallery-card .artifact-card-summary { padding-top: 12px; border: none; }
.gallery-card:focus-visible { outline: 2px solid rgb(var(--c-accent)); outline-offset: 3px; }
@media (hover: hover) {
  .gallery-card .file-pin { box-shadow: 0 1px 5px rgb(0 0 0 / .14); color: rgb(var(--c-txt2)); }
  .gallery-card:hover .artifact-card-cover::after { border-color: rgb(var(--c-txt) / .26); }
}
@media (hover: none) {
  .gallery-caption { padding-right: 32px; }
  .gallery-card .file-pin { top: auto; right: 0; bottom: 0; width: 32px; height: 36px; background: transparent; }
}
.file-row { display: flex; align-items: center; gap: 11px; border-radius: 10px; padding: 8px 40px 8px 8px; cursor: pointer; }
.file-row-cover { flex: none; width: 68px; height: 42px; }
@container (max-width: 420px) {
  .file-row-cover { width: 56px; height: 38px; }
}
.file-row:hover { background: rgb(var(--c-txt) / .04); }
.file-row .artifact-card-title { font-size: 13px; }
.file-pin { position: absolute; z-index: 2; top: 8px; right: 8px; display: grid; place-items: center; width: 28px; height: 28px; border-radius: 50%; color: var(--ra-muted); background: var(--ra-surface); }
.file-row .file-pin { top: calc(50% - 14px); background: transparent; }
.file-pin[aria-pressed=true], .file-pin:hover { color: var(--ra-accent); }
.file-pin[aria-pressed=true] :deep(svg) { fill: currentColor; }
@media (hover: hover) {
  .file-pin[aria-pressed=false]:not(:focus-visible) { opacity: 0; }
  :hover > .file-pin[aria-pressed=false] { opacity: 1; }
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
