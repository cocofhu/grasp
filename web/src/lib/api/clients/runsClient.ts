import { responseError } from '../apiErrors'
import { toReferenceInput } from './referenceInput'
import type {
  Run,
  Artifact,
  ClarifyImage,
} from '../../shared/types'
import type { operations } from '../generated/openapi'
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

type PreviewIssueInput = operations['createRunNodePreviewIssue']['requestBody']['content']['application/json']
type PreviewIssueDeleteResult = operations['deleteRunNodePreviewIssue']['responses'][200]['content']['application/json']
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
  runArtifacts: (id: string) => req<Artifact[]>(`/runs/${id}/artifacts`),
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
  confirmWorkflowNode: (runId: string, nodeId: string, visitId: number, clientMessageId: string) =>
    req<{ status: string }>(`/runs/${runId}/nodes/${encodeURIComponent(nodeId)}/reply`, {
      method: 'POST',
      headers: { 'X-Workflow-Visit': String(visitId) },
      body: JSON.stringify({ text: '', force: true, clientMessageId }),
    }),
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
}
