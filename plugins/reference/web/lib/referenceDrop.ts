import { REFERENCE_DRAG_TYPE, type ReferenceSource } from '@/plugins/api/reference'
import { referenceRevision } from './reference-ui'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'

/** Types are readable during dragenter / dragover; the payload only on drop. */
export function hasReferenceDrag(e: DragEvent) {
  return Array.from(e.dataTransfer?.types || []).includes(REFERENCE_DRAG_TYPE)
}

export function readReferenceDrag(e: DragEvent, sources: readonly ReferenceSource[]): MessageReference | null {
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
  const source = sources.find(entry => entry.kind === v.kind)
  if (!source || typeof v.target !== 'string' || !v.target.trim()) return null
  const ref: MessageReference = { kind: source.kind, target: v.target.trim(), title: typeof v.title === 'string' ? v.title : '' }
  if (source.pinsRevision) {
    const revision = referenceRevision({ anchor: v.anchor, revision: v.revision })
    if (revision === null) return null
    if (revision !== undefined) ref.revision = revision
  }
  if (typeof v.state === 'string') ref.state = v.state
  if (typeof v.url === 'string') ref.url = v.url
  return ref
}
