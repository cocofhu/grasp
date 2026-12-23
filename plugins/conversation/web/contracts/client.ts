import { conversationClient } from '../api/conversationClient'
import { notificationsClient } from '../api/notificationsClient'
import { previewClient } from '../api/previewClient'
import { statsClient } from '../api/statsClient'

export type { GlobalTokenStatsParams } from '../api/statsClient'

export const api = {
  ...conversationClient,
  ...notificationsClient,
  ...previewClient,
  ...statsClient,
}
