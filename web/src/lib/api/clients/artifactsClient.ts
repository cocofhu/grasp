import { apiErrorText, readErrorBody, responseError } from '../apiErrors'
import type { Artifact } from '../../shared/types'
import { acceptLanguage, i18n } from '../../shared/i18n'
import {
  isDraining,
  mutationsBlocked,
  showDrainToast,
  shutdownState,
} from '../../composables/useShutdownState'
import { apiState, BASE, blobContentUrl, origin, redirectToLogin, req } from '../httpCore'
import type { PaginatedResponse } from '../apiTypes'

function filenameFromContentDisposition(header: string | null, fallback: string): string {
  if (!header) return fallback
  const star = /filename\*=(?:UTF-8''|utf-8'')([^;]+)/i.exec(header)
  if (star?.[1]) {
    try {
      return decodeURIComponent(star[1])
    } catch {
      /* ignore */
    }
  }
  const quoted = /filename="([^"]+)"/i.exec(header)
  if (quoted?.[1]) return quoted[1]
  const plain = /filename=([^;]+)/i.exec(header)
  if (plain?.[1]) return plain[1].trim()
  return fallback
}

type ListArtifactsParams = {
  groupBy?: 'run'
  sessionId?: string
  page?: number
  pageSize?: number
  q?: string
}

export const artifactsClient = {
  listArtifacts: (params: ListArtifactsParams) => {
    const qs = new URLSearchParams()
    if (params.sessionId) qs.set('sessionId', params.sessionId)
    if (params.groupBy) qs.set('groupBy', params.groupBy)
    if (params.q) qs.set('q', params.q)
    if (params.page != null) qs.set('page', String(params.page))
    if (params.pageSize != null) qs.set('pageSize', String(params.pageSize))
    return req<PaginatedResponse<Artifact>>(`/artifacts?${qs.toString()}`)
  },
  artifactContent: (id: string, opts?: { signal?: AbortSignal }) =>
    req<Artifact>(`/artifacts/${id}/content`, opts?.signal ? { signal: opts.signal } : undefined),
  artifactVersions: (id: string, opts?: { signal?: AbortSignal }) =>
    req<
      Array<{
        artifactId: string
        runId?: string
        nodeId: string
        revision: number
        kind?: Artifact['kind']
        mimeType?: string
        sizeBytes: number
        createdAt: string
      }>
    >(`/artifacts/${id}/versions`, opts?.signal ? { signal: opts.signal } : undefined),
  artifactVersionContent: (id: string, rev: number, opts?: { signal?: AbortSignal }) =>
    req<{
      artifactId: string
      revision: number
      nodeId: string
      kind?: Artifact['kind']
      mimeType?: string
      sizeBytes: number
      createdAt: string
      content: string
    }>(
      `/artifacts/${id}/versions/${rev}/content`,
      opts?.signal ? { signal: opts.signal } : undefined,
    ),
  artifactDownloadUrl: (id: string, revision?: number) => `${origin()}/api/artifacts/${encodeURIComponent(id)}/download${revision ? `?revision=${revision}` : ''}`,
  artifactRawUrl: (id: string, revision?: number) => `${origin()}/api/artifacts/${encodeURIComponent(id)}/raw${revision ? `?revision=${revision}` : ''}`,
  packRunArtifacts: async (runId: string): Promise<{ blob: Blob; filename: string }> => {
    const res = await fetch(`${BASE}/solo/sessions/${encodeURIComponent(runId)}/artifacts/pack`, {
      credentials: 'include',
      headers: acceptLanguage(),
    })
    if (res.status === 401) {
      redirectToLogin()
      throw Object.assign(new Error('unauthorized'), { status: 401 })
    }
    if (!res.ok) {
      throw await responseError(res, `${res.status} pack failed`)
    }
    const blob = await res.blob()
    const filename = filenameFromContentDisposition(
      res.headers.get('Content-Disposition'),
      `${runId}-artifacts.zip`,
    )
    return { blob, filename }
  },
  blobContentUrl,
  // DELETE returns 204 No Content — must not go through req()'s unconditional res.json().
  deleteArtifact: async (id: string): Promise<void> => {
    const path = `/artifacts/${id}`
    if (mutationsBlocked()) {
      const msg = shutdownState.message || i18n.global.t('common.shutdown.notAcceptingRequests')
      showDrainToast(msg)
      throw new Error(msg)
    }
    const res = await fetch(BASE + path, {
      method: 'DELETE',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', ...acceptLanguage() },
    })
    apiState.checked = true
    if (res.status === 204) {
      apiState.online = true
      return
    }
    if (res.status === 401) {
      redirectToLogin()
      throw Object.assign(new Error('unauthorized'), { status: 401 })
    }
    const body = await readErrorBody(res)
    if (res.status === 503 && body?.status === 'shutting_down') {
      const msg = i18n.global.t('common.shutdown.notAcceptingRequests')
      showDrainToast(msg)
      throw Object.assign(new Error(msg), { status: 503 })
    }
    if (!isDraining()) apiState.online = false
    throw Object.assign(new Error(apiErrorText(body, `${res.status} ${path}`)), { status: res.status })
  },
}
