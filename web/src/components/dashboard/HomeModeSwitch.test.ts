// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import HomeModeSwitch from './HomeModeSwitch.vue'

const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'HomeModeSwitch.vue'), 'utf8')

function mountSwitch(modelValue: 'solo' | 'workflow' = 'solo') {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(HomeModeSwitch, { props: { modelValue }, global: { plugins: [i18n] } })
}

describe('HomeModeSwitch order', () => {
  it('puts Solo first and Workflow second', () => {
    const w = mountSwitch()
    const ids = w.findAll('button[role="tab"]').map((b) => b.attributes('data-testid'))
    expect(ids).toEqual(['home-mode-solo', 'home-mode-workflow'])
    w.unmount()
  })

  it('keeps selection and emits the clicked mode', async () => {
    const w = mountSwitch('workflow')
    expect(w.get('[data-testid="home-mode-workflow"]').attributes('aria-selected')).toBe('true')
    expect(w.get('[data-testid="home-mode-solo"]').attributes('aria-selected')).toBe('false')
    await w.get('[data-testid="home-mode-solo"]').trigger('click')
    expect(w.emitted('update:modelValue')).toEqual([['solo']])
    w.unmount()
  })
})

describe('HomeModeSwitch hover', () => {
  it('deepens idle options one step and leaves the selected accent alone', () => {
    expect(src).toContain('.home-mode__opt:hover:not(.home-mode__opt--on)')
    expect(src).toMatch(/\.home-mode__opt:hover:not\(\.home-mode__opt--on\)\s*\{[^}]*--c-txt2/)
    expect(src).not.toMatch(/\.home-mode__opt:hover[^{]*\{[^}]*--c-txt\)/)
    expect(src).toMatch(/\.home-mode__opt--on\s*\{[^}]*--c-accent-2/)
  })
})
