import type { Component } from 'vue'
import type { MessageReference, ReferenceExtensionId, ReferenceKind, ReferenceSearchLane } from '@/plugins/api/transport/apiTypes'

export type SourceTab = ReferenceExtensionId | 'conversation' | 'issue' | 'pr' | 'discussion' | 'artifact'
export type ReferenceLabel = Pick<MessageReference, 'target' | 'title'>
export type ReferenceLink = Pick<MessageReference, 'target' | 'url' | 'anchor' | 'error'>

export type ReferenceSource = {
  requires?: readonly string[]
  kind: ReferenceKind
  tab: SourceTab
  lane: ReferenceSearchLane
  workspace: boolean
  pinsRevision?: boolean
  sameSession?: boolean
  githubSegment?: string
  tabLabel?: (locale: string) => string
  menu?: { label: ReferenceExtensionId | 'session' | 'github' | 'discussion' | 'artifact'; icon: string }
  key: (target: string) => string
  label: (ref: ReferenceLabel, defaultRepo: string) => string
  icon: (state?: string) => string
  tone: (state?: string) => string
  href: (ref: ReferenceLink) => string
}

/** Custom type so a reference drag never looks like a file or a link to other drop zones. */
export const REFERENCE_DRAG_TYPE = 'application/x-grasp-reference'

export type ReferenceDropOutcome = 'ok' | 'off' | 'taken' | 'full' | 'self' | 'unsupported'

export type ReferenceFeature = {
  hasReferenceDrag(event: DragEvent): boolean
  readReferenceDrag(event: DragEvent): MessageReference | null
  picker: Component
  chip: Component
  composerChips: Component
  sources: readonly ReferenceSource[]
  defaultGitHubReference?: ReferenceSource
}
