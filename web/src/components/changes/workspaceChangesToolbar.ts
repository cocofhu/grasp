import type { ConversationToolbarWidget } from '@/lib/chat/conversationToolbarRegistry'
import type { WorkspaceChangesTarget } from '@/lib/api/clients/workspaceChangesClient'
import WorkspaceChangesEntry from './WorkspaceChangesEntry.vue'

export type WorkspaceChangesToolbarProps = {
  target: WorkspaceChangesTarget
  revision?: string
  workspaceLabels?: Record<string, string>
}

export const workspaceChangesToolbarEntry: ConversationToolbarWidget = {
  kind: 'widget',
  id: 'workspace-changes',
  order: 10,
  icon: 'branch',
  titleKey: 'pages.workspaceChanges.changes',
  surfaces: ['solo', 'run-detail', 'clarify'],
  component: WorkspaceChangesEntry,
  bindings: context => context.workspaceChanges,
}
