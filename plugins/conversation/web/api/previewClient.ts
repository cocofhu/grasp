import type { ClarifyImage } from '@/plugins/api/shared/types'
import type { PreviewIssue, PreviewPort } from '@/plugins/api/transport/apiTypes'
import { req } from '@/plugins/api/transport/httpCore'

const path = (id: string) => `/conversations/${encodeURIComponent(id)}/preview`
export const previewClient = {
  sessionPreview: (sessionId: string, opts?: { signal?: AbortSignal }) =>
    req<{ preview: PreviewPort | null }>(path(sessionId), opts?.signal ? { signal: opts.signal } : undefined),
  listPreviewIssues: (sessionId: string) => req<{ issues: PreviewIssue[] }>(`${path(sessionId)}-issues`),
  createPreviewIssue: (sessionId: string, body: string, selector = '', port = 0, images: ClarifyImage[] = []) =>
    req<PreviewIssue>(`${path(sessionId)}-issues`, {
      method: 'POST',
      body: JSON.stringify({ body, selector, port, images }),
    }),
  deletePreviewIssue: (sessionId: string, issueId: string) =>
    req<void>(`${path(sessionId)}-issues/${encodeURIComponent(issueId)}`, {
      method: 'DELETE',
    }),
}
