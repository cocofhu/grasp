import type { Component } from 'vue'
import type { WorkspaceChangesToolbarProps } from '@/components/changes/workspaceChangesToolbar'
import type { SandboxInfoToolbarProps } from '@/components/sandbox/sandboxInfoToolbar'
import { conversationPanels, type ConversationPanel } from './conversationPanelRegistry'

type ToolbarSurface = 'conversation' | 'solo' | 'run-detail' | 'clarify'

export interface ConversationToolbarContext {
  surface: ToolbarSurface
  /** The host's lazy route loads its widgets together with the first keyboard focus targets. */
  widgets?: readonly ConversationToolbarWidget[]
  workspaceChanges?: WorkspaceChangesToolbarProps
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

export function resolveConversationToolbar(context: ConversationToolbarContext) {
  const entries: ToolbarEntry[] = [...(context.widgets ?? []), ...panelControls]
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
