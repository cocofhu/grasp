import { createServer as createHttpServer } from 'node:http'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { createServer } from 'vite'
import { expect, it, vi } from 'vitest'
import { pluginLocales } from '../../vite-plugins/pluginLocales'

it('reloads selected page and API messages together in the development server', async () => {
  const root = mkdtempSync(join(tmpdir(), 'grasp-locale-'))
  const web = join(root, 'web')
  const source = join(root, 'plugins/knowledge/locales/en.json')
  const write = (path: string, messages: unknown) => {
    mkdirSync(dirname(path), { recursive: true })
    writeFileSync(path, JSON.stringify(messages))
  }
  const update = (label: string) => write(source, { pages: { search: { text: label } }, route: { search: label }, errors: { Missing: label } })
  write(join(web, 'src/locales/en/pages.json'), { pages: { search: { title: 'Search' } } })
  write(join(root, 'plugins/other/locales/en.json'), { pages: { search: { title: 'never' } } })
  update('old text')
  const server = await createServer({
    root: web, configFile: false, logLevel: 'silent',
    server: { middlewareMode: true, watch: null, hmr: { server: createHttpServer() } },
    optimizeDeps: { noDiscovery: true },
    plugins: [pluginLocales(root, new Set(['knowledge']), { 'Knowledge.Missing': 'Knowledge.Missing', 'Other.Missing': 'Other.Missing' })],
  })
  try {
    const chunks = () => Promise.all(['/src/locales/en/pages.json', 'virtual:grasp/error-messages/en', 'virtual:grasp/plugin-messages/en'].map(id => server.transformRequest(id)))
    const initial = await chunks()
    expect(initial[0]?.code).toContain('Search')
    for (const chunk of initial) expect(chunk?.code).toContain('old text')
    const sent = vi.spyOn(server.ws, 'send')
    update('new text')
    server.watcher.emit('change', source)
    await vi.waitFor(() => expect(sent).toHaveBeenCalledWith({ type: 'full-reload' }))
    const updated = await chunks()
    for (const chunk of updated) {
      expect(chunk?.code).toContain('new text')
      expect(chunk?.code).not.toContain('old text')
    }
    // An unknown root would otherwise disappear from every built locale chunk.
    write(source, { knowledge: { find: 'Search' } })
    server.moduleGraph.invalidateAll()
    await expect(server.transformRequest('/src/locales/en/pages.json')).rejects.toThrow('unsupported translation section "knowledge"')
  } finally {
    await server.close()
    rmSync(root, { recursive: true })
  }
})
