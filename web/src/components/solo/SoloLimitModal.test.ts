// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { SoloSession } from '@/lib/api/apiTypes'
import pages from '@/locales/zh-CN/pages.json'

const api = vi.hoisted(() => ({
  listSoloSessions: vi.fn(),
  listSandboxes: vi.fn(),
  stopSoloSession: vi.fn(),
  closeSoloSession: vi.fn(),
}))
vi.mock('@/lib/api/api', () => ({ api }))

import { useProjects } from '@/lib/solo/useProjects'
import SoloLimitModal from './SoloLimitModal.vue'
import { isSoloActive, isSoloComputing, useSoloSessions } from '@/lib/solo/useSoloSessions'

const row = (id: string, status: SoloSession['status'], over: Partial<SoloSession> = {}) =>
  ({ id, title: id, agentName: 'Coder', status, busy: false, repos: [], ...over }) as unknown as SoloSession

function mountModal() {
  return mount(SoloLimitModal, {
    props: { open: true },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
      stubs: {
        Icon: true,
        RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
        AppModal: { props: ['open'], template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
      },
    },
  })
}

describe('SoloLimitModal', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const store = useSoloSessions()
    store.sessions.value = []
    api.listSandboxes.mockResolvedValue([])
    store.usedSandboxes.value = 15
    store.maxSandboxes.value = 15
    store.loaded.value = true
    store.error.value = ''
  })

  it('counts stopped sessions as open but not as holding a sandbox', () => {
    expect(['starting', 'running', 'stopping', 'stopped'].every((s) => isSoloActive({ status: s as SoloSession['status'] }))).toBe(true)
    expect(isSoloActive({ status: 'closed' })).toBe(false)
    expect(isSoloComputing({ status: 'stopping' })).toBe(true)
    expect(isSoloComputing({ status: 'stopped' })).toBe(false)
  })

  it('groups chats by sandbox, including a guest without open chats, and links to management', async () => {
    const store = useSoloSessions()
    useProjects().projects.value = [{ id: 'p', name: 'Shop', defaultSpaceId: 'a', spaces: [] }]
    store.upsert(row('Menu', 'running', { sandboxId: 7, projectId: 'p' }))
    store.upsert(row('Cart', 'running', { sandboxId: 7, projectId: 'p', busy: true }))
    store.upsert(row('Closed chat', 'closed', { sandboxId: 7 }))
    store.upsert(row('Paused', 'stopped', { sandboxId: 9 }))
    api.listSandboxes.mockResolvedValueOnce([
      { id: 7, name: 'guest', projectId: 'p', status: 'running' },
      { id: 8, name: 'idle', status: 'running' },
      { id: 9, name: 'asleep', status: 'stopped' },
    ])
    const wrapper = mountModal()
    await flushPromises()
    const items = wrapper.findAll('li')
    expect(items).toHaveLength(2)
    for (const text of ['Shop', '#7', 'Menu', 'Cart']) expect(items[0].text()).toContain(text)
    expect(items[1].text()).toContain('idle')
    expect(wrapper.text()).not.toMatch(/Closed chat|Paused|asleep/)
    expect(wrapper.get('a').attributes('href')).toBe('/sandboxes')
    expect(wrapper.find('li button').exists()).toBe(false)
    expect(api.closeSoloSession).not.toHaveBeenCalled()
    expect(api.stopSoloSession).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('refreshes the inventory even if global usage has not changed', async () => {
    api.listSandboxes.mockResolvedValueOnce([{ id: 7, name: 'old', status: 'running' }])
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.get('li').text()).toContain('#7')
    api.listSoloSessions.mockResolvedValueOnce({ sessions: [], maxSandboxes: 15, usedSandboxes: 15 })
    api.listSandboxes.mockResolvedValueOnce([{ id: 8, name: 'new', status: 'running' }])
    await wrapper.get('[data-testid="sandbox-limit-refresh"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('li').text()).toContain('#8')
    wrapper.unmount()
  })

  it('only enables retry after a global slot is released', async () => {
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.find('[data-testid="sandbox-limit-retry"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('15 / 15')
    expect(wrapper.get('[data-testid="solo-limit-others"]').text()).toContain('清理中')
    api.listSoloSessions.mockResolvedValueOnce({ sessions: [], maxSandboxes: 15, usedSandboxes: 14 })
    await wrapper.get('[data-testid="sandbox-limit-refresh"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="sandbox-limit-retry"]').trigger('click')
    expect(wrapper.emitted('freed')).toHaveLength(1)
    wrapper.unmount()
  })

  it('deduplicates known bindings if the inventory is unavailable', async () => {
    const store = useSoloSessions()
    api.listSandboxes.mockRejectedValueOnce(new Error('offline'))
    store.upsert(row('mine', 'running', { sandboxId: 4 }))
    store.upsert(row('peer', 'running', { sandboxId: 4 }))
    store.upsert(row('broken', 'error', { sandboxId: 7 }))
    store.upsert(row('gone', 'error'))
    store.usedSandboxes.value = 4
    store.maxSandboxes.value = 4
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.text()).toContain('已用 4 / 4')
    expect(wrapper.findAll('li')).toHaveLength(2)
    expect(wrapper.text()).toContain('broken')
    expect(wrapper.text()).not.toContain('gone')
    expect(wrapper.get('[data-testid="solo-limit-others"]').text()).toContain('2')
    wrapper.unmount()
  })
})
