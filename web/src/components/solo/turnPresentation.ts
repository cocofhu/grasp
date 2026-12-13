import type { SoloTurn } from '@/lib/solo/acpTurn'

export interface TurnGroup {
  id: string
  label?: string
  detail?: string
  busy?: boolean
  failed?: boolean
  completed?: boolean
  collapsed?: boolean
  rows: SoloTurn[]
}

/** Optional presentation for an embedded conversation. The pane retains the
 * original turns for streaming, questions, history and workspace actions. */
export interface TurnPresentation {
  agentLabel?: string
  revision?: string
  groups: (turns: SoloTurn[]) => TurnGroup[]
  expand?: (groupId: string) => void
}
