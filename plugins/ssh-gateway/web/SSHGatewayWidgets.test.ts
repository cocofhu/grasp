// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import common from '@/locales/zh-CN/common.json'
import * as features from '@/plugins/api/features'
import { createFeatureRegistry } from '@/plugins/api/registry'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { api as identity } from '@plugins/identity/web/contracts/client'
import { sandboxInfoToolbarEntry } from '@plugins/sandbox/web/contracts/sandboxInfoToolbar'
import messages from '../locales/zh-CN.json'
import gateway from './plugin'
import { clearSSHGateway } from './composables/useSSHGateway'

// The source tree can include this plugin even when the product omits its widgets and messages.
const registry = createFeatureRegistry()
for (const { owner, plugin } of features.getFeatures().plugins) {
  if (owner === 'identity' || owner === 'projects' || owner === 'sandbox') registry.add(owner, plugin)
}
registry.add('ssh-gateway', gateway)
const withGateway = registry.features()

function locale() {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': structuredClone({ ...pages, ...common }) } })
  i18n.global.mergeLocaleMessage('zh-CN', messages)
  return i18n
}

const copied = vi.hoisted(() => [] as string[])
vi.mock('@/plugins/api/shared/copyToClipboard', () => ({
  copyToClipboard: vi.fn(async (text: string) => { copied.push(text); return true }),
}))

let gatewayInfo: Record<string, unknown>
let mounted: ReturnType<typeof mount> | undefined

function unmount() {
  mounted?.unmount()
  mounted = undefined
  document.body.innerHTML = ''
}

beforeEach(() => {
  vi.spyOn(features, 'getFeatures').mockReturnValue(withGateway)
  gatewayInfo = { enabled: false }
  vi.stubGlobal('fetch', vi.fn(async () => Response.json(gatewayInfo)))
  copied.length = 0
  localStorage.clear()
})

afterEach(() => {
  unmount()
  clearSSHGateway()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('SSHKeysView with the SSH gateway', () => {
  async function renderKeys() {
    const page = withGateway.pages.find(page => page.id === 'identity.sshKeys')!
    const { default: view } = await page.load()
    const wrapper = mount(view, {
      attachTo: document.body,
      global: { plugins: [locale()], stubs: { Icon: true, Teleport: true } },
    })
    mounted = wrapper
    await flushPromises()
    return wrapper
  }

  it('warns when the gateway is off or admin-only, and retries a failed load', async () => {
    const list = vi.spyOn(identity, 'listSSHKeys').mockResolvedValue({
      keys: [{ id: 1, name: 'laptop', publicKey: 'ssh-ed25519 AAAA', fingerprint: 'SHA256:old', createdAt: '2026-11-20T10:00:00Z' }],
    })
    let wrapper = await renderKeys()
    expect(fetch).toHaveBeenCalledWith('/api/ssh-gateway', expect.objectContaining({ credentials: 'include' }))
    expect(wrapper.get('[data-testid="ssh-keys-gateway-notice"]').text()).toContain('尚未开启 SSH 网关')
    unmount()

    gatewayInfo = { enabled: true, allowed: false }
    list.mockRejectedValueOnce(new Error('boom'))
    wrapper = await renderKeys()
    expect(wrapper.get('[data-testid="ssh-keys-gateway-notice"]').text()).toContain('只对管理员开放')
    expect(wrapper.text()).toContain('boom')
    await wrapper.findAll('button').find((b) => b.text() === '重试')!.trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="ssh-key-row"]')).toHaveLength(1)
  })
})

function session(patch: Partial<Conversation> = {}): Conversation {
  return {
    id: 's1', userId: 'alice', title: 't', agentName: 'claude', status: 'running', restarts: 0,
    createdAt: '2026-11-25T10:00:00Z', updatedAt: '2026-11-25T10:00:00Z', busy: false, waiting: 0,
    projectId: 'app', spaceId: 'main', sandboxId: 12,
    sandbox: {
      id: 12, name: 'sandbox', status: 'running', keepAlive: false, connected: true, hasCodeServer: true,
      recoveryKind: 'snapshot', createdAt: '2026-11-25T10:02:00Z',
    },
    ...patch,
  }
}

async function render(props: Record<string, unknown> = {}) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:p(.*)*', component: { template: '<div />' } }] })
  const wrapper = mount(sandboxInfoToolbarEntry.component, {
    props: { loadTask: vi.fn(), session: session(), busy: false, paused: false, waking: false, ...props },
    attachTo: document.body,
    global: { plugins: [router, locale()], stubs: { Icon: true } },
  })
  mounted = wrapper
  return wrapper
}

function q(testId: string) {
  return document.body.querySelector<HTMLElement>(`[data-testid="${testId}"]`)
}

async function openPanel(wrapper: Awaited<ReturnType<typeof render>>) {
  await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
  await flushPromises()
  return q('sandbox-info-panel')!
}

describe('SandboxInfoButton with the SSH gateway', () => {
  it('offers wake for a paused sandbox and wakes it when an IDE link is used', async () => {
    gatewayInfo = { enabled: true, host: 'ssh.example.com', port: 2222, allowed: true, hasKey: true, hostKeyFingerprint: 'SHA256:abc' }
    const wrapper = await render({ paused: true, session: session({ workDir: '/root/workspace/task' }) })
    const panel = await openPanel(wrapper)
    expect(q('sandbox-info-dot')?.dataset.tone).toBe('idle')
    expect(q('sandbox-info-state')!.textContent).toBe('已暂停')
    const trigger = q('sandbox-ide-picker-trigger')!
    expect(trigger.textContent).toContain('SSH 连接')
    expect(trigger.querySelector('icon-stub')?.getAttribute('name')).toBe('terminal')
    trigger.click()
    await flushPromises()
    const vscode = q('sandbox-ide-vscode')!
    expect(vscode.getAttribute('href')).toBe('vscode://vscode-remote/ssh-remote+sbx-12@ssh.example.com:2222/root/workspace/task')
    vscode.addEventListener('click', (e) => e.preventDefault())
    vscode.click()
    expect(wrapper.emitted('action')).toEqual([['wake']])
    expect(panel.textContent).toContain('连接时会自动唤醒')
    expect(q('sandbox-info-command')).toBeNull()

    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    expect(q('sandbox-ide-picker-search')).toBeNull()
    expect(q('sandbox-ide-cursor')!.getAttribute('href')).toBe('cursor://vscode-remote/ssh-remote+sbx-12@ssh.example.com:2222/root/workspace/task')
    expect(q('sandbox-ide-trae-cn')!.getAttribute('href')).toMatch(/^trae-cn:\/\/vscode-remote\/ssh-remote\+sbx-12@/)
    expect(q('sandbox-ide-trae-cn')!.textContent).toContain('Trae 中国版')
    expect(q('sandbox-ide-codebuddy-cn')!.getAttribute('href')).toMatch(/^codebuddycn:\/\//)
    expect(q('sandbox-ide-codebuddy-cn')!.textContent).toContain('CodeBuddy 中国版')
    expect(q('sandbox-ide-picker-panel')!.querySelector('.ide-menu-cn')).toBeNull()
    expect(q('sandbox-ide-antigravity')!.getAttribute('href')).toBe('antigravity://vscode-remote/ssh-remote+sbx-12@ssh.example.com:2222/root/workspace/task')
    expect(q('sandbox-ide-antigravity')!.textContent).toContain('Antigravity')
    expect(q('sandbox-ide-codex')!.getAttribute('href')).toBe('codex://vscode-remote/ssh-remote+sbx-12@ssh.example.com:2222/root/workspace/task')
    expect(q('sandbox-ide-codex')!.textContent).toContain('Codex')
    expect(q('sandbox-ide-jetbrains')).toBeNull()
    expect(document.querySelectorAll('[data-ide-logo]').length).toBeGreaterThanOrEqual(9)
    const trae = q('sandbox-ide-trae-cn')!
    trae.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(q('sandbox-info-panel')).not.toBeNull()
    trae.addEventListener('click', (e) => e.preventDefault())
    trae.click()
    await flushPromises()
    expect(q('sandbox-ide-picker-panel')).toBeNull()
    expect(q('sandbox-ide-picker-trigger')!.textContent).toContain('Trae 中国版')
    expect(JSON.parse(localStorage.getItem('grasp.sandbox.localIde')!)).toEqual({ id: 'trae', cn: true })

    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    q('sandbox-ide-info')!.click()
    await flushPromises()
    expect(q('sandbox-info-command')!.textContent).toBe('ssh -p 2222 sbx-12@ssh.example.com')
    expect(q('sandbox-info-config')!.textContent).toContain('HostName ssh.example.com')
    q('sandbox-info-copy-command')!.click()
    q('sandbox-ide-copy-port')!.click()
    await flushPromises()
    expect(copied).toEqual(['ssh -p 2222 sbx-12@ssh.example.com', '2222'])
    expect(q('sandbox-ide-details')!.textContent).toContain('SHA256:abc')
  })

  it('SSH connection details open in a dialog', async () => {
    gatewayInfo = { enabled: true, host: 'ssh.example.com', port: 2222, allowed: true, hasKey: true }
    const wrapper = await render()
    await openPanel(wrapper)
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    q('sandbox-ide-info')!.click()
    await flushPromises()
    expect(wrapper.emitted('action')).toBeUndefined()
    expect(q('sandbox-ide-picker-panel')).toBeNull()
    const details = q('sandbox-ide-details')!
    expect(details.querySelector('[role="dialog"]')).not.toBeNull()
    expect(q('sandbox-info-panel')!.contains(details)).toBe(false)
    expect(details.textContent).toContain('sbx-12')
    const closeButton = details.querySelector<HTMLButtonElement>('button[aria-label="关闭"]')!
    expect(document.activeElement).toBe(closeButton)
    details.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(q('sandbox-info-panel')).not.toBeNull()
    closeButton.click()
    await flushPromises()
    expect(q('sandbox-ide-details')).toBeNull()
    expect(q('sandbox-info-panel')).not.toBeNull()
    expect(document.activeElement).toBe(q('sandbox-ide-picker-trigger'))

    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    q('sandbox-ide-picker-panel')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(q('sandbox-ide-picker-panel')).toBeNull()
    expect(q('sandbox-info-panel')).not.toBeNull()
    q('sandbox-ide-picker-trigger')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(q('sandbox-info-panel')).toBeNull()
    await openPanel(wrapper)
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    await flushPromises()
    expect(q('sandbox-ide-picker-panel')).toBeNull()
  })

  it('shows open connections and why the countdown is paused', async () => {
    gatewayInfo = { enabled: true, port: 2222, allowed: true, hasKey: true }
    const s = session()
    s.sandbox = { ...s.sandbox!, externalSessions: 2, destroyAt: undefined }
    const wrapper = await render({ session: s })
    await openPanel(wrapper)
    expect(q('sandbox-info-connections')!.textContent).toBe('2 个本地 IDE 连接')
    expect(q('sandbox-info-reclaim')!.textContent).toBe('计时已暂停')
    expect(q('sandbox-info-lifecycle')!.textContent).toContain('全部断开后重新计时')
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    expect(q('sandbox-ide-vscode')!.getAttribute('href')).toContain(`sbx-12@${window.location.hostname}:2222`)
  })

  it('revokes open SSH details and blocks links when the chat closes or the sandbox stops', async () => {
    gatewayInfo = { enabled: true, port: 2222, allowed: true, hasKey: true }
    const wrapper = await render()
    await openPanel(wrapper)
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    q('sandbox-ide-info')!.click()
    await flushPromises()
    expect(q('sandbox-info-command')).not.toBeNull()
    await wrapper.setProps({ session: session({ status: 'closed' }) })
    await flushPromises()
    expect(q('sandbox-ide-details')).toBeNull()
    expect(q('sandbox-info-command')).toBeNull()
    const row = session()
    row.sandbox!.containerStatus = 'exited'
    await wrapper.setProps({ session: row })
    expect(q('sandbox-info-ide-blocked')?.textContent).toContain('沙箱已停止')
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    expect(q('sandbox-ide-picker-trigger')?.hasAttribute('disabled')).toBe(true)
    expect(q('sandbox-ide-vscode')).toBeNull()
    expect(q('sandbox-ide-info')).toBeNull()
    await wrapper.setProps({ readonly: true, session: session() })
    await flushPromises()
    expect(q('sandbox-ide-picker-trigger')).toBeNull()
    expect(q('sandbox-info-web-ide')).toBeNull()
    expect(q('sandbox-info-project-settings')).toBeNull()
  })

  it('guides users without a key or permission, and blocks closed chats', async () => {
    gatewayInfo = { enabled: true, port: 2222, allowed: true, hasKey: false }
    let wrapper = await render()
    await openPanel(wrapper)
    expect(q('sandbox-info-no-key')!.textContent).toContain('先登记 SSH 公钥')
    unmount()

    gatewayInfo = { enabled: true, port: 2222, allowed: false, hasKey: true }
    wrapper = await render()
    let panel = await openPanel(wrapper)
    expect(panel.textContent).toContain('SSH 连接只对管理员开放')
    unmount()

    gatewayInfo = { enabled: true, port: 2222, allowed: true, hasKey: true }
    wrapper = await render({ session: session({ status: 'closed', backupAt: new Date().toISOString(), backupSize: 2048 }) })
    panel = await openPanel(wrapper)
    expect(q('sandbox-info-state')?.textContent).toBe('运行中')
    expect(q('sandbox-info-ide-blocked')!.textContent).toContain('聊天已关闭')
    expect(q('sandbox-ide-picker-trigger')!.tagName).toBe('BUTTON')
    q('sandbox-ide-picker-trigger')!.click()
    await flushPromises()
    expect(q('sandbox-ide-picker-trigger')?.hasAttribute('disabled')).toBe(true)
    expect(q('sandbox-ide-picker-panel')).toBeNull()
    expect(q('sandbox-ide-vscode')).toBeNull()
    expect(q('sandbox-ide-trae-cn')).toBeNull()
    expect(q('sandbox-info-action')!.textContent).toContain('重新')
    expect(q('sandbox-ide-info')).toBeNull()
    expect(q('sandbox-info-keep-alive')).toBeNull()
    expect(q('sandbox-info-project-settings')?.getAttribute('href')).toBe('/project?project=app&tab=projects.settings')
    expect(panel.textContent).toContain('2.0 KiB')
    expect(q('sandbox-info-reclaim')).toBeNull()
    expect(q('sandbox-info-web-ide')).toBeNull()
  })
})
