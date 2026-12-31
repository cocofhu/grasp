import path from 'node:path'
import { fileURLToPath } from 'node:url'

const web = fileURLToPath(new URL('..', import.meta.url))
const plugins = path.resolve(web, '../plugins')
const src = path.join(web, 'src')
const registry = path.join(src, 'plugins/registry.generated.ts')

function inside(parent, child) {
  const relative = path.relative(parent, child)
  return relative !== '..' && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative)
}

function importedPath(file, value) {
  if (value.startsWith('@plugins/')) return path.resolve(plugins, value.slice(9))
  if (value.startsWith('@/')) return path.resolve(src, value.slice(2))
  if (value.startsWith('./') || value.startsWith('../')) return path.resolve(path.dirname(file), value)
  return undefined
}

function pluginName(file) {
  if (inside(plugins, file)) return path.relative(plugins, file).split(path.sep)[0]
  return undefined
}

function typeOnly(node) {
  if (node.importKind === 'type' || node.exportKind === 'type') return true
  return node.specifiers?.length > 0 && node.specifiers.every(spec => spec.importKind === 'type' || spec.exportKind === 'type')
}

function boundaryProblem(file, imported, node) {
  const owner = pluginName(file)
  const provider = pluginName(imported)
  if (provider !== undefined) {
    if (owner === provider) return undefined
    const entry = path.join(plugins, provider, 'web')
    if (inside(path.join(entry, 'contracts'), imported)) {
      // A public contract can expose a component or client, not only types.
      // Runtime dependencies enter the shell through its selected registry.
      if (inside(src, file) && !/\.test\.tsx?$/.test(file) && !inside(path.join(src, 'test'), file) && !typeOnly(node)) {
        return 'Use registered capabilities or pass a component through its owner. The Web core can only import plugin contract types.'
      }
      return undefined
    }
    if (file === registry && (imported === path.join(entry, 'plugin') || path.dirname(imported) === path.join(entry, 'parts'))) return undefined
    return 'Import feature plugins through the generated registry.'
  }
  if (/\.test\.tsx?$/.test(file) && ['test', 'locales'].some(dir => inside(path.join(src, dir), imported))) return undefined
  if (owner && inside(web, imported) && !inside(path.join(src, 'plugins/api'), imported) && !inside(path.join(src, 'components/ui'), imported)) {
    return 'A feature plugin may only import the public plugin API and common UI components from the Web core.'
  }
  return undefined
}

export const featurePluginBoundary = {
  meta: { type: 'problem', schema: [] },
  create(context) {
    function inspect(node) {
      const source = node.source
      const value = source?.type === 'Literal' ? source.value : source?.type === 'TemplateLiteral' ? source.quasis[0]?.value.cooked : undefined
      if (typeof value !== 'string') return
      const imported = importedPath(context.filename, value)
      const problem = imported && boundaryProblem(context.filename, imported, node)
      if (problem) context.report({ node, message: problem })
    }
    return {
      ImportDeclaration: inspect,
      ImportExpression: inspect,
      ExportNamedDeclaration: inspect,
      ExportAllDeclaration: inspect,
    }
  },
}
