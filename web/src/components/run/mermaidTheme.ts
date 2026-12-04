import { surfaceTheme } from '@/styles/designTokens.json'

/** True when document uses light chrome (html.light), including public force-light. */
export function isLightTheme(root: Element = document.documentElement): boolean {
  return root.classList.contains('light')
}

/** Convert Grasp `--c-*` space-separated RGB channels into css color strings. */
export function cssTokenColor(name: string, fallback: string, root: Element = document.documentElement): string {
  const raw = getComputedStyle(root).getPropertyValue(name).trim()
  if (!raw) return fallback
  if (raw.startsWith('#') || raw.startsWith('rgb') || raw.startsWith('hsl')) return raw
  const channels = raw.split(/[\s,]+/).filter(Boolean)
  if (channels.length >= 3) return `rgb(${channels.slice(0, 3).join(', ')})`
  return fallback
}

export function themeVars(root: Element = document.documentElement): Record<string, string> {
  const light = isLightTheme(root)
  const palette = light ? surfaceTheme.light : surfaceTheme.dark
  const resolve = (name: keyof typeof palette, fallback = palette[name]) =>
    cssTokenColor(name, `rgb(${fallback.replaceAll(' ', ', ')})`, root)
  const base = resolve('--c-base')
  const elevated = resolve('--c-elevated')
  const txt = resolve('--c-txt')
  const txt2 = resolve('--c-txt2', light ? palette['--c-txt3'] : palette['--c-txt2'])
  const border = resolve('--c-line-strong')
  return {
    background: base,
    primaryColor: elevated,
    primaryTextColor: txt,
    primaryBorderColor: border,
    clusterBorder: border,
    // Edges are thin strokes; a border token disappears against the light canvas.
    lineColor: resolve('--c-txt3'),
    secondaryColor: elevated,
    tertiaryColor: base,
    // Node / edge / secondary labels: keep readable on light chrome (avoid faint gray-on-white).
    secondaryTextColor: txt,
    tertiaryTextColor: txt2,
    textColor: txt,
    titleColor: txt,
    nodeTextColor: txt,
    clusterBkg: elevated,
    clusterTextColor: txt,
    edgeLabelBackground: base,
    actorTextColor: txt,
    labelTextColor: txt,
  }
}

export function mermaidThemeName(root: Element = document.documentElement): 'base' | 'dark' {
  return isLightTheme(root) ? 'base' : 'dark'
}
