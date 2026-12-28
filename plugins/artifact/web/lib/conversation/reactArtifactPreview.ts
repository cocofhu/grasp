import { selectedPlugins } from '@/plugins/api/product'
import type { ArtifactPin } from '@/plugins/api/transport/apiTypes'
import type { Artifact } from '@/plugins/api/shared/types'
export const REACT_STAGE_TAB_GRID = 'grid'
export const REACT_STAGE_TAB_NOVNC = 'novnc'
const PREVIEW_TAB_PREFIX = 'preview:'

export type ReactStageRemoteKind = 'sandbox' | 'app' | 'off'

export type ArtifactVersionMeta = {
  artifactId: string
  revision: number
  sizeBytes: number
  createdAt: string
  kind?: Artifact['kind']
  mimeType?: string
}

export type ArtifactVersionChoice = {
  index: number
  revision: number
  latest: boolean
  available: boolean
}

/** Live row + archived snapshots → user-visible v1..vN (live is always last). */
export function buildArtifactVersionChoices(
  liveRevision: number,
  archived: ArtifactVersionMeta[] | null | undefined,
): ArtifactVersionChoice[] {
  const live = artifactRevision({ revision: liveRevision })
  const seen = new Set<number>()
  const choices: ArtifactVersionChoice[] = []
  // A paginated envelope is not a version list; iterating it blanks the stage.
  const rows = Array.isArray(archived) ? archived : []
  for (const row of rows) {
    const rev = artifactRevision(row)
    if (rev === live || seen.has(rev)) continue
    seen.add(rev)
    choices.push({ index: rev, revision: rev, latest: false, available: true })
  }
  choices.sort((a, b) => a.revision - b.revision)
  choices.push({ index: live, revision: live, latest: true, available: true })
  return choices
}

export function resolveStageRemoteKind(opts: {
  remoteKind?: ReactStageRemoteKind | null
  sessionId?: string | null
  inlineContent?: boolean
}): ReactStageRemoteKind {
  if (opts.remoteKind) return opts.remoteKind
  if (opts.inlineContent) return 'off'
  if (opts.sessionId) return 'sandbox'
  return 'off'
}

// Artifact names are exact session keys. Only an entirely blank name is absent.
export function exactArtifactName(value: unknown): string {
  return typeof value === 'string' && value.trim() ? value : ''
}

export function previewTabId(id: string): string {
  return PREVIEW_TAB_PREFIX + id
}

export function previewTabArtifactId(tabId: string): string | null {
  if (!tabId.startsWith(PREVIEW_TAB_PREFIX)) return null
  const n = tabId.slice(PREVIEW_TAB_PREFIX.length)
  return n || null
}

/** Append a preview tab; clicking an already-open artifact only focuses it. */
export function openStagePreviewTab(openIds: string[], id: string): string[] {
  if (!id) return openIds
  if (openIds.includes(id)) return openIds
  return [...openIds, id]
}

export function closeStagePreviewTab(openIds: string[], id: string): string[] {
  return openIds.filter((n) => n !== id)
}

const KIND_I18N: Record<string, string> = {
  html: 'pages.reactArtifactStage.kindHtml',
  json: 'pages.reactArtifactStage.kindJson',
  markdown: 'pages.reactArtifactStage.kindMarkdown',
  yaml: 'pages.reactArtifactStage.kindYaml',
  image: 'pages.reactArtifactStage.kindImage',
  text: 'pages.reactArtifactStage.kindText',
}

export function artifactKindLabelKey(kind: string | undefined): string {
  return KIND_I18N[kind || ''] || 'pages.reactArtifactStage.kindFile'
}

export function artifactRevision(a: Pick<Artifact, 'revision'> | null | undefined): number {
  const n = a?.revision
  if (typeof n === 'number' && Number.isFinite(n) && n >= 1) return Math.floor(n)
  return 1
}

/** One tab, preview and thumbnail per immutable revision. */
export function artifactKey(a: Pick<Artifact, 'id' | 'revision'>): string {
  return `${a.id}:${artifactRevision(a)}`
}

export function isIncoming(a: Artifact): boolean {
  return !a.local && !!(a.shared || a.referenced)
}

export function findArtifactByName(artifacts: Artifact[], name: string | null | undefined): Artifact | null {
  const n = exactArtifactName(name)
  if (!n) return null
  const matches = artifacts.filter((a) => a.name === n)
  return matches.length === 1 ? matches[0] : null
}

export function resolveEffectivePreviewPin(opts: {
  previewArtifact?: ArtifactPin | null
  artifacts: Artifact[]
}): ArtifactPin | null {
  const pin = opts.previewArtifact
  return pin && opts.artifacts.some((a) => a.id === pin.artifactId && !isIncoming(a)) ? pin : null
}

function isHtmlStageArtifact(artifact: Pick<Artifact, 'kind' | 'name'>) {
  return artifact.kind === 'html' || /\.html?$/i.test(artifact.name)
}

export function shouldActivatePinnedPreview(pin: ArtifactPin | null, previous?: ArtifactPin | null): boolean {
  return !!pin && (pin.artifactId !== previous?.artifactId || pin.revision !== previous.revision)
}

export function artifactFingerprint(a: Artifact | null | undefined): string {
  if (!a) return ''
  return `${a.id}:${a.updatedAt || ''}:${a.revision ?? ''}:${a.sizeBytes}:${a.content?.length ?? ''}`
}

export type StageTabUnreadKind = 'new' | 'updated'

/** Idle chrome tabs where auto-pin / pin may steal focus without interrupting reading. */
export function isIdleStageTab(activeTab: string | null | undefined): boolean {
  return String(activeTab || '').trim() === REACT_STAGE_TAB_GRID
}

/**
 * Whether to switch focus after ensuring a tab is open.
 * Idle chrome (empty/grid) always allows focus.
 * Auto-pin (onlyIdle) never yanks an already-open preview/remote tab.
 * Explicit pin_artifact may steal until the user has moved tabs.
 */
export function shouldFocusPinnedOrAutoTab(opts: {
  userMoved: boolean
  activeTab: string
  /** When true, only empty/grid may take focus (fingerprint auto-pin). */
  onlyIdle?: boolean
}): boolean {
  if (isIdleStageTab(opts.activeTab)) return true
  if (opts.onlyIdle) return false
  return !opts.userMoved
}

export function markStageTabUnread(
  marks: Record<string, StageTabUnreadKind>,
  id: string,
  kind: StageTabUnreadKind,
): Record<string, StageTabUnreadKind> {
  if (!id) return marks
  const prev = marks[id]
  // Prefer sticky "new" until the tab is opened; do not downgrade to "updated".
  if (prev === 'new' && kind === 'updated') return marks
  if (prev === kind) return marks
  return { ...marks, [id]: kind }
}

export function clearStageTabUnread(
  marks: Record<string, StageTabUnreadKind>,
  id: string,
): Record<string, StageTabUnreadKind> {
  if (!id || !(id in marks)) return marks
  const next = { ...marks }
  delete next[id]
  return next
}

/** Prefer a text summary for JSON and HTML. Otherwise render isolated HTML. */
export type StageCardThumb =
  | { kind: 'text'; title: string; summary: string }
  | { kind: 'html'; html: string }

const FRIENDLY_NAME_KEYS: Record<string, string> = {
  'plan.json': 'common.artifactLabels.plan',
  'clarified_requirement.json': 'common.artifactLabels.clarifiedRequirement',
  'research.json': 'common.artifactLabels.research',
  'root_cause.json': 'common.artifactLabels.rootCause',
  'test_result.json': 'common.artifactLabels.testResult',
  'review.json': 'common.artifactLabels.review',
  'implementation_result.json': 'common.artifactLabels.implementationResult',
  'merge_request.json': 'common.artifactLabels.mergeRequest',
  'preflight.json': 'common.artifactLabels.preflight',
}

/** i18n key for reserved product display names; null → keep technical file name. */
export function artifactFriendlyNameKey(name: string | null | undefined): string | null {
  const base = exactArtifactName(name)
  if (!base) return null
  if (FRIENDLY_NAME_KEYS[base]) return FRIENDLY_NAME_KEYS[base]
  return null
}

export function artifactTechnicalDisplayName(name: string | null | undefined): string {
  return exactArtifactName(name)
}

function nonemptyText(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

/** Root-level title/summary from known contract JSON; either field is enough. */
export function parseStructuredArtifactSummary(content: string | null | undefined): {
  title: string
  summary: string
} | null {
  const raw = String(content || '').trim()
  if (!raw) return null
  try {
    const data = JSON.parse(raw) as Record<string, unknown>
    if (!data || typeof data !== 'object' || Array.isArray(data)) return null
    const title = nonemptyText(data.title)
    const summary = nonemptyText(data.summary)
    if (!title && !summary) return null
    return { title, summary }
  } catch {
    return null
  }
}

function decodeHtmlEntities(s: string): string {
  return s
    .replace(/&nbsp;/gi, ' ')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
    .replace(/&#(\d+);/g, (_, n) => String.fromCharCode(Number(n)))
    .replace(/&amp;/gi, '&')
}

function stripTags(html: string): string {
  return decodeHtmlEntities(html.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim())
}

/**
 * Light HTML peep for visual preview pages: title/h1 + meta description / banner p.
 * Returns null when neither title nor summary can be extracted.
 */
export function extractVisualHtmlSummary(html: string | null | undefined): {
  title: string
  summary: string
} | null {
  const raw = String(html || '')
  if (!raw.trim()) return null

  let title = ''
  const titleMatch = raw.match(/<title[^>]*>([\s\S]*?)<\/title>/i)
  if (titleMatch) title = stripTags(titleMatch[1])
  if (!title) {
    const h1Match = raw.match(/<h1[^>]*>([\s\S]*?)<\/h1>/i)
    if (h1Match) title = stripTags(h1Match[1])
  }

  let summary = ''
  const metaMatch = raw.match(
    /<meta[^>]+name=["']description["'][^>]*content=["']([^"']*)["'][^>]*>/i,
  ) || raw.match(
    /<meta[^>]+content=["']([^"']*)["'][^>]*name=["']description["'][^>]*>/i,
  )
  if (metaMatch) summary = decodeHtmlEntities(metaMatch[1]).trim()
  if (!summary) {
    const bannerP = raw.match(/<div[^>]*class=["'][^"']*\bbanner\b[^"']*["'][^>]*>[\s\S]*?<p[^>]*>([\s\S]*?)<\/p>/i)
    if (bannerP) summary = stripTags(bannerP[1])
  }
  if (!summary) {
    const pMatch = raw.match(/<p[^>]*>([\s\S]*?)<\/p>/i)
    if (pMatch) {
      const t = stripTags(pMatch[1])
      if (t && t !== title) summary = t
    }
  }

  if (!title && !summary) return null
  return { title, summary }
}

/** Whether this grid card should try text summary peep (vs HtmlPreview / icon). */
export function wantsTextSummaryThumb(artifact: Pick<Artifact, 'kind' | 'name'> | null | undefined): boolean {
  return !!artifact && (artifact.kind === 'json' || isHtmlStageArtifact(artifact))
}

/** Build StageCardThumb from fetched content; null → keep document icon. */
export function buildStageCardThumb(
  artifact: Pick<Artifact, 'kind' | 'name'> | null | undefined,
  content: string | null | undefined,
): StageCardThumb | null {
  if (!artifact) return null
  const body = content ?? ''
  if (wantsTextSummaryThumb(artifact)) {
    const peep =
      artifact.kind === 'json'
        ? parseStructuredArtifactSummary(body)
        : extractVisualHtmlSummary(body)
    if (peep && (artifact.kind === 'json' || peep.summary || /<title[ >]/i.test(body))) {
      return { kind: 'text', title: peep.title, summary: peep.summary }
    }
  }
  if (artifact.kind === 'html' || isHtmlStageArtifact(artifact)) {
    if (!String(body).trim()) return null
    return { kind: 'html', html: body }
  }
  return null
}

const FIXED_STAGE_PANEL_IDS = new Set(['ide', 'terminal', 'log', ...(selectedPlugins.has('desktop-browser') ? ['browser', 'computer'] : [])])

/** Keep only IDE / terminal / browser / computer / log ids, in first-seen order. */
function normalizeFixedOpen(raw: unknown): string[] {
  if (!Array.isArray(raw)) return []
  const out: string[] = []
  for (const item of raw) {
    const id = String(item || '').trim()
    if (!FIXED_STAGE_PANEL_IDS.has(id) || out.includes(id)) continue
    out.push(id)
  }
  return out
}

type StageOpenState = {
  openIds: string[]
  activeTab: string
  novncOpen: boolean
  /** Open IDE / terminal / browser / log tabs. App preview stays on novncOpen. */
  fixedOpen?: string[]
  /** Closing a tab suppresses only this exact platform pin. */
  dismissedPin?: ArtifactPin
  /** Local ordering override, independent of the producer's preview. */
  listPin?: string
}

const STAGE_OPEN_PREFIX = 'grasp.reactStageOpen:'
const stageOpenMemory = new Map<string, StageOpenState>()

export function stageOpenStateStorageKey(sessionId?: string | null): string {
  return `${STAGE_OPEN_PREFIX}${String(sessionId || '').trim()}`
}

function copyStageOpenState(state: StageOpenState): StageOpenState {
  const fixedOpen = normalizeFixedOpen(state.fixedOpen)
  const next: StageOpenState = {
    openIds: [...state.openIds],
    activeTab: restoredTabId(state.activeTab),
    novncOpen: !!state.novncOpen,
  }
  if (fixedOpen.length) next.fixedOpen = fixedOpen
  const pin = state.dismissedPin
  if (pin && typeof pin.artifactId === 'string' && (pin.revision === undefined || Number.isSafeInteger(pin.revision))) {
    next.dismissedPin = { artifactId: pin.artifactId, revision: pin.revision }
  }
  if (typeof state.listPin === 'string') next.listPin = state.listPin
  return next
}

function fallbackStageTab(openIds: string[], novncOpen: boolean, fixedOpen: string[]): string {
  if (openIds.length) return previewTabId(openIds[openIds.length - 1])
  if (novncOpen) return REACT_STAGE_TAB_NOVNC
  if (fixedOpen.length) return fixedOpen[fixedOpen.length - 1]
  return REACT_STAGE_TAB_GRID
}

function restoredTabId(value: unknown): string {
  if (typeof value !== 'string') return REACT_STAGE_TAB_GRID
  if (value.startsWith(PREVIEW_TAB_PREFIX)) return value
  const tab = value.trim()
  if ((tab === 'browser' || tab === 'computer') && !FIXED_STAGE_PANEL_IDS.has(tab)) return REACT_STAGE_TAB_GRID
  return tab || REACT_STAGE_TAB_GRID
}

export function loadStageOpenState(sessionId?: string | null): StageOpenState | null {
  const rid = String(sessionId || '').trim()
  if (!rid) return null
  const key = stageOpenStateStorageKey(rid)
  const mem = stageOpenMemory.get(key)
  if (mem) return copyStageOpenState(mem)
  if (typeof sessionStorage === 'undefined') return null
  try {
    const raw = sessionStorage.getItem(key)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<StageOpenState>
    if (!parsed || !Array.isArray(parsed.openIds)) return null
    const openIds = parsed.openIds.filter((id) => typeof id === 'string' && id.length > 0)
    const state = copyStageOpenState({
      openIds,
      activeTab: parsed.activeTab ?? REACT_STAGE_TAB_GRID,
      novncOpen: !!parsed.novncOpen,
      fixedOpen: parsed.fixedOpen,
      dismissedPin: parsed.dismissedPin,
      listPin: parsed.listPin,
    })
    stageOpenMemory.set(key, state)
    return copyStageOpenState(state)
  } catch {
    return null
  }
}

export function saveStageOpenState(
  sessionId: string | null | undefined,
  state: StageOpenState,
): void {
  const rid = String(sessionId || '').trim()
  if (!rid) return
  const key = stageOpenStateStorageKey(rid)
  const next = copyStageOpenState(state)
  stageOpenMemory.set(key, next)
  if (typeof sessionStorage === 'undefined') return
  try {
    sessionStorage.setItem(key, JSON.stringify(next))
  } catch {
    // quota / private mode — memory still holds refresh-within-SPA; hard reload needs storage
  }
}

/** Drop a remembered preview so the next conversation does not reopen it. */
export function clearStageOpenState(sessionId?: string | null): void {
  const rid = String(sessionId || '').trim()
  if (!rid) return
  const key = stageOpenStateStorageKey(rid)
  stageOpenMemory.delete(key)
  if (typeof sessionStorage === 'undefined') return
  try {
    sessionStorage.removeItem(key)
  } catch {
    // private mode
  }
}

/** Apply persisted open state against currently available artifact IDs. */
export function restoreStageOpenState(
  saved: StageOpenState | null | undefined,
  availableIds: string[],
): StageOpenState | null {
  if (!saved) return null
  const fixedOpen = normalizeFixedOpen(saved.fixedOpen)
  const hasAny = saved.openIds.length > 0 || !!saved.novncOpen || fixedOpen.length > 0
  const savedTab = restoredTabId(saved.activeTab)
  if (!hasAny && savedTab === REACT_STAGE_TAB_GRID) return null

  // Artifacts may not be loaded on first paint — keep IDs; gone-filter watch prunes later.
  if (!availableIds.length) {
    return copyStageOpenState({
      ...saved,
      openIds: [...saved.openIds],
      activeTab: savedTab,
      novncOpen: !!saved.novncOpen,
      fixedOpen,
    })
  }

  const idSet = new Set(availableIds)
  const openIds = saved.openIds.filter((n) => idSet.has(n))
  let activeTab = savedTab
  const activeId = previewTabArtifactId(activeTab)
  const fixedActive = fixedOpen.includes(activeTab)
  if (activeId && !openIds.includes(activeId)) {
    activeTab = fallbackStageTab(openIds, !!saved.novncOpen, fixedOpen)
  } else if (activeTab === REACT_STAGE_TAB_NOVNC && !saved.novncOpen) {
    activeTab = fallbackStageTab(openIds, false, fixedOpen)
  } else if (fixedActive === false && FIXED_STAGE_PANEL_IDS.has(activeTab)) {
    activeTab = fallbackStageTab(openIds, !!saved.novncOpen, fixedOpen)
  }
  if (!openIds.length && !saved.novncOpen && !fixedOpen.length && activeTab === REACT_STAGE_TAB_GRID) return null
  return copyStageOpenState({
    ...saved,
    openIds,
    activeTab,
    novncOpen: !!saved.novncOpen,
    fixedOpen,
  })
}

/** Test-only: clear stage open session keys. Optional needle limits which keys are removed. */
export function resetStageOpenStateForTests(needle?: string): void {
  const match = String(needle || '').trim()
  for (const key of [...stageOpenMemory.keys()]) {
    if (!match || key.includes(match)) stageOpenMemory.delete(key)
  }
  if (typeof sessionStorage === 'undefined') return
  const keys: string[] = []
  for (let i = 0; i < sessionStorage.length; i++) {
    const k = sessionStorage.key(i)
    if (!k?.startsWith(STAGE_OPEN_PREFIX)) continue
    if (match && !k.includes(match)) continue
    keys.push(k)
  }
  for (const k of keys) sessionStorage.removeItem(k)
}
