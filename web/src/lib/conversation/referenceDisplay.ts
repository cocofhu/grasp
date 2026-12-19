import type { MessageReference } from '@/lib/api/apiTypes'
import { defaultGitHubReference, referenceSource } from './referenceSources'

/** Icon for a reference chip or picker row. */
export function referenceIcon(ref: Pick<MessageReference, 'kind' | 'state' | 'access' | 'error'>): string {
  if (ref.access === 'denied' || ref.error) return 'warning'
  return (referenceSource(ref.kind) ?? defaultGitHubReference())?.icon(ref.state) ?? 'link'
}

/** Icon tone class: open green, merged accent, closed grey; sessions keep the text color. */
export function referenceTone(ref: Pick<MessageReference, 'kind' | 'state' | 'access' | 'error'>): string {
  if (ref.access === 'denied' || ref.error) return ''
  return (referenceSource(ref.kind) ?? defaultGitHubReference())?.tone(ref.state) ?? ''
}

/** owner/repo of a github.com clone URL (https or ssh), or ''. */
export function githubRepoOf(url: string | undefined): string {
  const m = (url || '').trim().match(/github\.com[:/]([\w.-]+)\/([\w.-]+?)(?:\.git)?\/?$/i)
  return m ? `${m[1]}/${m[2]}` : ''
}

/** Link a history chip opens. */
export function referenceHref(ref: Pick<MessageReference, 'kind' | 'target' | 'url' | 'anchor' | 'error'>): string {
  return (referenceSource(ref.kind) ?? defaultGitHubReference())?.href(ref) ?? ''
}
