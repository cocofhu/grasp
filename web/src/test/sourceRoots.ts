import { existsSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

// Product builds can physically omit plugins. Scan the shell and every plugin
// that is on disk, including plugins outside the current product selection.
export const repo = fileURLToPath(new URL('../../../', import.meta.url))
const plugins = join(repo, 'plugins')
export const sourceRoots = [
  join(repo, 'web/src'),
  ...readdirSync(plugins, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => join(plugins, entry.name, 'web'))
    .filter((dir) => existsSync(dir)),
]

export function omittedOwner(path: string) {
  const plugin = /^plugins\/([^/]+)\//.exec(path)?.[1]
  return plugin !== undefined && !existsSync(join(plugins, plugin))
}
