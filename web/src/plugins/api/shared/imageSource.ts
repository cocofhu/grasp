import type { ClarifyImage } from '@/plugins/api/shared/types'
import { blobContentUrl } from '@/plugins/api/transport/httpCore'

/** Prefer explicit url, then blob:{id}, then data. */
export function imgSrc(im: ClarifyImage): string {
  const url = (im.url || '').trim()
  if (url) return url
  const ref = (im.ref || '').trim()
  if (ref.startsWith('blob:')) {
    return blobContentUrl(ref)
  }
  if (im.data) {
    return `data:${im.mimeType || 'image/png'};base64,${im.data}`
  }
  return ''
}
