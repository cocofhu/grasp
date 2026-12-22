import { repositoryHref, repositoryLabel, stateTone, type ReferenceSource } from '../source/types'

const githubIssueSource: ReferenceSource = {
  kind: 'github_issue',
  tab: 'issue',
  lane: 'github',
  workspace: false,
  githubSegment: 'issues',
  menu: { label: 'github', icon: 'branch' },
  key: (target) => target.toLowerCase(),
  label: repositoryLabel,
  icon: (state) => state === 'closed' ? 'check' : 'circle',
  tone: stateTone,
  href: repositoryHref,
}


const githubPRSource: ReferenceSource = {
  kind: 'github_pr',
  tab: 'pr',
  lane: 'github',
  workspace: false,
  githubSegment: 'pull',
  key: (target) => target.toLowerCase(),
  label: repositoryLabel,
  icon: (state) => state === 'merged' ? 'git' : 'branch',
  tone: stateTone,
  href: repositoryHref,
}


const githubDiscussionSource: ReferenceSource = {
  kind: 'github_discussion',
  tab: 'discussion',
  lane: 'discussion',
  workspace: true,
  githubSegment: 'discussions',
  menu: { label: 'discussion', icon: 'pending-chat' },
  key: (target) => `discussion:${target.toLowerCase()}`,
  label: repositoryLabel,
  icon: () => 'pending-chat',
  tone: stateTone,
  href: repositoryHref,
}

export const sources = [githubIssueSource, githubPRSource, githubDiscussionSource] as const
