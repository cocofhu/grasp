import type { Artifact } from '@/lib/shared/types'
const FEEDBACK_INDEX_NAME = 'feedback_index.json'
const FEEDBACK_PREFIX = 'feedback.'
const PREVIEW_ANNOTATIONS_ARTIFACT = 'preview_annotations.json'

const BOOKKEEPING_EXACT_NAMES = new Set([
  FEEDBACK_INDEX_NAME,
  PREVIEW_ANNOTATIONS_ARTIFACT,
])

export const REACT_STAGE_TAB_GRID = 'grid'
export const REACT_STAGE_TAB_NOVNC = 'novnc'
const PREVIEW_TAB_PREFIX = 'preview:'

export type ReactStageRemoteKind = 'sandbox' | 'app' | 'off'

/** Own-node artifacts can be annotated; foreign / unnamed-own stay view-only. */
export function isOwnNodeArtifact(artifact: Pick<Artifact, 'nodeId'> | null | undefined, nodeId?: string | null): boolean {
  const own = String(nodeId || '').trim()
  if (!own) return true
  const artNode = String(artifact?.nodeId || '').trim()
  if (!artNode) return true
  return artNode === own
}

export function canAnnotateStageArtifact(
  annotatable: boolean,
  artifact: (Pick<Artifact, 'nodeId'> & Partial<Pick<Artifact, 'id'>>) | null | undefined,
  nodeId?: string | null,
): boolean {
  return !!annotatable && isOwnNodeArtifact(artifact, nodeId) && !isHistoricalStageArtifact(artifact)
}

const HISTORICAL_PAGE_ID = /^historical-page:([^:]+):(\d+)$/

export function parseHistoricalStageArtifact(
  artifact: Partial<Pick<Artifact, 'id'>> | null | undefined,
): { nodeId: string; iteration: number } | null {
  const m = HISTORICAL_PAGE_ID.exec(String(artifact?.id || ''))
  if (!m) return null
  return { nodeId: m[1], iteration: Number(m[2]) }
}

export function isHistoricalStageArtifact(artifact: Partial<Pick<Artifact, 'id'>> | null | undefined): boolean {
  return parseHistoricalStageArtifact(artifact) != null
}

function visualProductPageName(): string {
  return 'page.html'
}

/** Physical copy written by finalizeVisual: `{nodeId}.page.html`. */
export function visualNodePageName(nodeId: string): string {
  return `${String(nodeId || '').trim()}.page.html`
}

function parseVisualNodePageName(name: string | null | undefined): string | null {
  const n = String(name || '')
  const suffix = '.page.html'
  if (!n.endsWith(suffix)) return null
  const nodeId = n.slice(0, -suffix.length)
  if (!nodeId || n === visualProductPageName()) return null
  return nodeId
}

/** Hide `{nodeId}.page.html` when page.html from the same visual node is also in the grid. */
export function isSamePreviewVisualCopy(
  artifact: Pick<Artifact, 'name' | 'nodeId'>,
  artifacts: Pick<Artifact, 'name' | 'nodeId'>[],
): boolean {
  const owner = parseVisualNodePageName(artifact.name)
  if (!owner) return false
  const page = artifacts.find((a) => a.name === visualProductPageName())
  if (!page) return false
  return String(page.nodeId || '').trim() === owner
}

export type ArtifactVersionMeta = {
  artifactId: string
  revision: number
  nodeId: string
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

/**
 * Grid display list: never flatten page.html#iter-N into extra cards.
 * Hide same-preview visual_{nodeId}.page.html when page.html is present.
 */
export function expandStageArtifacts(
  artifacts: Artifact[],
): Artifact[] {
  const list = artifacts.filter((a) => !isHistoricalStageArtifact(a))
  const page = list.find((a) => a.name === visualProductPageName())
  if (!page) return list
  const owner = String(page.nodeId || '').trim()
  if (!owner) return list
  const alias = visualNodePageName(owner)
  return list.filter((a) => a.name !== alias)
}

function gridArtifactBaseName(name: string): string {
  return String(name || '').replace(/#iter-\d+$/, '')
}

function isFeedbackStageArtifactName(name: string): boolean {
  return name === FEEDBACK_INDEX_NAME || name.startsWith(FEEDBACK_PREFIX)
}

/** Preview / stage lists: feedback_index.json and feedback.* names. */
export function isFeedbackArtifactName(name: string | null | undefined): boolean {
  const n = String(name || '').trim()
  if (!n) return false
  return isFeedbackStageArtifactName(gridArtifactBaseName(n))
}

/** Platform bookkeeping — hidden from the artifact grid. Everything else stays. */
export function isBookkeepingArtifact(
  artifact: Pick<Artifact, 'name' | 'nodeId'> | null | undefined,
): boolean {
  if (!artifact) return false
  const name = String(artifact.name || '').trim()
  if (!name) return false
  const base = gridArtifactBaseName(name)
  if (BOOKKEEPING_EXACT_NAMES.has(base) || isFeedbackStageArtifactName(base)) return true
  if (parseVisualNodePageName(base)) return true
  return false
}

/** Artifact grid subset; preview tabs / pins still use the unfiltered stage list. */
export function filterStageGridArtifacts(artifacts: Artifact[]): Artifact[] {
  return artifacts.filter((a) => !isBookkeepingArtifact(a))
}

/**
 * Grid cards: known products, plus the effective pin so a closed auto-pin
 * (e.g. react demo HTML) remains reopenable from the artifact grid.
 */
export function stageGridArtifactsWithPin(
  artifacts: Artifact[],
  pin?: string | null,
): Artifact[] {
  const filtered = filterStageGridArtifacts(artifacts)
  const name = String(pin || '').trim()
  if (!name || filtered.some((a) => a.name === name)) return filtered
  const pinned = artifacts.find((a) => a.name === name)
  if (!pinned) return filtered
  const keepIds = new Set(filtered.map((a) => a.id))
  keepIds.add(pinned.id)
  return artifacts.filter((a) => keepIds.has(a.id))
}

export function resolveStageRemoteKind(opts: {
  remoteKind?: ReactStageRemoteKind | null
  runId?: string | null
  nodeId?: string | null
  inlineContent?: boolean
}): ReactStageRemoteKind {
  if (opts.remoteKind) return opts.remoteKind
  if (opts.inlineContent) return 'off'
  if (opts.runId && opts.nodeId) return 'sandbox'
  return 'off'
}

export function previewTabId(name: string): string {
  return PREVIEW_TAB_PREFIX + name
}

export function previewTabName(tabId: string): string | null {
  if (!tabId.startsWith(PREVIEW_TAB_PREFIX)) return null
  const n = tabId.slice(PREVIEW_TAB_PREFIX.length)
  return n || null
}

/** Append a preview tab; clicking an already-open artifact only focuses it. */
export function openStagePreviewTab(openNames: string[], name: string): string[] {
  const n = String(name || '').trim()
  if (!n) return openNames
  if (openNames.includes(n)) return openNames
  return [...openNames, n]
}

export function closeStagePreviewTab(openNames: string[], name: string): string[] {
  return openNames.filter((n) => n !== name)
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

export function findArtifactByName(artifacts: Artifact[], name: string | null | undefined): Artifact | null {
  const n = String(name || '').trim()
  if (!n) return null
  return artifacts.find((a) => a.name === n) || null
}

export function resolveEffectivePreviewPin(opts: {
  previewArtifact?: string | null
  artifacts: Artifact[]
}): string {
  const artifacts = opts.artifacts || []
  const names = artifacts.map((a) => a.name)
  const pin = String(opts.previewArtifact || '').trim()
  if (pin) {
    return names.includes(pin) ? pin : ''
  }
  return ''
}

function isHtmlStageArtifact(artifact: Pick<Artifact, 'kind' | 'name'>) {
  return artifact.kind === 'html' || /\.html?$/i.test(artifact.name)
}

export function shouldActivatePinnedPreview(
  pin: string,
  names: string[],
  prevPin?: string,
  prevNames?: string[],
  userMoved = false,
): boolean {
  if (userMoved) return false
  const n = String(pin || '').trim()
  if (!n || !names.includes(n)) return false
  if (prevPin === undefined || prevNames === undefined) return true
  return n !== prevPin || !prevNames.includes(n)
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
 * Explicit set_artifact_preview may steal until the user has moved tabs.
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
  name: string,
  kind: StageTabUnreadKind,
): Record<string, StageTabUnreadKind> {
  const n = String(name || '').trim()
  if (!n) return marks
  const prev = marks[n]
  // Prefer sticky "new" until the tab is opened; do not downgrade to "updated".
  if (prev === 'new' && kind === 'updated') return marks
  if (prev === kind) return marks
  return { ...marks, [n]: kind }
}

export function clearStageTabUnread(
  marks: Record<string, StageTabUnreadKind>,
  name: string,
): Record<string, StageTabUnreadKind> {
  const n = String(name || '').trim()
  if (!n || !(n in marks)) return marks
  const next = { ...marks }
  delete next[n]
  return next
}

/** Card thumb: text peep for known JSON / visual HTML; HtmlPreview for other grid HTML. */
export type StageCardThumb =
  | { kind: 'text'; title: string; summary: string }
  | { kind: 'html'; html: string }

const FRIENDLY_NAME_KEYS: Record<string, string> = {
  'plan.json': 'common.gateBodyLabels.plan',
  'clarified_requirement.json': 'common.gateBodyLabels.clarifiedRequirement',
  'research.json': 'common.gateBodyLabels.research',
  'root_cause.json': 'common.gateBodyLabels.rootCause',
  'test_result.json': 'common.gateBodyLabels.testResult',
  'review.json': 'common.gateBodyLabels.review',
  'implementation_result.json': 'common.gateBodyLabels.implementationResult',
  'merge_request.json': 'common.gateBodyLabels.mergeRequest',
  'preflight.json': 'common.gateBodyLabels.preflight',
}

/** page.html and same-content visual_{node}.page.html share one friendly label. */
export function isVisualPreviewArtifactName(name: string | null | undefined): boolean {
  const base = gridArtifactBaseName(String(name || '').trim())
  if (!base) return false
  if (base === visualProductPageName()) return true
  return parseVisualNodePageName(base) != null
}

/** i18n key for reserved product display names; null → keep technical file name. */
export function artifactFriendlyNameKey(name: string | null | undefined): string | null {
  const base = gridArtifactBaseName(String(name || '').trim())
  if (!base) return null
  if (FRIENDLY_NAME_KEYS[base]) return FRIENDLY_NAME_KEYS[base]
  if (isVisualPreviewArtifactName(base)) return 'common.gateBodyLabels.pagePreview'
  return null
}

/** Technical file name shown in meta (strip historical #iter-N suffix for display). */
export function artifactTechnicalDisplayName(name: string | null | undefined): string {
  const n = String(name || '').trim()
  if (!n) return ''
  return gridArtifactBaseName(n) || n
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
  if (!artifact) return false
  if (artifact.kind === 'json') return true
  if (isVisualPreviewArtifactName(artifact.name)) return true
  return false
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
    if (!peep) return null
    return { kind: 'text', title: peep.title, summary: peep.summary }
  }
  if (artifact.kind === 'html' || isHtmlStageArtifact(artifact)) {
    if (!String(body).trim()) return null
    return { kind: 'html', html: body }
  }
  return null
}

const FIXED_STAGE_PANEL_IDS = new Set(['ide', 'terminal', 'browser', 'computer', 'log'])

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
  openNames: string[]
  activeTab: string
  novncOpen: boolean
  /** Open IDE / terminal / browser / log tabs. App preview stays on novncOpen. */
  fixedOpen?: string[]
}

const STAGE_OPEN_PREFIX = 'appr.reactStageOpen:'
const stageOpenMemory = new Map<string, StageOpenState>()

export function stageOpenStateStorageKey(runId?: string | null, nodeId?: string | null): string {
  return `${STAGE_OPEN_PREFIX}${String(runId || '').trim()}:${String(nodeId || '').trim()}`
}

function copyStageOpenState(state: StageOpenState): StageOpenState {
  const fixedOpen = normalizeFixedOpen(state.fixedOpen)
  const next: StageOpenState = {
    openNames: [...state.openNames],
    activeTab: state.activeTab,
    novncOpen: !!state.novncOpen,
  }
  if (fixedOpen.length) next.fixedOpen = fixedOpen
  return next
}

function fallbackStageTab(openNames: string[], novncOpen: boolean, fixedOpen: string[]): string {
  if (openNames.length) return previewTabId(openNames[openNames.length - 1])
  if (novncOpen) return REACT_STAGE_TAB_NOVNC
  if (fixedOpen.length) return fixedOpen[fixedOpen.length - 1]
  return REACT_STAGE_TAB_GRID
}

export function loadStageOpenState(runId?: string | null, nodeId?: string | null): StageOpenState | null {
  const rid = String(runId || '').trim()
  const nid = String(nodeId || '').trim()
  if (!rid || !nid) return null
  const key = stageOpenStateStorageKey(rid, nid)
  const mem = stageOpenMemory.get(key)
  if (mem) return copyStageOpenState(mem)
  if (typeof sessionStorage === 'undefined') return null
  try {
    const raw = sessionStorage.getItem(key)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<StageOpenState>
    if (!parsed || !Array.isArray(parsed.openNames)) return null
    const openNames = parsed.openNames.map((n) => String(n || '').trim()).filter(Boolean)
    const activeTab = String(parsed.activeTab || REACT_STAGE_TAB_GRID).trim() || REACT_STAGE_TAB_GRID
    const state = copyStageOpenState({
      openNames,
      activeTab,
      novncOpen: !!parsed.novncOpen,
      fixedOpen: parsed.fixedOpen,
    })
    stageOpenMemory.set(key, state)
    return copyStageOpenState(state)
  } catch {
    return null
  }
}

export function saveStageOpenState(
  runId: string | null | undefined,
  nodeId: string | null | undefined,
  state: StageOpenState,
): void {
  const rid = String(runId || '').trim()
  const nid = String(nodeId || '').trim()
  if (!rid || !nid) return
  const key = stageOpenStateStorageKey(rid, nid)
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
export function clearStageOpenState(runId?: string | null, nodeId?: string | null): void {
  const rid = String(runId || '').trim()
  const nid = String(nodeId || '').trim()
  if (!rid || !nid) return
  const key = stageOpenStateStorageKey(rid, nid)
  stageOpenMemory.delete(key)
  if (typeof sessionStorage === 'undefined') return
  try {
    sessionStorage.removeItem(key)
  } catch {
    // private mode
  }
}

/** Apply persisted open state against currently available artifact names. */
export function restoreStageOpenState(
  saved: StageOpenState | null | undefined,
  availableNames: string[],
): StageOpenState | null {
  if (!saved) return null
  const fixedOpen = normalizeFixedOpen(saved.fixedOpen)
  const hasAny = saved.openNames.length > 0 || !!saved.novncOpen || fixedOpen.length > 0
  const savedTab = String(saved.activeTab || '').trim() || REACT_STAGE_TAB_GRID
  if (!hasAny && savedTab === REACT_STAGE_TAB_GRID) return null

  // Artifacts may not be loaded on first paint — keep names; gone-filter watch prunes later.
  if (!availableNames.length) {
    return copyStageOpenState({
      openNames: [...saved.openNames],
      activeTab: savedTab,
      novncOpen: !!saved.novncOpen,
      fixedOpen,
    })
  }

  const nameSet = new Set(availableNames)
  const openNames = saved.openNames.filter((n) => nameSet.has(n))
  let activeTab = savedTab
  const activeName = previewTabName(activeTab)
  const fixedActive = fixedOpen.includes(activeTab)
  if (activeName && !openNames.includes(activeName)) {
    activeTab = fallbackStageTab(openNames, !!saved.novncOpen, fixedOpen)
  } else if (activeTab === REACT_STAGE_TAB_NOVNC && !saved.novncOpen) {
    activeTab = fallbackStageTab(openNames, false, fixedOpen)
  } else if (fixedActive === false && FIXED_STAGE_PANEL_IDS.has(activeTab)) {
    activeTab = fallbackStageTab(openNames, !!saved.novncOpen, fixedOpen)
  }
  if (!openNames.length && !saved.novncOpen && !fixedOpen.length && activeTab === REACT_STAGE_TAB_GRID) return null
  return copyStageOpenState({
    openNames,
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
