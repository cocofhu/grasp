// @vitest-environment happy-dom
import * as features from '@/plugins/api/features'
import { selectedPlugins } from '@/plugins/api/product'
import { defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import AppPreviewPanel from './AppPreviewPanel.vue'
import { locale } from '@/plugins/api/shared/locale'

const apiMocks = vi.hoisted(() => ({
  sessionPreview: vi.fn(),
  conversationEmbedTicket: vi.fn(),
  getConversation: vi.fn(),
}))

vi.mock('@plugins/conversation/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/conversation/web/contracts/client')>('@plugins/conversation/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      sessionPreview: apiMocks.sessionPreview,
      conversationEmbedTicket: actual.api.conversationEmbedTicket && apiMocks.conversationEmbedTicket,
      getConversation: apiMocks.getConversation,
    },
  }
})

const NovncStub = defineComponent({
  name: 'NovncPreviewPanel',
  props: { sandboxId: Number, targetPort: Number, fill: Boolean, compact: Boolean },
  emits: ['pick', 'staged-pick'],
  template:
    '<div data-testid="novnc-stub" :data-sandbox-id="sandboxId" :data-target-port="targetPort"><slot name="toolbar-extra" /></div>',
})

function mountPanel(opts: Partial<InstanceType<typeof AppPreviewPanel>['$props']> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(AppPreviewPanel, {
    props: {
      sessionId: 'run-1',
      ...opts,
    },
    global: {
      plugins: [i18n],
      stubs: { NovncPreviewPanel: NovncStub },
    },
  })
}

describe.runIf(selectedPlugins.has('desktop-browser'))('AppPreviewPanel with desktop', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.sessionPreview.mockResolvedValue({
      preview: { port: 5173, label: '前端' },
    })
    apiMocks.getConversation.mockResolvedValue({ sandbox: { id: 7 } })
  })

  it('loads the active preview', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    expect(apiMocks.sessionPreview).toHaveBeenCalledWith(
      'run-1',
      expect.objectContaining({ signal: expect.any(AbortSignal) }),
    )
    expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-target-port')).toBe('5173')
    wrapper.unmount()
  })

  it('forwards DOM picks without opening a separate feedback composer', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    const desktop = wrapper.getComponent(NovncStub)
    const pick = { selector: '#save', tagName: 'button', outerHTML: '<button>Save</button>' }
    desktop.vm.$emit('staged-pick', pick)
    desktop.vm.$emit('pick', pick)
    desktop.vm.$emit('staged-pick', null)
    expect(wrapper.emitted('staged-pick')).toEqual([[pick], [null]])
    expect(wrapper.emitted('pick')).toEqual([[pick]])
    expect(wrapper.find('[data-testid="preview-feedback-chat"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('uses the Conversation preview and the resident sandbox without extra requests', async () => {
    const port = { sessionId: 'conversation-session', kind: 'port', port: 8899, proxyUrl: '/preview/conversation/', healthy: true }
    const wrapper = mountPanel({ sessionId: 'conversation-session', registeredPreview: port, residentSandboxId: 42 })
    try {
      await flushPromises()
      expect(apiMocks.sessionPreview).not.toHaveBeenCalled()
      expect(apiMocks.getConversation).not.toHaveBeenCalled()
      expect(wrapper.get('[data-testid="novnc-stub"]').attributes()).toMatchObject({
        'data-sandbox-id': '42',
        'data-target-port': '8899',
      })
      await wrapper.setProps({ registeredPreview: { ...port, port: 5173 } })
      expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-target-port')).toBe('5173')
    } finally {
      wrapper.unmount()
    }
  })

  it('isolates the shared chat preview regardless of the session ID format', async () => {
    const sessionId = 'opaque-chat'
    const port = { sessionId, kind: 'port', port: 5173, proxyUrl: '/preview/opaque-chat/5173/', healthy: true }
    const wrapper = mountPanel({ sessionId, shared: true, registeredPreview: port, residentSandboxId: 42 })
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      const frame = wrapper.get('[data-testid="app-preview-proxy"]')
      expect(frame.attributes('src')).toBe(port.proxyUrl)
      expect(frame.attributes('sandbox')).not.toContain('allow-same-origin')
      expect(apiMocks.getConversation).not.toHaveBeenCalled()
      await wrapper.setProps({ shared: false, sessionId: 'conversation-team-private' })
      expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-sandbox-id')).toBe('42')
      await wrapper.setProps({ shared: true })
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      await wrapper.setProps({ registeredPreview: null })
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
    } finally {
      wrapper.unmount()
    }
  })

  it('uses the fetched sharing state and clears it on a session switch', async () => {
    apiMocks.getConversation.mockResolvedValueOnce({ shared: true, sandbox: { id: 42 } })
    apiMocks.sessionPreview.mockResolvedValueOnce({ preview: { port: 5173, proxyUrl: '/preview/shared/' } })
    const wrapper = mountPanel()
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      expect(wrapper.get('[data-testid="app-preview-proxy"]').attributes('src')).toBe('/preview/shared/')
      await wrapper.setProps({ sessionId: 'another-chat' })
      await flushPromises()
      expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-sandbox-id')).toBe('7')
    } finally {
      wrapper.unmount()
    }
  })

  it('shows the Agent desktop before any preview is registered', async () => {
    apiMocks.sessionPreview.mockResolvedValue({ preview: null })
    const wrapper = mountPanel()
    await flushPromises()
    const novnc = wrapper.get('[data-testid="novnc-stub"]')
    expect(novnc.attributes('data-sandbox-id')).toBe('7')
    expect(novnc.attributes('data-target-port')).toBeUndefined()
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('says the sandbox is gone when a preview exists but the node has none', async () => {
    vi.useFakeTimers()
    apiMocks.getConversation.mockResolvedValue({ sandbox: null })
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="app-preview-no-sandbox"]').exists()).toBe(true)
    const sandboxCalls = apiMocks.getConversation.mock.calls.length
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBe(sandboxCalls)
    wrapper.unmount()
    vi.useRealTimers()
  })

  it('shows the empty message with no sandbox and no preview', async () => {
    apiMocks.sessionPreview.mockResolvedValue({ preview: null })
    apiMocks.getConversation.mockResolvedValue({ sandbox: null })
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.text()).toMatch(/暂无|没有|未/)
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('passes AbortSignal and replaces the preview on node switch', async () => {
    apiMocks.sessionPreview.mockResolvedValue({
      preview: { port: 5173, label: '前端' },
    })
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-target-port')).toBe('5173')
    expect(apiMocks.sessionPreview.mock.calls[0][1]).toEqual(
      expect.objectContaining({ signal: expect.any(AbortSignal) }),
    )
    apiMocks.sessionPreview.mockResolvedValue({
      preview: { port: 3000, label: 'NEWPORT' },
    })
    await wrapper.setProps({ sessionId: 'session-2' })
    await flushPromises()
    expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-target-port')).toBe('3000')
    wrapper.unmount()
  })

  it('sandboxes loadError and keeps retry without e.message', async () => {
    apiMocks.sessionPreview.mockRejectedValue(new Error('internal-preview-token-leak'))
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.find('[data-testid="app-preview-load-error"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('internal-preview-token-leak')
    expect(wrapper.text()).toMatch(/失败|retry|重试/i)
    wrapper.unmount()
  })

  it('direct mode keeps noVNC and only requests a drawer ticket with Page Harness', async () => {
    apiMocks.sessionPreview.mockResolvedValue({
      preview: {
        port: 18081,
        label: '前端',
        mode: 'direct',
        directUrl: 'http://127.0.0.1:18081/',
      },
    })
    const wrapper = mountPanel({ sessionId: 'session-1' })
    await flushPromises()
    const novnc = wrapper.get('[data-testid="novnc-stub"]')
    expect(novnc.attributes('data-target-port')).toBe('18081')
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(novnc.find('[data-testid="app-preview-direct-open"]').attributes('title')).toBe('http://127.0.0.1:18081/')

    const tab = { opener: {} as unknown, closed: false, location: { href: '' } }
    const openSpy = vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
    apiMocks.conversationEmbedTicket.mockResolvedValue({ ticket: 'tk', sessionId: 'run-1', expiresAt: '' })
    await wrapper.get('[data-testid="app-preview-direct-open"]').trigger('click')
    await flushPromises()
    expect(openSpy).toHaveBeenCalledWith('about:blank', '_blank')
    expect(tab.opener).toBeNull()
    if (selectedPlugins.has('web') && selectedPlugins.has('page-harness')) {
      expect(apiMocks.conversationEmbedTicket).toHaveBeenCalledWith('session-1')
      expect(tab.location.href).toBe(`http://127.0.0.1:18081/#__grasp_embed&sessionId=run-1&ticket=tk&theme=dark&lang=${locale.value}`)
    } else {
      expect(apiMocks.conversationEmbedTicket).not.toHaveBeenCalled()
      expect(tab.location.href).toBe('http://127.0.0.1:18081/')
    }
    openSpy.mockRestore()
    wrapper.unmount()
  })

  it('external url preview iframes url directly without pick controls', async () => {
    apiMocks.sessionPreview.mockResolvedValue({
      preview: {
        kind: 'url',
        port: 0,
        url: 'https://staging.example.com:8443/app',
        label: 'Staging',
        healthy: true,
      },
    })
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.get('[data-testid="novnc-stub"]').attributes('style')).toContain('display: none')
    const frame = wrapper.get('[data-testid="app-preview-external-url-frame"]')
    expect(frame.find('iframe').attributes('src')).toBe('https://staging.example.com:8443/app')
    expect(wrapper.text()).toContain('外部 URL 直连预览')
    expect(wrapper.find('[data-testid="app-preview-direct-open"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('stops polling once the sandbox is confirmed absent', async () => {
    vi.useFakeTimers()
    apiMocks.sessionPreview.mockResolvedValue({ preview: null })
    apiMocks.getConversation.mockResolvedValue({ sandbox: null })
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="hard-load-layer"]').exists()).toBe(false)
    expect(wrapper.text()).toMatch(/沙箱还没启动/)
    const sandboxCalls = apiMocks.getConversation.mock.calls.length
    const previewCalls = apiMocks.sessionPreview.mock.calls.length
    expect(wrapper.attributes('aria-busy')).toBe('false')
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBe(sandboxCalls)
    expect(apiMocks.sessionPreview.mock.calls.length).toBe(previewCalls)
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="app-preview-load-error"]').exists()).toBe(false)
    wrapper.unmount()
    vi.useRealTimers()
  })

  it('keeps polling while the sandbox is creating and stops once it is running', async () => {
    vi.useFakeTimers()
    apiMocks.sessionPreview.mockResolvedValue({ preview: null })
    apiMocks.getConversation.mockResolvedValue({ sandbox: { id: 4, status: 'creating' } })
    const wrapper = mountPanel()
    await flushPromises()
    expect(apiMocks.getConversation).toHaveBeenCalledTimes(1)
    apiMocks.getConversation.mockResolvedValue({ sandbox: { id: 4, status: 'running' } })
    await vi.advanceTimersByTimeAsync(2500)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBeGreaterThan(1)
    expect(wrapper.attributes('aria-busy')).toBe('false')
    const afterReady = apiMocks.getConversation.mock.calls.length
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBe(afterReady)
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBe(afterReady)
    vi.useRealTimers()
  })

  it('drops the previous node timer when the preview switches nodes', async () => {
    vi.useFakeTimers()
    apiMocks.sessionPreview.mockResolvedValue({ preview: null })
    apiMocks.getConversation.mockResolvedValue({ sandbox: { id: 4, status: 'pulling' } })
    const wrapper = mountPanel()
    await flushPromises()
    apiMocks.getConversation.mockResolvedValue({ sandbox: null })
    await wrapper.setProps({ sessionId: 'session-2' })
    await flushPromises()
    expect(apiMocks.getConversation).toHaveBeenCalledWith('run-1')
    const sandboxCalls = apiMocks.getConversation.mock.calls.length
    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(apiMocks.getConversation.mock.calls.length).toBe(sandboxCalls)
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
    wrapper.unmount()
    vi.useRealTimers()
  })

  it('shows the port load failure when the sandbox query itself fails', async () => {
    apiMocks.getConversation.mockRejectedValue(new Error('sandbox-backend-down'))
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.find('[data-testid="app-preview-load-error"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('端口列表加载失败，可重试。')
    expect(wrapper.text()).not.toContain('sandbox-backend-down')
    expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="app-preview-no-sandbox"]').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('AppPreviewPanel without desktop', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    const registry = features.getFeatures()
    vi.spyOn(features, 'getFeatures').mockReturnValue({ ...registry, desktop: undefined })
  })
  afterEach(() => vi.restoreAllMocks())

  it('offers resume for a paused port, keeps external URLs available and waits before reconnecting the proxy', async () => {
    const port = { sessionId: 'run-1', kind: 'port', port: 5173, proxyUrl: '/preview/run-1/5173/', healthy: true }
    const wrapper = mountPanel({ registeredPreview: port, sandboxPaused: true })
    try {
      expect(wrapper.find('iframe').exists()).toBe(false)
      const wake = wrapper.get('[data-testid="react-artifact-sandbox-resume"]')
      await wake.trigger('click')
      expect(wrapper.emitted('resume')).toHaveLength(1)
      await wrapper.setProps({ sandboxWaking: true })
      expect(wake.attributes('disabled')).toBeDefined()
      await wrapper.setProps({ registeredPreview: { ...port, kind: 'url', port: 0, url: 'https://example.com/' } })
      expect(wrapper.get('iframe').attributes('src')).toBe('https://example.com/')
      expect(wrapper.find('[data-testid="react-artifact-sandbox-resume"]').exists()).toBe(false)
      await wrapper.setProps({
        registeredPreview: port, sandboxPaused: false, sandboxWaking: false,
        sandboxUnavailable: { id: 42, kind: 'waking' },
      })
      expect(wrapper.find('iframe').exists()).toBe(false)
      expect(wrapper.find('[data-testid="app-preview-unavailable"]').exists()).toBe(true)
      await wrapper.setProps({ sandboxUnavailable: undefined, residentSandboxId: 42 })
      expect(wrapper.get('iframe').attributes('src')).toBe(port.proxyUrl)
    } finally { wrapper.unmount() }
  })

  it('shows the registered app through the sandboxed proxy and follows changes', async () => {
    const wrapper = mountPanel({ registeredPreview: null, residentSandboxId: 42 })
    try {
      expect(wrapper.find('[data-testid="app-preview-empty"]').exists()).toBe(true)
      const port = { sessionId: 'run-1', kind: 'port', port: 8899, proxyUrl: '/preview/run-1/8899/shop/a%2Fb?tag=a%2Bb&tag=x+y&empty=', healthy: true }
      await wrapper.setProps({ registeredPreview: port })
      const frame = wrapper.get('[data-testid="app-preview-proxy"]')
      expect(frame.attributes('src')).toBe(port.proxyUrl)
      expect(frame.attributes('sandbox')).not.toContain('allow-same-origin')
      await wrapper.setProps({ registeredPreview: { ...port, port: 5173, proxyUrl: '/preview/run-1/5173/' } })
      expect(frame.attributes('src')).toBe('/preview/run-1/5173/')
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      expect(apiMocks.getConversation).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })

  it('opens direct previews separately and never requests a desktop sandbox', async () => {
    const directUrl = 'http://127.0.0.1:18081/'
    apiMocks.sessionPreview.mockResolvedValue({ preview: { mode: 'direct', port: 18081, directUrl } })
    const wrapper = mountPanel()
    try {
      await flushPromises()
      expect(wrapper.get('[data-testid="direct-preview-address"]').text()).toBe(directUrl)
      expect(wrapper.text().includes('带上 Agent 对话')).toBe(selectedPlugins.has('web') && selectedPlugins.has('page-harness'))
      expect(wrapper.find('iframe').exists()).toBe(false)
      expect(apiMocks.getConversation).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
    }
  })
})
