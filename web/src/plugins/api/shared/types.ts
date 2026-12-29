import type { TokenAccountingStatus } from '../transport/apiTypes'
import type { components } from '../../../lib/api/generated/openapi'
import type { ContextCommand } from '@plugins/conversation/web/contracts/chatCommands'

type InstallationWireDetails = components['schemas']['InstallationDetails']
export type Installation = Pick<InstallationWireDetails, 'name' | 'description'>
  & Partial<Omit<InstallationWireDetails, 'name' | 'description'>>

export type AuditEvent = components['schemas']['AuditEvent']
export type AuditFacetSession = components['schemas']['AuditFacetSession']
export type AuditFacetResource = components['schemas']['AuditFacetResource']
export type AuditFacets = components['schemas']['AuditFacets']
export type AuditStats = components['schemas']['AuditStats']

/** Preset time windows for token usage analytics. */
export type TokenStatsWindow = '24h' | '7d' | '30d' | '90d' | 'all'

export interface TokenStatsBucket {
  bucket: string
  total: number
  conversationTotal?: number
  /** Usage from failed/cancelled calls (global stats only). */
  failedTotal?: number
  /** Estimated spend for the bucket (global stats only). */
  cost?: number
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
}

export interface TokenStatsComposition {
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
  total: number
}

export interface TokenStatsModel {
  modelKey?: string
  name: string
  total: number
  inputTokens?: number
  outputTokens?: number
  cacheReadTokens?: number
  cacheWriteTokens?: number
  /** True for unattributed usage. Only a top-ten bucket is shown separately. */
  unknown?: boolean
  /** Top10 remainder (may include unknown usage that did not qualify). other is not unknown. */
  other?: boolean
  /** Includes ACP_BRIDGE_MODEL weak-key backfill. */
  filled?: boolean
  /** upstream | via ACP_BRIDGE_MODEL | unknown */
  source?: string
  cost?: number
}

/** Response of GET /stats/token — global analytics page. */
export interface GlobalTokenStatsKPI {
  total: number
  prevTotal?: number | null
  deltaPct?: number | null
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
  conversationTotal?: number
  /** Usage from failed/cancelled calls. */
  failedTotal?: number
  threadCount: number
  modelCount: number
  /** Ledger rows in the window. */
  eventCount?: number
  /** cacheRead / (input + cacheRead + cacheWrite), 0..1. */
  cacheHitRate?: number
  cost?: number
  prevCost?: number | null
  costDeltaPct?: number | null
  /** Tokens whose model has no configured price. */
  unpricedTotal?: number
}

export interface GlobalTokenStatsNamedBucket {
  key?: string
  name: string
  total: number
  inputTokens?: number
  outputTokens?: number
  cacheReadTokens?: number
  cacheWriteTokens?: number
  cost?: number
  count?: number
  other?: boolean
}

export interface GlobalTokenStatsTreeNode {
  key: string
  name: string
  kind: 'conversation' | 'session' | string
  value: number
  cost?: number
  children?: GlobalTokenStatsTreeNode[]
}

export interface GlobalTokenStatsSeries {
  key: string
  name: string
  trend: TokenStatsBucket[]
}

export interface GlobalTokenStatsFilterOption {
  key: string
  name: string
}

export type { TokenAccountingStatus, TokenUsageEventRow, TokenUsageEventsPage } from '../transport/apiTypes'

export interface GlobalTokenStats {
  accounting?: TokenAccountingStatus
  window: TokenStatsWindow | 'custom' | string
  bucketWidth: 'hour' | 'day' | 'week' | string
  timezone: string
  range?: { start?: string; end: string }
  /** Currency of every cost field (USD | CNY). */
  currency?: string
  empty: boolean
  kpi: GlobalTokenStatsKPI
  trend: TokenStatsBucket[]
  prevTrend: TokenStatsBucket[]
  composition: TokenStatsComposition
  modelRanking: TokenStatsModel[]
  sources?: GlobalTokenStatsNamedBucket[]
  statuses?: GlobalTokenStatsNamedBucket[]
  phases?: GlobalTokenStatsNamedBucket[]
  /** [weekday Mon=0..Sun=6][hour 0..23] in the requested timezone. */
  weekHour?: number[][]
  tree?: GlobalTokenStatsTreeNode[]
  modelTrends: GlobalTokenStatsSeries[]
  unpricedModels?: string[]
  filterOptions: {
    models: GlobalTokenStatsFilterOption[]
  }
}

/** Per-1M-token unit prices for one model key. */
export interface TokenModelPrice {
  input: number
  output: number
  cacheRead: number
  cacheWrite: number
}

export interface TokenPricing {
  currency: 'USD' | 'CNY' | string
  models: Record<string, TokenModelPrice>
  updatedAt?: string
}

export interface AcpEvent {
  t: number // seconds offset
  // prompt / turn_end bracket each persisted chat turn (LLM 过程 transcript only).
  // timeline: the open agent row's thought / tool / message steps in order (parts).
  // liveness: the sandbox's latest heartbeat for the running turn (live only).
  kind: 'message' | 'thought' | 'plan' | 'tool_call' | 'commands' | 'segment' | 'prompt' | 'turn_end' | 'timeline' | 'liveness'
  title?: string
  text?: string
  status?: 'running' | 'completed' | 'failed'
  /** RFC3339; set on prompt (turn start) and turn_end. */
  at?: string
  /** Turn token usage; turn_end only. */
  usage?: TokenUsage | null
  /** Prompt text was truncated. */
  truncated?: boolean
  /** kind=timeline only. */
  parts?: AgentPart[]
  /** kind=liveness only. */
  liveness?: AcpLiveness
}

/** What the sandbox watchdog sees while a turn runs (sent about once a minute). */
export interface AcpLiveness {
  active: boolean
  cpuMs: number
  ioBytes: number
  /** Seconds without any output, CPU or IO; the turn is stopped at limitSec. */
  idleSec: number
  limitSec: number
  lastTool?: string
}

/**
 * One step of an agent reply in arrival order. Tool steps carry a redacted
 * one-line summary and truncated input/output (absent on public pages). A
 * steer step is user input the running turn took mid-flight.
 */
export interface AgentPart {
  kind: 'thought' | 'message' | 'tool' | 'steer'
  text?: string
  /** When the runner received this steer, if recorded. */
  createdAt?: string
  /** Image attachments carried by a steer event. */
  imageURLs?: string[]
  title?: string
  status?: string
  summary?: string
  input?: string
  output?: string
  /** How long a finished tool ran, when the agent reports it. */
  durationMs?: number
}

/** Per-execution LLM token usage. Absent/undefined = not reported (UI —). */
export interface TokenUsage {
  inputTokens: number
  outputTokens: number
  cacheReadTokens: number
  cacheWriteTokens: number
}

/** One model bucket with optional source / backfill semantics. */
export interface ModelTokenUsage extends TokenUsage {
  source?: string
  filled?: boolean
}

/** Model key to usage, with the reserved key __unknown__ for unattributed tokens. */
export type TokenUsageByModel = Record<string, ModelTokenUsage>

/** Frozen execution identity of one reply; never inferred from current settings. */
export interface ChatExecution {
  agentName: string
  backend: string
  configurationId?: string
  modelId?: string
  reasoningEffort?: string
  serviceTier?: string
  startedAt?: string
}

/** Message-local facts shared by chat views. */
export interface ChatMessageMetadata {
  contextCommand?: ContextCommand
  createdAt?: string
  at?: string
  startedAt?: string
  endedAt?: string
  execution?: ChatExecution
  usage?: TokenUsage | null
  usageByModel?: TokenUsageByModel | null
  durationMs?: number
}

export type ArtifactKind = 'markdown' | 'json' | 'yaml' | 'html' | 'image' | 'text' | 'video' | 'audio' | 'pdf' | 'file'

export interface ArtifactAttachment {
  deliveryId?: string
  artifactId: string
  revision: number
  name: string
  kind: ArtifactKind
  mimeType?: string
  sizeBytes: number
  caption?: string
}

export interface Artifact {
  local?: boolean
  shared?: boolean
  referenced?: boolean
  ref?: string
  id: string
  name: string
  kind: ArtifactKind
  mimeType?: string
  sha256?: string
  sessionId: string
  sessionTitle?: string
  sizeBytes: number
  createdAt: string
  /** Bumped on every Save upsert; used for external-change detection. */
  updatedAt?: string
  /** Content revision used for conditional writes. */
  etag?: string
  /** Same-name register_artifact overwrite count (1 on first write). */
  revision?: number
  /** Omitted in session/inbox list responses; load via GET /api/artifacts/:id/content. */
  content?: string
}


export interface ClarifyImage {
  /** Composer-only: never send while a local file is still being read. */
  readState?: 'reading'
  /** Base64 (no data: prefix) on upload; omitted after blob externalization. */
  data?: string
  /** blob:{id} reference after server-side externalization. */
  ref?: string
  /**
   * Direct display URL. Preferred by imgSrc
   * over ref/data so preview workbench never embeds blob: or /api/blobs paths.
   */
  url?: string
  mimeType: string
  /** Original filename when known; forwarded through platform → ACP Bridge. */
  name?: string
  /** Decoded byte length when known. */
  sizeBytes?: number
}

export interface ReactOption {
  id: string
  label: string
  // Agent suggestion highlighted in the question card. Multiple-choice
  // questions can have several suggestions.
  recommended?: boolean
  /** Optional self-contained HTML document for UI/layout visual decisions. */
  demoHtml?: string
}

export interface ReactQuestion {
  id: string
  prompt: string
  options: ReactOption[]
  allowMultiple?: boolean
}

/** One plaintext form field from ask_form (preflight). Type is text|url only. */
export interface ReactFormField {
  name: string
  label: string
  /** text | url only — never password; passwords use plaintext text. */
  type?: string
  placeholder?: string
  value?: string
  required?: boolean
  /** Hover reason (plan gap); agents may also send `reason`. */
  why?: string
  reason?: string
}

/** One plaintext env-collection form raised via ask_form (preflight). */
export interface ReactForm {
  title?: string
  fields: ReactFormField[]
}

// ReactAnnotation is one precise reference a human pins to a review turn:
// a JSON path into a structured product (jsonPath), a DOM CSS selector into a
// visual page (selector), and/or a paragraph quote excerpt from product text.
// Optional label + note. Sent with api.reactReply and rendered into the agent's
// review prompt. quote uses a ~500-char soft cap (truncated marks truncation).
export interface ReactAnnotation {
  jsonPath?: string
  selector?: string
  /** Page location.href at DOM pick time (SPA navigations). */
  url?: string
  label?: string
  note?: string
  /** Paragraph excerpt from a text selection ("添加到聊天"). */
  quote?: string
  /** True when quote was soft-truncated to the ~500-char limit. */
  truncated?: boolean
  /** DOM pick context: lowercase tag, visible text excerpt, clipped outerHTML. */
  tagName?: string
  text?: string
  outerHTML?: string
}

/** One tool call shown in the folded tool row of an agent turn. */
export interface AgentTool {
  title: string
  status?: string
  summary?: string
  input?: string
  output?: string
  durationMs?: number
}
