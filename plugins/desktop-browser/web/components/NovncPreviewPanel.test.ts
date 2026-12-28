// @vitest-environment happy-dom
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import enCommon from '@/locales/en/common.json'
import common from '@/locales/zh-CN/common.json'
import enPages from '../../locales/en.json'
import pages from '../../locales/zh-CN.json'
import NovncPreviewPanel from './NovncPreviewPanel.vue'
import { DESKTOP_POLL_MAX_FAILURES, DESKTOP_POLL_MS } from '../composables/useDesktopControl'

class MockWebSocket {
  static OPEN = 1
  readyState = MockWebSocket.OPEN
  onopen: (() => void) | null = null
  onmessage: ((ev: { data: string }) => void) | null = null
  onclose: (() => void) | null = null
  onerror: (() => void) | null = null
  sent: string[] = []
  constructor(_url: string) {
    MockWebSocket.instances.push(this)
    queueMicrotask(() => {
      this.onopen?.()
      if (MockWebSocket.holdServer) return
      const frame = MockWebSocket.failWith
        ? { type: 'error', message: MockWebSocket.failWith }
        : { type: 'ready', url: MockWebSocket.readyUrl, viewer: 'test-view' }
      this.onmessage?.({ data: JSON.stringify(frame) })
    })
  }
  static instances: MockWebSocket[] = []
  static readyUrl = 'http://localhost:5173'
  /** When set, new sockets answer with this server error instead of ready. */
  static failWith = ''
  /** When set, the socket opens and stays quiet so the pane remains connecting. */
  static holdServer = false
  static reset() {
    MockWebSocket.instances = []
    MockWebSocket.readyUrl = 'http://localhost:5173'
    MockWebSocket.failWith = ''
    MockWebSocket.holdServer = false
  }
  send(data: string) {
    this.sent.push(data)
  }
  close = vi.fn(() => { this.readyState = 3 })
}

const rfbMocks = vi.hoisted(() => {
  const instances: Array<{
    scaleViewport: boolean
    scaleViewportSets: boolean[]
    resizeSession: boolean
    disconnect: () => void
  }> = []
  return {
    instances,
    /** When set, the RFB connect event is not fired, so the pane stays connecting. */
    holdConnect: false,
    reset() {
      instances.length = 0
      this.holdConnect = false
    },
    last() {
      return instances[instances.length - 1] ?? null
    },
  }
})

vi.mock('@novnc/novnc/lib/rfb.js', () => ({
  default: class MockRFB {
    _scaleViewport = false
    scaleViewportSets: boolean[] = []
    resizeSession = false
    viewOnly = false
    focusOnClick = false
    focusCount = 0
    showDotCursor = false
    background = ''
    /** viewOnly at each key release; noVNC drops releases sent while view-only. */
    keyReleases: boolean[] = []
    _keyboard = { _allKeysUp: () => this.keyReleases.push(this.viewOnly) }
    constructor(_host: HTMLElement, _channel: unknown) {
      rfbMocks.instances.push(this)
    }
    focus() {
      this.focusCount += 1
    }
    get scaleViewport() {
      return this._scaleViewport
    }
    set scaleViewport(v: boolean) {
      this._scaleViewport = v
      this.scaleViewportSets.push(v)
    }
    addEventListener(event: string, cb: () => void) {
      if (event === 'connect' && !rfbMocks.holdConnect) queueMicrotask(cb)
    }
    disconnect() {}
  },
}))

/** Capture ResizeObserver callbacks so tests can simulate hide→show. */
const resizeObserverMocks = vi.hoisted(() => {
  const callbacks: ResizeObserverCallback[] = []
  class MockResizeObserver {
    constructor(cb: ResizeObserverCallback) {
      callbacks.push(cb)
    }
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  return {
    callbacks,
    MockResizeObserver,
    reset() {
      callbacks.length = 0
    },
    trigger() {
      for (const cb of callbacks) cb([], {} as ResizeObserver)
    },
  }
})

const browserStatus = { mode: 'browser', shellReady: false, agentActive: false, holder: 'agent', apps: [] }
const apiMocks = vi.hoisted(() => ({
  sandboxVncWsUrl: vi.fn(() => 'ws://localhost/sandbox-vnc/1/ws'),
  sandboxDesktop: vi.fn(),
  setSandboxDesktopControl: vi.fn(),
}))

vi.mock('../client', async () => {
  const actual = await vi.importActual<typeof import('../client')>('../client')
  return {
    ...actual,
    api: {
      ...actual.api,
      sandboxVncWsUrl: apiMocks.sandboxVncWsUrl,
      sandboxDesktop: apiMocks.sandboxDesktop,
      setSandboxDesktopControl: apiMocks.setSandboxDesktopControl,
    },
  }
})

function mountNovnc(props: Record<string, unknown> = {}, locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages:
      locale === 'en'
        ? { en: { ...enCommon, ...enPages } }
        : { 'zh-CN': { ...common, ...pages } },
  })
  return mount(NovncPreviewPanel, {
    props: {
      sandboxId: 1,
      fill: false,
      compact: false,
      ...props,
    },
    global: { plugins: [i18n] },
    attachTo: document.body,
  })
}

function inspectButton(wrapper: ReturnType<typeof mountNovnc>) {
  return wrapper.find('[data-testid="novnc-inspect-toggle"]')
}

function controlButton(wrapper: ReturnType<typeof mountNovnc>) {
  return wrapper.get('[data-testid="novnc-control-toggle"]')
}

const SCREEN_GESTURE = ['mousedown', 'mousemove', 'mouseup', 'click'] as const

/** Child standing in for the noVNC canvas. Capture on the host must run first. */
function screenStandIn(wrapper: ReturnType<typeof mountNovnc>) {
  const host = wrapper.get('.novnc-canvas-host').element
  const child = document.createElement('div')
  child.dataset.testid = 'novnc-screen'
  host.appendChild(child)
  return child
}

function trackEvents(el: Element, types: readonly string[]) {
  const seen: string[] = []
  for (const type of types) el.addEventListener(type, () => seen.push(type))
  return seen
}

function dispatchMouse(el: Element, type: string, button = 0) {
  el.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, button, buttons: button === 0 ? 1 : 0 }))
}

/** One press-move-release, including the click or context menu that follows. */
function clickScreen(el: Element, button = 0) {
  dispatchMouse(el, 'mousedown', button)
  dispatchMouse(el, 'mousemove', button)
  dispatchMouse(el, 'mouseup', button)
  if (button === 0) {
    dispatchMouse(el, 'click', button)
    return
  }
  dispatchMouse(el, 'auxclick', button)
  el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, button }))
}

function dispatchTouch(el: Element, type: string) {
  let ev: Event
  try {
    ev = new TouchEvent(type, { bubbles: true, cancelable: true })
  } catch {
    ev = new Event(type, { bubbles: true, cancelable: true })
  }
  el.dispatchEvent(ev)
}

/** Accepts the take-over confirmation (teleported to body). */
async function confirmTakeover() {
  await flushPromises()
  const ok = document.querySelector('[data-testid="desktop-takeover-ok"]') as HTMLElement | null
  expect(ok).not.toBeNull()
  ok!.click()
  await flushPromises()
}

function lastInspectCtrl(): { type: string; on: boolean } | null {
  const ws = MockWebSocket.instances[0]
  if (!ws) return null
  for (let i = ws.sent.length - 1; i >= 0; i--) {
    try {
      const msg = JSON.parse(ws.sent[i]) as { type?: string; on?: boolean }
      if (msg.type === 'inspect') return msg as { type: string; on: boolean }
    } catch {
      /* ignore */
    }
  }
  return null
}

describe('NovncPreviewPanel', () => {
  beforeEach(() => {
    MockWebSocket.reset()
    rfbMocks.reset()
    resizeObserverMocks.reset()
    apiMocks.sandboxVncWsUrl.mockClear()
    apiMocks.sandboxDesktop.mockReset().mockResolvedValue(browserStatus)
    apiMocks.setSandboxDesktopControl.mockReset().mockImplementation(async (_id: number, holder: string) => ({ ...browserStatus, mode: 'desktop', shellReady: true, holder }))
    vi.stubGlobal('WebSocket', MockWebSocket)
    vi.stubGlobal('ResizeObserver', resizeObserverMocks.MockResizeObserver)
  })

  afterEach(() => {
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  function setPreviewBoxSize(wrapper: ReturnType<typeof mountNovnc>, w: number, h: number) {
    // Scale tracks the preview viewport (definite box). Size the host too so
    // noVNC's screen and the pane stay in lockstep in this jsdom-less setup.
    for (const sel of ['.novnc-fs-viewport', '.novnc-canvas-host']) {
      const el = wrapper.find(sel).element as HTMLElement
      Object.defineProperty(el, 'clientWidth', { configurable: true, get: () => w })
      Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => h })
    }
  }

  it.each([false, true])('renders navigation icons in the noVNC toolbar (console=%s)', async (consoleMode) => {
    const wrapper = mountNovnc({ console: consoleMode })
    try {
      await flushPromises()
      const icons = wrapper.findAll('button > svg[data-icon]').map(icon => icon.attributes('data-icon'))
      expect(icons).toEqual(['arrow-left', 'arrow-right', 'refresh', 'copy', 'volume-off'])
    } finally {
      wrapper.unmount()
    }
  })

  it('holds clipboard text until the user submits and keeps the draft when the write fails', async () => {
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      await controlButton(wrapper).trigger('click')
      await flushPromises()
      const toggle = wrapper.get('[data-testid="novnc-clipboard-toggle"]')
      await toggle.trigger('click')
      await flushPromises()
      const modal = document.querySelector('[role="dialog"]')!
      const input = modal.querySelector('textarea')!
      const submit = [...modal.querySelectorAll('button')].find(el => el.textContent?.includes('粘贴到当前窗口'))!
      const ws = MockWebSocket.instances[0]
      const sent = () => ws.sent.map(frame => JSON.parse(frame)).filter(frame => frame.type === 'clipboard')
      const text = '  多行 🙂\n  const x = 1;'
      input.value = text
      input.dispatchEvent(new Event('input', { bubbles: true }))
      await nextTick()
      expect(sent()).toHaveLength(0)
      submit.click()
      expect(sent()).toEqual([{ type: 'clipboard', id: 1, text, paste: true, shift: false }])
      ws.onmessage?.({ data: JSON.stringify({ type: 'clipboard-result', id: 1, ok: false }) })
      await nextTick()
      expect(modal.textContent).toContain('无法写入沙箱剪贴板，请重试')
      expect(input.value).toBe(text)

      submit.click()
      modal.querySelector<HTMLButtonElement>('button[aria-label="关闭"]')!.click()
      await flushPromises()
      await toggle.trigger('click')
      await flushPromises()
      ws.onmessage?.({ data: JSON.stringify({ type: 'clipboard-result', id: 2, ok: false }) })
      await nextTick()
      const reopened = document.querySelector('[role="dialog"]')!
      expect(reopened.querySelector('textarea')?.value).toBe('')
      expect(reopened.textContent).not.toContain('无法写入沙箱剪贴板')
    } finally {
      wrapper.unmount()
    }
  })



  it('hides the toolbar clipboard when the server denies clipboard writes', async () => {
    MockWebSocket.holdServer = true
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      MockWebSocket.instances[0].onmessage?.({ data: JSON.stringify({ type: 'ready', clipboard: false }) })
      await nextTick()
      await controlButton(wrapper).trigger('click')
      expect(wrapper.find('[data-testid="novnc-clipboard-toggle"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })

  it('offers the terminal paste shortcut on the desktop image', async () => {
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: true })
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      await controlButton(wrapper).trigger('click')
      await flushPromises()
      await wrapper.get('[data-testid="novnc-clipboard-toggle"]').trigger('click')
      await flushPromises()
      const modal = document.querySelector('[role="dialog"]')!
      const input = modal.querySelector('textarea')!
      const terminalPaste = modal.querySelector<HTMLInputElement>('input[type="checkbox"]')!
      const submit = [...modal.querySelectorAll('button')].find(el => el.textContent?.includes('粘贴到当前窗口'))!
      input.value = 'terminal text'
      input.dispatchEvent(new Event('input', { bubbles: true }))
      expect(terminalPaste.checked).toBe(false)
      terminalPaste.click()
      await nextTick()
      submit.click()
      const sent = MockWebSocket.instances[0].sent.map(frame => JSON.parse(frame)).filter(frame => frame.type === 'clipboard')
      expect(sent).toEqual([{ type: 'clipboard', id: 1, text: 'terminal text', paste: true, shift: true }])
    } finally {
      wrapper.unmount()
    }
  })

  it('turns desktop sound on and off from the toolbar', async () => {
    const ctx = { currentTime: 0, resume: vi.fn(() => Promise.resolve()), close: vi.fn(() => Promise.resolve()) }
    vi.stubGlobal('AudioContext', vi.fn(function () {
      return ctx
    }))
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      const btn = wrapper.get('[data-testid="novnc-audio-toggle"]')
      expect(btn.attributes('aria-pressed')).toBe('false')
      const before = MockWebSocket.instances.length
      await btn.trigger('click')
      expect(MockWebSocket.instances.length).toBe(before)
      const ws = MockWebSocket.instances[0]!
      expect(JSON.parse(ws.sent.at(-1)!)).toEqual({ type: 'audio', viewer: 'test-view', id: 1, on: true })
      ws.onmessage?.({ data: JSON.stringify({ type: 'audio', viewer: 'test-view', id: 1, on: true }) })
      await nextTick()
      expect(wrapper.get('[data-testid="novnc-audio-toggle"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.find('[data-testid="novnc-audio-toggle"] svg[data-icon="volume"]').exists()).toBe(true)
      await wrapper.get('[data-testid="novnc-audio-toggle"]').trigger('click')
      expect(wrapper.get('[data-testid="novnc-audio-toggle"]').attributes('aria-pressed')).toBe('false')
      expect(JSON.parse(ws.sent.at(-1)!)).toEqual({ type: 'audio', viewer: 'test-view', id: 1, on: false })
      expect(ws.close).not.toHaveBeenCalled()
      expect(ctx.close).toHaveBeenCalled()
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('ignores another viewer’s same-ID rejection but reports the current viewer’s audio error', async () => {
    const close = vi.fn(() => Promise.resolve())
    vi.stubGlobal('AudioContext', vi.fn(function () { return { close } }))
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      const ws = MockWebSocket.instances[0]!
      const button = wrapper.get('[data-testid="novnc-audio-toggle"]')
      const reply = async (viewer: string, id: number, on: boolean) => {
        ws.onmessage?.({ data: JSON.stringify({ type: 'audio', viewer, id, on }) })
        await nextTick()
      }

      await button.trigger('click')
      await reply('test-view', 1, true)
      await reply('old-view', 1, false)
      expect(close).not.toHaveBeenCalled()
      expect(button.attributes('aria-pressed')).toBe('true')

      await button.trigger('click')
      await button.trigger('click')
      await reply('old-view', 2, false)
      expect(close).toHaveBeenCalledTimes(1)
      await reply('test-view', 2, false)
      expect(close).toHaveBeenCalledTimes(2)
      expect(button.attributes('aria-pressed')).toBe('false')
      expect(button.attributes('aria-label')).toContain('声音不可用')
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('sets aria-busy while connecting', async () => {
    const wrapper = mountNovnc()
    expect(wrapper.find('[aria-busy="true"]').exists()).toBe(true)
    await flushPromises()
    wrapper.unmount()
  })

  it('warns the preview may be stuck only after the advertised first-boot window', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    rfbMocks.holdConnect = true
    MockWebSocket.holdServer = true
    const wrapper = mountNovnc()
    try {
      await flushPromises()
      expect(wrapper.find('[data-testid="novnc-connecting-hint"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="novnc-preview-stuck"]').exists()).toBe(false)

      await vi.advanceTimersByTimeAsync(20_000)
      await flushPromises()
      expect(wrapper.find('[data-testid="novnc-preview-stuck"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="novnc-connecting-hint"]').text()).toContain('30')

      await vi.advanceTimersByTimeAsync(40_000)
      await flushPromises()
      const stuck = wrapper.find('[data-testid="novnc-preview-stuck"]')
      expect(stuck.exists()).toBe(true)
      expect(stuck.text()).toContain('可能卡死')
      expect(stuck.text()).toContain('重新连接')
      expect(wrapper.find('[data-testid="novnc-connecting-hint"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('connects preview mode and shows live toolbar without share-approval entry', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    expect(apiMocks.sandboxVncWsUrl).toHaveBeenCalledWith(1)
    expect(wrapper.text()).toMatch(/已连接|连接中/)
    expect(inspectButton(wrapper).exists()).toBe(true)
    expect(inspectButton(wrapper).text()).toContain('取点标注')
    expect(wrapper.find('[data-testid="novnc-share-approval"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('attaching shows the Agent screen as is; only a port change navigates it', async () => {
    const gotos = () =>
      MockWebSocket.instances.flatMap((ws) =>
        ws.sent
          .map((s) => JSON.parse(s) as { type?: string; action?: string; url?: string })
          .filter((m) => m.type === 'navigate' && m.action === 'goto')
          .map((m) => m.url),
      )
    const wrapper = mountNovnc({ targetPort: 8080 })
    await flushPromises()
    expect(gotos()).toEqual([])
    await wrapper.setProps({ targetPort: 3000 })
    await flushPromises()
    expect(gotos()).toEqual(['http://127.0.0.1:3000/'])
    expect(MockWebSocket.instances).toHaveLength(1)
    wrapper.unmount()
  })

  it('opens a requested url in a new desktop tab, holding it until the desktop is ready', async () => {
    const opens = () =>
      MockWebSocket.instances.flatMap((ws) =>
        ws.sent
          .map((s) => JSON.parse(s) as { type?: string; action?: string; url?: string })
          .filter((m) => m.type === 'navigate' && m.action === 'open')
          .map((m) => m.url),
      )
    const wrapper = mountNovnc({ console: true, openRequest: { url: 'http://127.0.0.1:5173/', seq: 1 } })
    await flushPromises()
    expect(opens()).toEqual(['http://127.0.0.1:5173/'])
    expect(wrapper.emitted('open-sent')).toHaveLength(1)
    await wrapper.setProps({ openRequest: { url: 'http://127.0.0.1:5173/', seq: 2 } })
    await flushPromises()
    expect(opens()).toEqual(['http://127.0.0.1:5173/', 'http://127.0.0.1:5173/'])
    wrapper.unmount()
  })

  it('switching to the port the desktop already shows does not navigate', async () => {
    MockWebSocket.readyUrl = 'http://127.0.0.1:8080/orders/7'
    const wrapper = mountNovnc({ targetPort: 5173 })
    await flushPromises()
    await wrapper.setProps({ targetPort: 8080 })
    await flushPromises()
    const gotos = MockWebSocket.instances[0].sent
      .map((s) => JSON.parse(s) as { type?: string; action?: string })
      .filter((m) => m.type === 'navigate' && m.action === 'goto')
    expect(gotos).toEqual([])
    wrapper.unmount()
  })

  it('starts watch-only; take over and return toggle remote input', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    const toggle = () => wrapper.get('[data-testid="novnc-control-toggle"]')
    expect(rfb.viewOnly).toBe(true)
    expect(toggle().text()).toBe('接管')
    expect(wrapper.find('[data-testid="novnc-watch-hint"]').exists()).toBe(true)

    await toggle().trigger('click')
    expect(rfb.viewOnly).toBe(false)
    expect(toggle().text()).toBe('交还')
    expect(toggle().attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="novnc-watch-hint"]').exists()).toBe(false)

    await toggle().trigger('click')
    expect(rfb.viewOnly).toBe(true)
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('releases held keys before returning to watch-only', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; keyReleases: boolean[] }
    const toggle = () => wrapper.get('[data-testid="novnc-control-toggle"]')
    await toggle().trigger('click')
    expect(rfb.keyReleases).toEqual([])

    await toggle().trigger('click')
    expect(rfb.keyReleases).toEqual([false])
    expect(rfb.viewOnly).toBe(true)
    wrapper.unmount()
  })

  it('releases held keys when focus leaves the remote screen', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { keyReleases: boolean[] }
    const host = wrapper.get('.novnc-canvas-host')
    await host.trigger('focusout')
    expect(rfb.keyReleases).toEqual([])

    await wrapper.get('[data-testid="novnc-control-toggle"]').trigger('click')
    await host.trigger('focusout')
    expect(rfb.keyReleases).toEqual([false])
    wrapper.unmount()
  })

  it('inspect lifts watch-only while armed, then restores it', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    await inspectButton(wrapper).trigger('click')
    expect(rfb.viewOnly).toBe(false)
    expect(wrapper.find('[data-testid="novnc-watch-hint"]').exists()).toBe(false)
    await inspectButton(wrapper).trigger('click')
    expect(rfb.viewOnly).toBe(true)
    wrapper.unmount()
  })

  it('reconnect drops take-over back to watch-only', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    await wrapper.get('[data-testid="novnc-control-toggle"]').trigger('click')
    await wrapper.setProps({ sandboxId: 2 })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    expect(rfb.viewOnly).toBe(true)
    expect(wrapper.get('[data-testid="novnc-control-toggle"]').text()).toBe('接管')
    wrapper.unmount()
  })

  it('console mode also offers take over', async () => {
    const wrapper = mountNovnc({ sandboxId: 42, console: true })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    expect(rfb.viewOnly).toBe(true)
    await wrapper.get('[data-testid="novnc-control-toggle"]').trigger('click')
    expect(rfb.viewOnly).toBe(false)
    wrapper.unmount()
  })

  it('clicking the watch-only screen takes over and swallows that gesture', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }
    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, SCREEN_GESTURE)
    expect(wrapper.get('[data-testid="novnc-watch-hint"]').text()).toBe(
      '仅观看 · 点击画面接管，本次点击不会操作页面',
    )

    clickScreen(screen)
    await nextTick()

    expect(seen).toEqual([])
    expect(rfb.viewOnly).toBe(false)
    expect(rfb.focusCount).toBe(1)
    expect(controlButton(wrapper).text()).toBe('交还')
    expect(controlButton(wrapper).attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="novnc-watch-hint"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('你正在操作这个页面，完成后点「交还」')

    seen.length = 0
    clickScreen(screen)
    expect(seen).toEqual(['mousedown', 'mousemove', 'mouseup', 'click'])
    expect(rfb.focusCount).toBe(1)
    wrapper.unmount()
  })

  it('right click and touch on a watch-only screen only take over', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }
    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, [...SCREEN_GESTURE, 'auxclick', 'contextmenu', 'touchstart', 'touchend'])

    clickScreen(screen, 2)
    await nextTick()
    expect(seen).toEqual([])
    expect(rfb.viewOnly).toBe(false)
    expect(controlButton(wrapper).text()).toBe('交还')

    wrapper.unmount()

    const again = mountNovnc()
    await flushPromises()
    const rfb2 = rfbMocks.last() as unknown as { viewOnly: boolean }
    const screen2 = screenStandIn(again)
    const touches = trackEvents(screen2, ['touchstart', 'touchmove', 'touchend', 'mousedown', 'click'])
    dispatchTouch(screen2, 'touchstart')
    dispatchTouch(screen2, 'touchmove')
    dispatchTouch(screen2, 'touchend')
    dispatchTouch(screen2, 'mousedown')
    dispatchTouch(screen2, 'click')
    await nextTick()
    expect(touches).toEqual([])
    expect(rfb2.viewOnly).toBe(false)
    expect(controlButton(again).text()).toBe('交还')

    touches.length = 0
    dispatchTouch(screen2, 'touchstart')
    dispatchTouch(screen2, 'touchend')
    expect(touches).toEqual(['touchstart', 'touchend'])
    again.unmount()
  })

  it('keydown and wheel while watch-only do not take over', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }
    const screen = screenStandIn(wrapper)
    screen.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 40 }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', bubbles: true, cancelable: true }))
    await nextTick()
    expect(rfb.viewOnly).toBe(true)
    expect(rfb.focusCount).toBe(0)
    expect(controlButton(wrapper).text()).toBe('接管')
    expect(wrapper.find('[data-testid="novnc-watch-hint"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('inspect clicks are not captured and do not rewrite take over', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    await inspectButton(wrapper).trigger('click')
    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, SCREEN_GESTURE)
    clickScreen(screen)
    await nextTick()
    expect(seen).toEqual(['mousedown', 'mousemove', 'mouseup', 'click'])
    expect(controlButton(wrapper).text()).toBe('接管')
    expect(controlButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(false)
    expect(rfb.viewOnly).toBe(false)

    await inspectButton(wrapper).trigger('click')
    expect(rfb.viewOnly).toBe(true)
    expect(controlButton(wrapper).text()).toBe('接管')
    wrapper.unmount()
  })

  it('browser image shows no desktop bar and reports no control', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    await controlButton(wrapper).trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="desktop-status-bar"]').exists()).toBe(false)
    expect(apiMocks.setSandboxDesktopControl).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('desktop image keeps the browser toolbar unless the panel is the 电脑 view', async () => {
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true })
    const browser = mountNovnc({ console: true })
    await flushPromises()
    expect(browser.find('[data-testid="desktop-status-bar"]').exists()).toBe(false)
    expect(browser.find('input[type="text"]').exists()).toBe(true)
    browser.unmount()

    const computer = mountNovnc({ console: true, computer: true })
    await flushPromises()
    expect(computer.find('[data-testid="desktop-status-bar"]').exists()).toBe(true)
    expect(computer.find('input[type="text"]').exists()).toBe(false)
    computer.unmount()
  })

  it('电脑 view never flashes the browser toolbar while the desktop status is pending', async () => {
    const desktopStatus = { ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true }
    let answer!: (value: typeof desktopStatus) => void
    apiMocks.sandboxDesktop.mockReturnValue(new Promise(resolve => { answer = resolve }))
    rfbMocks.holdConnect = true
    const wrapper = mountNovnc({ console: true, computer: true })
    await nextTick()
    expect(wrapper.find('[data-testid="novnc-computer-loading"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="desktop-status-bar"]').exists()).toBe(true)
    expect(wrapper.find('input[type="text"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="desktop-agent"]').exists()).toBe(false)

    answer(desktopStatus)
    await flushPromises()
    expect(wrapper.find('input[type="text"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="desktop-agent"]').text()).toBe('Agent 运行中')
    wrapper.unmount()
  })

  it('电脑 view falls back to the browser toolbar once the sandbox reports the browser image', async () => {
    const wrapper = mountNovnc({ console: true, computer: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="desktop-status-bar"]').exists()).toBe(false)
    expect(wrapper.find('input[type="text"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('电脑 view keeps the desktop shell while booting and falls back once the screen connects without a status', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    try {
      apiMocks.sandboxDesktop.mockRejectedValue(new Error('404'))
      rfbMocks.holdConnect = true
      const booting = mountNovnc({ console: true, computer: true })
      await flushPromises()
      vi.advanceTimersByTime(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 1))
      await flushPromises()
      expect(booting.find('[data-testid="desktop-status-bar"]').exists()).toBe(true)
      expect(booting.find('input[type="text"]').exists()).toBe(false)
      booting.unmount()

      rfbMocks.holdConnect = false
      const connected = mountNovnc({ console: true, computer: true })
      await flushPromises()
      expect(connected.find('[data-testid="desktop-status-bar"]').exists()).toBe(true)
      vi.advanceTimersByTime(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 1))
      await flushPromises()
      expect(connected.find('[data-testid="desktop-status-bar"]').exists()).toBe(false)
      expect(connected.find('input[type="text"]').exists()).toBe(true)
      connected.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('desktop image: status bar, take over reports holder=user with heartbeat, return and unmount hand back', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true })
    apiMocks.setSandboxDesktopControl.mockImplementation(async (_id: number, holder: string) => ({ ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true, holder }))
    const wrapper = mountNovnc({ computer: true })
    await flushPromises()
    expect(wrapper.get('[data-testid="desktop-status-bar"]').text()).toContain('电脑')
    expect(wrapper.get('[data-testid="desktop-holder"]').text()).toBe('Agent 控制中')
    expect(wrapper.get('[data-testid="desktop-agent"]').text()).toBe('Agent 运行中')
    expect(wrapper.find('[data-testid="desktop-takeover-hint"]').exists()).toBe(true)

    await controlButton(wrapper).trigger('click')
    await confirmTakeover()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'user', expect.any(String), undefined)
    expect(wrapper.get('[data-testid="desktop-holder"]').text()).toBe('你正在控制')
    expect(wrapper.find('[data-testid="desktop-takeover-tip"]').exists()).toBe(true)

    vi.advanceTimersByTime(10_000)
    await flushPromises()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenCalledTimes(2)

    await controlButton(wrapper).trigger('click')
    await flushPromises()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'agent', expect.any(String), undefined)
    vi.advanceTimersByTime(30_000)
    await flushPromises()
    expect(apiMocks.setSandboxDesktopControl.mock.calls.filter((c) => c[1] === 'user')).toHaveLength(2)

    await controlButton(wrapper).trigger('click')
    await confirmTakeover()
    wrapper.unmount()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'agent', expect.any(String), { keepalive: true })
    vi.useRealTimers()
  })

  it('desktop image: taking over while the Agent runs asks first; cancel keeps watch-only', async () => {
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true })
    const wrapper = mountNovnc({ computer: true })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }

    await controlButton(wrapper).trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')?.textContent).toContain('Agent 的鼠标和键盘操作会被拒绝')
    expect(rfb.viewOnly).toBe(true)
    ;(document.querySelector('[data-testid="desktop-takeover-cancel"]') as HTMLElement).click()
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')).toBeNull()
    expect(rfb.viewOnly).toBe(true)
    expect(apiMocks.setSandboxDesktopControl).not.toHaveBeenCalled()

    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, SCREEN_GESTURE)
    clickScreen(screen)
    await flushPromises()
    expect(seen).toEqual([])
    expect(rfb.viewOnly).toBe(true)
    await confirmTakeover()
    expect(rfb.viewOnly).toBe(false)
    expect(rfb.focusCount).toBe(1)
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'user', expect.any(String), undefined)

    await controlButton(wrapper).trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')).toBeNull()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'agent', expect.any(String), undefined)
    wrapper.unmount()
  })

  it('desktop image: an idle Agent is taken over without asking', async () => {
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: true, agentActive: false })
    const wrapper = mountNovnc({ computer: true })
    await flushPromises()
    await controlButton(wrapper).trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')).toBeNull()
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'user', expect.any(String), undefined)
    wrapper.unmount()
  })

  it('checks the current turn before taking over from a cached idle desktop', async () => {
    const active = { ...browserStatus, mode: 'desktop', shellReady: true, agentActive: true }
    apiMocks.sandboxDesktop.mockResolvedValueOnce({ ...active, agentActive: false })
    let reportActive!: (value: typeof active) => void
    apiMocks.sandboxDesktop.mockReturnValueOnce(new Promise(resolve => { reportActive = resolve }))
    const wrapper = mountNovnc({ computer: true })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    clickScreen(screenStandIn(wrapper))
    await controlButton(wrapper).trigger('click')
    expect(rfb.viewOnly).toBe(true)
    expect(apiMocks.sandboxDesktop).toHaveBeenCalledTimes(2)
    reportActive(active)
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')).not.toBeNull()
    expect(apiMocks.setSandboxDesktopControl).not.toHaveBeenCalled()
    await wrapper.setProps({ sandboxId: 2 })
    await flushPromises()
    expect(document.querySelector('[data-testid="desktop-takeover-confirm"]')).toBeNull()
    expect(apiMocks.setSandboxDesktopControl).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('desktop image: hiding the page returns control', async () => {
    apiMocks.sandboxDesktop.mockResolvedValue({ ...browserStatus, mode: 'desktop', shellReady: false })
    const wrapper = mountNovnc({ computer: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="desktop-starting"]').exists()).toBe(true)
    await controlButton(wrapper).trigger('click')
    await flushPromises()
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' })
    expect(controlButton(wrapper).text()).toBe('接管')
    expect(apiMocks.setSandboxDesktopControl).toHaveBeenLastCalledWith(1, 'agent', expect.any(String), undefined)
    window.dispatchEvent(new Event('pagehide'))
    wrapper.unmount()
  })

  it('cancelling inspect keeps a take over that was already on', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean }
    await controlButton(wrapper).trigger('click')
    await inspectButton(wrapper).trigger('click')
    const screen = screenStandIn(wrapper)
    clickScreen(screen)
    await inspectButton(wrapper).trigger('click')
    expect(controlButton(wrapper).text()).toBe('交还')
    expect(rfb.viewOnly).toBe(false)
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('does not take over when the screen is clicked before the session is live', async () => {
    MockWebSocket.failWith = 'down'
    const wrapper = mountNovnc()
    await flushPromises()
    const toggle = controlButton(wrapper)
    expect(toggle.text()).toBe('接管')
    expect(toggle.attributes('disabled')).toBeDefined()
    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, SCREEN_GESTURE)
    clickScreen(screen)
    await nextTick()
    expect(seen).toEqual(['mousedown', 'mousemove', 'mouseup', 'click'])
    expect(toggle.text()).toBe('接管')
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('reconnect clears take over so the next screen click is swallowed again', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const screen = screenStandIn(wrapper)
    clickScreen(screen)
    await nextTick()
    expect(controlButton(wrapper).text()).toBe('交还')

    await wrapper.setProps({ sandboxId: 2 })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }
    expect(rfb.viewOnly).toBe(true)
    expect(controlButton(wrapper).text()).toBe('接管')
    expect(wrapper.find('[data-testid="novnc-control-frame"]').exists()).toBe(false)

    const screen2 = screenStandIn(wrapper)
    const seen = trackEvents(screen2, SCREEN_GESTURE)
    clickScreen(screen2)
    await nextTick()
    expect(seen).toEqual([])
    expect(rfb.viewOnly).toBe(false)
    expect(rfb.focusCount).toBe(1)
    expect(controlButton(wrapper).text()).toBe('交还')
    wrapper.unmount()
  })

  it('console mode screen click takes over without sending that gesture', async () => {
    const wrapper = mountNovnc({ sandboxId: 42, console: true })
    await flushPromises()
    const rfb = rfbMocks.last() as unknown as { viewOnly: boolean; focusCount: number }
    const screen = screenStandIn(wrapper)
    const seen = trackEvents(screen, SCREEN_GESTURE)
    clickScreen(screen)
    await nextTick()
    expect(seen).toEqual([])
    expect(rfb.viewOnly).toBe(false)
    expect(rfb.focusCount).toBe(1)
    expect(controlButton(wrapper).text()).toBe('交还')
    seen.length = 0
    clickScreen(screen)
    expect(seen).toEqual(['mousedown', 'mousemove', 'mouseup', 'click'])
    wrapper.unmount()
  })

  it('shows the english watch-only hint', async () => {
    const wrapper = mountNovnc({}, 'en')
    await flushPromises()
    expect(wrapper.get('[data-testid="novnc-watch-hint"]').text()).toBe(
      'Watching only · Click the screen to take over. This click will not affect the page.',
    )
    wrapper.unmount()
  })

  it('renders console mode address bar', async () => {
    const wrapper = mountNovnc({ sandboxId: 42, console: true })
    await flushPromises()
    expect(apiMocks.sandboxVncWsUrl).toHaveBeenCalledWith(42)
    expect(wrapper.find('form').exists()).toBe(true)
    expect(inspectButton(wrapper).exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows inspect on console noVNC when inspectable', async () => {
    const wrapper = mountNovnc({
      sandboxId: 42,
      console: true,
      inspectable: true,
    })
    await flushPromises()
    expect(inspectButton(wrapper).exists()).toBe(true)
    expect(inspectButton(wrapper).text()).toContain('取点标注')
    wrapper.unmount()
  })

  it('uses platform WS only and never mentions websockify/6080 (g4.2)', async () => {
    const preview = mountNovnc()
    await flushPromises()
    expect(apiMocks.sandboxVncWsUrl).toHaveBeenCalledWith(1)
    expect(preview.html()).not.toMatch(/6080|websockify/i)
    preview.unmount()

    const consoleWrap = mountNovnc({ sandboxId: 42, console: true })
    await flushPromises()
    expect(apiMocks.sandboxVncWsUrl).toHaveBeenCalledWith(42)
    expect(consoleWrap.html()).not.toMatch(/6080|websockify/i)
    consoleWrap.unmount()
  })

  it('toggles inspect label to 取消标注; second click sends on:false', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const btn = inspectButton(wrapper)
    expect(btn.attributes('aria-pressed')).toBe('false')
    expect(btn.text()).toContain('取点标注')
    expect(wrapper.text()).not.toContain('取消标注')

    await btn.trigger('click')
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('true')
    expect(btn.text()).toContain('取消标注')
    expect(btn.text()).not.toContain('取点标注')
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: true })

    await btn.trigger('click')
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('false')
    expect(btn.text()).toContain('取点标注')
    expect(wrapper.text()).not.toContain('取消标注')
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: false })
    wrapper.unmount()
  })

  it('Esc while inspecting clears pressed state but keeps staged pick', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]
    expect(ws).toBeTruthy()

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('true')

    ws!.onmessage?.({
      data: JSON.stringify({
        type: 'picked',
        pick: { selector: '#x', tagName: 'div', outerHTML: '<div id="x"></div>' },
      }),
    })
    await flushPromises()
    // pick auto-exits inspect; re-enter then Esc must keep staged
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.text()).toContain('#x')

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('true')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.text()).toContain('#x')
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: false })
    wrapper.unmount()
  })

  it('remote inspect-canceled clears button without clearing staged pick', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    ws.onmessage?.({
      data: JSON.stringify({
        type: 'picked',
        pick: { selector: '#keep', tagName: 'span', outerHTML: '<span id="keep"></span>' },
      }),
    })
    await flushPromises()
    expect(wrapper.text()).toContain('#keep')

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    const beforeLen = ws.sent.length
    ws.onmessage?.({ data: JSON.stringify({ type: 'inspect-canceled' }) })
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.text()).toContain('#keep')
    expect(wrapper.find('[data-testid="novnc-inline-tip"]').exists()).toBe(false)
    // Overlay.inspectModeCanceled does not leave searchForNode; echo on:false.
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: false })
    expect(ws.sent.slice(beforeLen).some((s) => s.includes('"on":false'))).toBe(true)
    wrapper.unmount()
  })

  it('after remote cancel, toolbar click can turn inspect on then off again', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!
    const btn = inspectButton(wrapper)

    await btn.trigger('click')
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('true')

    ws.onmessage?.({ data: JSON.stringify({ type: 'inspect-canceled' }) })
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('false')
    expect(btn.text()).toContain('取点标注')

    await btn.trigger('click')
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('true')
    expect(btn.text()).toContain('取消标注')
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: true })

    await btn.trigger('click')
    await flushPromises()
    expect(btn.attributes('aria-pressed')).toBe('false')
    expect(btn.text()).toContain('取点标注')
    expect(lastInspectCtrl()).toEqual({ type: 'inspect', on: false })
    wrapper.unmount()
  })



  it('not-ready clears sticky inspect and shows Demo intercept tip (g3.1/S2)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('true')

    ws.onmessage?.({ data: JSON.stringify({ type: 'not-ready' }) })
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    const tip = wrapper.find('[data-testid="novnc-inline-tip"]')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('窗口未就绪，无法可靠取点')
    expect(wrapper.find('[data-testid="novnc-pick-result"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('inspect-off-failed shows a tip after cancel', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!

    await inspectButton(wrapper).trigger('click')
    await inspectButton(wrapper).trigger('click')
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')

    ws.onmessage?.({ data: JSON.stringify({ type: 'inspect-off-failed' }) })
    await flushPromises()
    const tip = wrapper.find('[data-testid="novnc-inline-tip"]')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('页面可能仍在取点模式')
    wrapper.unmount()
  })

  it('describe-failed shows tip, clears sticky, no pick result (g3.2/S3)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('true')

    ws.onmessage?.({ data: JSON.stringify({ type: 'describe-failed' }) })
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    const tip = wrapper.find('[data-testid="novnc-inline-tip"]')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('未能识别该元素，请重试')
    expect(wrapper.find('[data-testid="novnc-pick-result"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('picked result bar shows selector and url then exits inspect (g3.3/S1)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!

    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    ws.onmessage?.({
      data: JSON.stringify({
        type: 'picked',
        pick: {
          selector: 'textarea#msg',
          tagName: 'textarea',
          outerHTML: '<textarea id="msg"></textarea>',
          url: 'http://127.0.0.1:8080/',
        },
      }),
    })
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="novnc-inline-tip"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="novnc-pick-selector"]').text()).toBe('textarea#msg')
    expect(wrapper.find('[data-testid="novnc-pick-url"]').text()).toBe('http://127.0.0.1:8080/')
    expect(wrapper.text()).toContain('selector')
    expect(wrapper.text()).toContain('url')
    wrapper.unmount()
  })

  it('Esc while inspecting does not show failure tip (S3 cancel path)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    await inspectButton(wrapper).trigger('click')
    await flushPromises()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(inspectButton(wrapper).attributes('aria-pressed')).toBe('false')
    expect(wrapper.find('[data-testid="novnc-inline-tip"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('restoreViewport reasserts scaleViewport after host size 0→positive (g2.1/g2.2 hide→show)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last()
    expect(rfb).toBeTruthy()
    expect(resizeObserverMocks.callbacks.length).toBeGreaterThan(0)

    // Simulate v-show hide: viewport collapses to 0×0 (noVNC would autoscale to 0).
    setPreviewBoxSize(wrapper, 0, 0)
    resizeObserverMocks.trigger()
    await flushPromises()

    const setsBefore = rfb!.scaleViewportSets.length

    // Simulate tab return: viewport lays out again → restore must reassert scaleViewport.
    setPreviewBoxSize(wrapper, 800, 600)
    resizeObserverMocks.trigger()
    await flushPromises()

    expect(rfb!.scaleViewportSets.length).toBeGreaterThan(setsBefore)
    expect(rfb!.scaleViewportSets[rfb!.scaleViewportSets.length - 1]).toBe(true)
    // Must not teardown/reconnect on a live session.
    expect(MockWebSocket.instances.length).toBe(1)
    expect(wrapper.find('[data-testid="novnc-inspect-toggle"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('dead socket after hide surfaces closed/reconnect UI instead of silent black (g2.2)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const ws = MockWebSocket.instances[0]!
    expect(wrapper.text()).toMatch(/已连接|连接中/)

    setPreviewBoxSize(wrapper, 0, 0)
    resizeObserverMocks.trigger()
    await flushPromises()

    // Session dies while hidden (WS closed); readyState no longer OPEN.
    ws.readyState = 3 // CLOSED
    setPreviewBoxSize(wrapper, 800, 600)
    resizeObserverMocks.trigger()
    await flushPromises()

    expect(wrapper.find('[data-testid="novnc-closed-msg"]').text()).toContain('连接已断开')
    expect(wrapper.find('[data-testid="novnc-closed-msg"]').text()).toContain('正在重新连接')
    // Toolbar controls remain usable (g2.3).
    expect(inspectButton(wrapper).exists()).toBe(true)
    wrapper.unmount()
  })

  describe('auto reconnect', () => {
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    })
    afterEach(() => {
      vi.useRealTimers()
      setVisibility('visible')
    })

    function setVisibility(v: 'visible' | 'hidden') {
      Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => v })
    }

    function serverClose(ws: MockWebSocket, reason: string) {
      ws.onmessage?.({ data: JSON.stringify({ type: 'closed', reason }) })
    }

    const idleDesktop = { ...browserStatus, mode: 'desktop', shellReady: true }
    const audio = '[data-testid="novnc-audio-toggle"]'

    async function controlledScreen() {
      const close = vi.fn(() => Promise.resolve())
      vi.stubGlobal('AudioContext', vi.fn(function () { return { close } }))
      apiMocks.sandboxDesktop.mockResolvedValue(idleDesktop)
      const wrapper = mountNovnc({ computer: true })
      await flushPromises()
      await controlButton(wrapper).trigger('click')
      await flushPromises()
      expect(controlButton(wrapper).text()).toBe('交还')
      await wrapper.get(audio).trigger('click')
      const ws = MockWebSocket.instances[0]!
      ws.onmessage?.({ data: JSON.stringify({ type: 'audio', viewer: 'test-view', id: 1, on: true }) })
      await flushPromises()
      expect(wrapper.get(audio).attributes('aria-pressed')).toBe('true')
      return { wrapper, ws, close }
    }

    function expectSingleRelease(keepalive = false) {
      const calls = apiMocks.setSandboxDesktopControl.mock.calls
      expect(calls).toHaveLength(2)
      expect(calls[0]).toEqual([1, 'user', expect.any(String), undefined])
      expect(calls[1]).toEqual([1, 'agent', calls[0]![2], keepalive ? { keepalive: true } : undefined])
    }

    it.each(['gateway', 'shutdown', 'error'])('returns control and stops both media after %s', async (reason) => {
      const { wrapper, ws, close } = await controlledScreen()
      try {
        if (reason === 'error') ws.onmessage?.({ data: JSON.stringify({ type: 'error', message: 'ended' }) })
        else serverClose(ws, reason)
        ws.onclose?.()
        const polls = apiMocks.sandboxDesktop.mock.calls.length
        await vi.advanceTimersByTimeAsync(31_000)
        expectSingleRelease()
        expect(apiMocks.sandboxDesktop).toHaveBeenCalledTimes(polls)
        expect(MockWebSocket.instances).toHaveLength(1)
        expect(ws.close).toHaveBeenCalled()
        expect(close).toHaveBeenCalledTimes(1)
        expect(wrapper.find(audio).exists()).toBe(false)
        expect(wrapper.get('[data-testid="desktop-holder"]').text()).toBe(reason === 'error' ? '错误' : '已断开')
        expect(wrapper.find('[data-testid="desktop-agent"]').exists()).toBe(false)
        window.dispatchEvent(new Event('pagehide'))
        window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
        expect(MockWebSocket.instances).toHaveLength(1)
        await wrapper.get('[data-testid="novnc-reconnect"]').trigger('click')
        await flushPromises()
        expect(MockWebSocket.instances).toHaveLength(2)
        expect(wrapper.get(audio).attributes('aria-pressed')).toBe('false')
        expect(controlButton(wrapper).text()).toBe('接管')
      } finally {
        wrapper.unmount()
      }
      expectSingleRelease()
    })

    it('closes both media on pagehide and restores a muted read-only session', async () => {
      const { wrapper, ws, close } = await controlledScreen()
      try {
        window.dispatchEvent(Object.assign(new Event('pagehide'), { persisted: true }))
        expect(ws.close).toHaveBeenCalledTimes(1)
        expect(close).toHaveBeenCalledTimes(1)
        await vi.advanceTimersByTimeAsync(31_000)
        expectSingleRelease(true)
        window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
        await flushPromises()
        ws.onmessage?.({ data: JSON.stringify({ type: 'error', message: 'late' }) })
        ws.onclose?.()
        expect(MockWebSocket.instances).toHaveLength(2)
        expect(controlButton(wrapper).text()).toBe('接管')
        expect(wrapper.get(audio).attributes('aria-pressed')).toBe('false')
        expectSingleRelease(true)
      } finally {
        wrapper.unmount()
      }
    })

    it('keeps media playing while an ordinary tab switch returns control', async () => {
      const { wrapper, ws, close } = await controlledScreen()
      try {
        for (const state of ['hidden', 'visible'] as const) {
          setVisibility(state)
          document.dispatchEvent(new Event('visibilitychange'))
        }
        await vi.advanceTimersByTimeAsync(31_000)
        expectSingleRelease()
        expect(ws.close).not.toHaveBeenCalled()
        expect(close).not.toHaveBeenCalled()
        expect(wrapper.get(audio).attributes('aria-pressed')).toBe('true')
      } finally {
        wrapper.unmount()
      }
    })

    it('ignores a pending takeover and never releases another client on re-entry', async () => {
      apiMocks.sandboxDesktop.mockResolvedValue({ ...idleDesktop, holder: 'user' })
      const wrapper = mountNovnc({ computer: true })
      try {
        await flushPromises()
        let finish!: (status: typeof idleDesktop) => void
        apiMocks.sandboxDesktop.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
        await controlButton(wrapper).trigger('click')
        serverClose(MockWebSocket.instances[0]!, 'gateway')
        await nextTick()
        await wrapper.get('[data-testid="novnc-reconnect"]').trigger('click')
        await flushPromises()
        finish(idleDesktop)
        await vi.advanceTimersByTimeAsync(31_000)
        expect(controlButton(wrapper).text()).toBe('接管')
        expect(apiMocks.setSandboxDesktopControl).not.toHaveBeenCalled()
      } finally {
        wrapper.unmount()
      }
    })

    it('closed idle shows a localized reason and reconnects with a fresh socket', async () => {
      const wrapper = mountNovnc()
      await flushPromises()
      serverClose(MockWebSocket.instances[0]!, 'idle')
      await flushPromises()
      const msg = wrapper.find('[data-testid="novnc-closed-msg"]').text()
      expect(msg).toContain('长时间无操作已断开')
      expect(msg).not.toMatch(/\bidle\b/)
      expect(wrapper.find('[data-testid="novnc-status"]').text()).toBe('重连中…')
      expect(wrapper.find('[data-testid="novnc-reconnect"]').exists()).toBe(false)

      await vi.advanceTimersByTimeAsync(1000)
      await flushPromises()
      expect(MockWebSocket.instances).toHaveLength(2)
      expect(wrapper.find('[data-testid="novnc-status"]').text()).toBe('已连接')
      wrapper.unmount()
    })

    it('waits for the tab to become visible before reconnecting', async () => {
      const wrapper = mountNovnc()
      await flushPromises()
      setVisibility('hidden')
      serverClose(MockWebSocket.instances[0]!, 'idle')
      await vi.advanceTimersByTimeAsync(60_000)
      expect(MockWebSocket.instances).toHaveLength(1)

      setVisibility('visible')
      document.dispatchEvent(new Event('visibilitychange'))
      await flushPromises()
      expect(MockWebSocket.instances).toHaveLength(2)
      wrapper.unmount()
    })

    it('superseded does not reconnect and keeps the manual button', async () => {
      const wrapper = mountNovnc()
      await flushPromises()
      serverClose(MockWebSocket.instances[0]!, 'superseded')
      await flushPromises()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(MockWebSocket.instances).toHaveLength(1)
      expect(wrapper.find('[data-testid="novnc-closed-msg"]').text()).toContain('已在其他窗口打开')
      expect(wrapper.find('[data-testid="novnc-reconnect"]').exists()).toBe(true)
      wrapper.unmount()
    })

    it('gives up after the retry budget and shows the manual button', async () => {
      const wrapper = mountNovnc()
      await flushPromises()
      MockWebSocket.failWith = 'sandbox gone'
      serverClose(MockWebSocket.instances[0]!, 'idle')
      for (let i = 0; i < 8; i++) await vi.advanceTimersByTimeAsync(30_000)
      expect(MockWebSocket.instances.length).toBe(1 + 6)
      expect(wrapper.find('[data-testid="novnc-reconnect"]').exists()).toBe(true)
      wrapper.unmount()
    })

    it('sends ping heartbeats only while live and visible', async () => {
      const wrapper = mountNovnc()
      await flushPromises()
      const ws = MockWebSocket.instances[0]!
      const pings = () => ws.sent.filter((d) => d === JSON.stringify({ type: 'ping' })).length

      await vi.advanceTimersByTimeAsync(60_000)
      expect(pings()).toBe(1)
      setVisibility('hidden')
      await vi.advanceTimersByTimeAsync(120_000)
      expect(pings()).toBe(1)
      wrapper.unmount()
    })
  })

  it('document visibility restore reasserts scaleViewport without reconnect (g2.2)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last()!
    setPreviewBoxSize(wrapper, 640, 480)
    const setsBefore = rfb.scaleViewportSets.length

    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => 'visible',
    })
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()

    expect(rfb.scaleViewportSets.length).toBeGreaterThan(setsBefore)
    expect(rfb.scaleViewportSets[rfb.scaleViewportSets.length - 1]).toBe(true)
    expect(MockWebSocket.instances.length).toBe(1)
    wrapper.unmount()
  })

  it('reasserts scaleViewport when a small positive viewport grows, without a new socket (g1.2/g2.1)', async () => {
    const wrapper = mountNovnc()
    await flushPromises()
    const rfb = rfbMocks.last()
    expect(rfb).toBeTruthy()
    expect(resizeObserverMocks.callbacks.length).toBeGreaterThan(0)
    const socketsBefore = MockWebSocket.instances.length

    // Connection-time box is already positive (screenshot failure: ~538×302), not 0×0.
    setPreviewBoxSize(wrapper, 538, 302)
    resizeObserverMocks.trigger()
    await flushPromises()
    const setsAfterSmall = rfb!.scaleViewportSets.length
    expect(setsAfterSmall).toBeGreaterThan(0)
    expect(rfb!.scaleViewportSets[setsAfterSmall - 1]).toBe(true)

    // Same session, pane grows to the full preview area. Must fit again.
    setPreviewBoxSize(wrapper, 1932, 1279)
    resizeObserverMocks.trigger()
    await flushPromises()

    expect(rfb!.scaleViewportSets.length).toBeGreaterThan(setsAfterSmall)
    expect(rfb!.scaleViewportSets[rfb!.scaleViewportSets.length - 1]).toBe(true)
    expect(rfb!.resizeSession).toBe(false)
    expect(MockWebSocket.instances.length).toBe(socketsBefore)
    wrapper.unmount()
  })
})
