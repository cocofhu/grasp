// @vitest-environment node
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { omittedOwner, repo } from '@/test/sourceRoots'

type LibMap = { domains: Record<string, string[]>; totals: Record<string, number> }

describe('LIB_DOMAIN_MAP', () => {
  it('lists every non-test lib module and no extras', () => {
    const map = JSON.parse(readFileSync(join(repo, 'web/LIB_DOMAIN_MAP.json'), 'utf8')) as LibMap
    for (const domain of Object.keys(map.domains)) {
      if (!omittedOwner(domain)) continue
      delete map.domains[domain]
      delete map.totals[domain]
    }
    const script = join(repo, 'web/scripts/lib-domain-map.mjs')
    const disk = JSON.parse(execFileSync(process.execPath, [script], { encoding: 'utf8' }))
    expect(map, 'Regenerate with node web/scripts/lib-domain-map.mjs --write').toEqual(disk)
  })
})
