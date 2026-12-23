import { api } from '@plugins/agent/web/contracts/client'
import type { CliCatalogModel } from '@/plugins/api/transport/apiTypes'
import { cliCatalogKey, cliCatalogSite } from './cliCatalogKey'

/**
 * Reads a coding CLI's model shortlist through the server.
 *
 * Like the OpenCode catalog this is a convenience, never a gate: failures
 * resolve to an empty list and the picker falls back to "auto" plus a typed id.
 * Answers are memoized for the page's lifetime; the list ships with the server.
 */

const once = new Map<string, Promise<CliCatalogModel[]>>()
const failed = new Set<string>()

const cacheKey = cliCatalogKey

/** A site narrows the list to models that vendor site's accounts accept. */
export function loadCliModels(backend: string, site = ''): Promise<CliCatalogModel[]> {
  const id = backend.trim().toLowerCase()
  if (!id) return Promise.resolve([])
  const key = cacheKey(id, site)
  const cached = once.get(key)
  if (cached) return cached
  const listSite = cliCatalogSite(id, site)
  const pending = Promise.resolve()
    .then(() => (listSite ? api.cliModels(id, listSite) : api.cliModels(id)))
    .then((r) => {
      if (!Array.isArray(r.models)) throw new Error('Invalid model list')
      failed.delete(key)
      return r.models
    })
    .catch(() => {
      failed.add(key)
      once.delete(key)
      return []
    })
  once.set(key, pending)
  return pending
}

/** True when the last attempt to read this backend's list failed outright. */
export function cliCatalogFailed(backend: string, site = ''): boolean {
  return failed.has(cacheKey(backend, site))
}

export function resetCliCatalog(): void {
  once.clear()
  failed.clear()
}
