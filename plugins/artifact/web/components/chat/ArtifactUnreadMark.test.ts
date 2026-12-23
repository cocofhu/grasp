import { it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

it('pops the badge once and stays still when motion is reduced', () => {
  const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'ArtifactUnreadMark.vue'), 'utf8')
  expect(src).toMatch(/animation:\s*artifact-unread-pop 280ms ease/)
  expect(src).toMatch(/@keyframes artifact-unread-pop[\s\S]*opacity:\s*0[\s\S]*scale\(0\.55\)[\s\S]*opacity:\s*1[\s\S]*scale\(1\)/)
  expect(src).toMatch(/background:\s*rgb\(var\(--c-accent\)\)/)
  expect(src).toMatch(/box-shadow:\s*0 0 0 1\.5px rgb\(var\(--c-surface\)\)/)
  expect(src).toMatch(/color:\s*#fff/)
  expect(src).not.toMatch(/--c-err|bg-err/)
  expect(src).not.toMatch(/\shidden\b/)
  expect(src).toMatch(/prefers-reduced-motion:\s*reduce[\s\S]*\.artifact-unread-badge\s*\{[^}]*animation:\s*none/)
})
