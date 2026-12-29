import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { normalizePath, type Plugin } from 'vite'
import errorIds from '../src/data/errorIds.generated.json'
import { selectedPlugins } from '../src/plugins/selection.generated'

type Messages = Record<string, unknown>
function isMessages(value: unknown): value is Messages {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

// Plugins can extend the same page, but no provider may replace a sibling's
// translation or turn a host string into a subtree.
export function mergePages(target: Messages, pages: unknown, path = 'pages') {
  if (!isMessages(pages)) throw new Error(`${path}: expected page messages`)
  for (const [name, value] of Object.entries(pages)) {
    const key = `${path}.${name}`
    if (!name || name.includes('.') || name === '__proto__' || name === 'prototype' || Object.hasOwn(Object.prototype, name)) {
      throw new Error(`Invalid translation key ${key}`)
    }
    // Treat catalogs as dictionaries. Never follow an inherited branch or invoke an accessor.
    const existing = Object.getOwnPropertyDescriptor(target, name)
    let message = value
    if (isMessages(value)) {
      const branch: unknown = existing ? existing.value : Object.create(null)
      if (!isMessages(branch)) throw new Error(`Duplicate translation ${key}`)
      mergePages(branch, value, key)
      if (existing) continue
      message = branch
    } else {
      if (existing) throw new Error(`Duplicate translation ${key}`)
      const items = Array.isArray(value) ? value : [value]
      if (!items.length || items.some(item => typeof item !== 'string' || !item.trim())) throw new Error(`Empty translation ${key}`)
    }
    Object.defineProperty(target, name, { value: message, enumerable: true, writable: true, configurable: true })
  }
}

// A product can exclude plugins without deleting their sources, or remove them
// from disk entirely. Resolve owners before reading any translation files.
export function errorCatalog(selected: ReadonlySet<string>, manifest: Record<string, string>) {
  const owners = new Map([['Kernel', 'kernel/errors']])
  for (const plugin of selected) {
    const namespace = plugin.split('-').map(part => part.charAt(0).toUpperCase() + part.slice(1)).join('')
    if (owners.has(namespace)) throw new Error(`Duplicate error namespace ${namespace}`)
    owners.set(namespace, `plugins/${plugin}`)
  }
  const ids: Record<string, string> = {}
  const keys = new Map<string, Map<string, string>>()
  for (const [code, id] of Object.entries(manifest)) {
    const [namespace, name] = id.split('.')
    const owner = owners.get(namespace!)
    if (!owner) continue
    ids[code] = id
    const local = keys.get(owner) ?? new Map<string, string>()
    // Original wire codes keep their snake_case key. New codes use the
    // plugin's local name, even when another plugin uses the same name.
    local.set(code === id ? name! : code, code)
    keys.set(owner, local)
  }

  function messages(read: (owner: string) => unknown) {
    const errors: Record<string, string | Record<string, string>> = {}
    for (const [owner, expected] of keys) {
      const entries = read(owner)
      if (!isMessages(entries)) throw new Error(`${owner}: expected an errors catalog`)
      for (const [key, text] of Object.entries(entries)) {
        const code = expected.get(key)
        if (!code) throw new Error(`${owner}: undeclared error ${key}`)
        if (typeof text !== 'string' || !text.trim()) throw new Error(`${owner}: empty translation for ${key}`)
        if (code === key) errors[key] = text
        else {
          const namespace = code.split('.')[0]!
          const group = errors[namespace] ??= {}
          if (typeof group === 'string') throw new Error(`Duplicate error namespace ${namespace}`)
          group[key] = text
        }
      }
      for (const key of expected.keys()) {
        if (!Object.hasOwn(entries, key)) throw new Error(`${owner}: missing translation for ${key}`)
      }
    }
    return { errors }
  }
  return { ids, messages, declaresErrors: (owner: string) => keys.has(owner) }
}

const index = 'virtual:grasp/error-ids'
const languages = ['zh-CN', 'en']
const virtual = (locale: string) => `virtual:grasp/error-messages/${locale}`
const pluginMessages = (locale: string) => 'virtual:grasp/plugin-messages/' + locale
const rootDir = fileURLToPath(new URL('../../', import.meta.url))

/** Keep the usual lazy page imports and omit all disabled plugin resources. */
export function pluginLocales(root = rootDir, selected = selectedPlugins, manifest: Record<string, string> = errorIds): Plugin {
  const catalog = errorCatalog(selected, manifest)
  const providers = [...selected].map(name => `plugins/${name}`)
  const file = (owner: string, locale: string) => normalizePath(resolve(root, owner, 'locales', `${locale}.json`))
  // Each public host import resolves to exactly one section of the selected product.
  const sections = ['pages', 'nav', 'common', 'shell']
  const pluginSections = ['route', 'projects', 'agentCapabilities']
  const supported = new Set([...sections, ...pluginSections, 'errors'])
  const hosts = new Map<string, { locale: string; section: string }>()
  const watched = new Map<string, string>()
  for (const locale of languages) {
    for (const section of sections) {
      hosts.set(normalizePath(resolve(root, 'web/src/locales', locale, section + '.json')), { locale, section })
    }
    for (const owner of ['kernel/errors', ...providers]) watched.set(file(owner, locale), locale)
  }

  function mergeSections(locale: string, requested: string[], host: Record<string, Messages>, watch: (path: string) => void) {
    for (const owner of providers) {
      const path = file(owner, locale)
      if (!existsSync(path)) continue
      watch(path)
      const entries: unknown = JSON.parse(readFileSync(path, 'utf8'))
      if (!isMessages(entries)) throw new Error(`${path}: expected a translation catalog`)
      for (const key of Object.keys(entries)) {
        if (!supported.has(key)) throw new Error(`${path}: unsupported translation section "${key}", use pages for page messages`)
      }
      const { errors } = entries
      if (errors !== undefined && !isMessages(errors)) throw new Error(`${path}: expected an errors catalog`)
      if (errors !== undefined && !catalog.declaresErrors(owner) && Object.keys(errors).length) {
        throw new Error(`${path}: no registered errors, run go run ./cmd/gen-errcodes`)
      }
      for (const section of requested) {
        const messages = entries[section]
        if (messages !== undefined) mergePages(host[section] ??= {}, messages, `${path}:${section}`)
      }
    }
  }

  return {
    name: 'grasp-plugin-locales',
    enforce: 'pre',
    resolveId(id) {
      if (id === index || languages.some(locale => virtual(locale) === id || pluginMessages(locale) === id)) return '\0' + id
    },
    load(id) {
      if (id === '\0' + index) return `export default ${JSON.stringify(catalog.ids)}`
      // Sections provided entirely by plugins have no host JSON file.
      const pluginLocale = languages.find(lang => id === '\0' + pluginMessages(lang))
      if (pluginLocale) {
        const messages = {}
        mergeSections(pluginLocale, pluginSections, messages, path => this.addWatchFile(path))
        return 'export default ' + JSON.stringify(messages)
      }
      const locale = languages.find(lang => id === '\0' + virtual(lang))
      if (!locale) return
      const messages = catalog.messages(owner => {
        const path = file(owner, locale)
        this.addWatchFile(path)
        return JSON.parse(readFileSync(path, 'utf8')).errors
      })
      return `export default ${JSON.stringify(messages)}`
    },
    // Merge the selected plugin fragments before Vite transforms the host JSON.
    transform(source, id) {
      const fragment = hosts.get(id)
      if (!fragment) return
      const { locale, section } = fragment
      const host = JSON.parse(source)
      mergeSections(locale, [section], host, path => this.addWatchFile(path))
      return { code: JSON.stringify(host), map: null }
    },
    handleHotUpdate({ file, server }) {
      const locale = watched.get(file)
      if (!locale) return
      // Multiple chunks can contain the edited file. The app also caches loaded
      // languages, so refresh the document after invalidating Vite's modules.
      const affected = [...hosts].filter(([, target]) => target.locale === locale).map(([id]) => id)
      for (const id of [...affected, '\0' + virtual(locale), '\0' + pluginMessages(locale)]) {
        const mod = server.moduleGraph.getModuleById(id)
        if (mod) server.moduleGraph.invalidateModule(mod)
      }
      server.ws.send({ type: 'full-reload' })
      return []
    },
  }
}
