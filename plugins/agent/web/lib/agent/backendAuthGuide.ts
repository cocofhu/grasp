import { authGuideOrder } from '@/plugins/api/product'
import { codingToolsById, type CodingToolId } from '@/plugins/api/shared/codingTools'
import type { BackendId } from '@/plugins/api/shared/regionPolicy'

export const BACKEND_AUTH_KEYS = Object.fromEntries(
  (authGuideOrder as CodingToolId[]).map(id => [id, codingToolsById[id].envKey]),
) as Record<BackendId, string>

export function backendAuthNoteKey(backend: BackendId): string {
  return `pages.agentStudio.env.authNotes.${codingToolsById[backend]?.authNote ?? backend}`
}
