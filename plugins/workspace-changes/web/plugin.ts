import { defineWebPlugin } from '@/plugins/api/web'
import type { ConversationWidget, FeatureRegistry } from '@/plugins/api'
import WorkspaceChangesEntry from './WorkspaceChangesEntry.vue'

const widget = {
  icon: 'branch',
  titleKey: 'pages.workspaceChanges.changes',
  component: WorkspaceChangesEntry,
  bindings: context => context.workspace,
} satisfies Omit<ConversationWidget, 'id' | 'order' | 'surfaces'>

function register(registry: FeatureRegistry) {
  registry.registerConversationWidget('toolbar', {
    ...widget, id: 'workspace-changes', order: 10, surfaces: ['conversation'],
  })
}

export default defineWebPlugin({ register })
