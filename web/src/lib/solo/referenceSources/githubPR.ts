import { repositoryHref, repositoryLabel, stateTone, type ReferenceSource } from './types'

export const githubPRSource: ReferenceSource = {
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
