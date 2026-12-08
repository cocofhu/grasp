import { featurePlugins } from '@/plugins/registry.generated'
import type { SourceTab } from '@/plugins/api/reference'

export type ReferenceTab = 'all' | SourceTab

export function referenceFeatureEnabled() {
  return !!featurePlugins.reference
}

export function defaultGitHubReference() {
  return featurePlugins.reference?.defaultGitHubReference
}

export function referenceSource(kind: unknown) {
  if (typeof kind !== 'string') return undefined
  return featurePlugins.reference?.sources.find((source) => source.kind === kind)
}

export function referenceSourceByTab(tab: ReferenceTab) {
  return featurePlugins.reference?.sources.find((source) => source.tab === tab)
}

export function githubReferenceSource(segment: string | undefined) {
  if (segment === undefined) return defaultGitHubReference()
  return featurePlugins.reference?.sources.find((source) => source.githubSegment === segment)
}

export function visibleReferenceSources(allowWorkspace: boolean) {
  return featurePlugins.reference?.sources.filter((source) => allowWorkspace || !source.workspace) ?? []
}
