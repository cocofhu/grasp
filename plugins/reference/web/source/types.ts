import type { ReferenceLabel, ReferenceLink } from '@/plugins/api/reference'
export type { ReferenceSource } from '@/plugins/api/reference'

export const plainKey = (target: string) => target
export const titleLabel = (ref: ReferenceLabel) => ref.title.replace(/\s+/g, ' ').trim() || ref.target
export const neutralTone = () => ''

export function repositoryLabel(ref: ReferenceLabel, defaultRepo: string) {
  const [repo, n] = ref.target.split('#')
  return defaultRepo && repo?.toLowerCase() === defaultRepo.toLowerCase() ? `#${n}` : ref.target
}

export function stateTone(state?: string) {
  if (state === 'merged') return 'ref-tone--merged'
  if (state === 'closed') return 'ref-tone--closed'
  return 'ref-tone--open'
}

export const repositoryHref = (ref: ReferenceLink) => ref.url || ''
