// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import type { CredentialItem } from '@/lib/api/api'
import AgentCredentialsSection from './AgentCredentialsSection.vue'

const mocks = vi.hoisted(() => ({
  create: vi.fn(),
  put: vi.fn(),
  remove: vi.fn(),
  uses: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}))

vi.mock('@/lib/api/api', () => ({
  api: { createCredential: mocks.create, putCredential: mocks.put, removeCredential: mocks.remove, listCredentialUses: mocks.uses },
}))
vi.mock('@/lib/composables/useToast', () => ({ useToast: () => mocks }))

const login: CredentialItem = {
  id: 'cred-login', type: 'agent', purpose: 'agent', secretKind: 'login', name: 'Staging admin', configured: true, enabled: true, scope: 'workspace',
  note: 'staging only', metadata: { url: 'https://admin.example.com', username: 'bot', secretFields: ['password', 'totpSecret'] },
}
const ssh: CredentialItem = {
  id: 'cred-ssh', type: 'agent', purpose: 'agent', secretKind: 'ssh_private_key', name: 'Prod box', configured: true, enabled: false, scope: 'personal',
  metadata: { host: '10.0.0.5', user: 'deploy', port: '2222', secretFields: ['privateKey'] },
}

function mountSection(items: CredentialItem[] = [login, ssh], locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n = createI18n({ legacy: false, locale, messages: { 'zh-CN': { ...common, ...pages }, en: { ...enCommon, ...enPages } } })
  return mount(AgentCredentialsSection, {
    props: { items },
    attachTo: document.body,
    global: { plugins: [i18n], stubs: { Icon: true, Teleport: true } },
  })
}

async function fill(w: ReturnType<typeof mountSection>, field: string, value: string) {
  await w.get(`[data-testid="agent-credential-field-${field}"]`).setValue(value)
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(window, 'confirm').mockReturnValue(true)
})

describe('AgentCredentialsSection', () => {
  it('lists credentials with their kind, owner, state and summary', () => {
    const w = mountSection()
    const rows = w.findAll('[data-testid="agent-credential-row"]')
    expect(rows.map((r) => r.get('[data-testid="agent-credential-name"]').text())).toEqual(['Prod box', 'Staging admin'])
    expect(rows[0]!.text()).toContain('SSH 私钥')
    expect(rows[0]!.text()).toContain('已停用')
    expect(rows[0]!.find('[data-testid="agent-credential-personal"]').exists()).toBe(true)
    expect(rows[0]!.get('[data-testid="agent-credential-summary"]').text()).toBe('deploy@10.0.0.5:2222')
    expect(rows[1]!.get('[data-testid="agent-credential-summary"]').text()).toBe('bot · https://admin.example.com')
    expect(rows[1]!.text()).toContain('staging only')
    expect(w.text()).not.toContain('password')
    w.unmount()
  })

  it('shows an empty state and creates an API key credential', async () => {
    const w = mountSection([])
    expect(w.find('[data-testid="agent-credential-empty"]').exists()).toBe(true)
    await w.get('[data-testid="agent-credential-create"]').trigger('click')
    await w.get('[data-testid="agent-credential-kind-api_key"]').trigger('click')
    expect(w.get('[data-testid="agent-credential-save"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="agent-credential-name-input"]').setValue('Stripe')
    await fill(w, 'envKey', 'STRIPE_KEY')
    await fill(w, 'value', 'sk_test_123')
    await w.get('[data-testid="agent-credential-scope-personal"]').trigger('click')
    await w.get('[data-testid="agent-credential-note"]').setValue('test mode')
    expect(w.get('[data-testid="agent-credential-field-value"]').attributes('type')).toBe('password')
    const saved = { ...login, id: 'cred-new', name: 'Stripe', secretKind: 'api_key' as const }
    mocks.create.mockResolvedValue(saved)
    await w.get('[data-testid="agent-credential-save"]').trigger('click')
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledWith({
      purpose: 'agent', secretKind: 'api_key', name: 'Stripe', note: 'test mode', scope: 'personal',
      fields: { envKey: 'STRIPE_KEY', hosts: '' }, secrets: { value: 'sk_test_123' },
    })
    expect(w.emitted('saved')?.[0]?.[0]).toEqual(saved)
    expect(mocks.success).toHaveBeenCalled()
    expect(w.find('[data-testid="agent-credential-form"]').exists()).toBe(false)
    w.unmount()
  })

  it('edits without resending stored secrets and can clear an optional one', async () => {
    const w = mountSection()
    await w.get('[data-testid="agent-credential-edit-cred-login"]').trigger('click')
    expect(w.find('[data-testid="agent-credential-kind-login"]').exists()).toBe(false)
    expect((w.get('[data-testid="agent-credential-field-url"]').element as HTMLInputElement).value).toBe('https://admin.example.com')
    expect(w.get('[data-testid="agent-credential-field-password"]').attributes('placeholder')).toBe('已设置，留空保持不变')
    expect(w.get('[data-testid="agent-credential-save"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="agent-credential-clear-totpSecret"]').setValue(true)
    expect(w.get('[data-testid="agent-credential-field-totpSecret"]').attributes('disabled')).toBeDefined()
    await fill(w, 'username', 'bot2')
    mocks.put.mockResolvedValue({ ...login, metadata: { ...login.metadata, username: 'bot2' } })
    await w.get('[data-testid="agent-credential-save"]').trigger('click')
    await flushPromises()
    expect(mocks.put).toHaveBeenCalledWith('cred-login', {
      purpose: 'agent', secretKind: 'login', name: 'Staging admin', note: 'staging only',
      fields: { url: 'https://admin.example.com', username: 'bot2' }, secrets: {}, clearSecrets: ['totpSecret'], enabled: true,
    })
    w.unmount()
  })

  it('shows the server error next to the form', async () => {
    const w = mountSection()
    await w.get('[data-testid="agent-credential-create"]').trigger('click')
    await w.get('[data-testid="agent-credential-kind-file"]').trigger('click')
    await w.get('[data-testid="agent-credential-name-input"]').setValue('Kube')
    await fill(w, 'path', '/etc/x')
    await fill(w, 'content', 'apiVersion: v1')
    mocks.create.mockRejectedValue(Object.assign(new Error('path: 必须以 ~/ 开头'), { field: 'path' }))
    await w.get('[data-testid="agent-credential-form"]').trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="agent-credential-error"]').text()).toContain('必须以 ~/ 开头')
    expect(w.get('[data-testid="agent-credential-field-path"]').attributes('aria-invalid')).toBe('true')
    mocks.create.mockRejectedValue(Object.assign(new Error('taken'), { code: 'alias_taken', alias: 'kube' }))
    await w.get('[data-testid="agent-credential-save"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="agent-credential-error"]').text()).toBe('已有同名凭据「kube」')
    w.unmount()
  })

  it('deletes after confirmation and shows usage history', async () => {
    const w = mountSection()
    mocks.remove.mockResolvedValue({ status: 'removed' })
    await w.get('[data-testid="agent-credential-delete-cred-ssh"]').trigger('click')
    await flushPromises()
    expect(mocks.remove).toHaveBeenCalledWith('cred-ssh')
    expect(w.emitted('removed')?.[0]).toEqual(['cred-ssh'])

    mocks.uses.mockResolvedValue({ items: [
      { at: '2026-12-02T10:00:00Z', actor: 'alice', runId: 'solo-s1-x', nodeId: 'solo', tool: 'use_credential' },
      { at: '2026-12-02T10:01:00Z', runId: 'run-1', tool: 'get_totp' },
    ] })
    await w.get('[data-testid="agent-credential-uses-cred-login"]').trigger('click')
    await flushPromises()
    const uses = w.get('[data-testid="agent-credential-uses"]')
    expect(uses.text()).toContain('alice · 放进沙箱')
    expect(uses.text()).toContain('工作流 · 获取动态码')
    expect(uses.text()).toContain('run-1')
    mocks.uses.mockResolvedValue({ items: [] })
    await w.get('[data-testid="agent-credential-uses-cred-ssh"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="agent-credential-uses-empty"]').exists()).toBe(true)
    w.unmount()
  })

  it('reports failures of delete and usage loading', async () => {
    const w = mountSection()
    mocks.remove.mockRejectedValue(new Error('nope'))
    await w.get('[data-testid="agent-credential-delete-cred-ssh"]').trigger('click')
    await flushPromises()
    expect(mocks.error).toHaveBeenCalledWith('nope')
    expect(w.emitted('removed')).toBeUndefined()
    mocks.uses.mockRejectedValue(new Error('down'))
    await w.get('[data-testid="agent-credential-uses-cred-ssh"]').trigger('click')
    await flushPromises()
    expect(mocks.error).toHaveBeenCalledWith('down')
    vi.mocked(window.confirm).mockReturnValue(false)
    await w.get('[data-testid="agent-credential-delete-cred-login"]').trigger('click')
    expect(mocks.remove).toHaveBeenCalledTimes(1)
    w.unmount()
  })

  it('keeps the name when switching kind and offers SSH fields', async () => {
    const w = mountSection([], 'en')
    w.vm.openCreate('login')
    await flushPromises()
    await w.get('[data-testid="agent-credential-name-input"]').setValue('Box')
    await fill(w, 'username', 'gone')
    await w.get('[data-testid="agent-credential-kind-ssh_private_key"]').trigger('click')
    expect((w.get('[data-testid="agent-credential-name-input"]').element as HTMLInputElement).value).toBe('Box')
    for (const f of ['host', 'user', 'port', 'privateKey', 'passphrase', 'knownHosts']) expect(w.find(`[data-testid="agent-credential-field-${f}"]`).exists()).toBe(true)
    expect(w.find('[data-testid="agent-credential-field-username"]').exists()).toBe(false)
    expect(w.text()).toContain('Add Agent credential')
    w.unmount()
  })
})
