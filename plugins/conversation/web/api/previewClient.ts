import type { PreviewPort } from '@/plugins/api/transport/apiTypes'
import { req } from '@/plugins/api/transport/httpCore'

const path = (id: string) => `/conversations/${encodeURIComponent(id)}/preview`
export const previewClient = {
  sessionPreview: (sessionId: string, opts?: { signal?: AbortSignal }) =>
    req<{ preview: PreviewPort | null }>(path(sessionId), opts?.signal ? { signal: opts.signal } : undefined),
}
