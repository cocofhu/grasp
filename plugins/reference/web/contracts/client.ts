import { req } from '@/plugins/api/transport/httpCore'
import type { ReferenceClient, ReferenceRequest, ReferenceSearchParams, ScopedReferenceSearch } from '@/plugins/api/reference'
import type { ReferenceSearchResult } from '@/plugins/api/transport/apiTypes'

function referenceQuery(params: ReferenceSearchParams) {
  const qs = new URLSearchParams({ lane: params.lane, q: params.q })
  if (params.kind) qs.set('kind', params.kind)
  if (params.state) qs.set('state', params.state)
  if (params.page && params.page > 1) qs.set('page', String(params.page))
  return qs
}

function sessionSearch(request: ReferenceRequest, path: (id: string) => string): ScopedReferenceSearch {
  return <T>(id: string, params: ReferenceSearchParams, signal?: AbortSignal) =>
    request<ReferenceSearchResult<T>>(`${path(id)}/references/search?${referenceQuery(params)}`, { signal })
}

export const client: ReferenceClient = {
  scoped: request => sessionSearch(request, () => ''),
  session: sessionSearch(req, id => `/conversations/${encodeURIComponent(id)}`),
  launch: (params, signal) => {
    const qs = referenceQuery(params)
    qs.set('agent', params.agent)
    if (params.lane === 'conversation') {
      if (params.projectId) qs.set('projectId', params.projectId)
      for (const id of params.targets ?? []) qs.append('targets', id)
    }
    if (params.repositories.length) qs.set('repositories', params.repositories.join(','))
    return req(`/conversations/references/search?${qs}`, { signal })
  },
}
