import type { LiveCtx, LiveEvent } from '@/lib/inbox/liveVariants'
import type { AgentPart, Artifact, ClarifyImage, ClarifyInboxItem, ClarifyTurn, GateInboxItem, GateShareInboxStatus, InboxItem, ReactForm, ReactQuestion } from '@/lib/shared/types'
import type { EmbedTicket } from '@/lib/inbox/embedChat'
import type { AgentInteraction, ReferenceInput } from '@/lib/api/apiTypes'
import type { operations } from '@/lib/api/generated/openapi'
import { apiErrorCode, apiErrorText } from '@/lib/api/apiErrors'
import { acceptLanguage } from '@/lib/shared/i18n'

export const GATE_SHARE_TTL_TIERS = ['1h', '8h', '24h', '72h', '7d'] as const
export type GateShareTTLTier = (typeof GATE_SHARE_TTL_TIERS)[number]
export const DEFAULT_GATE_SHARE_TTL: GateShareTTLTier = '24h'

export const GATE_SHARE_PERMISSION_PRESETS = ['full', 'react_only'] as const
export type GateSharePermissionPreset = (typeof GATE_SHARE_PERMISSION_PRESETS)[number]
export const DEFAULT_GATE_SHARE_PERMISSION: GateSharePermissionPreset = 'full'

export const GATE_SHARE_TOKEN_HEADER = 'X-Gate-Share-Token'
export const GATE_SHARE_REQUEST_HEADER = 'X-Gate-Share-Requested'
/** Must match server handlers.headerShareVisitor. */
const GATE_SHARE_VISITOR_HEADER = 'X-Gate-Share-Visitor'
const SHARE_VISITOR_STORAGE_KEY = 'grasp.gateShareVisitor'
const SHARE_VISITOR_RE = /^[0-9a-f]{32}$/

let shareVisitorMemory = ''

function randomShareVisitorId(): string {
  const bytes = new Uint8Array(16)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

/**
 * Anonymous per-browser id: each visitor of the same share link gets an own
 * conversation. localStorage (not sessionStorage) so a refresh or a new tab
 * keeps the visitor's dialogue.
 */
export function getShareVisitorId(): string {
  try {
    const saved = localStorage.getItem(SHARE_VISITOR_STORAGE_KEY) || ''
    if (SHARE_VISITOR_RE.test(saved)) return saved
    const id = randomShareVisitorId()
    localStorage.setItem(SHARE_VISITOR_STORAGE_KEY, id)
    return id
  } catch {
    // Storage blocked: the visitor id lasts until reload.
    if (!shareVisitorMemory) shareVisitorMemory = randomShareVisitorId()
    return shareVisitorMemory
  }
}

/** Base headers for every public share request; token is optional (body-token mutates). */
function publicShareHeaders(token?: string, json = false): Record<string, string> {
  const headers: Record<string, string> = {
    [GATE_SHARE_REQUEST_HEADER]: '1',
    [GATE_SHARE_VISITOR_HEADER]: getShareVisitorId(),
    ...acceptLanguage(),
  }
  if (token != null) headers[GATE_SHARE_TOKEN_HEADER] = token
  if (json) headers['Content-Type'] = 'application/json'
  return headers
}

const SHARE_URL_STORAGE_PREFIX = 'grasp.gateShareUrl.'

/** In-memory cache plus sessionStorage so refresh can copy the same active URL. */
const shareUrlMemory = new Map<string, string>()

function shareMemoryKey(runId: string, nodeId: string, iteration?: number): string {
  return `${runId}:${nodeId}:${iteration ?? 0}`
}

function storageKey(runId: string, nodeId: string, iteration?: number): string {
  return SHARE_URL_STORAGE_PREFIX + shareMemoryKey(runId, nodeId, iteration)
}

export function rememberShareUrl(runId: string, nodeId: string, iteration: number | undefined, url: string) {
  const u = url.trim()
  if (!u) return
  const memKey = shareMemoryKey(runId, nodeId, iteration)
  shareUrlMemory.set(memKey, u)
  try {
    sessionStorage.setItem(storageKey(runId, nodeId, iteration), u)
  } catch {
    /* private mode / quota */
  }
}

export function recallShareUrl(runId: string, nodeId: string, iteration?: number): string {
  const mem = shareUrlMemory.get(shareMemoryKey(runId, nodeId, iteration))
  if (mem) return mem
  try {
    return sessionStorage.getItem(storageKey(runId, nodeId, iteration)) || ''
  } catch {
    return ''
  }
}

export function forgetShareUrl(runId: string, nodeId: string, iteration?: number) {
  shareUrlMemory.delete(shareMemoryKey(runId, nodeId, iteration))
  try {
    sessionStorage.removeItem(storageKey(runId, nodeId, iteration))
  } catch {
    /* ignore */
  }
}

export function isHumanGateInboxItem(item: InboxItem | null | undefined): item is GateInboxItem {
  return !!item && item.type === 'gate' && item.nodeType === 'human_gate'
}

function isReviewInboxItem(item: InboxItem | null | undefined): item is ClarifyInboxItem {
  return !!item && item.type === 'clarify' && item.kind === 'review'
}

/** Inbox 待澄清: kind=clarify. */
function isClarifyInboxItem(item: InboxItem | null | undefined): item is ClarifyInboxItem {
  return !!item && item.type === 'clarify' && item.kind === 'clarify'
}

/** Inbox share entry: human_gate, 待复审, or 待澄清 (review share API). */
export function isShareableInboxItem(item: InboxItem | null | undefined): boolean {
  return isHumanGateInboxItem(item) || isReviewInboxItem(item) || isClarifyInboxItem(item)
}

/** Clarify / Inbox review both mint ShareLinkKindReview links — never /gates. */
export function inboxShareKind(item: InboxItem | null | undefined): 'human_gate' | 'review' {
  return isReviewInboxItem(item) || isClarifyInboxItem(item) ? 'review' : 'human_gate'
}

/** Older public responses carry the code in `error`. */
export function publicShareErrorText(body: { code?: string; error?: string; message?: string; params?: Record<string, unknown> }, fallback: string): string {
  return apiErrorText({ ...body, code: body.code ?? body.error }, fallback)
}

function publicShareError(res: Response, body: { error?: string; message?: string }, status?: string) {
  return Object.assign(new Error(publicShareErrorText(body, status || `${res.status}`)), { status: res.status, code: apiErrorCode(body), body })
}

const SHARE_API_ERROR_KEYS: Record<string, string> = {
  no_standard_action: 'pages.gatesInbox.share.errors.noStandardAction',
  not_human_gate: 'pages.gatesInbox.share.errors.notHumanGate',
  not_review_session: 'pages.gatesInbox.share.errors.notReviewSession',
  used_readonly: 'pages.gatesInbox.share.errors.usedReadonly',
  run_ended: 'pages.gatesInbox.share.errors.runEnded',
  gate_not_pending: 'pages.gatesInbox.share.errors.gateNotPending',
  review_not_pending: 'pages.gatesInbox.share.errors.reviewNotPending',
  review_busy: 'pages.gatesInbox.share.errors.reviewBusy',
  review_validation_failed: 'pages.gatesInbox.share.errors.reviewValidationFailed',
  invalid_ttl: 'pages.gatesInbox.share.errors.invalidTtl',
  invalid_permission_preset: 'pages.gatesInbox.share.errors.invalidPermissionPreset',
  permission_denied: 'pages.gatesInbox.share.errors.permissionDenied',
  not_active: 'pages.gatesInbox.share.errors.notActive',
  not_found: 'pages.gatesInbox.share.errors.notFound',
  share_failed: 'pages.gatesInbox.share.errors.shareFailed',
}

export function shareApiErrorMessage(
  err: unknown,
  t: (key: string, values?: Record<string, unknown>) => string,
): string {
  const msg = err instanceof Error ? err.message : String(err || '')
  const code = err instanceof Error && 'code' in err && typeof err.code === 'string' ? err.code : msg.trim()
  // A current server supplies translated text. Older share endpoints return just the code.
  if (code !== msg.trim()) return msg
  const key = SHARE_API_ERROR_KEYS[code]
  if (key) return t(key)
  return msg || t('pages.gatesInbox.share.errors.shareFailed')
}

/** Mask fragment token so the management panel never shows plaintext by default. */
export function maskShareUrl(url: string): string {
  const i = url.indexOf('#t=')
  if (i < 0) return url
  return `${url.slice(0, i + 3)}••••••••`
}

/**
 * Loopback hosts that must not be one-click copied for external share.
 * Only localhost / 127.0.0.1 / ::1 (with or without port); general LAN is allowed.
 */
export function isLoopbackHostname(hostname: string): boolean {
  const host = hostname.trim().toLowerCase().replace(/^\[|\]$/g, '')
  return host === 'localhost' || host === '127.0.0.1' || host === '::1'
}

/** True when a share URL (or host:port) resolves to a loopback hostname. */
export function isLoopbackShareHost(urlOrHost: string): boolean {
  const raw = urlOrHost.trim()
  if (!raw) return false
  try {
    const u = raw.includes('://') ? new URL(raw) : new URL(`http://${raw}`)
    return isLoopbackHostname(u.hostname)
  } catch {
    return false
  }
}

/**
 * Dev API proxy rewrites Host to localhost:8080, so the server mints a loopback
 * share URL. When this page was opened on a reachable host, keep the path and
 * token but use that page origin. A page that is itself loopback stays blocked.
 */
export function reachableShareUrl(url: string, pageOrigin?: string): string {
  const raw = url.trim()
  if (!raw || !isLoopbackShareHost(raw)) return url
  const origin = (pageOrigin ?? (typeof window !== 'undefined' ? window.location.origin : '')).trim()
  if (!origin || isLoopbackShareHost(origin)) return url
  try {
    const src = new URL(raw)
    const page = new URL(origin)
    src.protocol = page.protocol
    src.host = page.host
    return src.toString()
  } catch {
    return url
  }
}

/** Read token from `#t=…` only — never from path/query. */
export function parseShareTokenFromHash(hash: string): string {
  const raw = (hash || '').startsWith('#') ? hash.slice(1) : hash || ''
  if (!raw) return ''
  const params = new URLSearchParams(raw)
  return (params.get('t') || '').trim()
}

export function isGateShareActive(st?: GateShareInboxStatus | null): boolean {
  return st?.state === 'active'
}

export function canCreateGateShare(st?: GateShareInboxStatus | null): boolean {
  if (!st) return true
  if (st.state === 'used') return false
  if (st.canCreate != null) return !!st.canCreate
  return st.state === 'none' || st.state === 'revoked' || st.state === 'expired'
}

/** Seconds left until expiresAt; falls back to remainingSec snapshot. */
export function remainingSecFromExpiresAt(
  expiresAt?: string,
  remainingSec?: number,
  nowMs: number = Date.now(),
): number | undefined {
  if (expiresAt) {
    const ms = Date.parse(expiresAt)
    if (!Number.isNaN(ms)) return Math.max(0, Math.floor((ms - nowMs) / 1000))
  }
  if (typeof remainingSec === 'number') return Math.max(0, Math.floor(remainingSec))
  return undefined
}

export function formatRemainingSec(
  sec: number | undefined,
  t: (key: string, values?: Record<string, unknown>) => string,
): string {
  const n = Math.max(0, Math.floor(sec ?? 0))
  if (n <= 0) return t('pages.gatesInbox.share.expired')
  const days = Math.floor(n / 86400)
  if (days >= 2) return t('pages.gatesInbox.share.remainingDays', { n: days })
  const hours = Math.floor(n / 3600)
  if (hours >= 1) return t('pages.gatesInbox.share.remainingHours', { n: hours })
  const mins = Math.max(1, Math.floor(n / 60))
  return t('pages.gatesInbox.share.remainingMinutes', { n: mins })
}

type PublicGatePreviewImage = {
  mimeType?: string
  name?: string
  sizeBytes?: number
  /** Opaque dialogue-scoped index for GET /public/approvals/images/:index. */
  index: number
}

export type PublicGatePreviewTurn = {
  role: 'agent' | 'human' | string
  text?: string
  at?: string
  interrupted?: boolean
  contextCommand?: ClarifyTurn['contextCommand']
  images?: PublicGatePreviewImage[]
  annotations?: Array<{
    selector?: string
    jsonPath?: string
    label?: string
    note?: string
    quote?: string
    url?: string
    truncated?: boolean
  }>
  /** ask_question cards. Absent when the turn has none (sparse-poll hash stays stable). */
  questions?: ReactQuestion[]
  /** ask_form cards. Absent when the turn has none. */
  forms?: ReactForm[]
  /** Live variant request this human turn came from. */
  live?: { sid: string; op: string; variant?: number }
  /** Agent tool calls as bare names (server-sanitized). Absent when none. */
  tools?: Array<{ title?: string; status?: string }>
  /** Agent steps in order; tool steps carry bare names only (server-sanitized). */
  parts?: AgentPart[]
}

export type PublicGateQueueItem = {
  id?: string
  text?: string
  images?: PublicGatePreviewTurn['images']
  annotations?: PublicGatePreviewTurn['annotations']
}

export type PublicGateActiveItem = {
  id?: string
  text?: string
  images?: PublicGatePreviewTurn['images']
  annotations?: PublicGatePreviewTurn['annotations']
}

export type PublicGatePreview = {
  status: string
  kind?: 'human_gate' | 'review' | string
  title?: string
  description?: string
  remainingSec?: number
  expiresAt?: string
  /** Link-level capability; absent only when no link matched the token. */
  permissionPreset?: GateSharePermissionPreset
  actions?: { approve?: string; reject?: string; confirm?: string; reply?: string; cancel?: string }
  visualHtml?: string
  /** Content hash for sparse silent poll; always present when server computed it. */
  visualHtmlHash?: string
  /** Structured-doc hash for sparse silent poll (bodies may be omitted). */
  structuredHash?: string
  /** Turns hash for sparse silent poll (bodies may be omitted). */
  turnsHash?: string
  structured?: {
    name?: string
    title?: string
    goals?: unknown
    text?: string
    description?: string
    doc?: Record<string, unknown>
  }
  nonce?: string
  turns?: PublicGatePreviewTurn[]
  upstream?: {
    name?: string
    title?: string
    summary?: string
    description?: string
    text?: string
    /** Present only on on-demand /upstream; open/poll preview never embeds doc. */
    doc?: Record<string, unknown>
  }
  /** Summary upstream hash for sparse silent poll. */
  upstreamHash?: string
  reactSessionAlive?: boolean
  sessionBusy?: boolean
  waiting?: number
  queueItems?: PublicGateQueueItem[]
  activeItem?: PublicGateActiveItem | null
  productKind?: 'visual' | 'structured' | 'app' | string
  productName?: string
  /** Desensitized active set_preview for public remote / API iframe. */
  preview?: PublicPreview
  /** Graph node type from preview DTO. Kind stays review. */
  nodeType?: string
  /** Agent interaction from the node's caps snapshot; clarify ⇒ 待澄清. */
  interaction?: AgentInteraction
  /** In-flight ACP rails (message/thought) while sessionBusy — poll fallback. */
  liveEvents?: PublicGateLiveEvent[]
  /** The viewer's dialogue state (public view: opaque image refs, no run id). */
  dialogue?: unknown
}

export type PublicGateLiveEvent = {
  kind: 'message' | 'thought' | 'timeline' | string
  text?: string
  parts?: AgentPart[]
}

export type PublicPreview = {
  port: number
  label?: string
  kind: 'port' | 'url' | string
  url?: string
  /** vnc = remote+pick; api = same-origin iframe (no pick). */
  mode?: 'vnc' | 'api' | 'url' | string
  /** IP-direct iframe target when the node switch is on. */
  directUrl?: string
}

type PublicPreviewTicketResult = {
  status: string
  ticket?: string
  expiresAt?: string
  port?: number
  mode?: string
  wsPath?: string
  iframePath?: string
  error?: string
  message?: string
}

type PublicGateUpstreamResult = {
  status: string
  upstream?: PublicGatePreview['upstream'] | null
  error?: string
  message?: string
}

export type PublicGateDecideResult = {
  status: string
  action?: string
  alreadyProcessed?: boolean
  error?: string
  message?: string
  kind?: string
  code?: string
  runningOpId?: string
}

type PublicGateReplyResult = {
  status: string
  error?: string
  message?: string
  kind?: string
  code?: string
  /** Live session after a Live request. */
  live?: unknown
}

type PublicLiveDiscardInput = operations['discardPublicLiveSessions']['requestBody']['content']['application/json']

type PublicLiveSessionsResult = {
  status: string
  enabled?: boolean
  sessions?: unknown[]
  code?: string
  message?: string
  error?: string
}

/** Public review-share artifact list item (metadata only; no runId). */
export type PublicGateArtifactMeta = {
  id: string
  name: string
  kind: Artifact['kind']
  nodeId: string
  sizeBytes: number
  createdAt: string
  updatedAt?: string
  revision?: number
}

/** Latest execution status for one public-workflow node. No outputs or tokens. */
export type PublicGateNodeRun = {
  nodeId: string
  status: string
  iteration?: number
}

export type PublicGateArtifactsResult = {
  status: string
  artifacts?: PublicGateArtifactMeta[]
  /** Sanitized graph nodes for ReactArtifactStage grid filtering. */
  nodes?: Array<{ id: string; type: string; label?: string; config?: Record<string, unknown> }>
  /** This public conversation's workflow node. Absent until the share lookup resolves. */
  nodeId?: string
  /** Latest status per node. Empty or absent means status has not arrived. */
  nodeRuns?: Record<string, PublicGateNodeRun>
  error?: string
  message?: string
}

type PublicGateArtifactContentResult = {
  status?: string
  id?: string
  name?: string
  kind?: Artifact['kind']
  nodeId?: string
  sizeBytes?: number
  createdAt?: string
  updatedAt?: string
  revision?: number
  content?: string
  etag?: string
  error?: string
  message?: string
}

async function readJson<T>(res: Response): Promise<T> {
  try {
    return (await res.json()) as T
  } catch {
    throw new Error(`${res.status}`)
  }
}

function keepSparseField<K extends keyof PublicGatePreview>(
  merged: PublicGatePreview,
  prev: PublicGatePreview,
  next: PublicGatePreview,
  bodyKey: K,
  hashKey: 'visualHtmlHash' | 'upstreamHash' | 'structuredHash' | 'turnsHash',
) {
  const hashChanged = typeof next[hashKey] === 'string' && next[hashKey] !== (prev[hashKey] ?? '')
  if (Object.prototype.hasOwnProperty.call(next, bodyKey)) {
    merged[bodyKey] = next[bodyKey]
  } else if (hashChanged) {
    merged[bodyKey] = next[bodyKey]
  } else if (prev[bodyKey] != null) {
    merged[bodyKey] = prev[bodyKey]
  }
  if (typeof next[hashKey] === 'string') {
    merged[hashKey] = next[hashKey]
  } else if (prev[hashKey] != null) {
    merged[hashKey] = prev[hashKey]
  }
}

/** Merge sparse poll payloads: omitted large fields keep the previous client value. */
export function mergePublicGatePreview(
  prev: PublicGatePreview | null,
  next: PublicGatePreview,
): PublicGatePreview {
  if (!prev) return next
  const merged: PublicGatePreview = { ...prev, ...next }
  keepSparseField(merged, prev, next, 'visualHtml', 'visualHtmlHash')
  keepSparseField(merged, prev, next, 'upstream', 'upstreamHash')
  keepSparseField(merged, prev, next, 'structured', 'structuredHash')
  keepSparseField(merged, prev, next, 'turns', 'turnsHash')
  // Silent polls may omit nonce; never drop the last usable one.
  if (!next.nonce && prev.nonce) merged.nonce = prev.nonce
  // Session state is omitempty on the wire: absent means idle, never "unchanged".
  merged.sessionBusy = !!next.sessionBusy
  merged.waiting = next.waiting || 0
  merged.queueItems = next.queueItems
  if (!next.sessionBusy) {
    merged.liveEvents = undefined
    // Sparse idle payloads often omit activeItem; drop stale in-flight pointer.
    if (next.activeItem == null) merged.activeItem = undefined
  }
  return merged
}

/**
 * Content fingerprint for silent-poll short-circuit.
 * Excludes remainingSec / expiresAt clock drift and nonce rotation.
 */
export function publicGateContentKey(p: PublicGatePreview | null | undefined): string {
  if (!p) return ''
  return JSON.stringify({
    status: p.status,
    kind: p.kind || '',
    title: p.title || '',
    description: p.description || '',
    actions: p.actions || null,
    visualHtmlHash: p.visualHtmlHash || '',
    visualHtml: p.visualHtmlHash ? '' : p.visualHtml || '',
    structuredHash: p.structuredHash || '',
    structured: p.structuredHash ? null : p.structured || null,
    turnsHash: p.turnsHash || '',
    turns: p.turnsHash ? null : p.turns || null,
    upstreamHash: p.upstreamHash || '',
    reactSessionAlive: !!p.reactSessionAlive,
    sessionBusy: !!p.sessionBusy,
    waiting: p.waiting || 0,
    queueItems: p.queueItems || [],
    activeItem: p.activeItem || null,
    productKind: p.productKind || '',
    productName: p.productName || '',
    preview: p.preview ? { port: p.preview.port, label: p.preview.label || '', mode: p.preview.mode || '' } : null,
    liveEvents: p.liveEvents || null,
  })
}

export type PublicGatePreviewKnown = {
  visualHtmlHash?: string
  upstreamHash?: string
  structuredHash?: string
  turnsHash?: string
  silent?: boolean
  issueNonce?: boolean
}

function approvalScope(token: string): string {
  return token.trim().startsWith('gdo_') ? '/embed-api/drawer' : '/public/approvals'
}

/** Unauthenticated public gate APIs. Token goes in header except image URLs for <img src>. */
export function publicGateImageUrl(token: string, index: number): string {
  const tok = String(token || '').trim()
  const idx = Number(index)
  if (!tok || !Number.isFinite(idx) || idx < 0) return ''
  return `${approvalScope(tok)}/images/${Math.floor(idx)}?token=${encodeURIComponent(tok)}&v=${getShareVisitorId()}`
}

/** Map leak-free preview image indexes onto ClarifyImage rows with a token URL. */
export function mapPublicGateImages(
  token: string,
  images?: PublicGatePreviewImage[] | null,
): ClarifyImage[] {
  if (!images?.length) return []
  const out: ClarifyImage[] = []
  for (const im of images) {
    if (im == null || typeof im.index !== 'number' || im.index < 0) continue
    const url = publicGateImageUrl(token, im.index)
    if (!url) continue
    out.push({
      mimeType: (im.mimeType || 'image/png').trim() || 'image/png',
      name: im.name?.trim() || undefined,
      url,
      ...(im.sizeBytes !== undefined ? { sizeBytes: im.sizeBytes } : {}),
    })
  }
  return out
}

/** A public dialogue frame with its opaque image refs resolved to share URLs. */
export function mapPublicDialogue(token: string, frame: unknown): unknown {
  const f = frame as { type?: string; rows?: unknown[]; turns?: unknown[] } | null
  if (!f || f.type !== 'dialogue' || !Array.isArray(f.rows)) return frame
  const withImages = <T extends { images?: unknown }>(o: T): T =>
    Array.isArray(o.images) && o.images.length
      ? { ...o, images: mapPublicGateImages(token, o.images as PublicGatePreviewImage[]) }
      : o
  return {
    ...f,
    rows: f.rows.map((r) => withImages(r as { images?: unknown })),
    turns: (f.turns || []).map((t) => {
      const turn = t as { item?: { images?: unknown } }
      return turn.item ? { ...turn, item: withImages(turn.item) } : turn
    }),
  }
}

export const publicGateApi = {
  eventsWsUrl(token = ''): string {
    return window.location.origin.replace(/^http/, 'ws') + approvalScope(token) + '/events'
  },
  preview(
    token: string,
    signal?: AbortSignal,
    known?: PublicGatePreviewKnown,
  ): Promise<PublicGatePreview> {
    const headers = publicShareHeaders(token)
    const vh = known?.visualHtmlHash?.trim()
    const uh = known?.upstreamHash?.trim()
    const sh = known?.structuredHash?.trim()
    const th = known?.turnsHash?.trim()
    if (vh) headers['X-Gate-Known-Visual-Html-Hash'] = vh
    if (uh) headers['X-Gate-Known-Upstream-Hash'] = uh
    if (sh) headers['X-Gate-Known-Structured-Hash'] = sh
    if (th) headers['X-Gate-Known-Turns-Hash'] = th
    if (known?.silent) headers['X-Gate-Silent-Poll'] = '1'
    if (known?.issueNonce) headers['X-Gate-Issue-Nonce'] = '1'
    return fetch(`${approvalScope(token)}/preview`, {
      method: 'GET',
      credentials: 'omit',
      signal,
      headers,
    }).then(async (res) => {
      const body = await readJson<PublicGatePreview & { error?: string; message?: string }>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  upstream(token: string, signal?: AbortSignal): Promise<PublicGateUpstreamResult> {
    return fetch(`${approvalScope(token)}/upstream`, {
      method: 'GET',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(token),
    }).then(async (res) => {
      const body = await readJson<PublicGateUpstreamResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  decide(
    payload: {
      token: string
      action: string
      comment?: string
      name?: string
      nonce: string
      abortRunning?: boolean
    },
    signal?: AbortSignal,
  ): Promise<PublicGateDecideResult> {
    return fetch('/public/approvals/decide', {
      method: 'POST',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify(payload),
    }).then(async (res) => {
      const body = await readJson<PublicGateDecideResult>(res)
      if (body.status === 'sandbox_busy' || body.code === 'sandbox_busy') {
        return { ...body, status: 'sandbox_busy' }
      }
      if (!res.ok && !(res.status === 409 && (!body.code || body.code === 'share_decision_conflict'))) {
        throw publicShareError(res, body)
      }
      return { ...body, status: body.status || (res.status === 409 ? 'used' : body.status) }
    })
  },
  reply(payload: {
    token: string
    text: string
    annotations?: Array<{
      selector?: string
      jsonPath?: string
      label?: string
      note?: string
      quote?: string
    }>
    images?: Array<{ data?: string; mimeType?: string; name?: string }>
    references?: ReferenceInput[]
    live?: LiveEvent
    liveCtx?: LiveCtx | null
    /** Echoed in the dialogue state so the page can replace its optimistic row. */
    clientMessageId?: string
  }): Promise<PublicGateReplyResult> {
    return fetch(`${approvalScope(payload.token)}/reply`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify(payload),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  liveSessions(token: string): Promise<PublicLiveSessionsResult> {
    return fetch(`${approvalScope(token)}/live-sessions`, {
      method: 'GET',
      credentials: 'omit',
      headers: publicShareHeaders(token),
    }).then(async (res) => {
      const body = await readJson<PublicLiveSessionsResult>(res)
      if (!res.ok) throw publicShareError(res, body)
      return body
    })
  },
  liveDiscardAll(token: string): Promise<PublicGateReplyResult & { discarding?: number }> {
    return fetch(`${approvalScope(token)}/live-discard-all`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify({ token } satisfies PublicLiveDiscardInput),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult & { discarding?: number }>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  cancel(token: string): Promise<PublicGateReplyResult> {
    return fetch(`${approvalScope(token)}/cancel`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify({ token }),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  queueRemove(token: string, itemId: string): Promise<PublicGateReplyResult> {
    return fetch(`${approvalScope(token)}/queue/remove`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify({ token, itemId }),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  /** Handle one waiting item now (the link must allow replying and cancelling). */
  queueSteer(token: string, itemId: string): Promise<PublicGateReplyResult> {
    return fetch(`${approvalScope(token)}/queue/steer`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify({ token, itemId }),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  queueReorder(token: string, itemIds: string[]): Promise<PublicGateReplyResult> {
    return fetch(`${approvalScope(token)}/queue/reorder`, {
      method: 'POST',
      credentials: 'omit',
      headers: publicShareHeaders(undefined, true),
      body: JSON.stringify({ token, itemIds }),
    }).then(async (res) => {
      const body = await readJson<PublicGateReplyResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  artifacts(token: string, signal?: AbortSignal): Promise<PublicGateArtifactsResult> {
    return fetch(`${approvalScope(token)}/artifacts`, {
      method: 'GET',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(token),
    }).then(async (res) => {
      const body = await readJson<PublicGateArtifactsResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  artifactContent(
    token: string,
    name: string,
    signal?: AbortSignal,
  ): Promise<PublicGateArtifactContentResult> {
    const encoded = encodeURIComponent(name)
    return fetch(`${approvalScope(token)}/artifacts/${encoded}/content`, {
      method: 'GET',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(token),
    }).then(async (res) => {
      const body = await readJson<PublicGateArtifactContentResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  /**
   * Exchange share token for a short-lived preview ticket (VNC or API iframe).
   * Share token stays in header; ticket may appear in WS query / iframe path.
   */
  /** port 0 with purpose vnc watches the node's sandbox desktop; api names a port. */
  previewTicket(
    token: string,
    port: number,
    purpose?: 'vnc' | 'api' | string,
    signal?: AbortSignal,
  ): Promise<PublicPreviewTicketResult> {
    return fetch('/public/approvals/preview-ticket', {
      method: 'POST',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(token, true),
      body: JSON.stringify(port > 0 ? { port, purpose: purpose || 'vnc' } : { purpose: purpose || 'vnc' }),
    }).then(async (res) => {
      const body = await readJson<PublicPreviewTicketResult>(res)
      if (!res.ok) {
        throw publicShareError(res, body)
      }
      return body
    })
  },
  /** One-shot ticket for the direct-preview chat drawer; needs reply permission. */
  embedTicket(token: string, signal?: AbortSignal): Promise<EmbedTicket> {
    return fetch('/public/approvals/embed-ticket', {
      method: 'POST',
      credentials: 'omit',
      signal,
      headers: publicShareHeaders(token, true),
    }).then(async (res) => {
      const body = await readJson<EmbedTicket & { status?: string; error?: string; message?: string }>(res)
      // A spent or revoked link answers 200 with a status and no ticket.
      if (!res.ok || !body.ticket) {
        throw publicShareError(res, body, body.status)
      }
      return body
    })
  },
}

/** Build a site-root ws(s) URL for the public preview-vnc channel. */
export function publicPreviewVncWsUrl(ticket: string, wsPath?: string): string {
  const path = (wsPath || '/public/approvals/preview-vnc/ws').trim() || '/public/approvals/preview-vnc/ws'
  const q = `ticket=${encodeURIComponent(ticket)}`
  const base = path.includes('?') ? `${path}&${q}` : `${path}?${q}`
  return window.location.origin.replace(/^http/, 'ws') + base
}
