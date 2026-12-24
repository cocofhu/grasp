import { shallowRef, shallowReactive, computed, type Ref } from 'vue'
import type { Conversation, ConversationCreateBody } from '@/plugins/api/transport/apiTypes'

export type WorkspaceMode = NonNullable<ConversationCreateBody['workspaceMode']>

export function isIsolated(row?: Conversation | null) {
  return row?.workspaceKind === 'isolated'
}

export const inspected = shallowRef<{ spaceId: string; anchor: HTMLSpanElement } | null>(null)

const choices = shallowReactive(new Map<string, WorkspaceMode>())
export function resetWorkspaceChoices() {
  choices.clear()
  inspected.value = null
}

export function useWorkspaceChoice(draftKey: Ref<string>) {
  const workspaceMode = computed({
    get: () => choices.get(draftKey.value) ?? 'inherit',
    set: (mode: WorkspaceMode) => {
      if (mode === 'inherit') choices.delete(draftKey.value)
      else if (draftKey.value) choices.set(draftKey.value, mode)
    },
  })
  return { workspaceMode, clearWorkspaceMode: (key: string) => choices.delete(key) }
}
