import type { ConversationWidget, FeatureRegistry } from '@/plugins/api'
import WorkspaceChangesEntry from './WorkspaceChangesEntry.vue'

const widget = {
  icon: 'branch',
  titleKey: 'pages.workspaceChanges.changes',
  component: WorkspaceChangesEntry,
  bindings: context => context.workspace,
} satisfies Omit<ConversationWidget, 'id' | 'order' | 'surfaces'>

export function register(registry: FeatureRegistry) {
  registry.registerConversationWidget('toolbar', {
    ...widget, id: 'workspace-changes', order: 10, surfaces: ['solo', 'run-detail', 'clarify'],
  })
  // The latest completed Solo turn's changes sit above the composer.
  registry.registerConversationWidget('composer', {
    ...widget, id: 'workspace-turn-changes', order: 10, surfaces: ['solo'],
  })
}
