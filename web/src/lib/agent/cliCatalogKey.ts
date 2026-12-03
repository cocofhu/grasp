/** Key of one backend+site list in catalog maps; must match the server's clicatalog.CatalogKey. */
export function cliCatalogKey(backend: string, site = ''): string {
  const id = backend.trim().toLowerCase()
  return site.trim() ? `${id}@${site.trim()}` : id
}
