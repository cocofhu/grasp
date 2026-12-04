// @vitest-environment node
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const dir = dirname(fileURLToPath(import.meta.url))
const { surfaceTheme } = JSON.parse(readFileSync(join(dir, 'designTokens.json'), 'utf8'))
const sidebar = readFileSync(join(dir, '../components/shell/AppSidebar.vue'), 'utf8')

describe('light theme contrast tokens', () => {
  it('darkens light txt2/txt3 and leaves the dark tokens alone', () => {
    expect(surfaceTheme.light).toMatchObject({ '--c-txt2': '52 52 60', '--c-txt3': '82 82 91' })
    expect(surfaceTheme.dark).toMatchObject({ '--c-txt2': '161 161 170', '--c-txt3': '110 110 120' })
  })

  it('whitens the light sidebar rail and keeps the dark rail on base', () => {
    expect(sidebar).toContain('--sidebar-rail-bg: var(--sidebar-rail-surface);')
    const palettes = readFileSync(join(dir, 'palettes.css'), 'utf8')
    expect(palettes).toContain('--sidebar-rail-surface: light-dark(#fcfcfc, rgb(var(--c-base)));')
  })
})
