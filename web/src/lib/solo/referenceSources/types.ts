import type { MessageReference, ReferenceKind, ReferenceSearchLane } from '@/lib/api/apiTypes'

export type SourceTab = 'solo' | 'issue' | 'pr' | 'discussion' | 'artifact'
type Label = Pick<MessageReference, 'target' | 'title'>
type Link = Pick<MessageReference, 'target' | 'url' | 'anchor' | 'error'>

export type ReferenceSource = {
  kind: ReferenceKind
  tab: SourceTab
  lane: ReferenceSearchLane
  workspace: boolean
  pinsRevision?: boolean
  sameSession?: boolean
  githubSegment?: string
  menu?: { label: 'session' | 'github' | 'discussion' | 'artifact'; icon: string }
  key: (target: string) => string
  label: (ref: Label, defaultRepo: string) => string
  icon: (state?: string) => string
  tone: (state?: string) => string
  href: (ref: Link) => string
}

export const plainKey = (target: string) => target
export const titleLabel = (ref: Label) => ref.title.replace(/\s+/g, ' ').trim() || ref.target
export const neutralTone = () => ''

export function repositoryLabel(ref: Label, defaultRepo: string) {
  const [repo, n] = ref.target.split('#')
  return defaultRepo && repo?.toLowerCase() === defaultRepo.toLowerCase() ? `#${n}` : ref.target
}

export function stateTone(state?: string) {
  if (state === 'merged') return 'ref-tone--merged'
  if (state === 'closed') return 'ref-tone--closed'
  return 'ref-tone--open'
}

export const repositoryHref = (ref: Link) => ref.url || ''
