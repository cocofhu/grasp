import type { ClarifyImage, ReactAnnotation } from '../../shared/types'
import { req, wsUrl } from '../httpCore'
import type { components, operations } from '../generated/openapi'
import type {
  Repository,
  RepositoryInput,
  ReferenceInput,
  ReferenceSearchLane,
  ReferenceSearchResult,
  ConversationCreateBody,
  ConversationMessagePage,
  ConversationResources,
  Conversation,
  ConversationList,
  ConversationTaskInfo,
} from '../apiTypes'
import type { EmbedTicket } from '../../inbox/embedChat'

const enc = encodeURIComponent

type ConversationQueueAcknowledged = components['schemas']['ConversationQueueAcknowledged']
type ConversationQueueOrder = components['schemas']['ConversationQueueOrder']
type ConversationQueueSteered = components['schemas']['ConversationQueueSteered']
// The composer validates reference kinds against the selected source registry.
// Its input model also supports extension IDs and drafts from other profiles.
type ConversationSubmitInput = Omit<components['schemas']['ConversationSubmitInput'], 'references'> & {
  references?: ReferenceInput[]
}
type ConversationSubmitWaiting = components['schemas']['ConversationSubmitWaiting']
type ConversationModelInput = components['schemas']['ConversationModelInput']
type ConversationCreateInput = operations['createConversation']['requestBody']['content']['application/json']
type ConversationUpdateInput = operations['updateConversation']['requestBody']['content']['application/json']
type ConversationDeleteResult = operations['deleteConversation']['responses'][200]['content']['application/json']

export type ReferenceSearchParams = { lane: ReferenceSearchLane; q: string; kind?: string; state?: string; page?: number }

export function referenceQuery(params: ReferenceSearchParams) {
  const qs = new URLSearchParams({ lane: params.lane, q: params.q })
  if (params.kind) qs.set('kind', params.kind)
  if (params.state) qs.set('state', params.state)
  if (params.page && params.page > 1) qs.set('page', String(params.page))
  return qs
}

/** The Conversation page and the bearer-scoped drawer use the same chat contract. */
export function createConversationChatClient(req: <T>(path: string, init?: RequestInit) => Promise<T>, wsUrl: (path: string) => string, path: (id: string) => string) {
  return {
    getConversation: (id: string, signal?: AbortSignal, turnIds?: readonly string[]) => {
      const query = new URLSearchParams()
      for (const key of turnIds ?? []) query.append('turnId', key)
      return req<Conversation>(path(id) + (query.size ? '?' + query : ''), { signal })
    },
    /** Empty modelId selects the primary model. The sandbox changes on the next turn. */
    setConversationModel: (id: string, modelId: string, reasoningEffort?: string, configurationId?: string) =>
      req<Conversation>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ modelId, ...(reasoningEffort === undefined ? {} : { reasoningEffort }), ...(configurationId === undefined ? {} : { configurationId }) } satisfies ConversationModelInput) }),
    /** Omit modelId so changing effort preserves the selected model. */
    setConversationReasoningEffort: (id: string, reasoningEffort: string) =>
      req<Conversation>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ reasoningEffort } satisfies ConversationModelInput) }),
    /** Fast mode changes preserve both the selected model and reasoning effort. */
    setConversationServiceTier: (id: string, serviceTier: string) =>
      req<Conversation>(`${path(id)}/model`, { method: 'POST', body: JSON.stringify({ serviceTier } satisfies ConversationModelInput) }),
    listConversationMessagePage: (id: string, limit: number, cursor?: string, signal?: AbortSignal) =>
      req<ConversationMessagePage>(`${path(id)}/messages?limit=${limit}${cursor ? `&cursor=${enc(cursor)}` : ''}`, { signal }),
    sendConversationTurn: (id: string, body: { clientMessageId: string; text: string; images?: ClarifyImage[]; annotations?: ReactAnnotation[]; references?: ReferenceInput[] }) =>
      req<ConversationSubmitWaiting>(`${path(id)}/turns`, { method: 'POST', body: JSON.stringify(body satisfies ConversationSubmitInput) }),
    searchConversationReferences: <T>(id: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
      req<ReferenceSearchResult<T>>(`${path(id)}/references/search?${referenceQuery(params)}`, { signal }),
    cancelConversationTurn: (id: string) =>
      req<ConversationQueueAcknowledged>(`${path(id)}/turns/cancel`, {
        method: 'POST',
      }),
    removeConversationQueued: (id: string, turnId: string) =>
      req<ConversationQueueAcknowledged>(`${path(id)}/queue/${enc(turnId)}`, { method: 'DELETE' }),
    /** joined: the running turn took it; next: that turn was interrupted and this one runs next. */
    steerConversationQueued: (id: string, turnId: string) =>
      req<ConversationQueueSteered>(`${path(id)}/queue/${enc(turnId)}/steer`, { method: 'POST' }),
    reorderConversationQueue: (id: string, ids: string[]) =>
      req<ConversationQueueAcknowledged>(`${path(id)}/queue`, { method: 'PUT', body: JSON.stringify({ ids } satisfies ConversationQueueOrder) }),
    conversationChatWsUrl: (id: string, afterSeq?: number, streamId?: string) => {
      const url = `${path(id)}/chat`
      if (!streamId || afterSeq == null || afterSeq < 0) return wsUrl(url)
      return wsUrl(`${url}?after=${afterSeq}&streamId=${enc(streamId)}`)
    },
  }
}

export const conversationClient = {
  ...createConversationChatClient(req, wsUrl, id => `/conversations/${enc(id)}`),
  listRepositories: () => req<Repository[]>('/repositories'),
  getRepository: (id: string) =>
    req<components['schemas']['RepositoryDetail']>(`/repositories/${enc(id)}`),
  createRepository: (body: RepositoryInput) =>
    req<Repository>('/repositories', { method: 'POST', body: JSON.stringify(body) }),
  updateRepository: (id: string, body: RepositoryInput) =>
    req<Repository>(`/repositories/${enc(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteRepository: (id: string) =>
    req<{ ok: boolean }>(`/repositories/${enc(id)}`, { method: 'DELETE' }),

  listConversations: (params?: { status?: 'active' }) =>
    req<ConversationList>(`/conversations${params?.status ? `?status=${params.status}` : ''}`),
  createConversation: (body: ConversationCreateBody) =>
    req<Conversation>('/conversations', { method: 'POST', body: JSON.stringify(body satisfies ConversationCreateInput) }),
  getConversationResources: (id: string, signal?: AbortSignal) =>
    req<ConversationResources>(`/conversations/${enc(id)}/resources`, { signal }),
  getConversationTaskInfo: (id: string, signal?: AbortSignal) =>
    req<ConversationTaskInfo>(`/conversations/${enc(id)}/task-info`, { signal }),
  conversationEmbedTicket: (id: string) =>
    req<EmbedTicket>(`/conversations/${enc(id)}/embed-ticket`, { method: 'POST' }),
  updateConversation: (id: string, body: ConversationUpdateInput) =>
    req<components['schemas']['ConversationRecord']>(`/conversations/${enc(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteConversation: (id: string) =>
    req<ConversationDeleteResult>(`/conversations/${enc(id)}`, { method: 'DELETE' }),
  closeConversation: (id: string) =>
    req<Conversation>(`/conversations/${enc(id)}/close`, { method: 'POST' }),
  restartConversation: (id: string) =>
    req<Conversation>(`/conversations/${enc(id)}/restart`, { method: 'POST' }),
  /** Before a session exists: agent and picked repositories stand in for it. */
  searchLaunchReferences: <T>(params: ReferenceSearchParams & { agent: string; repositories: string[] }, signal?: AbortSignal) => {
    const qs = new URLSearchParams({ lane: params.lane, q: params.q, agent: params.agent })
    if (params.repositories.length) qs.set('repositories', params.repositories.join(','))
    if (params.kind) qs.set('kind', params.kind)
    if (params.state) qs.set('state', params.state)
    if (params.page && params.page > 1) qs.set('page', String(params.page))
    return req<ReferenceSearchResult<T>>(`/conversations/references/search?${qs}`, { signal })
  },
}
