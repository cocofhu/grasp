// Regenerate with `node web/scripts/lib-domain-map.mjs --write` in a full checkout.
import { existsSync, readdirSync, writeFileSync } from 'node:fs'
import { join, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const repo = fileURLToPath(new URL('../../', import.meta.url))
const dirs = []
function collect(dir) {
  if (!existsSync(dir)) return
  const files = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (entry.name !== '__fixtures__') collect(join(dir, entry.name))
    } else if (entry.name.endsWith('.ts') && !/\.(test|spec|d)\./.test(entry.name)) {
      files.push(entry.name)
    }
  }
  if (files.length) dirs.push([relative(repo, dir).split(sep).join('/'), files.sort()])
}

collect(join(repo, 'web/src/lib'))
collect(join(repo, 'web/src/plugins/api'))
for (const name of readdirSync(join(repo, 'plugins'))) {
  for (const domain of ['api', 'composables', 'contracts', 'lib']) {
    collect(join(repo, 'plugins', name, 'web', domain))
  }
}
dirs.sort(([a], [b]) => a.localeCompare(b, 'en'))
const map = {
  principle: 'Host SDK and shared utilities live in web/src. Each plugin owns its clients, private helpers, composables and public contracts.',
  domains: Object.fromEntries(dirs),
  totals: Object.fromEntries(dirs.map(([name, files]) => [name, files.length])),
}
const json = JSON.stringify(map, null, 2) + '\n'
if (process.argv.includes('--write')) writeFileSync(join(repo, 'web/LIB_DOMAIN_MAP.json'), json)
else process.stdout.write(json)
