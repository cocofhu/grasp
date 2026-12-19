import { artifactSource } from './artifact'
import { githubDiscussionSource } from './githubDiscussion'
import { githubIssueSource } from './githubIssue'
import { githubPRSource } from './githubPR'
import { conversationSource } from './conversation'
import type { ReferenceSource } from '@/plugins/api/reference'

export const referenceSources: readonly ReferenceSource[] = [
  conversationSource,
  githubIssueSource,
  githubPRSource,
  githubDiscussionSource,
  artifactSource,
]

export const defaultGitHubReference = githubIssueSource
