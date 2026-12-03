/** Tools that ship a model list per vendor site; must match the server's clicatalog siteCatalog. */
const PER_SITE_CATALOGS = new Set(['codebuddy'])

/** The site that selects a separate list for this tool, or '' when the tool has one list. */
export function cliCatalogSite(backend: string, site = ''): string {
  return PER_SITE_CATALOGS.has(backend.trim().toLowerCase()) ? site.trim() : ''
}

/** Key of one backend+site list in catalog maps; must match the server's clicatalog.CatalogKey. */
export function cliCatalogKey(backend: string, site = ''): string {
  const id = backend.trim().toLowerCase()
  const listSite = cliCatalogSite(id, site)
  return listSite ? `${id}@${listSite}` : id
}
