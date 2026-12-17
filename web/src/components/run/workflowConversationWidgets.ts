import type { FeatureRegistry } from '@/plugins/api'
import WorkflowConfirmWidget from './WorkflowConfirmWidget.vue'

export function registerWorkflowConversationWidgets(registry: FeatureRegistry) {
  registry.registerConversationWidget('composer', {
    id: 'workflow-confirm',
    order: 50,
    icon: 'check',
    titleKey: 'pages.clarify.confirmFlow',
    surfaces: ['solo'],
    bindings: () => ({}),
    component: WorkflowConfirmWidget,
  })
}
