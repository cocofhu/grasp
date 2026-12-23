import type { ReferenceInput } from '@/plugins/api/transport/apiTypes'

/** Forward only the fields accepted by the reference wire contract. */
export function toReferenceInput({ kind, target, revision }: ReferenceInput): ReferenceInput {
  return kind === 'artifact' && revision && revision > 0 ? { kind, target, revision } : { kind, target }
}
