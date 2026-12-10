import { defineComponent } from 'vue'
import type { ConversationWidget, ConversationWidgetPlacement } from './conversation'
import type { ReferenceFeature } from './reference'

export type {
  ConversationSurface, ConversationWidget, ConversationWidgetContext, ConversationWidgetPlacement,
  ConversationWorkspace, ConversationWorkspaceTarget,
} from './conversation'
export { featureHttp } from './http'
export { renderMarkdown } from '@/lib/shared/markdown'
// The core bundles highlight.js for Markdown; plugins share it instead of resolving their own copy.
export { default as codeHighlighter } from 'highlight.js/lib/common'
export type { components as ApiSchemas } from '@/lib/api/generated/openapi'

export type FeatureRegistry = {
  registerReference(feature: ReferenceFeature): void
  registerConversationWidget(placement: ConversationWidgetPlacement, widget: ConversationWidget): void
}

type SelectedFeatures = {
  reference?: ReferenceFeature
  toolbarWidgets: readonly ConversationWidget[]
  composerWidgets: readonly ConversationWidget[]
}

export function createFeatureRegistry(): FeatureRegistry & {
  features(): Readonly<SelectedFeatures>
} {
  let reference: ReferenceFeature | undefined
  const widgets: Record<ConversationWidgetPlacement, ConversationWidget[]> = { toolbar: [], composer: [] }
  return {
    registerReference(feature) {
      if (reference) throw new Error('Duplicate reference plugin')
      reference = feature
    },
    registerConversationWidget(placement, widget) {
      if (widgets[placement].some(other => other.id === widget.id)) throw new Error(`Duplicate ${placement} widget ${widget.id}`)
      widgets[placement].push(widget)
    },
    features() {
      return { reference, toolbarWidgets: [...widgets.toolbar], composerWidgets: [...widgets.composer] }
    },
  }
}

export const EmptyFeature = defineComponent({ render: () => null })
