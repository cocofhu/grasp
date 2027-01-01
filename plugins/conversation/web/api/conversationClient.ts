import type { ClarifyImage, PreviewPick } from '@/plugins/api/shared/types'
import { embedEnabled } from '@/plugins/api/product'
import { req, wsUrl } from '@/plugins/api/transport/httpCore'
import type { components, operations } from '@/plugins/api/schemas'
import type {
  ReferenceInput,
  ConversationCreateBody,
  ConversationMessagePage,
  ConversationResources,
  Conversation,
  ConversationList,
  ConversationTaskInfo,
} from '@/plugins/api/transport/apiTypes'
import type { EmbedTicket } from '../contracts/embedChat'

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
    sendConversationTurn: (id: string, body: { clientMessageId: string; text: string; images?: ClarifyImage[]; annotations?: PreviewPick[]; references?: ReferenceInput[] }) =>
      req<ConversationSubmitWaiting>(`${path(id)}/turns`, {
        method: 'POST',
        body: JSON.stringify({
          ...body,
          // A withdrawn queue item may carry annotations from an older server.
          annotations: body.annotations?.filter(pick => pick.selector?.trim())
            .map(({ selector, url, label, tagName, text, outerHTML }) => ({ selector, url, label, tagName, text, outerHTML })),
        } satisfies ConversationSubmitInput),
      }),
    decideConversationReview: (id: string, body: components['schemas']['ConversationReviewDecision']) =>
      req<components['schemas']['ConversationReviewResult']>(`${path(id)}/queue/review`, { method: 'POST', body: JSON.stringify(body) }),
    cancelConversationTurn: (id: string, body: components['schemas']['ConversationCancelInput']) =>
      req<components['schemas']['ConversationCancelResult']>(`${path(id)}/turns/cancel`, {
        method: 'POST', body: JSON.stringify(body),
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
  searchConversationMessages: (body: operations['searchConversationMessages']['requestBody']['content']['application/json'], signal: AbortSignal) =>
    req<operations['searchConversationMessages']['responses'][200]['content']['application/json']>('/conversations/search', {
      method: 'POST', body: JSON.stringify(body), signal,
    }),
  previewConversation: (id: string, around: string | undefined, signal: AbortSignal) =>
    req<ConversationMessagePage>(`/conversations/${enc(id)}/messages?limit=24${around ? `&around=${enc(around)}` : ''}`, { signal }),
  listConversations: (params?: { status?: 'active' }) =>
    req<ConversationList>(`/conversations${params?.status ? `?status=${params.status}` : ''}`),
  createConversation: (body: ConversationCreateBody) =>
    req<Conversation>('/conversations', { method: 'POST', body: JSON.stringify(body satisfies ConversationCreateInput) }),
  getConversationResources: (id: string, signal?: AbortSignal) =>
    req<ConversationResources>(`/conversations/${enc(id)}/resources`, { signal }),
  getConversationTaskInfo: (id: string, signal?: AbortSignal) =>
    req<ConversationTaskInfo>(`/conversations/${enc(id)}/task-info`, { signal }),
  conversationEmbedTicket: embedEnabled
    ? (id: string) => req<EmbedTicket>(`/conversations/${enc(id)}/embed-ticket`, { method: 'POST' })
    : undefined,
  updateConversation: (id: string, body: ConversationUpdateInput) =>
    req<components['schemas']['ConversationRecord']>(`/conversations/${enc(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteConversation: (id: string) =>
    req<ConversationDeleteResult>(`/conversations/${enc(id)}`, { method: 'DELETE' }),
  closeConversation: (id: string) =>
    req<Conversation>(`/conversations/${enc(id)}/close`, { method: 'POST' }),
  restartConversation: (id: string) =>
    req<Conversation>(`/conversations/${enc(id)}/restart`, { method: 'POST' }),
}
