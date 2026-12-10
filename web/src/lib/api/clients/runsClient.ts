import { responseError } from '../apiErrors'
import { toReferenceInput } from './referenceInput'
import type {
  Run,
  Artifact,
  RunArtifactSaveResult,
  GateShareInboxStatus,
  ClarifyImage,
  ReactAnnotation,
  NodeTakeoverResult,
} from '../../shared/types'
import type { DialogueState } from '../../chat/dialogueState'
import type { components, operations } from '../generated/openapi'
import type { InboxContextResponse, InboxLeftPending } from '../../inbox/inboxContext'
import type { RunChainResponse } from '../../inbox/runConversationChain'
import type { EmbedTicket } from '../../inbox/embedChat'
import { apiState, BASE, origin, req, wsUrl } from '../httpCore'
import { acceptLanguage } from '../../shared/i18n'
import type {
  EventPaginatedResponse,
  LlmTranscriptResponse,
  NodeEventsResponse,
  PaginatedResponse,
  PreviewIssue,
  PreviewPort,
  ReferenceInput,
  RepoChoice,
  RunKeepAliveResult,
  RunNodeSandboxResult,
  RunPriorityResult,
  RunTagsResult,
  RunTitleResult,
  SandboxLogView,
  SandboxView,
} from '../apiTypes'

export type VisitModelChoice = Partial<components['schemas']['ShareAppModelChoice']>
type VisitModelInput = components['schemas']['VisitModelInput']
type PreviewIssueInput = operations['createRunNodePreviewIssue']['requestBody']['content']['application/json']
type PreviewIssueDeleteResult = operations['deleteRunNodePreviewIssue']['responses'][200]['content']['application/json']
type RunNodeLiveSessions = operations['listRunNodeLiveSessions']['responses'][200]['content']['application/json']
type NodeQueueItemInput = components['schemas']['NodeQueueItemInput']
type NodeQueueReorderInput = components['schemas']['NodeQueueReorderInput']
type NodeQueueResult = components['schemas']['NodeQueueResult']
type NodeQueueSteerResult = components['schemas']['NodeQueueSteerResult']

type SharePermissionPreset = NonNullable<GateShareInboxStatus['permissionPreset']>
type ShareLinkResult = {
  id: string
  url: string
  ttlTier: string
  permissionPreset: SharePermissionPreset
  expiresAt: string
  state: string
}

/** Body fragment for the home composer's launch model. Absent means "do not send". */
function startRunLaunchModel(
  model?: { configurationId?: string; modelId?: string; reasoningEffort?: string; serviceTier?: string } | null,
): { launchConfigurationId: string; launchModelId: string; launchReasoningEffort: string; launchServiceTier?: string } | null {
  if (!model) return null
  return {
    launchConfigurationId: model.configurationId ?? '',
    launchModelId: model.modelId ?? '',
    launchReasoningEffort: model.reasoningEffort ?? '',
    ...(model.serviceTier === undefined ? {} : { launchServiceTier: model.serviceTier }),
  }
}

/** Only kind, target and an artifact revision travel; the server resolves the rest. */
function referenceBody(refs: ReferenceInput[]): { references?: ReferenceInput[] } {
  return refs.length ? { references: refs.map(toReferenceInput) } : {}
}

/** Body fragment for startRun's opening message; blank messages are omitted. */
function startRunFirstMessage(
  msg?: { text?: string; images?: ClarifyImage[]; references?: ReferenceInput[] } | null,
): { firstMessage: { text: string; images: ClarifyImage[]; references?: ReferenceInput[] } } | null {
  const text = String(msg?.text ?? '').trim()
  const images = msg?.images ?? []
  const refs = referenceBody(msg?.references ?? [])
  if (!text && !images.length && !refs.references) return null
  return { firstMessage: { text, images, ...refs } }
}

export const runsClient = {
  // runs
  listRuns: (params?: {
    status?: string
    tag?: string
    wf?: string
    page?: number
    pageSize?: number
    /** Whitelist: started_at | priority | last_activity. Only sent when paired with a valid order. */
    sort?: string
    /** Whitelist: asc | desc. Only sent when paired with a valid sort. */
    order?: 'asc' | 'desc' | string
    signal?: AbortSignal
  }) => {
    const qs = new URLSearchParams()
    if (params?.status) qs.set('status', params.status)
    if (params?.tag) qs.set('tag', params.tag)
    if (params?.wf) qs.set('wf', params.wf)
    if (params?.page != null) qs.set('page', String(params.page))
    if (params?.pageSize != null) qs.set('pageSize', String(params.pageSize))
    const sort = params?.sort
    const order = params?.order
    if (
      (sort === 'started_at' || sort === 'priority' || sort === 'last_activity') &&
      (order === 'asc' || order === 'desc')
    ) {
      qs.set('sort', sort)
      qs.set('order', order)
    }
    const q = qs.toString()
    const path = q ? `/runs?${q}` : '/runs'
    const init = params?.signal ? { signal: params.signal } : undefined
    return req<PaginatedResponse<Run>>(path, init)
  },
  getRun: (id: string, opts?: { signal?: AbortSignal }) =>
    req<Run>(`/runs/${id}`, opts?.signal ? { signal: opts.signal } : undefined),
  /**
   * Slim per-node conversation chain of a run, in execution order (#850).
   * Callers fall back to getRun only on 404 (unknown run / older backend).
   */
  runConversationChain: (id: string, init?: { signal?: AbortSignal }) =>
    req<RunChainResponse>(`/runs/${id}/conversation-chain`, init),
  runArtifacts: (id: string) => req<Artifact[]>(`/runs/${id}/artifacts`),
  nodeDialogue: (runId: string, nodeId: string) =>
    req<DialogueState>(`/runs/${runId}/nodes/${encodeURIComponent(nodeId)}/dialogue`),
  inboxContext: (
    runId: string,
    nodeId: string,
    iteration: number,
    opts?: { signal?: AbortSignal },
  ) =>
    req<InboxContextResponse | InboxLeftPending>(
      `/runs/${runId}/nodes/${encodeURIComponent(nodeId)}/context?iteration=${iteration}`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  listRunTags: () =>
    req<RunTagsResult>(`/workspace/run-tags`),
  startRun: (
    workflowId: string,
    inputs: Record<string, any>,
    trigger = 'manual',
    priority = 'normal',
    tags: string[] = [],
    opts?: {
      signal?: AbortSignal
      env?: { key: string; value: string; secret?: boolean }[]
      title?: string
      /** Opening chat message; the engine delivers it once the approve node parks. */
      firstMessage?: { text: string; images?: ClarifyImage[]; references?: ReferenceInput[] }
      /** Home page: execute the published snapshot instead of the draft head. */
      publishedSnapshot?: boolean
      /**
       * Home composer only. Empty modelId is the primary model. Omitted by
       * every other start path, including a non-clarify workflow.
       */
      launchModel?: { configurationId?: string; modelId?: string; reasoningEffort?: string; serviceTier?: string } | null
      /** Subset of the workflow's bound repositories; omitted clones all of them. */
      repos?: RepoChoice[]
    },
  ) =>
    req<RunPriorityResult>(`/workflows/${workflowId}/runs`, {
      method: 'POST',
      body: JSON.stringify({
        inputs,
        trigger,
        priority,
        tags,
        ...(opts?.env && opts.env.length ? { env: opts.env } : {}),
        ...(opts?.title && opts.title.trim() ? { title: opts.title.trim() } : {}),
        ...(startRunFirstMessage(opts?.firstMessage) ?? {}),
        ...(opts?.publishedSnapshot ? { publishedSnapshot: true } : {}),
        ...(startRunLaunchModel(opts?.launchModel) ?? {}),
        ...(opts?.repos ? { repos: opts.repos } : {}),
      }),
      ...(opts?.signal ? { signal: opts.signal } : {}),
    }),
  updateRunPriority: (id: string, priority: string) =>
    req<RunPriorityResult>(`/runs/${id}/priority`, {
      method: 'PATCH',
      body: JSON.stringify({ priority }),
    }),
  updateRunTitle: (id: string, title: string) =>
    req<RunTitleResult>(`/runs/${id}/title`, {
      method: 'PATCH',
      body: JSON.stringify({ title }),
    }),
  /** Turns automatic idle reclaim off (true) or back on for the run's sandboxes. */
  setRunKeepAlive: (id: string, keepAlive: boolean) =>
    req<RunKeepAliveResult>(`/runs/${id}/keep-alive`, {
      method: 'PUT',
      body: JSON.stringify({ keepAlive }),
    }),
  cancelRun: (id: string) => req<{ status: string }>(`/runs/${id}/cancel`, { method: 'POST' }),
  // Hard-delete a completed/failed run. Missing → 404; non-deletable status → 409.
  deleteRun: (id: string) => req<{ status: string }>(`/runs/${id}`, { method: 'DELETE' }),
  resumeRun: (id: string, nodeId = '') =>
    req<{ status: string }>(`/runs/${id}/resume`, {
      method: 'POST',
      body: JSON.stringify({ nodeId }),
    }),
  runEventsWsUrl: (id: string) => wsUrl(`/runs/${id}/events`),
  /**
   * Interrupt an auto node and hand it to a person (idempotent 200; 409 carries
   * {error, message, current}). iteration guards stale clicks.
   */
  takeoverNode: (runId: string, nodeId: string, iteration?: number) =>
    req<NodeTakeoverResult>(`/runs/${runId}/nodes/${nodeId}/takeover`, {
      method: 'POST',
      body: JSON.stringify(iteration != null && iteration >= 0 ? { iteration } : {}),
    }),
  resumeGate: (runId: string, nodeId: string, action: string, form: Record<string, any> = {}) =>
    req<{ status: string }>(`/runs/${runId}/nodes/${nodeId}/decision`, {
      method: 'POST',
      body: JSON.stringify({ action, form }),
    }),
  createGateShareLink: (runId: string, nodeId: string, ttlTier = '24h', permissionPreset: SharePermissionPreset = 'full') =>
    req<ShareLinkResult>(
      `/runs/${runId}/nodes/${nodeId}/share-link`,
      { method: 'POST', body: JSON.stringify({ ttlTier, permissionPreset }) },
    ),
  regenGateShareLink: (runId: string, nodeId: string) =>
    req<ShareLinkResult>(
      `/runs/${runId}/nodes/${nodeId}/share-link/regen`,
      { method: 'POST' },
    ),
  revokeGateShareLink: (runId: string, nodeId: string) =>
    req<{ status: string }>(`/runs/${runId}/nodes/${nodeId}/share-link/revoke`, { method: 'POST' }),
  createReviewShareLink: (runId: string, nodeId: string, ttlTier = '24h', permissionPreset: SharePermissionPreset = 'full') =>
    req<ShareLinkResult>(
      `/runs/${runId}/nodes/${nodeId}/share-link`,
      { method: 'POST', body: JSON.stringify({ ttlTier, permissionPreset }) },
    ),
  regenReviewShareLink: (runId: string, nodeId: string) =>
    req<ShareLinkResult>(
      `/runs/${runId}/nodes/${nodeId}/share-link/regen`,
      { method: 'POST' },
    ),
  revokeReviewShareLink: (runId: string, nodeId: string) =>
    req<{ status: string }>(`/runs/${runId}/nodes/${nodeId}/share-link/revoke`, { method: 'POST' }),
  listGatePrimaryArtifacts: (runId: string, nodeId: string) =>
    req<{
      items: {
        name: string
        kind: string
        readonly: boolean
        nodeId?: string
        outputKey?: string
      }[]
    }>(`/runs/${runId}/nodes/${nodeId}/primary-artifacts`),
  saveGateArtifact: (
    runId: string,
    nodeId: string,
    name: string,
    content: string,
    ifMatch?: string,
  ) => {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' }
    if (ifMatch) headers['If-Match'] = ifMatch
    return req<{
      id: string
      name: string
      kind: string
      sizeBytes: number
      updatedAt: string
      etag: string
      nodeId: string
      content: string
    }>(`/runs/${runId}/nodes/${nodeId}/artifacts/${encodeURIComponent(name)}`, {
      method: 'PUT',
      headers,
      body: JSON.stringify({ content }),
    })
  },
  /** Human edit of any text artifact in a paused / failed run; errors carry code (+ revision / field). */
  saveRunArtifact: (runId: string, name: string, content: string, ifMatch?: string) => {
    const headers: Record<string, string> = { 'Content-Type': 'application/json' }
    if (ifMatch) headers['If-Match'] = ifMatch
    return req<RunArtifactSaveResult>(`/runs/${runId}/artifacts/${encodeURIComponent(name)}`, {
      method: 'PUT',
      headers,
      body: JSON.stringify({ content }),
    })
  },
  /** Explicit CommentPin package write (preview_annotations.json); not primary whitelist. */
  saveAnnotationArtifact: (
    runId: string,
    nodeId: string,
    body: {
      kind?: string
      consumer?: string
      route?: string
      count?: number
      annotations: Array<{
        seq: number
        selector: string
        comment: string
        currentText?: string
        screenshot: 'present' | 'MISSING'
        imageDataUrl?: string
        markKind?: string
        bounds?: { left: number; top: number; width: number; height: number }
      }>
    },
  ) =>
    req<{
      id: string
      name: string
      kind: string
      sizeBytes: number
      updatedAt: string
      etag: string
      nodeId: string
      content: string
      cleared?: boolean
    }>(`/runs/${runId}/nodes/${nodeId}/annotation-artifact`, {
      method: 'PUT',
      body: JSON.stringify(body),
    }),
  getVisitModel: (runId: string, nodeId: string, iteration = 1) =>
    req<VisitModelChoice>(`/runs/${runId}/nodes/${nodeId}/model?iteration=${iteration}`),
  setVisitModel: (
    runId: string,
    nodeId: string,
    body: { iteration?: number; configurationId?: string; modelId?: string; reasoningEffort?: string; serviceTier?: string },
  ) =>
    req<VisitModelChoice>(`/runs/${runId}/nodes/${nodeId}/model`, {
      method: 'POST',
      body: JSON.stringify({
        iteration: body.iteration ?? 1,
        ...(body.configurationId === undefined ? {} : { configurationId: body.configurationId }),
        ...(body.modelId === undefined ? {} : { modelId: body.modelId }),
        ...(body.reasoningEffort === undefined ? {} : { reasoningEffort: body.reasoningEffort }),
        ...(body.serviceTier === undefined ? {} : { serviceTier: body.serviceTier }),
      } satisfies VisitModelInput),
    }),
  reactReply: (
    runId: string,
    nodeId: string,
    text: string,
    images: ClarifyImage[] = [],
    force = false,
    annotations: ReactAnnotation[] = [],
    retryLast = false,
    abortRunning = false,
    /** Per-send id echoed by clarify_visit_ended (409 and WS) to match this tab's outbox. */
    clientMessageId?: string,
    references: ReferenceInput[] = [],
  ) =>
    req<{ status: string; waiting?: number }>(`/runs/${runId}/nodes/${nodeId}/reply`, {
      method: 'POST',
      body: JSON.stringify({
        text,
        images,
        force,
        annotations,
        retryLast,
        abortRunning,
        ...(clientMessageId ? { clientMessageId } : {}),
        ...referenceBody(references),
      }),
    }),
  /** 轮级 Cancel for node-inline review (clears FIFO + aborts active ACP turn). */
  reactCancel: (runId: string, nodeId: string) =>
    req<{ status: string }>(`/runs/${runId}/nodes/${nodeId}/cancel`, { method: 'POST' }),
  /** Remove one waiting queue item by server id. */
  reactQueueRemove: (runId: string, nodeId: string, itemId: string) =>
    req<NodeQueueResult>(`/runs/${runId}/nodes/${nodeId}/queue/remove`, {
      method: 'POST',
      body: JSON.stringify({ itemId } satisfies NodeQueueItemInput),
    }),
  /**
   * Handle one waiting item now; works for node and gate queues alike. joined:
   * the running turn took it; next: that turn was interrupted and it runs next.
   */
  reactQueueSteer: (runId: string, nodeId: string, itemId: string) =>
    req<NodeQueueSteerResult>(`/runs/${runId}/nodes/${nodeId}/queue/steer`, {
      method: 'POST',
      body: JSON.stringify({ itemId } satisfies NodeQueueItemInput),
    }),
  /** Reorder waiting queue items (authoritative ids). */
  reactQueueReorder: (runId: string, nodeId: string, itemIds: string[]) =>
    req<NodeQueueResult>(`/runs/${runId}/nodes/${nodeId}/queue/reorder`, {
      method: 'POST',
      body: JSON.stringify({ itemIds } satisfies NodeQueueReorderInput),
    }),
  // Approval-gate ReAct reject: send annotations/text/images to the gate's
  // upstream producer's still-alive session for an in-place edit; the gate stays
  // pending. Requires gate.reactSessionAlive.
  gateReactRevise: (
    runId: string,
    nodeId: string,
    text: string,
    images: ClarifyImage[] = [],
    annotations: ReactAnnotation[] = [],
    references: ReferenceInput[] = [],
  ) =>
    req<{ status: string; waiting?: number; producerNodeId?: string }>(
      `/runs/${runId}/nodes/${nodeId}/reply`,
      {
        method: 'POST',
        body: JSON.stringify({ text, images, annotations, ...referenceBody(references) }),
      },
    ),
  /** 轮级 Cancel for gate hot-revise (upstream producer session). */
  gateReactCancel: (runId: string, nodeId: string) =>
    req<{ status: string; producerNodeId?: string }>(
      `/runs/${runId}/nodes/${nodeId}/cancel`,
      { method: 'POST' },
    ),
  gateReactQueueRemove: (runId: string, nodeId: string, itemId: string) =>
    req<NodeQueueResult>(
      `/runs/${runId}/nodes/${nodeId}/queue/remove`,
      { method: 'POST', body: JSON.stringify({ itemId } satisfies NodeQueueItemInput) },
    ),
  gateReactQueueReorder: (runId: string, nodeId: string, itemIds: string[]) =>
    req<NodeQueueResult>(
      `/runs/${runId}/nodes/${nodeId}/queue/reorder`,
      { method: 'POST', body: JSON.stringify({ itemIds } satisfies NodeQueueReorderInput) },
    ),

  exportRunLogsUrl: (id: string) => `${origin()}/api/runs/${id}/logs/export`,
  // Every node execution with full prompts (run detail only carries previews).
  llmTranscript: (runId: string, opts?: { signal?: AbortSignal }) =>
    req<LlmTranscriptResponse>(
      `/runs/${runId}/llm-transcript`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  // Agent event log, read straight from the node's live sandbox (falls back to
  // the persisted snapshot once the sandbox is gone).
  nodeEvents: (
    runId: string,
    nodeId: string,
    params?: { cursor?: string; limit?: number; signal?: AbortSignal },
  ) => {
    const qs = new URLSearchParams()
    if (params?.cursor) qs.set('cursor', params.cursor)
    if (params?.limit != null) qs.set('limit', String(params.limit))
    const q = qs.toString()
    const path = `/runs/${runId}/nodes/${nodeId}/events` + (q ? `?${q}` : '')
    const init = params?.signal ? { signal: params.signal } : undefined
    if (params?.cursor || params?.limit != null) {
      return req<EventPaginatedResponse>(path, init)
    }
    return req<NodeEventsResponse>(path, init)
  },
  // Raw sandbox container logs (docker logs): live if running, else the archived
  // snapshot captured at teardown. Used for post-mortem troubleshooting.
  // `error` is set when the control plane should have logs but the read failed
  // (distinct from found=false = no log source).
  nodeSandboxLog: (runId: string, nodeId: string, opts?: { signal?: AbortSignal }) =>
    req<SandboxLogView>(
      `/runs/${runId}/nodes/${nodeId}/sandbox-log`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  getRunNodeSandbox: async (runId: string, nodeId: string): Promise<SandboxView | null> => {
    const res = await fetch(BASE + `/runs/${runId}/nodes/${nodeId}/sandbox`, {
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', ...acceptLanguage() },
    })
    if (!res.ok) {
      throw await responseError(res, `${res.status} /runs/${runId}/nodes/${nodeId}/sandbox`)
    }
    const body: RunNodeSandboxResult = await res.json()
    apiState.checked = true
    apiState.online = true
    // found:false is confirmed absence. Never turn that into a sandbox with no id.
    if (body && typeof body === 'object' && (body as { found?: unknown }).found === false) {
      return null
    }
    return body as SandboxView
  },
  nodePreview: (runId: string, nodeId: string, opts?: { signal?: AbortSignal }) =>
    req<{ preview: PreviewPort | null }>(
      `/runs/${runId}/nodes/${nodeId}/preview`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  listPreviewIssues: (runId: string, nodeId: string) =>
    req<{ issues: PreviewIssue[] }>(`/runs/${runId}/nodes/${nodeId}/preview-issues`),
  createPreviewIssue: (
    runId: string,
    nodeId: string,
    body: string,
    selector = '',
    port = 0,
    images: ClarifyImage[] = [],
  ) =>
    req<PreviewIssue>(`/runs/${runId}/nodes/${nodeId}/preview-issues`, {
      method: 'POST',
      body: JSON.stringify({ body, selector, port, images } satisfies PreviewIssueInput),
    }),
  deletePreviewIssue: (runId: string, nodeId: string, issueId: string) =>
    req<PreviewIssueDeleteResult>(`/runs/${runId}/nodes/${nodeId}/preview-issues/${issueId}`, {
      method: 'DELETE',
    }),
  /** Node Live variant sessions (newest first); raw sessions, parse with parseLiveSession. */
  liveSessions: (runId: string, nodeId: string) =>
    req<RunNodeLiveSessions>(`/runs/${runId}/nodes/${encodeURIComponent(nodeId)}/live-sessions`),
  /** One-shot ticket for the direct-preview chat drawer (see lib/inbox/embedChat). */
  embedTicket: (runId: string, nodeId: string) =>
    req<EmbedTicket>(`/runs/${runId}/nodes/${nodeId}/embed-ticket`, { method: 'POST' }),
}
