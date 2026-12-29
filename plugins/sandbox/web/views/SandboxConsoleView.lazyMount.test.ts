// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { defineComponent, h, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enPages from '@/locales/en/pages.json'
import { selectedPlugins } from '@/plugins/api/product'
import type { SandboxView } from '@/plugins/api/transport/apiTypes'

const hasDesktop = selectedPlugins.has('desktop-browser')

const apiMocks = vi.hoisted(() => ({
  getSandbox: vi.fn(),
  listSandboxes: vi.fn(),
  sandboxLog: vi.fn(),
  disableDesktop: false,
  sandboxDesktop: vi.fn(async () => ({ mode: 'browser', shellReady: false, agentActive: false, holder: 'agent', apps: [] })),
  sandboxIdeUrl: (_id: number) => 'about:blank#ide',
  sandboxTerminalWsUrl: (id: number) => `wss://test.local/sandboxes/${id}/terminal`,
}))

vi.mock('@plugins/sandbox/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/sandbox/web/contracts/client')>('@plugins/sandbox/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      getSandbox: apiMocks.getSandbox,
      listSandboxes: apiMocks.listSandboxes,
      sandboxLog: apiMocks.sandboxLog,
      sandboxIdeUrl: apiMocks.sandboxIdeUrl,
      sandboxTerminalWsUrl: apiMocks.sandboxTerminalWsUrl,
    },
  }
})

vi.mock('@/plugins/api/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: vi.fn() }),
}))

const breakpointMocks = await vi.hoisted(async () => {
  const vue = await import('vue')
  return { isMobile: vue.ref(false) }
})

vi.mock('@/plugins/api/composables/useBreakpoint', () => ({
  useBreakpoint: () => ({ isMobile: breakpointMocks.isMobile }),
}))

vi.mock('@xterm/xterm', () => {
  class Terminal {
    cols = 80
    rows = 24
    private field = document.createElement('textarea')
    loadAddon() {}
    open(host: HTMLElement) {
      host.append(this.field)
    }
    write(data: string) {
      this.field.value += data
    }
    dispose() {
      this.field.remove()
    }
    onData(listener: (data: string) => void) {
      this.field.addEventListener('input', () => listener(this.field.value))
      return { dispose() {} }
    }
  }
  return { Terminal }
})

vi.mock('@xterm/addon-fit', () => {
  class FitAddon {
    fit() {}
  }
  return { FitAddon }
})

vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

vi.mock('@/plugins/api/features', () => ({
  getFeatures: () => ({ desktop: hasDesktop && !apiMocks.disableDesktop ? {
    status: apiMocks.sandboxDesktop,
    panel: {
      name: 'NovncPreviewPanel',
      props: ['sandboxId', 'fill'],
      template: '<div data-testid="novnc-stub" />',
    },
  } : undefined }),
}))

import SandboxConsoleView from './SandboxConsoleView.vue'

const MOCK_SANDBOX: SandboxView & { password: string; endpoints: Record<string, string> } = {
  id: 42,
  name: 'sb-42',
  status: 'running',
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  containerStatus: 'running',
  busy: false,
  connected: true,
  keepAlive: false,
  hasCodeServer: true,
  hasAcp: true,
  password: 'secret-password',
  endpoints: { '5173': '127.0.0.1:5173', '8080': '127.0.0.1:8080' },
}

class MockWebSocket {
  static all: MockWebSocket[] = []
  static CONNECTING = 0
  static OPEN = 1
  static CLOSING = 2
  static CLOSED = 3
  readyState = MockWebSocket.OPEN
  binaryType = 'arraybuffer'
  onopen: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null
  onclose: ((ev: CloseEvent) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  constructor(_url: string) {
    MockWebSocket.all.push(this)
    queueMicrotask(() => this.onopen?.(new Event('open')))
  }
  send = vi.fn()
  close() {
    this.readyState = MockWebSocket.CLOSED
  }
}

let heldMetaResolve: ((value: SandboxView) => void) | null = null

function sandboxView(overrides?: Partial<SandboxView>): SandboxView {
  return { ...MOCK_SANDBOX, ...overrides }
}

async function resolveHeldMeta(value: SandboxView = MOCK_SANDBOX) {
  expect(heldMetaResolve).toBeTruthy()
  heldMetaResolve!(value)
  heldMetaResolve = null
  await flushPromises()
  await nextTick()
}

function clickTab(wrapper: VueWrapper, label: string) {
  const btn = wrapper.findAll('button').find((b) => b.text().includes(label))
  expect(btn).toBeTruthy()
  return btn!.trigger('click')
}

function ideLayer(wrapper: VueWrapper) {
  return wrapper.find('[data-testid="sandbox-console-ide-pane"] [data-testid="hard-load-layer"]')
}

async function mountConsole(
  tabQuery?: string,
  opts?: { empty?: boolean; holdMeta?: boolean; sandbox?: Partial<SandboxView> },
): Promise<VueWrapper> {
  const happy = (window as unknown as { happyDOM?: { settings: { disableIframePageLoading: boolean } } }).happyDOM
  if (happy) happy.settings.disableIframePageLoading = true
  heldMetaResolve = null
  const sb = sandboxView(opts?.sandbox)
  if (opts?.holdMeta) {
    apiMocks.getSandbox.mockImplementation(
      () =>
        new Promise<SandboxView>((resolve) => {
          heldMetaResolve = resolve
        }),
    )
    apiMocks.listSandboxes.mockResolvedValue([sb])
  } else if (opts?.empty) {
    apiMocks.getSandbox.mockRejectedValue(new Error('missing'))
    apiMocks.listSandboxes.mockResolvedValue([])
  } else {
    apiMocks.getSandbox.mockResolvedValue(sb)
    apiMocks.listSandboxes.mockResolvedValue([sb])
  }
  apiMocks.sandboxLog.mockResolvedValue({ content: '', live: false, found: false })

  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/sandboxes', component: { render: () => h('div') } },
      { path: '/sandboxes/:id/console', component: SandboxConsoleView },
    ],
  })
  await router.push({
    path: '/sandboxes/42/console',
    query: tabQuery ? { tab: tabQuery } : {},
  })
  await router.isReady()

  const wrapper = mount(
    defineComponent({
      setup() {
        return () => h(RouterView)
      },
    }),
    {
      global: {
        plugins: [i18n, router],
        stubs: { Icon: true },
      },
      attachTo: document.body,
    },
  )
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('SandboxConsoleView IDE lazy mount', () => {
  let consoleErrorSpy: { mockRestore: () => void }

  beforeEach(() => {
    breakpointMocks.isMobile.value = false
    MockWebSocket.all = []
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket)
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
        unobserve() {}
      },
    )
    const nativeError = console.error.bind(console)
    consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation((...args: unknown[]) => {
      const first = args[0] as { message?: string } | string
      const text = typeof first === 'string' ? first : first?.message ?? String(first)
      if (text.includes('Iframe page loading is disabled')) return
      nativeError(...args)
    })
  })

  afterEach(() => {
    consoleErrorSpy.mockRestore()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
    heldMetaResolve = null
    document.body.innerHTML = ''
  })

  it.each(['computer', 'novnc'])('ignores ?tab=%s and skips probes without the desktop plugin', async tab => {
    apiMocks.disableDesktop = true
    const wrapper = await mountConsole(tab)
    try {
      await flushPromises()
      expect(wrapper.findAll('button').some(b => /浏览器|电脑/.test(b.text()))).toBe(false)
      expect(wrapper.get('button[data-active="true"]').text()).toContain('终端')
      expect(MockWebSocket.all).toHaveLength(1)
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
      expect(apiMocks.sandboxDesktop).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
      apiMocks.disableDesktop = false
    }
  })

  it('releases the PTY on navigation and restores one session on a cached return', async () => {
    const wrapper = await mountConsole()
    const original = MockWebSocket.all[0]!
    await clickTab(wrapper, 'IDE')
    await clickTab(wrapper, '终端')
    expect(original.readyState).toBe(MockWebSocket.OPEN)
    window.dispatchEvent(new Event('pagehide'))
    expect(original.readyState).toBe(MockWebSocket.CLOSED)
    const restore = () => window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    restore()
    restore()
    await flushPromises()
    expect(MockWebSocket.all).toHaveLength(2)
    original.onclose?.(new CloseEvent('close'))
    await nextTick()
    expect(wrapper.text()).toContain(catalogText(pages, 'pages.sandboxConsole.terminalStatus.open'))
    wrapper.unmount()
    expect(MockWebSocket.all[1]!.readyState).toBe(MockWebSocket.CLOSED)
    window.dispatchEvent(new Event('pagehide'))
    restore()
    await flushPromises()
    expect(MockWebSocket.all).toHaveLength(2)
  })

  it('does not open a PTY if metadata arrives after navigation', async () => {
    const wrapper = await mountConsole(undefined, { holdMeta: true })
    window.dispatchEvent(new Event('pagehide'))
    await resolveHeldMeta()
    expect(MockWebSocket.all).toHaveLength(0)
    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    await flushPromises()
    expect(MockWebSocket.all).toHaveLength(1)
    wrapper.unmount()
  })

  it('loads archived logs directly and refreshes on a cached return without opening a PTY', async () => {
    apiMocks.sandboxLog.mockResolvedValueOnce({ content: 'archived output', live: false, found: true })
    const wrapper = await mountConsole('log', { holdMeta: true })
    expect(wrapper.text()).toContain('archived output')
    await resolveHeldMeta(sandboxView({ status: 'stopped', connected: false }))
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(1)
    expect(MockWebSocket.all).toHaveLength(0)

    await clickTab(wrapper, '终端')
    const original = MockWebSocket.all[0]!
    await clickTab(wrapper, '日志')
    expect(original.readyState).toBe(MockWebSocket.OPEN)
    window.dispatchEvent(new Event('pagehide'))
    expect(original.readyState).toBe(MockWebSocket.CLOSED)
    apiMocks.sandboxLog.mockResolvedValueOnce({ content: 'updated output', live: true, found: true })
    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    await flushPromises()
    expect(wrapper.text()).toContain('updated output')
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(3)
    expect(MockWebSocket.all).toHaveLength(1)
    await clickTab(wrapper, '终端')
    expect(MockWebSocket.all).toHaveLength(2)
    wrapper.unmount()
  })

  it('uses the current tab when metadata finishes after a switch', async () => {
    const wrapper = await mountConsole('terminal', { holdMeta: true })
    await clickTab(wrapper, '日志')
    await resolveHeldMeta()
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(1)
    expect(MockWebSocket.all).toHaveLength(0)
    wrapper.unmount()
  })

  it.each(['novnc', 'computer'])('opens a PTY for ?tab=%s only on the terminal fallback', async tab => {
    const wrapper = await mountConsole(tab)
    expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(hasDesktop)
    expect(MockWebSocket.all).toHaveLength(hasDesktop ? 0 : 1)
    wrapper.unmount()
  })

  it('default terminal tab does not mount IDE iframes', async () => {
    const wrapper = await mountConsole()
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)
    expect(ideLayer(wrapper).exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows a 电脑 tab instead of 浏览器 on the desktop image only', async () => {
    let wrapper = await mountConsole()
    expect(wrapper.findAll('button').some((b) => b.text().includes('浏览器'))).toBe(hasDesktop)
    expect(wrapper.findAll('button').some((b) => b.text().includes('电脑'))).toBe(false)
    wrapper.unmount()

    const browser = apiMocks.sandboxDesktop.getMockImplementation()
    apiMocks.sandboxDesktop.mockResolvedValue({ mode: 'desktop', shellReady: true, agentActive: false, holder: 'agent', apps: [] })
    wrapper = await mountConsole()
    await flushPromises()
    expect(wrapper.findAll('button').some((b) => b.text().includes('电脑'))).toBe(hasDesktop)
    expect(wrapper.findAll('button').some((b) => b.text().includes('浏览器'))).toBe(false)
    wrapper.unmount()
    apiMocks.sandboxDesktop.mockImplementation(browser!)

    apiMocks.sandboxDesktop.mockRejectedValueOnce(new Error('409'))
    wrapper = await mountConsole()
    await flushPromises()
    expect(wrapper.findAll('button').some((b) => b.text().includes('浏览器'))).toBe(hasDesktop)
    if (!hasDesktop) expect(apiMocks.sandboxDesktop).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('?tab=computer falls back to 浏览器 on the browser image', async () => {
    const wrapper = await mountConsole('computer')
    await flushPromises()
    const active = wrapper.findAll('button').find((b) => b.attributes('data-active') === 'true')
    expect(active?.text()).toContain(hasDesktop ? '浏览器' : '终端')
    wrapper.unmount()
  })

  it('?tab=computer keeps 电脑 selected while the desktop probe is pending', async () => {
    const browser = apiMocks.sandboxDesktop.getMockImplementation()
    apiMocks.sandboxDesktop.mockImplementation(() => new Promise(() => {}))
    const wrapper = await mountConsole('computer')
    const active = wrapper.findAll('button').find((b) => b.attributes('data-active') === 'true')
    expect(active?.text()).toContain(hasDesktop ? '电脑' : '终端')
    expect(wrapper.findAll('button').some((b) => b.text().includes('浏览器'))).toBe(false)
    wrapper.unmount()
    apiMocks.sandboxDesktop.mockImplementation(browser!)
  })

  it('mounts the IDE iframe on first use and keeps it across tab switches and resizes', async () => {
    const wrapper = await mountConsole()
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)

    const ideBtn = wrapper.findAll('button').find((b) => b.text().includes('IDE'))
    expect(ideBtn).toBeTruthy()
    await ideBtn!.trigger('click')
    await flushPromises()
    await nextTick()

    const ideIframe = wrapper.find('iframe[title="code-server"]')
    expect(ideIframe.exists()).toBe(true)

    const termBtn = wrapper.findAll('button').find((b) => b.text().includes('终端'))
    expect(termBtn).toBeTruthy()
    await termBtn!.trigger('click')
    await nextTick()

    breakpointMocks.isMobile.value = true
    await nextTick()
    breakpointMocks.isMobile.value = false
    await nextTick()
    await clickTab(wrapper, 'IDE')
    expect(wrapper.get('iframe[title="code-server"]').element).toBe(ideIframe.element)
    wrapper.unmount()
  })

  it('?tab=ide deep link mounts IDE iframe', async () => {
    const wrapper = await mountConsole('ide')
    await flushPromises()
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(true)
    expect(MockWebSocket.all).toHaveLength(0)
    wrapper.unmount()
  })

  it.each(['response', 'transport'])('log tab keeps prior content on a %s failure', async (failure) => {
    const wrapper = await mountConsole()
    apiMocks.sandboxLog.mockReset()
    apiMocks.sandboxLog.mockResolvedValueOnce({ content: 'boot ok\n', live: true, found: true })
    if (failure === 'transport') apiMocks.sandboxLog.mockRejectedValueOnce(new Error('docker gone'))
    else apiMocks.sandboxLog.mockRejectedValueOnce(Object.assign(new Error('read failed'), { status: 502, code: 'sandbox_log_unavailable' }))
    const logBtn = wrapper.findAll('button').find((b) => b.text().includes('日志'))
    expect(logBtn).toBeTruthy()
    await logBtn!.trigger('click')
    await flushPromises()
    await nextTick()
    expect(wrapper.text()).toContain('boot ok')
    const refresh = wrapper.findAll('button').find((b) => b.attributes('title')?.includes('刷新') || b.attributes('title')?.includes('Refresh'))
    expect(refresh).toBeTruthy()
    await refresh!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="sandbox-console-log-error"]').text()).toContain(failure === 'transport' ? '日志请求失败' : 'read failed')
    expect(wrapper.text()).toContain('boot ok')
    expect(wrapper.find('[data-testid="sandbox-console-log-empty"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it.each(['acp', 'acp-native', 'unknown'])('falls back to the terminal for %s without loading an unbound chat', async tab => {
    const wrapper = await mountConsole(tab)
    await flushPromises()
    expect(wrapper.find('iframe').exists()).toBe(false)
    const active = wrapper.findAll('button').filter(button => button.attributes('data-active') === 'true')
    expect(active.map(button => button.text())).toEqual(['终端'])
    expect(wrapper.findAll('button').some(button => button.text() === 'Agent')).toBe(false)
    wrapper.unmount()
  })

  it('syncs IDE loading copy in zh-CN and en (g1.5)', () => {
    expect(catalogText(pages, 'pages.sandboxConsole.ideLoading')).toBe('正在启动 IDE')
    expect(catalogText(enPages, 'pages.sandboxConsole.ideLoading')).toBe('Starting IDE')
    const key = 'pages.sandboxConsole.tabs.novnc'
    if (hasDesktop) {
      expect(catalogText(pages, key)).toBe('浏览器')
      expect(catalogText(enPages, key)).toBe('Browser')
    } else {
      expect(pages).not.toHaveProperty(key)
      expect(enPages).not.toHaveProperty(key)
    }
  })

  it('shows HardLoadLayer on IDE before iframe load and keeps the top bar usable (g1.1 g3.1)', async () => {
    const wrapper = await mountConsole('ide', { holdMeta: true })
    const layer = ideLayer(wrapper)
    expect(layer.exists()).toBe(true)
    expect(layer.attributes('role')).toBe('status')
    expect(layer.attributes('aria-busy')).toBe('true')
    expect(layer.get('[data-testid="hard-load-stage"]').text()).toBe('正在启动 IDE')
    expect(wrapper.find('[data-testid="sandbox-console-ide-pane"]').attributes('aria-busy')).toBe('true')
    expect(wrapper.find('[data-testid="sandbox-console-ide-unavailable"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('该沙箱镜像未提供 code-server')
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)

    await clickTab(wrapper, '终端')
    await nextTick()
    expect(ideLayer(wrapper).exists()).toBe(false)
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('hides IDE loading after iframe load and does not replay on keep-alive switch (g1.2 g3.1)', async () => {
    const wrapper = await mountConsole('ide')
    await flushPromises()
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(true)
    expect(ideLayer(wrapper).exists()).toBe(true)

    await wrapper.get('iframe[title="code-server"]').trigger('load')
    await nextTick()
    expect(ideLayer(wrapper).exists()).toBe(false)
    expect(wrapper.find('[data-testid="sandbox-console-ide-pane"]').attributes('aria-busy')).toBe('false')

    await clickTab(wrapper, '终端')
    await nextTick()
    await clickTab(wrapper, 'IDE')
    await nextTick()
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(true)
    expect(ideLayer(wrapper).exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not flash ideUnavailable while meta is pending (g1.3 g3.1)', async () => {
    const wrapper = await mountConsole('ide', { holdMeta: true })
    expect(ideLayer(wrapper).exists()).toBe(true)
    expect(wrapper.find('[data-testid="sandbox-console-ide-unavailable"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('该沙箱镜像未提供 code-server')

    await resolveHeldMeta(sandboxView({ hasCodeServer: false }))
    expect(ideLayer(wrapper).exists()).toBe(false)
    expect(wrapper.find('[data-testid="sandbox-console-ide-unavailable"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('该沙箱镜像未提供 code-server')
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows only unavailable when hasCodeServer is false (g1.3 g3.1)', async () => {
    const wrapper = await mountConsole('ide', { sandbox: { hasCodeServer: false } })
    expect(wrapper.find('[data-testid="sandbox-console-ide-unavailable"]').exists()).toBe(true)
    expect(ideLayer(wrapper).exists()).toBe(false)
    expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows boot-class stuck retry after 60s and remounts the IDE iframe (g1.4)', async () => {
    vi.useFakeTimers()
    const wrapper = await mountConsole('ide')
    await flushPromises()
    expect(ideLayer(wrapper).exists()).toBe(true)
    const iframeEl = wrapper.find('iframe[title="code-server"]').element
    vi.advanceTimersByTime(59_000)
    await nextTick()
    expect(wrapper.find('[data-testid="hard-load-stuck"]').exists()).toBe(false)
    vi.advanceTimersByTime(1_000)
    await nextTick()
    expect(wrapper.find('[data-testid="hard-load-stuck"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="hard-load-retry"]').text()).toBe('重试')

    await wrapper.get('[data-testid="hard-load-retry"]').trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="hard-load-stuck"]').exists()).toBe(false)
    expect(ideLayer(wrapper).exists()).toBe(true)
    expect(wrapper.find('iframe[title="code-server"]').element).not.toBe(iframeEl)
    wrapper.unmount()
  })


})

describe('SandboxConsoleView mobile desktop-recommend', () => {
  beforeEach(() => {
    breakpointMocks.isMobile.value = true
    MockWebSocket.all = []
    vi.stubGlobal('WebSocket', MockWebSocket as unknown as typeof WebSocket)
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
        unobserve() {}
      },
    )
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.clearAllMocks()
    document.body.innerHTML = ''
  })

  it('waits for desktop to start the selected pane and keeps the same terminal across resizes', async () => {
    const wrapper = await mountConsole('log')
    expect(apiMocks.sandboxLog).not.toHaveBeenCalled()
    expect(apiMocks.sandboxDesktop).not.toHaveBeenCalled()
    expect(MockWebSocket.all).toHaveLength(0)
    breakpointMocks.isMobile.value = false
    await nextTick()
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(1)
    expect(MockWebSocket.all).toHaveLength(0)
    await clickTab(wrapper, '终端')
    const socket = MockWebSocket.all[0]!
    const input = wrapper.get('textarea')
    breakpointMocks.isMobile.value = true
    await nextTick()
    expect(socket.readyState).toBe(MockWebSocket.OPEN)
    expect(input.isVisible()).toBe(false)
    socket.onmessage?.(new MessageEvent('message', { data: 'background output' }))
    breakpointMocks.isMobile.value = false
    await nextTick()
    expect(wrapper.get('textarea').element).toBe(input.element)
    expect(input.isVisible()).toBe(true)
    expect(input.element.value).toBe('background output')
    await input.setValue('pwd')
    expect(socket.send).toHaveBeenCalledWith(JSON.stringify({ type: 'input', data: 'pwd' }))
    expect(MockWebSocket.all).toHaveLength(1)
    wrapper.unmount()
    expect(socket.readyState).toBe(MockWebSocket.CLOSED)
  })

  it('releases a hidden terminal on pagehide and defers a cached return until desktop', async () => {
    const wrapper = await mountConsole()
    expect(MockWebSocket.all).toHaveLength(0)
    breakpointMocks.isMobile.value = false
    await nextTick()
    const socket = MockWebSocket.all[0]!
    await clickTab(wrapper, '日志')
    breakpointMocks.isMobile.value = true
    await nextTick()
    expect(socket.readyState).toBe(MockWebSocket.OPEN)
    window.dispatchEvent(new Event('pagehide'))
    expect(socket.readyState).toBe(MockWebSocket.CLOSED)
    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    await nextTick()
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(1)
    breakpointMocks.isMobile.value = false
    await nextTick()
    expect(apiMocks.sandboxLog).toHaveBeenCalledTimes(2)
    expect(MockWebSocket.all).toHaveLength(1)
    await clickTab(wrapper, '终端')
    expect(MockWebSocket.all).toHaveLength(2)
    expect(wrapper.get('textarea').isVisible()).toBe(true)
    wrapper.unmount()
  })

  it('shows desktop recommend first and expands a read-only summary without terminal/iframe', async () => {
    const wrapper = await mountConsole()
    expect(wrapper.find('[data-testid="sandbox-console-mobile"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('推荐在桌面操作')
    expect(wrapper.text()).toContain('查看沙箱摘要')
    expect(wrapper.find('iframe').exists()).toBe(false)
    expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('直连密码')
    expect(wrapper.get('[data-testid="sandbox-console-peek"]').text()).toBe('查看沙箱摘要')

    await wrapper.get('[data-testid="sandbox-console-peek"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="sandbox-console-summary"]').text()).toContain('沙箱摘要（只读）')
    expect(wrapper.text()).toContain('sb-42')
    expect(wrapper.text()).toContain('running')
    expect(wrapper.text()).not.toContain('secret-password')
    wrapper.unmount()
  })

  it('names the sandbox while loading and in the English summary', async () => {
    const wrapper = await mountConsole(undefined, { holdMeta: true })
    try {
      await wrapper.get('[data-testid="sandbox-console-peek"]').trigger('click')
      expect(wrapper.text()).toContain('正在加载沙箱')
      await resolveHeldMeta()
      expect(wrapper.text()).toContain('sb-42')
      expect(catalogText(enPages, 'pages.sandboxConsole.mobile.peek')).toBe('View sandbox summary')
      expect(catalogText(enPages, 'pages.sandboxConsole.mobile.summaryLabel')).toBe('Sandbox summary (read-only)')
      expect(catalogText(enPages, 'pages.sandboxConsole.mobile.empty')).toBe('No sandbox data')
      expect(catalogText(enPages, 'pages.sandboxConsole.mobile.loading')).toBe('Loading sandbox…')
    } finally {
      wrapper.unmount()
    }
  })

  it('empty sandbox still shows recommend plus readable empty summary', async () => {
    const wrapper = await mountConsole(undefined, { empty: true })
    expect(wrapper.text()).toContain('推荐在桌面操作')
    await wrapper.get('[data-testid="sandbox-console-peek"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('暂无沙箱数据')
    expect(wrapper.find('iframe').exists()).toBe(false)
    wrapper.unmount()
  })
})
