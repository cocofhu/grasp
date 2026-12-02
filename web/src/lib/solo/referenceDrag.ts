import type { MessageReference, ReferenceKind } from '@/lib/api/apiTypes'
import type { ReferenceScope } from './useReferenceSearch'

/** Why a dropped reference was not added; 'ok' when it was. */
export type ReferenceDropOutcome = 'ok' | 'off' | 'taken' | 'full' | 'self' | 'unsupported'

/** Custom type so a reference drag never looks like a file or a link to other drop zones. */
export const REFERENCE_DRAG_TYPE = 'application/x-grasp-reference'

const KINDS: readonly ReferenceKind[] = ['solo', 'github_issue', 'github_pr', 'github_discussion', 'artifact', 'credential']

/** Start dragging a reference. The plain-text fallback is the title, never a URL. */
export function startReferenceDrag(e: DragEvent, ref: MessageReference) {
  const data = e.dataTransfer
  if (!data) return
  const payload: MessageReference = { kind: ref.kind, target: ref.target, title: ref.title }
  if (ref.kind === 'artifact' && ref.revision && ref.revision > 0) payload.revision = ref.revision
  if (ref.state) payload.state = ref.state
  if (ref.url) payload.url = ref.url
  data.clearData()
  data.setData(REFERENCE_DRAG_TYPE, JSON.stringify(payload))
  data.setData('text/plain', ref.title || ref.target)
  data.effectAllowed = 'copy'
}

/**
 * What the composer's scope rules out before the reference reaches the text:
 * its own session, or workspace kinds where only GitHub is allowed.
 */
export function blockedReferenceDrop(ref: MessageReference, scope: ReferenceScope, allowWorkspace = true): ReferenceDropOutcome | null {
  if (!allowWorkspace && (ref.kind === 'solo' || ref.kind === 'artifact' || ref.kind === 'credential' || ref.kind === 'github_discussion')) return 'unsupported'
  if (ref.kind === 'solo' && 'sessionId' in scope && scope.sessionId === ref.target) return 'self'
  return null
}

/** Types are readable during dragenter / dragover; the payload only on drop. */
export function hasReferenceDrag(e: DragEvent) {
  return Array.from(e.dataTransfer?.types || []).includes(REFERENCE_DRAG_TYPE)
}

export function readReferenceDrag(e: DragEvent): MessageReference | null {
  const raw = e.dataTransfer?.getData(REFERENCE_DRAG_TYPE)
  if (!raw) return null
  let value: unknown
  try {
    value = JSON.parse(raw)
  } catch {
    return null
  }
  if (!value || typeof value !== 'object') return null
  const v = value as Record<string, unknown>
  if (!KINDS.includes(v.kind as ReferenceKind) || typeof v.target !== 'string' || !v.target.trim()) return null
  const ref: MessageReference = { kind: v.kind as ReferenceKind, target: v.target.trim(), title: typeof v.title === 'string' ? v.title : '' }
  if (ref.kind === 'artifact' && Number.isSafeInteger(v.revision) && (v.revision as number) > 0) ref.revision = v.revision as number
  if (typeof v.state === 'string') ref.state = v.state
  if (typeof v.url === 'string') ref.url = v.url
  return ref
}
