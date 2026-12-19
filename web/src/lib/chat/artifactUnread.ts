import { artifactFingerprint } from '@/lib/conversation/reactArtifactPreview'
import type { Artifact } from '@/lib/shared/types'
import { formatUnreadBadge } from '@/lib/conversation/useSessionNotifications'

type ArtifactButtonLabels = {
  open: string
  close: string
  /** Receives the visible badge text, such as "2". */
  unread: (count: string) => string
  /** Full accessible name once the badge is capped at 99+. */
  cap: string
}

// The first resource snapshot is history. Later reads count only new or revised files.
export function changedArtifacts(previous?: Artifact[], current?: Artifact[]): number {
  if (!previous || !current) return 0
  const known = new Set(previous.map(artifactFingerprint))
  return current.reduce((count, artifact) => known.has(artifactFingerprint(artifact)) ? count : count + 1, 0)
}

/** Accessible name for an artifact button. The badge itself is not named. */
export function artifactButtonAriaLabel(panelOpen: boolean, count: number, labels: ArtifactButtonLabels): string {
  if (panelOpen) return labels.close
  const text = formatUnreadBadge(count)
  if (!text) return labels.open
  if (text === '99+') return labels.cap
  return labels.unread(text)
}
