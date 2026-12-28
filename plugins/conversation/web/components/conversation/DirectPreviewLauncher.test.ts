// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import { locale } from '@/plugins/api/shared/locale'
import DirectPreviewLauncher from './DirectPreviewLauncher.vue'

const DIRECT = 'https://p-ticket.apps.test:8443/shop/a%2Fb?tag=a%2Bb&tag=x+y&empty='

function mountLauncher(issueTicket?: () => Promise<unknown>, compact = false) {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })
  return mount(DirectPreviewLauncher, {
    props: { directUrl: DIRECT, issueTicket: issueTicket as never, compact },
    global: { plugins: [i18n] },
  })
}

function fakeTab() {
  return { opener: {} as unknown, closed: false, location: { href: '' } }
}

afterEach(() => vi.restoreAllMocks())

describe('DirectPreviewLauncher', () => {
  it('opens the shown address with the drawer ticket', async () => {
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const w = mountLauncher(() => Promise.resolve({ ticket: 'tk', sessionId: 'run-1', expiresAt: '' }))
    expect(w.text()).toContain('带上 Agent 对话')
    await w.get('[data-testid="direct-preview-address"]').trigger('click')
    await flushPromises()
    expect(tab.location.href).toBe(`${DIRECT}#__grasp_embed&sessionId=run-1&ticket=tk&theme=dark&lang=${locale.value}`)
  })

  it('opens the tab inside the click, then sends it to the preview with the ticket', async () => {
    const tab = fakeTab()
    const open = vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    let resolve!: (v: unknown) => void
    const w = mountLauncher(() => new Promise((r) => (resolve = r)))
    await w.get('[data-testid="app-preview-direct-open"]').trigger('click')
    expect(open).toHaveBeenCalledWith('about:blank', '_blank')
    expect(tab.opener).toBeNull()
    expect(tab.location.href).toBe('')
    resolve({ ticket: 't/1', sessionId: 'run-1', expiresAt: '' })
    await flushPromises()
    expect(tab.location.href).toBe(`${DIRECT}#__grasp_embed&sessionId=run-1&ticket=t%2F1&theme=dark&lang=${locale.value}`)
    expect(w.find('[data-testid="direct-preview-tip"]').exists()).toBe(false)
  })

  it('still opens the preview when no drawer ticket can be issued', async () => {
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const w = mountLauncher(() => Promise.reject(new Error('409')))
    await w.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    expect(tab.location.href).toBe(DIRECT)
    expect(w.get('[data-testid="direct-preview-tip"]').text()).toContain('没法附带对话抽屉')
  })

  it('opens without a drawer when the host offers no ticket', async () => {
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const w = mountLauncher()
    expect(w.get('[data-testid="direct-preview-address"]').text()).toBe(DIRECT)
    expect(w.text()).not.toContain('带上 Agent 对话')
    await w.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    expect(tab.location.href).toBe(DIRECT)
  })

  it('falls back to a link when the popup is blocked', async () => {
    vi.spyOn(window, 'open').mockReturnValue(null)
    const w = mountLauncher(() => Promise.resolve({ ticket: 'tk', sessionId: 'r', expiresAt: '' }))
    await w.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    const link = w.get('[data-testid="direct-preview-tip"]')
    expect(link.attributes('href')).toBe(`${DIRECT}#__grasp_embed&sessionId=r&ticket=tk&theme=dark&lang=${locale.value}`)
    expect(link.attributes('rel')).toBe('noopener')
  })

  it('compact variant is one toolbar button that opens with the ticket', async () => {
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    const w = mountLauncher(() => Promise.resolve({ ticket: 'tk', sessionId: 'run-1', expiresAt: '' }), true)
    expect(w.find('[data-testid="direct-preview-address"]').exists()).toBe(false)
    const btn = w.get('[data-testid="app-preview-direct-open"]')
    expect(btn.text()).toContain('新标签页直连打开')
    expect(btn.attributes('title')).toBe(DIRECT)
    await btn.trigger('click')
    await flushPromises()
    expect(tab.location.href).toBe(`${DIRECT}#__grasp_embed&sessionId=run-1&ticket=tk&theme=dark&lang=${locale.value}`)
  })

  it('compact variant shows tips for a missing drawer and a blocked popup', async () => {
    vi.spyOn(window, 'open').mockReturnValue(fakeTab() as unknown as Window)
    const w = mountLauncher(() => Promise.reject(new Error('409')), true)
    await w.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="direct-preview-tip"]').text()).toContain('没法附带对话抽屉')

    vi.spyOn(window, 'open').mockReturnValue(null)
    const blocked = mountLauncher(undefined, true)
    await blocked.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    expect(blocked.get('[data-testid="direct-preview-tip"]').attributes('href')).toBe(DIRECT)
  })
})
