import { repositoryHref, repositoryLabel, stateTone, type ReferenceSource } from './types'

export const githubDiscussionSource: ReferenceSource = {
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
