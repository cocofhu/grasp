import type { ReactAnnotation } from '@/plugins/api/shared/types'

/** True when the annotation carries a paragraph quote (vs whole-field / selector). */
export function isQuoteAnnotation(ann: ReactAnnotation): boolean {
  return !!(ann.quote && ann.quote.trim())
}
