// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it } from 'vitest'
import { fontSize } from '@/styles/designTokens.json'
import pages from '@/locales/en/pages.json'
import ChatMessageMeta from './ChatMessageMeta.vue'
import type { ChatMessageMetadata } from '@/lib/shared/types'

const componentStyle = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'ChatMessageMeta.vue'), 'utf8').match(/<style scoped>([\s\S]*?)<\/style>/)?.[1] ?? ''
function styleRule(selector: string) {
  const found = componentStyle.match(new RegExp(`${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{[^}]*\\}`))
  expect(found, selector).toBeTruthy()
  return found![0]
}

const mounted: Array<{ unmount(): void }> = []
function setup(metadata?: ChatMessageMetadata) {
  const wrapper = mount(ChatMessageMeta, { attachTo: document.body, props: { metadata }, global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: pages } })] } })
  mounted.push(wrapper)
  return wrapper
}
const panel = () => document.querySelector<HTMLElement>('[data-testid="chat-message-info-panel"]')
const usage = { inputTokens: 1000, outputTokens: 200, cacheReadTokens: 30, cacheWriteTokens: 0 }
afterEach(() => { for (const wrapper of mounted.splice(0)) wrapper.unmount(); document.body.innerHTML = '' })

describe('shared reply information', () => {
  it('shows only recorded execution, duration and exact token breakdown on hover', async () => {
    const wrapper = setup({ createdAt: '2026-10-28T08:00:25Z', durationMs: 25000, execution: { agentName: 'Original Agent', backend: 'opencode', modelId: 'original/model', configurationId: 'original-group', reasoningEffort: 'high' }, usage, usageByModel: { 'original/model': usage } })
    expect(wrapper.get('time').attributes('title')).toContain('2026-10-28')
    await wrapper.get('button').trigger('pointerenter', { pointerType: 'mouse' })
    await flushPromises()
    expect(wrapper.get('button').attributes('aria-label')).toBe('Statistics')
    expect(panel()?.textContent).toContain('Statistics')
    expect(panel()?.textContent).not.toContain('Reply information')
    expect(panel()?.textContent).toContain('Original Agent')
    expect(panel()?.textContent).toContain('OpenCode')
    expect(panel()?.textContent).toContain('original/model')
    expect(panel()?.textContent).not.toContain('original-group')
    expect(panel()?.querySelector('[data-info-row="group"]')).toBeNull()
    expect(panel()?.textContent).toContain('high')
    expect(panel()?.textContent).toContain('25s')
    expect(panel()?.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('1,230')
    expect(panel()?.querySelector('[data-token-row="input"] dd')?.textContent).toBe('1,000')
    expect(panel()?.querySelector('[data-token-row="output"] dd')?.textContent).toBe('200')
    expect(panel()?.querySelector('[data-token-row="cacheRead"] dd')?.textContent).toBe('30')
    expect(panel()?.querySelector('[data-token-row="cacheWrite"] dd')?.textContent).toBe('0')
    expect(panel()?.querySelector('[data-testid="chat-message-model-usage"]')).toBeNull()
    await wrapper.setProps({ metadata: { createdAt: '2026-10-28T08:00:25Z' } })
    expect(panel()?.textContent).not.toContain('Original Agent')
    expect(panel()?.textContent).not.toContain('original/model')
    expect(panel()?.querySelector('[data-info-row="model"] dd')?.textContent).toBe('Not reported')
  })

  it('shows the finish time and adds the start time only for long or cross-day replies', async () => {
    const at = (iso: string) => {
      const d = new Date(iso)
      const p = (n: number) => String(n).padStart(2, '0')
      return { full: `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`, clock: `${p(d.getHours())}:${p(d.getMinutes())}` }
    }
    const start = '2026-11-21T04:50:00Z', end = '2026-11-21T11:44:00Z'
    const wrapper = setup({ createdAt: end, execution: { startedAt: start }, durationMs: 24840000 })
    expect(wrapper.get('time').attributes('datetime')).toBe(end)
    expect(wrapper.get('time').text()).toBe(at(end).clock)
    await wrapper.get('button').trigger('focus'); await flushPromises()
    expect(panel()?.querySelector('[data-info-row="time"] dt')?.textContent).toBe('Finished')
    expect(panel()?.querySelector('[data-info-row="time"] dd')?.textContent).toBe(at(end).full)
    expect(panel()?.querySelector('[data-info-row="started"] dt')?.textContent).toBe('Started')
    expect(panel()?.querySelector('[data-info-row="started"] dd')?.textContent).toBe(at(start).full)

    await wrapper.setProps({ metadata: { at: '2026-11-21T04:50:00Z', startedAt: '2026-11-21T04:50:00Z', endedAt: '2026-11-21T04:53:00Z' } })
    expect(wrapper.get('time').attributes('datetime')).toBe('2026-11-21T04:53:00Z')
    expect(panel()?.querySelector('[data-info-row="started"]')).toBeNull()

    await wrapper.setProps({ metadata: { execution: { startedAt: start } } })
    expect(wrapper.get('time').attributes('datetime')).toBe(start)
    expect(panel()?.querySelector('[data-info-row="time"]')).toBeNull()
    expect(panel()?.querySelector('[data-info-row="started"] dd')?.textContent).toBe(at(start).full)
  })

  it('distinguishes absent token reports from explicit zeros and can total reported model buckets', async () => {
    const wrapper = setup()
    await wrapper.get('button').trigger('focus'); await flushPromises()
    expect(wrapper.find('time').exists()).toBe(false)
    expect(panel()?.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('Not reported')
    const zero = { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0 }
    await wrapper.setProps({ metadata: { usage: zero, durationMs: 0 } })
    expect(panel()?.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('0')
    expect(panel()?.querySelector('[data-info-row="duration"] dd')?.textContent).toBe('0s')
    await wrapper.setProps({ metadata: { usageByModel: { 'reported/model': usage } } })
    expect(panel()?.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('1,230')
    expect(panel()?.querySelector('[data-info-row="model"] dd')?.textContent).toBe('reported/model')
  })

  it('supports keyboard dismissal, touch-style toggles, outside dismissal and one open panel', async () => {
    const first = setup({ execution: { agentName: 'One', backend: 'codex' } })
    const second = setup({ execution: { agentName: 'Two', backend: 'opencode' } })
    await first.get('button').trigger('focus'); await flushPromises()
    expect(first.get('button').attributes('aria-expanded')).toBe('true')
    await first.get('button').trigger('keydown', { key: 'Escape' })
    expect(panel()).toBeNull()
    await first.get('button').trigger('click'); await flushPromises()
    expect(panel()).not.toBeNull()
    await second.get('button').trigger('click'); await flushPromises()
    expect(document.querySelectorAll('[role="tooltip"]')).toHaveLength(1)
    expect(panel()?.textContent).toContain('Two')
    document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }))
    await flushPromises()
    expect(panel()).toBeNull()
  })

  it('renders right-side values at 12px regular interface sans with tabular digits', async () => {
    expect(componentStyle).not.toMatch(/ui-monospace|SF Mono|Menlo|Consolas|monospace/)
    const mono = styleRule('.chat-info-mono')
    const totalRule = styleRule('.chat-info-token-total')
    const valueRule = styleRule('.chat-info-rows dd')
    const partRule = styleRule('.chat-info-token-part dd')
    for (const rule of [mono, totalRule, valueRule, partRule]) {
      expect(rule).toMatch(/font-family:\s*inherit/)
      expect(rule).toMatch(/font-size:\s*var\(--font-size-control\)/)
      expect(rule).toMatch(/font-weight:\s*400/)
    }
    expect(mono).toMatch(/font-variant-numeric:\s*tabular-nums/)
    expect(totalRule).toMatch(/font-variant-numeric:\s*tabular-nums/)
    expect(partRule).not.toMatch(/font-variant-numeric/)
    expect(totalRule).not.toMatch(/15px|font-weight:\s*600/)
    const titleRule = styleRule('.chat-info-title')
    expect(titleRule).toMatch(/font-size:\s*var\(--font-size-body-sm\)/)
    expect(titleRule).toMatch(/font-weight:\s*600/)
    const tokenLabel = styleRule('.chat-info-token-head strong')
    expect(tokenLabel).toMatch(/font-size:\s*var\(--font-size-control\)/)
    expect(tokenLabel).toMatch(/font-weight:\s*600/)

    const sheet = document.createElement('style')
    const sizes = Object.entries(fontSize).map(([name, px]) => `--font-size-${name}: ${px}px`).join(';')
    sheet.textContent = `:root { ${sizes} }
${componentStyle}`
    document.head.appendChild(sheet)
    const previousFont = document.body.style.fontFamily
    document.body.style.fontFamily = 'Inter, ui-sans-serif, system-ui, sans-serif'
    const wrapper = setup({ createdAt: '2026-10-28T08:00:25Z', durationMs: 25000, execution: { agentName: 'Original Agent', backend: 'opencode', modelId: 'original/model', reasoningEffort: 'high' }, usage })
    try {
      await wrapper.get('button').trigger('pointerenter', { pointerType: 'mouse' })
      await flushPromises()
      const root = panel()
      expect(root).not.toBeNull()
      const panelFont = getComputedStyle(root!).fontFamily
      expect(panelFont).toContain('Inter')
      expect(panelFont.toLowerCase()).not.toMatch(/monospace|menlo|consolas/)
      const weight = (value: string) => value === 'normal' ? '400' : value
      const right = [
        '[data-info-row="time"] dd',
        '[data-info-row="agent"] dd',
        '[data-info-row="tool"] dd',
        '[data-info-row="model"] dd',
        '[data-info-row="effort"] dd',
        '[data-info-row="duration"] dd',
        '[data-testid="chat-message-token-total"]',
        '[data-token-row="input"] dd',
        '[data-token-row="output"] dd',
        '[data-token-row="cacheRead"] dd',
        '[data-token-row="cacheWrite"] dd',
      ]
      for (const selector of right) {
        const style = getComputedStyle(root!.querySelector(selector)!)
        expect(style.fontSize, selector).toBe('12px')
        expect(weight(style.fontWeight), selector).toBe('400')
        expect(style.fontFamily, selector).toBe(panelFont)
        expect(style.fontFamily.toLowerCase(), selector).not.toMatch(/monospace|menlo|consolas/)
      }
      for (const selector of ['[data-info-row="time"] dd', '[data-info-row="duration"] dd', '[data-testid="chat-message-token-total"]', '[data-token-row="input"] dd', '[data-token-row="cacheWrite"] dd']) {
        expect(getComputedStyle(root!.querySelector(selector)!).fontVariantNumeric, selector).toContain('tabular-nums')
      }
      const title = getComputedStyle(root!.querySelector('.chat-info-title')!)
      expect(title.fontSize).toBe('13px')
      expect(weight(title.fontWeight)).toBe('600')
      expect(getComputedStyle(root!.querySelector('[data-info-row="agent"] dt')!).fontSize).toBe('12px')
      const tokens = getComputedStyle(root!.querySelector('.chat-info-token-head strong')!)
      expect(tokens.fontSize).toBe('12px')
      expect(weight(tokens.fontWeight)).toBe('600')

      await wrapper.setProps({ metadata: {} })
      await flushPromises()
      const missingTotal = getComputedStyle(root!.querySelector('[data-testid="chat-message-token-total"]')!)
      expect(root!.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('Not reported')
      expect(missingTotal.fontSize).toBe('12px')
      expect(weight(missingTotal.fontWeight)).toBe('400')
      expect(missingTotal.fontFamily).toBe(getComputedStyle(root!).fontFamily)
      const missingModel = getComputedStyle(root!.querySelector('[data-info-row="model"] dd')!)
      expect(root!.querySelector('[data-info-row="model"] dd')?.textContent).toBe('Not reported')
      expect(missingModel.fontSize).toBe('12px')
      expect(weight(missingModel.fontWeight)).toBe('400')
      expect(missingModel.fontFamily).toBe(getComputedStyle(root!).fontFamily)
    } finally {
      sheet.remove()
      document.body.style.fontFamily = previousFont
    }
  })

  it('keeps token attribution and custom unknown labels distinct from an observed execution model', async () => {
    const wrapper = setup({ usageByModel: {
      'estimated/model': { ...usage, filled: true, source: 'via ACP_BRIDGE_MODEL' },
      '未知/未分桶': usage,
    } })
    await wrapper.setProps({ unknownModelDisplayName: 'Unspecified upstream' })
    await wrapper.get('button').trigger('focus'); await flushPromises()
    expect(panel()?.querySelector('[data-info-row="model"] dd')?.textContent).toBe('Not reported')
    expect(panel()?.textContent).not.toContain('Unspecified upstream')
    expect(panel()?.textContent).not.toContain('Attributed to the execution model')
    expect(panel()?.textContent).not.toContain('Provider reported')
    expect(panel()?.textContent).not.toContain('Model not reported')
    expect(panel()?.textContent).not.toContain('Unattributed tokens')
    expect(panel()?.textContent).not.toContain('estimated/model')
    expect(panel()?.textContent).not.toContain('via ACP_BRIDGE_MODEL')
    expect(panel()?.querySelector('[data-testid="chat-message-model-usage"]')).toBeNull()
    expect(panel()?.querySelector('[data-testid="chat-message-token-total"]')?.textContent).toBe('2,460')
    expect(panel()?.querySelector('[data-token-row="input"] dd')?.textContent).toBe('2,000')
    expect(panel()?.querySelector('[data-token-row="output"] dd')?.textContent).toBe('400')
    expect(panel()?.querySelector('[data-token-row="cacheRead"] dd')?.textContent).toBe('60')
    expect(panel()?.querySelector('[data-token-row="cacheWrite"] dd')?.textContent).toBe('0')
  })
})
