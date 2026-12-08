import { artifactSource } from '@reference-source/artifact'
import { githubDiscussionSource } from '@reference-source/githubDiscussion'
import { githubIssueSource } from '@reference-source/githubIssue'
import { githubPRSource } from '@reference-source/githubPR'
import { soloSource } from '@reference-source/solo'
import type { ReferenceSource, SourceTab } from '@reference-source/types'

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
