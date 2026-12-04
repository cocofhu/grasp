// @vitest-environment node
import { globSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import postcss from 'postcss'
import tailwindcss from 'tailwindcss'
import { describe, expect, it } from 'vitest'
import config from '../../tailwind.config.js'
import tokens from './designTokens.json'

const src = fileURLToPath(new URL('../', import.meta.url))
const files = globSync('**/*.{vue,ts,css}', { cwd: src }).filter(file => !/\.(test|spec)\.ts$/.test(file))
const fontClass = (key: string) => `text-${/^\d/.test(key) ? 'size-' : ''}${key}`

describe('main Web design tokens', () => {
  it('uses the shared scale for fixed type, corners and utility colors in application code', () => {
    const hits: string[] = []
    const rawUtility = /\b(?:text|leading|rounded(?:-[trblse]{1,2})?)-\[[\d.]+(?:px)?\]|\b(?:bg|text|border|ring|fill|stroke|from|via|to|shadow)-\[[^\]\n]*(?:#[\da-f]{3,8}\b|rgba?\(\s*\d)/i
    const paletteUtility = /\b(?:bg|text|border|ring|fill|stroke|from|via|to)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\d+\b/
    const rawDeclaration = /(?:^|[^\w-])(?:font-size|line-height|border-(?:(?:top|bottom|start|end)-(?:left|right|start|end)-)?radius)\s*:\s*[^;}\n"']*?\b[\d.]+px|(?:^|[^\w-])font\s*:\s*(?:[\w-]+\s+)*[\d.]+px/
    const rawPaint = /#[\da-f]{3,8}\b|(?:rgb|hsl)a?\(\s*\d/i
    for (const file of files) {
      const source = readFileSync(join(src, file), 'utf8').replace(/\/\*[\s\S]*?\*\//g, comment => comment.replace(/[^\n]/g, ' '))
      // Scan CSS blocks only. SVG artwork and color strings read from inspected DOM nodes have their own palettes.
      if (file.endsWith('.vue') || (file.endsWith('.css') && !['styles/global.css', 'styles/palettes.css'].includes(file))) {
        const blocks = file.endsWith('.css') ? [source] : Array.from(source.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/g), match => match[1])
        if (blocks.some(block => rawPaint.test(block))) hits.push(file)
      }
      source.split('\n').forEach((line, i) => {
        // iOS Safari requires an absolute zoom threshold on editable controls.
        const css = line.replace('font-size: max(16px, 1em) !important', '')
        if (rawUtility.test(line) || paletteUtility.test(line) || (!file.endsWith('.ts') && rawDeclaration.test(css))) {
          hits.push(`${file}:${i + 1}`)
        }
      })
    }
    expect(hits).toEqual([])
  })

  it('emits the same absolute sizes for CSS and JavaScript without adding a line-height to a font utility', async () => {
    const sizes = Object.keys(tokens.fontSize)
    const corners = Object.keys(tokens.radius)
    const classes = [
      ...sizes.map(fontClass), ...corners.map(key => `rounded-${key}`),
      'rounded-sm', 'rounded-md', 'rounded-lg', 'rounded-xl', 'rounded-2xl', 'rounded-3xl',
      'leading-px-18', 'leading-ratio-1-7', 'bg-terminal', 'text-terminal-ink', 'bg-cache-hit',
    ]
    const { root } = await postcss([tailwindcss({ ...config, content: [{ raw: classes.join(' ') }] })])
      .process('@tailwind base; @tailwind utilities;', { from: undefined })
    function declarations(selector: string) {
      const result: Record<string, string> = {}
      root.walkRules(selector, rule => { rule.walkDecls(decl => { result[decl.prop] = decl.value }) })
      return result
    }
    const variables = declarations(':root')
    expect(variables).toMatchObject(tokens.surfaceTheme.dark)
    expect(declarations('html.light')).toMatchObject(tokens.surfaceTheme.light)
    expect(tokens.fontSize).toMatchObject({ caption: 11, control: 12, 'body-sm': 13, '12-5': 12.5 })
    expect(tokens.radius).toMatchObject({ control: 8, card: 12, shell: 16, pill: 999, full: 9999 })
    for (const [key, px] of Object.entries(tokens.fontSize)) {
      expect(variables[`--font-size-${key}`]).toBe(`${px}px`)
      expect(declarations(`.${fontClass(key)}`)).toEqual({ 'font-size': `var(--font-size-${key})` })
    }
    for (const [key, px] of Object.entries(tokens.radius)) {
      expect(variables[`--radius-${key}`]).toBe(`${px}px`)
      expect(declarations(`.rounded-${key}`)['border-radius']).toBe(`var(--radius-${key})`)
    }
    for (const [name, key] of Object.entries({ sm: 'control', md: 'control', lg: 'card', xl: 'shell', '2xl': 'shell', '3xl': 'shell' })) {
      expect(declarations(`.rounded-${name}`)['border-radius']).toBe(`var(--radius-${key})`)
    }
    for (const [key, value] of Object.entries(tokens.lineHeight)) {
      expect(variables[`--line-height-${key}`]).toBe(value)
    }
    expect(declarations('.leading-px-18')['line-height']).toBe('var(--line-height-px-18)')
    expect(declarations('.leading-ratio-1-7')['line-height']).toBe('var(--line-height-ratio-1-7)')
    expect(declarations('.bg-terminal')['background-color']).toContain('11 14 20')
    expect(declarations('.text-terminal-ink').color).toContain('205 214 244')
    expect(declarations('.bg-cache-hit')['background-color']).toContain('34 166 179')
  })
})
