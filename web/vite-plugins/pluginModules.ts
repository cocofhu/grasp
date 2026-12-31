import { fileURLToPath } from 'node:url'
import { normalizePath, type Plugin } from 'vite'
import { browserEntries } from '../src/plugins/selection.generated'

const root = normalizePath(fileURLToPath(new URL('../../plugins/', import.meta.url)))

/** Check the actual Rollup chunks, including lazy views and transitive imports. */
export function checkModules(ids: Iterable<string>, entries = browserEntries) {
  const required = new Set<string>()
  for (const [name, parts] of entries) {
    required.add(`${name}/web/plugin.ts`)
    for (const part of parts) required.add(`${name}/web/parts/${part}.ts`)
  }
  for (const id of ids) {
    const path = normalizePath(id).replace(/^\0/, '').split('?')[0]!
    if (!path.startsWith(root)) continue
    const relative = path.slice(root.length)
    const [owner, section, folder, file] = relative.split('/')
    if (!owner || section !== 'web') continue
    const parts = entries.get(owner)
    if (!parts || (folder === 'parts' && !parts.includes(file?.replace(/\.ts$/, '') ?? ''))) {
      throw new Error(`Unselected browser module: plugins/${relative}`)
    }
    required.delete(relative)
  }
  if (required.size) throw new Error(`Missing browser modules: ${[...required].join(', ')}`)
}

export function pluginModules(): Plugin {
  return {
    name: 'grasp-plugin-modules',
    apply: 'build',
    generateBundle(_, bundle) {
      checkModules(Object.values(bundle).flatMap(chunk => chunk.type === 'chunk' ? Object.keys(chunk.modules) : []))
      checkLazyReact(new Map(Object.values(bundle).filter(chunk => chunk.type === 'chunk').map(chunk => [chunk.fileName, chunk])))
    },
  }
}

// Follow static imports only. Frameworks used by optional editors must not
// become part of a product's startup graph through shared chunks.
export function checkLazyReact(chunks: Map<string, { imports: string[]; moduleIds: string[]; isEntry: boolean }>) {
  const visited = new Set<string>()
  function check(name: string) {
    const chunk = chunks.get(name)
    if (!chunk || visited.has(name)) return
    visited.add(name)
    if (chunk.moduleIds.some(id => /\/node_modules\/react(?:-dom)?\//.test(normalizePath(id)))) {
      throw new Error(`React is eagerly loaded by ${name}. Import the editor dynamically.`)
    }
    chunk.imports.forEach(check)
  }
  for (const [name, chunk] of chunks) if (chunk.isEntry) check(name)
}
