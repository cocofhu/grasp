// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import common from '@/locales/zh-CN/common.json'
import type { UserSSHKey } from '@/plugins/api/transport/apiTypes'
import * as features from '@/plugins/api/features'
import SSHKeysView from './SSHKeysView.vue'

const state = vi.hoisted(() => ({
  keys: [] as UserSSHKey[],
  addError: '' as string,
  listError: '' as string,
}))
const toasts = vi.hoisted(() => [] as string[])

vi.mock('@plugins/identity/web/contracts/client', () => ({
  api: {
    listSSHKeys: vi.fn(async () => {
      if (state.listError) throw new Error(state.listError)
      return { keys: state.keys }
    }),
    addSSHKey: vi.fn(async (publicKey: string, name: string) => {
      if (state.addError) throw new Error(state.addError)
      return { id: 9, name: name || 'me@laptop', publicKey, fingerprint: 'SHA256:new', createdAt: new Date().toISOString() }
    }),
    deleteSSHKey: vi.fn(async () => ({ status: 'ok' })),
  },
}))
vi.mock('@/plugins/api/composables/useToast', () => ({ useToast: () => ({ show: (m: string) => toasts.push(m) }) }))

const mounted: Array<ReturnType<typeof mount>> = []

async function render() {
  const wrapper = mount(SSHKeysView, {
    attachTo: document.body,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...pages, ...common } } })],
      stubs: { Icon: true, Teleport: true },
    },
  })
  mounted.push(wrapper)
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ enabled: true, allowed: true })))
  state.keys = [{ id: 1, name: 'laptop', publicKey: 'ssh-ed25519 AAAA', fingerprint: 'SHA256:old', createdAt: '2026-11-20T10:00:00Z' }]
  state.addError = ''
  state.listError = ''
  toasts.length = 0
})

afterEach(() => {
  while (mounted.length) mounted.pop()!.unmount()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

describe('SSHKeysView', () => {
  it('manages keys without loading gateway status when there is no contribution', async () => {
    vi.spyOn(features, 'getFeatures').mockReturnValue({ ...features.getFeatures(), widgets: () => [] })
    const wrapper = await render()
    expect(wrapper.get('[data-testid="ssh-key-row"]').text()).toContain('SHA256:old')
    expect(wrapper.find('[data-testid="ssh-keys-gateway-notice"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('VS Code')
    await wrapper.get('[data-testid="ssh-keys-public-key"]').setValue('ssh-ed25519 BBBB')
    await wrapper.get('[data-testid="ssh-keys-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(2)
    await wrapper.findAll('[data-testid="ssh-key-delete"]')[0]!.trigger('click')
    await wrapper.get('[data-testid="ssh-key-delete-confirm"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="ssh-key-row"]').text()).toContain('SHA256:new')
    expect(wrapper.find('[data-testid="ssh-keys-gateway-notice"]').exists()).toBe(false)
    expect(fetch).not.toHaveBeenCalled()
  })

  it('lists keys, adds one and deletes one', async () => {
    const wrapper = await render()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(1)
    expect(wrapper.text()).toContain('SHA256:old')
    expect(wrapper.text()).toContain('尚未使用')
    expect(wrapper.find('[data-testid="ssh-keys-gateway-notice"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="ssh-keys-submit"]').attributes('disabled')).toBeDefined()

    await wrapper.get('[data-testid="ssh-keys-public-key"]').setValue('ssh-ed25519 BBBB me@laptop')
    await wrapper.get('[data-testid="ssh-keys-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(2)
    expect(toasts).toEqual(['公钥已添加'])
    expect((wrapper.get('[data-testid="ssh-keys-public-key"]').element as HTMLTextAreaElement).value).toBe('')

    await wrapper.findAll('[data-testid="ssh-key-delete"]')[0]!.trigger('click')
    expect(wrapper.get('[data-testid="ssh-key-delete-body"]').text()).toContain('「laptop」')
    await wrapper.get('[data-testid="ssh-key-delete-confirm"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(1)
    expect(toasts).toContain('公钥已删除')
  })

  it('shows validation errors and the empty state', async () => {
    state.keys = []
    state.addError = '无法识别的 SSH 公钥'
    const wrapper = await render()
    expect(wrapper.find('[data-testid="ssh-keys-empty"]').exists()).toBe(true)
    await wrapper.get('[data-testid="ssh-keys-public-key"]').setValue('nope')
    await wrapper.get('[data-testid="ssh-keys-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="ssh-keys-error"]').text()).toBe('无法识别的 SSH 公钥')
  })

  it('retries a failed key list without a gateway contribution', async () => {
    vi.spyOn(features, 'getFeatures').mockReturnValue({ ...features.getFeatures(), widgets: () => [] })
    state.listError = 'boom'
    const wrapper = await render()
    expect(wrapper.text()).toContain('boom')
    state.listError = ''
    await wrapper.findAll('button').find((b) => b.text() === '重试')!.trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(1)
    expect(fetch).not.toHaveBeenCalled()
  })
})
