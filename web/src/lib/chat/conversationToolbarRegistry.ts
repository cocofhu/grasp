import type { Component } from 'vue'
import type { SandboxInfoToolbarProps } from '@/components/sandbox/sandboxInfoToolbar'
import { registerWorkflowConversationWidgets } from '@/components/run/workflowConversationWidgets'
import { createFeatureRegistry } from '@/plugins/api'
import type { ConversationSurface, ConversationWidget, ConversationWidgetContext, ConversationWorkspace } from '@/plugins/api'
import { featurePlugins } from '@/plugins/registry.generated'
import { conversationPanels, type ConversationPanel } from './conversationPanelRegistry'

type ToolbarSurface = ConversationSurface

export interface ConversationToolbarContext {
  surface: ToolbarSurface
  /** The host's lazy route loads its widgets together with the first keyboard focus targets. */
  widgets?: readonly ConversationToolbarWidget[]
  /** The workspace feature widgets read; omitted when the surface has none to show. */
  workspace?: ConversationWorkspace
  sandboxInfo?: SandboxInfoToolbarProps
  panelEnabled?: boolean
  splitModes?: boolean
}

export interface ConversationToolbarWidget {
  kind: 'widget'
  id: string
  order: number
  icon: string
  titleKey: string
  surfaces: readonly ToolbarSurface[]
  component: Component
  bindings: (context: ConversationToolbarContext) => Record<string, unknown> | undefined
}

type PanelControl = { kind: 'panel'; order: number; panel: ConversationPanel }
type ToolbarEntry = ConversationToolbarWidget | PanelControl

const panelControls = Object.values(conversationPanels).map((panel): PanelControl => ({
  kind: 'panel', order: panel.order, panel,
}))

function featureContext({ surface, workspace }: ConversationToolbarContext): ConversationWidgetContext {
  return { surface, workspace }
}

function featureWidget(widget: ConversationWidget): ConversationToolbarWidget {
  return { ...widget, kind: 'widget', bindings: context => widget.bindings(featureContext(context)) }
}

const featureToolbarWidgets = featurePlugins.toolbarWidgets.map(featureWidget)
const coreWidgets = createFeatureRegistry()
registerWorkflowConversationWidgets(coreWidgets)
const composerWidgets = [...featurePlugins.composerWidgets, ...coreWidgets.features().composerWidgets]

/** Feature widgets above the composer whose bindings have data in this context. */
export function resolveComposerWidgets(context: ConversationWidgetContext) {
  return composerWidgets
    .filter(widget => widget.surfaces.includes(context.surface))
    .sort((left, right) => left.order - right.order)
    .flatMap((widget) => {
      const props = widget.bindings(context)
      return props ? [{ id: widget.id, component: widget.component, props }] : []
    })
}

export function resolveConversationToolbar(context: ConversationToolbarContext) {
  const entries: ToolbarEntry[] = [...(context.widgets ?? []), ...featureToolbarWidgets, ...panelControls]
  entries.sort((left, right) => left.order - right.order)
  const widgets: { id: string; component: Component; props: Record<string, unknown> }[] = []
  const panels: ConversationPanel[] = []
  for (const entry of entries) {
    if (entry.kind === 'panel') {
      if (context.panelEnabled && (!entry.panel.splitOnly || context.splitModes)) panels.push(entry.panel)
    } else if (entry.surfaces.includes(context.surface)) {
      const props = entry.bindings(context)
      if (props) widgets.push({ id: entry.id, component: entry.component, props })
    }
  }
  return { widgets, panels }
}
