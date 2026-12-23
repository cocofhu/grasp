// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import ThinkingBusyCue from './ThinkingBusyCue.vue'

const here = dirname(fileURLToPath(import.meta.url))

function readSrc(rel: string) {
  return readFileSync(join(here, rel), 'utf8')
}

describe('ThinkingBusyCue', () => {
  it('uses an optional lamp for standalone and inline progress labels', async () => {
    const cue = mount(ThinkingBusyCue, { props: { label: 'Thinking' } })
    expect(cue.get('[data-testid="thinking-sheen"]').text()).toBe('Thinking')
    expect(cue.find('[data-testid="thinking-lamp"]').exists()).toBe(true)
    await cue.setProps({ lamp: false, label: 'Writing' })
    expect(cue.text()).toBe('Writing')
    expect(cue.find('[data-testid="thinking-lamp"]').exists()).toBe(false)
  })

  it('sizes the core at 4px, keeps the halo within 10px, and cycles at 0.8s / 1s', () => {
    const css = readSrc('ThinkingBusyCue.vue')
    const lamp = css.slice(css.indexOf('.thinking-lamp {'), css.indexOf('.thinking-lamp-core,'))
    expect(lamp).toMatch(/width:\s*12px/)
    expect(lamp).toMatch(/height:\s*12px/)
    expect(lamp).toMatch(/color:\s*rgb\(var\(--c-accent-2\)\)/)

    const coreBox = css.slice(css.indexOf('.thinking-lamp-core,'), css.indexOf('.thinking-lamp-core {'))
    expect(coreBox).toMatch(/width:\s*4px/)
    expect(coreBox).toMatch(/height:\s*4px/)

    expect(css).toMatch(/animation:\s*thinking-lamp-core 0\.8s ease-in-out infinite/)
    expect(css).toMatch(/animation:\s*thinking-lamp-halo 0\.8s ease-out infinite/)
    expect(css).toMatch(/animation:\s*thinking-sheen 1s linear infinite/)
    expect(css).not.toMatch(/1\.2s|1\.6s|2\.1s|2100ms/)

    const haloEnd = css.match(/@keyframes thinking-lamp-halo \{[\s\S]*?100% \{ transform: scale\(([\d.]+)\)/)
    expect(haloEnd).not.toBeNull()
    const reach = 4 * Number(haloEnd?.[1])
    expect(reach).toBeCloseTo(8.8)
    expect(reach).toBeLessThanOrEqual(10)
    expect(reach).toBeGreaterThan(8)

    const sheen = css.slice(css.indexOf('@supports'), css.indexOf('@keyframes thinking-lamp-core'))
    expect(sheen).toMatch(/rgb\(var\(--c-txt2\) \/ \.82\)/)
    expect(sheen).toMatch(/background-clip:\s*text/)
    expect(sheen).not.toMatch(/--c-accent|--grad-logo|#7[Bb]61[Ff]{2}|brand/)
    expect(css).toMatch(/font-size:\s*11px/)
    expect(css).toMatch(/font-weight:\s*400/)
  })

  it('stops motion for reduced motion and keeps a solid gray fallback', () => {
    const css = readSrc('ThinkingBusyCue.vue')
    const base = css.slice(css.indexOf('.thinking-sheen {'), css.indexOf('@supports'))
    expect(base).toMatch(/color:\s*rgb\(var\(--c-txt2\) \/ \.82\)/)
    expect(base).toMatch(/-webkit-text-fill-color:\s*rgb\(var\(--c-txt2\) \/ \.82\)/)
    expect(base).toMatch(/background-image:\s*none/)

    const reduced = css.slice(css.indexOf('@media (prefers-reduced-motion: reduce)'))
    expect(reduced).toMatch(/animation:\s*none/)
    expect(reduced).toMatch(/\.thinking-lamp-halo[\s\S]*opacity:\s*0/)
    expect(reduced).toMatch(/\.thinking-lamp-core[\s\S]*opacity:\s*1/)
    expect(reduced).toMatch(/transform:\s*none/)
    expect(reduced).toMatch(/box-shadow:\s*none/)
    expect(reduced).toMatch(/background-image:\s*none/)
    expect(reduced).toMatch(/color:\s*rgb\(var\(--c-txt2\) \/ \.82\)/)
  })

  it('leaves the shared busy breath and the next-round line alone', () => {
    const motion = readFileSync(join(here, '../../../../../web/src/styles/icon-motion.css'), 'utf8')
    expect(motion).toMatch(/animation: iconBusyCore 2100ms ease-in-out infinite/)
    expect(motion).toMatch(/animation: iconBusyRing 2100ms ease-out infinite/)
    expect(motion).toMatch(/@keyframes iconBusyCore \{ 0%,100% \{ transform: scale\(1\); \} 50% \{ transform: scale\(1\.06\); \} \}/)
    expect(motion).toMatch(/@keyframes iconBusyRing \{ 0% \{ transform: scale\(1\); opacity: \.5; \} 100% \{ transform: scale\(2\.1\); opacity: 0; \} \}/)

  })
})
