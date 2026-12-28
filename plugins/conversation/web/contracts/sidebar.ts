import type { InjectionKey, ShallowRef } from 'vue'

export interface StageTab {
  id: string
  name: string
  label: string
  icon: string
  selected: boolean
  select: () => void
  close: () => void
  placeholder?: boolean
  artifactId?: string
  revision?: number
  unread?: string
}

export interface SidebarStage {
  readonly tabs: StageTab[]
  newTab: () => void
}

// The conversation owns the strip. The lazy stage owns its live panels and
// publishes only tab metadata and actions, scoped to this workspace.
export const sidebarKey: InjectionKey<{
  stage: ShallowRef<SidebarStage | undefined>
  readonly canPickSide: boolean
  pickSide: () => void
}> = Symbol('conversation-sidebar')
