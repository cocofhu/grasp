import { shallowRef } from 'vue'
import type { Conversation, ConversationCreateBody } from '@/plugins/api/transport/apiTypes'

export type WorkspaceMode = NonNullable<ConversationCreateBody['workspaceMode']>

export function isIsolated(row?: Conversation | null) {
  return row?.workspaceKind === 'isolated'
}

export const inspected = shallowRef<{ spaceId: string; anchor: HTMLSpanElement } | null>(null)

export function resetWorkspaceChoices() {
  inspected.value = null
}
