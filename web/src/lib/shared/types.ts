import type { MessageReference, TokenAccountingStatus } from '../api/apiTypes'
import type { components } from '../api/generated/openapi'
import type { ContextCommand } from '../chat/chatCommands'

export type AgentLanguage = 'zh-CN' | 'en'

export interface SandboxEnvEntry {
  key: string
  value: string
  secret?: boolean
}

/** Workspace-level variable (vars.*); secret values masked on read. */
export interface WorkspaceVariable {
  name: string
  type: string
  value?: any
  desc?: string
  ask?: boolean
  required?: boolean
  editable?: boolean
  options?: string
  secret?: boolean
}

type WorkspaceWireDetails = components['schemas']['WorkspaceDetails']
export type Workspace = Pick<WorkspaceWireDetails, 'name' | 'description'>
  & Partial<Omit<WorkspaceWireDetails, 'name' | 'description'>>

type AuditWireEvent = components['schemas']['AuditEvent']
type OptionalAuditFields = 'callerKind' | 'resource' | 'runId' | 'nodeId'

/** Masked audit event, including older responses with omitted fields. */
export type AuditEvent = Omit<AuditWireEvent, OptionalAuditFields | 'payload'>
  & Partial<Pick<AuditWireEvent, OptionalAuditFields>>
  & { payload?: NonNullable<AuditWireEvent['payload']> }

export type AuditFacetRun = components['schemas']['AuditFacetRun']
export type AuditFacetNode = components['schemas']['AuditFacetNode']
export type AuditFacetResource = components['schemas']['AuditFacetResource']
export type AuditFacets = components['schemas']['AuditFacets']
export type AuditStats = components['schemas']['AuditStats']

/** Preset time windows for token usage analytics. */
export type TokenStatsWindow = '24h' | '7d' | '30d' | '90d' | 'all'

export interface TokenStatsBucket {
  bucket: string
  total: number
  soloTotal?: number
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
  /** 「未知/未分桶」. Shown in ranking only when it ranks in Top10; otherwise its usage is folded into other. */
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
  soloTotal?: number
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
  kind: 'solo' | 'session' | string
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

export type TokenLedgerSource = 'solo'

export type { TokenAccountingStatus, TokenUsageEventRow, TokenUsageEventsPage } from '../api/apiTypes'
export type TokenLedgerStatus = 'ok' | 'failed' | 'cancelled'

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
  // 当 tool_call 是 grasp-tool MCP 写入时,标记产物名/类型,供日志高亮与产物派生
  artifact?: { name: string; kind: 'markdown' | 'json' | 'yaml' }
  /** RFC3339; set on prompt (turn start) and turn_end. */
  at?: string
  /** Turn token usage; turn_end only. */
  usage?: TokenUsage | null
  /** prompt text was cut (storage cap, or a preview on run detail). */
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

// 一次内置 MCP 工具调用的记录(入参/结果均已截断,仅供调试)。
export interface McpCall {
  at: string
  tool: string
  args?: string
  result?: string
  isError?: boolean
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

/** modelKey → bucket (keys are ingest-merged;「未知/未分桶」when the model is unknown). */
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
  artifactId: string
  revision: number
  name: string
  kind: ArtifactKind
  mimeType?: string
  sizeBytes: number
  caption?: string
}

export interface Artifact {
  id: string
  name: string
  kind: ArtifactKind
  mimeType?: string
  sha256?: string
  sessionId?: string
  nodeId: string
  runId: string
  runTitle?: string
  sizeBytes: number
  createdAt: string
  /** Bumped on every Save upsert; used for external-change detection. */
  updatedAt?: string
  /** Concurrency token from GET /content or gate save; send as If-Match on save. */
  etag?: string
  /** Same-name write_artifact overwrite count (1 on first write). */
  revision?: number
  /** Omitted in run/inbox list responses; load via GET /api/artifacts/:id/content. */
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
   * Direct display URL (public gate opaque image route). Preferred by imgSrc
   * over ref/data so preview workbench never embeds blob: or /api/blobs paths.
   */
  url?: string
  mimeType: string
  /** Original filename when known; forwarded through platform → ACP Bridge. */
  name?: string
  /** Decoded byte length when known. */
  sizeBytes?: number
}

/** Paragraph variable composite value: text + optional image attachments. */
export type CompositeText = {
  text: string
  images?: ClarifyImage[]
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

export interface ClarifyTurn extends ChatMessageMetadata {
  files?: ArtifactAttachment[]
  /** Sender identity shared by the live request and its persisted reply group. */
  clientMessageId?: string
  role: 'agent' | 'human'
  text: string
  at: string
  images?: ClarifyImage[]
  // Structured choice questions the agent raised this turn (ask_question MCP
  // tool). The UI renders the latest such turn as selectable cards.
  questions?: ReactQuestion[]
  // Plaintext env-collection forms the agent raised this turn (ask_form MCP
  // tool, preflight). Persisted like questions so the inbox can re-render.
  forms?: ReactForm[]
  // Precise field/element annotations the human attached this review turn.
  annotations?: ReactAnnotation[]
  /** Sessions / Issues / PRs the human @-referenced on this turn. */
  references?: MessageReference[]
  /** Live variant request this human turn came from (preview page). */
  live?: { sid: string; op: string; variant?: number; prompt?: string; generated?: boolean }
  /** Agent turn stopped mid-stream by 轮级 Cancel; partial text retained. */
  interrupted?: boolean
  /** Sandbox turn id persisted with this assistant reply (plan g1.1). */
  opId?: string
  /** Live streaming agent bubble (not yet persisted). */
  streaming?: boolean
  /**
   * Accepted on this page before the transcript snapshot contains it.
   * A shorter or busy snapshot must not drop the row.
   */
  localPending?: boolean
  /**
   * Earlier agent row of the same user message. Keeps its text, no「已完成」.
   */
  handoff?: boolean
  /**
   * Streaming / persisted agent thought (ACP kind=thought). Kept separate from
   * `text` so message arrival does not erase the thought block.
   */
  thought?: string
  /** Tool calls of this agent turn (name + status only; live ACP or persisted). */
  tools?: AgentTool[]
  /** Thought / tool / message steps in order; rendered instead of the rails when set. */
  parts?: AgentPart[]
  /**
   * Wall clock when this reply started outputting (this page session). A
   * takeover's opening turn carries it from the server: the auto phase's start.
   */
  startedAt?: string
  /** Wall clock when this reply stopped (takeover opening turn: when the takeover took effect). */
  endedAt?: string
  /**
   * Aggregated ACP timeline behind this turn (prompt stripped). Today only the
   * opening agent turn of a takeover conversation carries it: the interrupted
   * auto phase. Absent when there are none.
   */
  events?: AcpEvent[]
  /** Platform queue item that produced this row; a request and its replies share it. */
  turnId?: string
  /** How this reply's turn ended (agent rows, server-decided). */
  outcome?: DialogueOutcome
  /** Failure detail when outcome is failed. */
  error?: string
}

export type DialogueOutcome = 'ok' | 'empty' | 'failed' | 'interrupted' | 'dropped'

/** One tool call shown in the folded tool row of an agent turn. */
export interface AgentTool {
  title: string
  status?: string
  summary?: string
  input?: string
  output?: string
  durationMs?: number
}

// FSM 状态轨迹:进入/离开状态、触发的转移、回滚事件
