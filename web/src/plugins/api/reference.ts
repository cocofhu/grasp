import type { Component } from 'vue'
import type { MessageReference, ReferenceExtensionId, ReferenceKind, ReferenceSearchLane, ReferenceSearchResult } from '@/plugins/api/transport/apiTypes'

export type SourceTab = ReferenceExtensionId | 'conversation' | 'issue' | 'pr' | 'discussion' | 'artifact'
export type ReferenceLabel = Pick<MessageReference, 'target' | 'title'>
export type ReferenceLink = Pick<MessageReference, 'target' | 'url' | 'anchor' | 'error'>

export type ReferenceSource = {
  requires?: readonly string[]
  kind: ReferenceKind
  tab: SourceTab
  lane: ReferenceSearchLane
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

type LaunchScope = { agent: string; repositories: string[]; projectId?: string }
export type ReferenceScope =
  | { sessionId: string }
  | LaunchScope

export type ReferenceSearchParams = { lane: ReferenceSearchLane; q: string; kind?: string; state?: string; page?: number }
export type ScopedReferenceSearch = <T>(id: string, params: ReferenceSearchParams, signal?: AbortSignal) => Promise<ReferenceSearchResult<T>>
export type ReferenceRequest = <T>(path: string, init?: RequestInit) => Promise<T>
export type ReferenceClient = {
  scoped(request: ReferenceRequest): ScopedReferenceSearch
  session: ScopedReferenceSearch
  launch<T>(params: ReferenceSearchParams & LaunchScope & { targets?: string[] }, signal?: AbortSignal): Promise<ReferenceSearchResult<T>>
}

export type ReferenceFeature = {
  client: ReferenceClient
  hasReferenceDrag(event: DragEvent): boolean
  readReferenceDrag(event: DragEvent): MessageReference | null
  picker: Component
  chip: Component
  composerChips: Component
  sources: readonly ReferenceSource[]
  defaultGitHubReference?: ReferenceSource
}
