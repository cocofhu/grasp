import { api as conversationApi } from '@plugins/conversation/web/contracts/artifact-host'
import { artifactsClient } from './clients/artifactsClient'
export type { PreviewPort } from '@plugins/conversation/web/contracts/artifact-host'

export const api = {
  ...artifactsClient,
  listConversations: conversationApi.listConversations,
  getConversationResources: conversationApi.getConversationResources,
}
