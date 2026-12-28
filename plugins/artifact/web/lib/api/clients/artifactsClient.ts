import { responseError } from '@/plugins/api/transport/apiErrors'
import type { Artifact } from '@/plugins/api/shared/types'
import { acceptLanguage } from '@/plugins/api/shared/i18n'
import { BASE, origin, redirectToLogin, req } from '@/plugins/api/transport/httpCore'
import type { PaginatedResponse } from '@/plugins/api/transport/apiTypes'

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
  groupBy?: 'session'
  sessionId?: string
  page?: number
  pageSize?: number
  q?: string
}

function sharesPath(session: string, id: string, revision: number) {
  return `/conversations/${encodeURIComponent(session)}/artifacts/${encodeURIComponent(id)}/versions/${revision}/shares`
}

function sessionVersionsPath(session: string, id: string) {
  return `/conversations/${encodeURIComponent(session)}/artifacts/${encodeURIComponent(id)}/versions`
}

function sessionArtifactUrl(session: string, id: string, revision: number) {
  return `${BASE}${sessionVersionsPath(session, id)}/${revision}/download`
}

export const artifactsClient = {
  sessionArtifactUrl,
  async sessionArtifactText(session: string, id: string, revision: number, signal: AbortSignal) {
    const res = await fetch(sessionArtifactUrl(session, id, revision), { credentials: 'include', signal })
    if (!res.ok) throw await responseError(res, 'Failed to load artifact revision')
    return res.text()
  },
  async sessionArtifactPage(session: string, query: URLSearchParams, signal: AbortSignal) {
    const url = `${BASE}/conversations/${encodeURIComponent(session)}/artifacts?${query}`
    const res = await fetch(url, { credentials: 'include', signal, headers: acceptLanguage() })
    if (!res.ok) throw await responseError(res, 'Failed to list artifacts')
    return { items: await res.json() as Artifact[], nextCursor: res.headers.get('X-Next-Cursor') || '' }
  },
  artifactShares: (session: string, id: string, revision: number) =>
    req<string[]>(sharesPath(session, id, revision)),
  setArtifactShare: (session: string, id: string, revision: number, target: string, grant: boolean) =>
    req<void>(`${sharesPath(session, id, revision)}/${encodeURIComponent(target)}`, { method: grant ? 'PUT' : 'DELETE' }),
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
  artifactVersions: (id: string, opts?: { signal?: AbortSignal; session?: string }) =>
    req<
      Array<{
        artifactId: string
        sessionId?: string
        revision: number
        kind?: Artifact['kind']
        mimeType?: string
        sizeBytes: number
        createdAt: string
      }>
    >(opts?.session ? sessionVersionsPath(opts.session, id) : `/artifacts/${id}/versions`, opts?.signal ? { signal: opts.signal } : undefined),
  artifactVersionContent: (id: string, rev: number, opts?: { signal?: AbortSignal }) =>
    req<{
      artifactId: string
      revision: number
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
  packSessionArtifacts: async (sessionId: string): Promise<{ blob: Blob; filename: string }> => {
    const res = await fetch(`${BASE}/conversations/${encodeURIComponent(sessionId)}/artifacts/pack`, {
      credentials: 'include',
      headers: acceptLanguage(),
    })
    if (!res.ok) {
      const error = await responseError(res, `${res.status} pack failed`)
      if (res.status === 401) redirectToLogin()
      throw error
    }
    const blob = await res.blob()
    const filename = filenameFromContentDisposition(
      res.headers.get('Content-Disposition'),
      `${sessionId}-artifacts.zip`,
    )
    return { blob, filename }
  },
  deleteArtifact: (id: string) => req<void>(`/artifacts/${id}`, { method: 'DELETE' }),
}
