import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { globSync } from 'tinyglobby'
import { normalizePath } from 'vite'
import { expect, it } from 'vitest'
import { pluginCoverageGlobs } from '../../vite-plugins/pluginCoverage'

it('counts unimported plugin sources and excludes tests under a literal checkout path', () => {
  const root = mkdtempSync(join(tmpdir(), 'grasp (1) [ci]-'))
  try {
    const web = join(root, 'web')
    const plugins = join(root, 'plugins')
    const sources = join(plugins, 'sample', 'web', 'nested')
    mkdirSync(web)
    mkdirSync(sources, { recursive: true })
    for (const name of ['editor.tsx', 'index.ts', 'unused.vue', 'index.test.ts', 'editor.test.tsx']) {
      writeFileSync(join(sources, name), '')
    }
    const { include, exclude } = pluginCoverageGlobs(normalizePath(plugins))
    const files = globSync(include, { cwd: web, ignore: [exclude], absolute: true })
    expect(files.sort()).toEqual(
      ['editor.tsx', 'index.ts', 'unused.vue'].map((name) => normalizePath(join(sources, name))),
    )
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
