import { defineComponent } from 'vue'

export type {
  ConversationSurface, ConversationWidget, ConversationWidgetContext, ConversationWidgetPlacement,
  ConversationWorkspace, ConversationWorkspaceTarget,
} from './conversation'
export { featureHttp } from './http'
export { renderMarkdown } from '@/plugins/api/shared/markdown'
// The core bundles highlight.js for Markdown; plugins share it instead of resolving their own copy.
export { default as codeHighlighter } from 'highlight.js/lib/common'
export type { components as ApiSchemas } from '@/lib/api/generated/openapi'

export { createFeatureRegistry, type FeatureRegistry } from './registry'
export { defineWebPlugin, type WebPage, type WebMenu, type WebPlugin, type WebScope, type ConversationPanel } from './web'

export const EmptyFeature = defineComponent({ render: () => null })
