import type { ReferenceInput } from '@/plugins/api/transport/apiTypes'

/** A saved pin is a decimal anchor, a new selection can have a numeric revision.
 * Undefined means the current version. Null means an invalid pin, never latest.
 */
export function referenceRevision({ anchor, revision }: { anchor?: unknown; revision?: unknown }): number | null | undefined {
  if (anchor !== undefined) {
    if (typeof anchor !== 'string' || !/^[1-9]\d*$/.test(anchor)) return null
    const pinned = Number(anchor)
    if (revision !== undefined && revision !== 0 && revision !== pinned) return null
    return Number.isSafeInteger(pinned) ? pinned : null
  }
  if (revision === undefined || revision === 0) return undefined
  return typeof revision === 'number' && Number.isSafeInteger(revision) && revision > 0 ? revision : null
}

/** Forward only the fields accepted by the reference wire contract. */
export function toReferenceInput(ref: ReferenceInput & { anchor?: string }): ReferenceInput {
  const { kind, target } = ref
  if (kind !== 'artifact') return { kind, target }
  const revision = referenceRevision(ref)
  if (revision === null) {
    throw Object.assign(new Error('Invalid artifact revision'), {
      status: 400, code: 'reference_revision_invalid', params: { revision: String(ref.anchor ?? ref.revision) },
    })
  }
  return revision === undefined ? { kind, target } : { kind, target, revision }
}
