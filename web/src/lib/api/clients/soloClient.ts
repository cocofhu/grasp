import type { ClarifyImage, ReactAnnotation } from '../../shared/types'
import { req, wsUrl } from '../httpCore'
import type { components, operations } from '../generated/openapi'
import type {
  Project,
  ProjectInput,
  ReferenceInput,
  ReferenceSearchLane,
  ReferenceSearchResult,
  SoloCreateBody,
  SoloMessage,
  SoloMessagePage,
  SoloResources,
  SoloSession,
  SoloSessionList,
  SoloTaskInfo,
} from '../apiTypes'
import type { EmbedTicket } from '../../inbox/embedChat'

const enc = encodeURIComponent

type SoloQueueAcknowledged = components['schemas']['SoloQueueAcknowledged']
type SoloQueueOrder = components['schemas']['SoloQueueOrder']
type SoloQueueSteered = components['schemas']['SoloQueueSteered']
type SoloSubmitInput = components['schemas']['SoloSubmitInput']
type SoloSubmitWaiting = components['schemas']['SoloSubmitWaiting']
type SoloModelInput = components['schemas']['SoloModelInput']
type SoloCreateInput = operations['createSoloSession']['requestBody']['content']['application/json']
type SoloRenameInput = operations['renameSoloSession']['requestBody']['content']['application/json']
type SoloKeepAliveInput = operations['setSoloKeepAlive']['requestBody']['content']['application/json']
type SoloDeleteResult = operations['deleteSoloSession']['responses'][200]['content']['application/json']

export type ReferenceSearchParams = { lane: ReferenceSearchLane; q: string; kind?: string; state?: string; page?: number }

export function referenceQuery(params: ReferenceSearchParams) {
  const qs = new URLSearchParams({ lane: params.lane, q: params.q })
  if (params.kind) qs.set('kind', params.kind)
  if (params.state) qs.set('state', params.state)
  if (params.page && params.page > 1) qs.set('page', String(params.page))
  return qs
}

/** The Solo page and the bearer-scoped drawer use the same chat contract. */
export function createSoloChatClient(req: <T>(path: string, init?: RequestInit) => Promise<T>, wsUrl: (path: string) => string, path: (id: string) => string) {
  return {
    getSoloSession: (id: string, signal?: AbortSignal, turnIds?: readonly string[]) => {
      const query = new URLSearchParams()
      for (const key of turnIds ?? []) query.append('turnId', key)
      return req<SoloSession>(path(id) + (query.size ? '?' + query : ''), { signal })
    },
    /** Empty modelId selects the primary model. The sandbox changes on the next turn. */
    setSoloSessionModel: (id: string, modelId: string, reasoningEffort?: string, configurationId?: string) =>
      req<SoloSession>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ modelId, ...(reasoningEffort === undefined ? {} : { reasoningEffort }), ...(configurationId === undefined ? {} : { configurationId }) } satisfies SoloModelInput) }),
    /** Omit modelId so changing effort preserves the selected model. */
    setSoloSessionReasoningEffort: (id: string, reasoningEffort: string) =>
      req<SoloSession>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ reasoningEffort } satisfies SoloModelInput) }),
    /** Fast mode changes preserve both the selected model and reasoning effort. */
    setSoloSessionServiceTier: (id: string, serviceTier: string) =>
      req<SoloSession>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ serviceTier } satisfies SoloModelInput) }),
    listSoloMessages: (id: string) => req<SoloMessage[]>(`${path(id)}/messages`),
    /** The latest limit messages, or those before the message cursor. A server without paging answers the whole history. */
    listSoloMessagePage: async (id: string, limit: number, cursor?: string, signal?: AbortSignal): Promise<SoloMessagePage> => {
      const page = await req<SoloMessagePage | SoloMessage[]>(`${path(id)}/messages?limit=${limit}${cursor ? `&cursor=${enc(cursor)}` : ''}`, { signal })
      return Array.isArray(page) ? { messages: cursor ? [] : page, hasMore: false } : page
    },
    sendSoloTurn: (id: string, body: { clientMessageId?: string; text: string; images?: ClarifyImage[]; annotations?: ReactAnnotation[]; references?: ReferenceInput[] }, visit?: string) =>
      req<SoloSubmitWaiting>(`${path(id)}/turns`, { method: 'POST', ...(visit && { headers: { 'X-Workflow-Visit': visit } }), body: JSON.stringify(body satisfies SoloSubmitInput) }),
    searchSoloReferences: <T>(id: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
      req<ReferenceSearchResult<T>>(`${path(id)}/references/search?${referenceQuery(params)}`, { signal }),
    cancelSoloTurn: (id: string, turnId?: string, visit?: string) =>
      req<SoloQueueAcknowledged>(`${path(id)}/turns/cancel`, {
        method: 'POST',
        ...(turnId && { headers: { 'X-Workflow-Turn': turnId, ...(visit && { 'X-Workflow-Visit': visit }) } }),
      }),
    removeSoloQueued: (id: string, turnId: string) =>
      req<SoloQueueAcknowledged>(`${path(id)}/queue/${enc(turnId)}`, { method: 'DELETE' }),
    /** joined: the running turn took it; next: that turn was interrupted and this one runs next. */
    steerSoloQueued: (id: string, turnId: string) =>
      req<SoloQueueSteered>(`${path(id)}/queue/${enc(turnId)}/steer`, { method: 'POST' }),
    reorderSoloQueue: (id: string, ids: string[]) =>
      req<SoloQueueAcknowledged>(`${path(id)}/queue`, { method: 'PUT', body: JSON.stringify({ ids } satisfies SoloQueueOrder) }),
    soloChatWsUrl: (id: string, afterSeq?: number, streamId?: string) => {
      const url = `${path(id)}/chat`
      if (afterSeq == null || afterSeq < 0) return wsUrl(url)
      return wsUrl(`${url}?after=${afterSeq}${streamId ? `&streamId=${enc(streamId)}` : ''}`)
    },
  }
}

export const soloClient = {
  ...createSoloChatClient(req, wsUrl, id => `/solo/sessions/${enc(id)}`),
  listProjects: () => req<Project[]>('/projects'),
  getProject: (id: string) =>
    req<{ project: Project; activeSessions: number }>(`/projects/${enc(id)}`),
  createProject: (body: ProjectInput) =>
    req<Project>('/projects', { method: 'POST', body: JSON.stringify(body) }),
  updateProject: (id: string, body: ProjectInput) =>
    req<Project>(`/projects/${enc(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteProject: (id: string) =>
    req<{ ok: boolean }>(`/projects/${enc(id)}`, { method: 'DELETE' }),

  listSoloSessions: (params?: { status?: 'active' }) =>
    req<SoloSessionList>(`/solo/sessions${params?.status ? `?status=${params.status}` : ''}`),
  createSoloSession: (body: SoloCreateBody) =>
    req<SoloSession>('/solo/sessions', { method: 'POST', body: JSON.stringify(body satisfies SoloCreateInput) }),
  getSoloResources: (id: string, signal?: AbortSignal) =>
    req<SoloResources>(`/solo/sessions/${enc(id)}/resources`, { signal }),
  getSoloTaskInfo: (id: string, signal?: AbortSignal) =>
    req<SoloTaskInfo>(`/solo/sessions/${enc(id)}/task-info`, { signal }),
  soloEmbedTicket: (id: string) =>
    req<EmbedTicket>(`/solo/sessions/${enc(id)}/embed-ticket`, { method: 'POST' }),
  renameSoloSession: (id: string, title: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}`, { method: 'PATCH', body: JSON.stringify({ title } satisfies SoloRenameInput) }),
  deleteSoloSession: (id: string) =>
    req<SoloDeleteResult>(`/solo/sessions/${enc(id)}`, { method: 'DELETE' }),
  closeSoloSession: (id: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/close`, { method: 'POST' }),
  restartSoloSession: (id: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/restart`, { method: 'POST' }),
  /** Saves a recovery point, then releases runtime resources. Returns while stopping. */
  stopSoloSession: (id: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/stop`, { method: 'POST' }),
  /** Restores the newest successful recovery point. */
  resumeSoloSession: (id: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/resume`, { method: 'POST' }),
  /** Turns automatic idle reclaim off (true) or back on; back on restarts the full idle interval. */
  setSoloKeepAlive: (id: string, keepAlive: boolean) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/keep-alive`, { method: 'PUT', body: JSON.stringify({ keepAlive } satisfies SoloKeepAliveInput) }),
  /** Resumes the same sandbox of a running session after the platform paused it. */
  wakeSoloSession: (id: string) =>
    req<SoloSession>(`/solo/sessions/${enc(id)}/wake`, { method: 'POST' }),
  /** Home workflow composer: the workflow's default repos and first clarify Agent. */
  searchWorkflowReferences: <T>(workflowId: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
    req<ReferenceSearchResult<T>>(`/workflows/${enc(workflowId)}/references/search?${referenceQuery(params)}`, { signal }),
  /** Run-node chats: the run's repos and the node's Agent. */
  searchRunNodeReferences: <T>(runId: string, nodeId: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
    req<ReferenceSearchResult<T>>(`/runs/${enc(runId)}/nodes/${enc(nodeId)}/references/search?${referenceQuery(params)}`, { signal }),
  /** Before a session exists: agent and picked projects stand in for it. */
  searchLaunchReferences: <T>(params: ReferenceSearchParams & { agent: string; projects: string[] }, signal?: AbortSignal) => {
    const qs = new URLSearchParams({ lane: params.lane, q: params.q, agent: params.agent })
    if (params.projects.length) qs.set('projects', params.projects.join(','))
    if (params.kind) qs.set('kind', params.kind)
    if (params.state) qs.set('state', params.state)
    if (params.page && params.page > 1) qs.set('page', String(params.page))
    return req<ReferenceSearchResult<T>>(`/solo/references/search?${qs}`, { signal })
  },
}
