import type { Component } from 'vue'

export type ConversationSurface = 'conversation' | 'conversation'

/** The workspace a conversation surface shows. A turn id narrows it to one completed turn. */
export type ConversationWorkspaceTarget = {
  kind: 'conversation'
  id: string
  turnId?: string
}

export type ConversationWorkspace = {
  target: ConversationWorkspaceTarget
  /** Changes when the host's session state may have changed the workspace. */
  revision?: string
}

/** What a host tells feature widgets. A widget without the data it needs stays hidden. */
export type ConversationWidgetContext = {
  surface: ConversationSurface
  workspace?: ConversationWorkspace
}

/** Where a feature widget appears: the conversation toolbar, or above the composer. */
export type ConversationWidgetPlacement = 'toolbar' | 'composer'

export interface ConversationWidget {
  id: string
  /** Toolbar position among core controls; lower comes first. */
  order: number
  icon: string
  titleKey: string
  surfaces: readonly ConversationSurface[]
  component: Component
  bindings: (context: ConversationWidgetContext) => Record<string, unknown> | undefined
}
