import { readFileSync } from 'node:fs'
import type { Connect, Plugin } from 'vite'
import { selectedPlugins } from '../src/plugins/selection.generated'

// A profile may retain the Web shell but remove Page Harness from disk.
export function pageHarness(): Plugin {
  const enabled = selectedPlugins.has('page-harness')
  const script = new URL('../../plugins/page-harness/assets/preview-pick.js', import.meta.url)
  const serve: Connect.NextHandleFunction = (req, res, next) => {
    if (req.url?.split('?')[0] !== '/preview-pick.js') return next()
    if (!enabled || (req.method !== 'GET' && req.method !== 'HEAD')) {
      res.statusCode = 404
      res.end()
      return
    }
    res.setHeader('Content-Type', 'application/javascript; charset=utf-8')
    res.setHeader('Access-Control-Allow-Origin', '*')
    res.setHeader('Cross-Origin-Resource-Policy', 'cross-origin')
    res.end(readFileSync(script))
  }
  return {
    name: 'grasp-page-harness',
    configureServer(server) {
      server.middlewares.use(serve)
    },
    configurePreviewServer(server) {
      server.middlewares.use(serve)
    },
    generateBundle() {
      if (enabled) this.emitFile({ type: 'asset', fileName: 'preview-pick.js', source: readFileSync(script) })
    },
  }
}
