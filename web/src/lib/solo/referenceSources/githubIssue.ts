import { repositoryHref, repositoryLabel, stateTone, type ReferenceSource } from './types'

export const githubIssueSource: ReferenceSource = {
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
