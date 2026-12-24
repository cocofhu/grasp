import { REFERENCE_DRAG_TYPE, type ReferenceDropOutcome } from '@/plugins/api/reference'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import type { ReferenceScope } from './useReferenceSearch'
import { referenceRevision } from '../api/referenceInput'
import { referenceSource } from './referenceSources'

/** Start dragging a reference. The plain-text fallback is the title, never a URL. */
export function startReferenceDrag(e: DragEvent, ref: MessageReference) {
  const data = e.dataTransfer
  if (!data) return
  const source = referenceSource(ref.kind)
  const revision = source?.pinsRevision ? referenceRevision(ref) : undefined
  if (!source || revision === null) {
    data.clearData()
    data.setData('text/plain', ref.title || ref.target)
    data.effectAllowed = 'copy'
    return
  }
  const payload: MessageReference = { kind: ref.kind, target: ref.target, title: ref.title }
  if (revision !== undefined) payload.revision = revision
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
  const source = referenceSource(ref.kind)
  if (!source || (!allowWorkspace && source.workspace)) return 'unsupported'
  if (source.sameSession && 'sessionId' in scope && scope.sessionId === ref.target) return 'self'
  return null
}
