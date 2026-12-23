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

export type ReferenceFeature = {
  picker: Component
  chip: Component
  composerChips: Component
  sources: readonly ReferenceSource[]
  defaultGitHubReference?: ReferenceSource
}
