import type { Artifact } from '@/plugins/api/shared/types'
import { previewSessionRequest } from '@plugins/conversation/web/contracts/artifact-host'

export function artifactEmbedClient(sessionId: string, token: string, onExpired?: () => void) {
  const base = `/embed-api/conversations/${encodeURIComponent(sessionId)}`
  const request = previewSessionRequest(base, token, onExpired)
  return {
    readFile: (artifactId: string, revision: number, signal: AbortSignal) => {
      const params = new URLSearchParams({ artifactId, revision: String(revision) })
      return request('/artifacts?' + params, { signal }, response => response.blob())
    },
    listArtifacts: (signal?: AbortSignal) => request<{ artifacts: Artifact[] | null }>('/artifacts', { signal }),
  }
}
