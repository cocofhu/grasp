import { artifactSource } from './referenceSources/artifact'
import { githubDiscussionSource } from './referenceSources/githubDiscussion'
import { githubIssueSource } from './referenceSources/githubIssue'
import { githubPRSource } from './referenceSources/githubPR'
import { soloSource } from './referenceSources/solo'
import type { ReferenceSource, SourceTab } from './referenceSources/types'

export type ReferenceTab = 'all' | SourceTab

export const referenceSources: readonly ReferenceSource[] = [
  soloSource,
  githubIssueSource,
  githubPRSource,
  githubDiscussionSource,
  artifactSource,
]

const byKind = new Map<string, ReferenceSource>(referenceSources.map((source) => [source.kind, source]))
export const defaultGitHubReference = githubIssueSource

export function referenceSource(kind: unknown) {
  return typeof kind === 'string' ? byKind.get(kind) : undefined
}

export function referenceSourceByTab(tab: ReferenceTab) {
  return referenceSources.find((source) => source.tab === tab)
}

export function githubReferenceSource(segment: string | undefined) {
  if (segment === undefined) return defaultGitHubReference
  return referenceSources.find((source) => source.githubSegment === segment)
}

export function visibleReferenceSources(allowWorkspace: boolean) {
  return referenceSources.filter((source) => allowWorkspace || !source.workspace)
}
