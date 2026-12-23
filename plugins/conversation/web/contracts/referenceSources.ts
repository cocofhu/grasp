import { getFeatures } from '@/plugins/api/features'
import type { SourceTab } from '@/plugins/api/reference'

export type ReferenceTab = 'all' | SourceTab

export function referenceFeatureEnabled() {
  return !!getFeatures().reference
}

export function defaultGitHubReference() {
  return getFeatures().reference?.defaultGitHubReference
}

export function referenceSource(kind: unknown) {
  if (typeof kind !== 'string') return undefined
  return getFeatures().reference?.sources.find((source) => source.kind === kind)
}

/** Clipboard payloads, saved drafts and history may outlive their source plugin. */
export function hasReferenceSource(ref: { kind: unknown }) {
  return !!referenceSource(ref.kind)
}

export function referenceSourceByTab(tab: ReferenceTab) {
  return getFeatures().reference?.sources.find((source) => source.tab === tab)
}

export function githubReferenceSource(segment: string | undefined) {
  if (segment === undefined) return defaultGitHubReference()
  return getFeatures().reference?.sources.find((source) => source.githubSegment === segment)
}

export function visibleReferenceSources(allowWorkspace: boolean) {
  return getFeatures().reference?.sources.filter((source) => allowWorkspace || !source.workspace) ?? []
}
