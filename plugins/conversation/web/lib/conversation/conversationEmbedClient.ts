import { getFeatures } from '@/plugins/api/features'
import { createConversationChatClient } from '../../api/conversationClient'
import type { ScopedSessionModelCatalog } from './useSessionModelCatalog'
import { rootWsUrl } from '@/plugins/api/transport/httpCore'
import { previewSessionRequest } from '../../contracts/embedChat'

export function conversationEmbedClient(sessionId: string, token: string, onExpired?: () => void) {
  const base = `/embed-api/conversations/${encodeURIComponent(sessionId)}`
  const request = previewSessionRequest(base, token, onExpired)
  return {
    ...createConversationChatClient(request, path => rootWsUrl(base + path), () => ''),
    scopedSearch: getFeatures().reference?.client.scoped(request),
    attachment: (messageId: string, id: string, signal: AbortSignal) =>
      request<Blob>(`/messages/${encodeURIComponent(messageId)}/blobs/${encodeURIComponent(id)}`, { signal }, res => res.blob()),
    modelCatalog: () => request<ScopedSessionModelCatalog>('/model-catalog'),
    conversationChatProtocols: ['grasp-conversation-embed', token],
  }
}
