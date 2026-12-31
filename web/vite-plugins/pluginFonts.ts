import { existsSync, readFileSync } from 'node:fs'
import { resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { globSync } from 'tinyglobby'
import type { Plugin } from 'vite'
import { browserEntries } from '../src/plugins/selection.generated'

// Some editors construct font URLs at runtime. Preserve their relative paths
// for selected plugins without copying every package's fonts into public/.
export function pluginFonts(): Plugin {
  const repo = fileURLToPath(new URL('../../', import.meta.url))
  const packages = resolve(repo, 'web/node_modules')
  const fonts = new Map<string, string>()
  for (const owner of browserEntries.keys()) {
    const manifest = resolve(repo, 'plugins', owner, 'web/fonts.json')
    if (!existsSync(manifest)) continue
    const { directory } = JSON.parse(readFileSync(manifest, 'utf8'))
    const root = resolve(packages, directory)
    if (!root.startsWith(packages + sep)) throw new Error(`Invalid font directory for ${owner}`)
    for (const file of globSync('**/*.woff2', { cwd: root })) {
      fonts.set(`assets/${owner}/fonts/${file}`, resolve(root, file))
    }
  }
  return {
    name: 'grasp-plugin-fonts',
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const file = fonts.get(req.url?.split('?')[0]?.slice(1) ?? '')
        if (!file) return next()
        res.setHeader('Content-Type', 'font/woff2')
        res.end(readFileSync(file))
      })
    },
    generateBundle() {
      for (const [fileName, path] of fonts) this.emitFile({ type: 'asset', fileName, source: readFileSync(path) })
    },
  }
}
