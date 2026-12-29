// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { Terminal } from '@xterm/xterm'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import SandboxStageSurface from './SandboxStageSurface.vue'
import SandboxLogPanel from './SandboxLogPanel.vue'
import { api } from '@plugins/sandbox/web/contracts/client'

const written = vi.hoisted(() => ({ lines: [] as string[] }))

vi.mock('@plugins/sandbox/web/contracts/client', () => ({
  api: {
    sandboxIdeUrl: (id: number, dir?: string) => `about:blank#ide-${id}${dir ?? ""}`,
    sandboxTerminalWsUrl: (id: number, sessionId: string, projectId?: string) =>
      `ws://test.local/sandboxes/${id}/terminal?sessionId=${sessionId}&projectId=${projectId ?? ''}`,
    sandboxLog: vi.fn(async () => ({ content: '', live: true, found: true })),
  },
}))
vi.mock('@xterm/xterm', () => {
  class Terminal {
    cols = 80
    rows = 24
    loadAddon() {}
    open() {}
    write(data: string) {
      written.lines.push(String(data))
    }
    dispose() {}
    onData() {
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

class FakeSocket {
  static all: FakeSocket[] = []
  static OPEN = 1
  readyState = 0
  binaryType = ''
  onopen: (() => void) | null = null
  onmessage: ((ev: { data: unknown }) => void) | null = null
  onclose: (() => void) | null = null
  constructor(public url: string) {
    FakeSocket.all.push(this)
  }
  send() {}
  close() {
    this.readyState = 3
    this.onclose?.()
  }
  drop() {
    this.readyState = 3
    this.onclose?.()
  }
}

function i18n() {
  return createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })
}

function mountSurface(props: Record<string, unknown>) {
  return mount(SandboxStageSurface, {
    props: { kind: 'ide', active: true, ...props },
    global: { plugins: [i18n()], stubs: { HardLoadLayer: true, SandboxLogPanel: true } },
  })
}

describe('SandboxStageSurface', () => {
  beforeEach(() => {
    FakeSocket.all = []
    written.lines = []
    vi.stubGlobal('WebSocket', FakeSocket)
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  it('keeps log content on a failed refresh only for the same sandbox', async () => {
    const log = { content: 'sandbox 1 output', found: true, live: true }
    const error = Object.assign(new Error('read failed'), { status: 502, code: 'sandbox_log_unavailable' })
    vi.mocked(api.sandboxLog).mockResolvedValueOnce(log).mockRejectedValueOnce(error).mockRejectedValueOnce(error)
    const wrapper = mountSurface({ kind: 'log', sandboxId: 1 })
    try {
      await flushPromises()
      const panel = wrapper.getComponent(SandboxLogPanel)
      expect(panel.props('sbxLog')).toEqual(log)
      panel.vm.$emit('refresh')
      await flushPromises()
      expect(panel.props('failure')).toBe('read failed')
      expect(panel.props('sbxLog')).toEqual(log)

      await wrapper.setProps({ sandboxId: 2 })
      await flushPromises()
      expect(panel.props('failure')).toBe('read failed')
      expect(panel.props('sbxLog')).toBeNull()
    } finally {
      wrapper.unmount()
    }
  })

  it('reports a dropped terminal socket and retries the same sandbox after 5, 10 and 20 seconds', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    await flushPromises()
    expect(FakeSocket.all).toHaveLength(1)
    FakeSocket.all[0]!.drop()
    expect(wrapper.emitted('lost')).toHaveLength(1)
    expect(written.lines.join('')).toContain(catalogText(pages, 'pages.sandboxStage.terminalReconnecting'))
    await vi.advanceTimersByTimeAsync(4_900)
    expect(FakeSocket.all).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(100)
    expect(FakeSocket.all).toHaveLength(2)
    expect(FakeSocket.all[1]!.url).toContain('/sandboxes/4/')

    FakeSocket.all[1]!.drop()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(FakeSocket.all).toHaveLength(3)
    FakeSocket.all[2]!.drop()
    await vi.advanceTimersByTimeAsync(20_000)
    expect(FakeSocket.all).toHaveLength(4)
    FakeSocket.all[3]!.drop()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeSocket.all).toHaveLength(4)
    expect(written.lines.at(-1)).toContain(catalogText(pages, 'pages.sandboxConsole.disconnected'))
    expect(wrapper.emitted('lost')).toHaveLength(4)
    wrapper.unmount()
  })

  it('reconnects in the same chat and never reuses a PTY across checkouts in one sandbox', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 }, sessionId: 'first' })
    await flushPromises()
    expect(FakeSocket.all[0]!.url).toContain('sessionId=first')
    FakeSocket.all[0]!.drop()
    await vi.advanceTimersByTimeAsync(5_000)
    expect(FakeSocket.all[1]!.url).toBe(FakeSocket.all[0]!.url)
    await wrapper.setProps({ active: false, sessionId: 'second' })
    expect(FakeSocket.all[1]!.readyState).toBe(3)
    await wrapper.setProps({ active: true })
    await flushPromises()
    expect(FakeSocket.all[2]!.url).toContain('sessionId=second')
    FakeSocket.all[2]!.drop()
    await wrapper.setProps({ sessionId: 'third' })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(FakeSocket.all).toHaveLength(4)
    expect(FakeSocket.all[3]!.url).toContain('sessionId=third')
    wrapper.unmount()
  })

  it('only preserves an existing terminal through an unknown probe of the same binding', async () => {
    const unknown = { id: 4, kind: 'unknown' as const }
    const wrapper = mountSurface({ kind: 'terminal', sandboxUnavailable: unknown })
    try {
      await flushPromises()
      expect(FakeSocket.all).toHaveLength(0)
      await wrapper.setProps({ sandbox: { id: 4 }, sandboxUnavailable: undefined })
      await flushPromises()
      const socket = FakeSocket.all[0]!
      await wrapper.setProps({ sandbox: null, sandboxUnavailable: unknown })
      expect(socket.readyState).not.toBe(3)
      await wrapper.setProps({ sandboxUnavailable: { id: 5, kind: 'unknown' } })
      expect(socket.readyState).toBe(3)
      expect(FakeSocket.all).toHaveLength(1)
      await wrapper.setProps({ sandbox: { id: 5 }, sandboxUnavailable: undefined })
      await flushPromises()
      await wrapper.setProps({ sandbox: null })
      expect(FakeSocket.all[1]!.readyState).toBe(3)
    } finally { wrapper.unmount() }
  })

  it('does not shorten a pending retry if the sandbox recovers before the delay expires', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    try {
      await flushPromises()
      FakeSocket.all[0]!.drop()
      await wrapper.setProps({ sandbox: null, sandboxUnavailable: { id: 4, kind: 'unknown' } })
      await vi.advanceTimersByTimeAsync(4_000)
      await wrapper.setProps({ sandbox: { id: 4 }, sandboxUnavailable: undefined })
      await flushPromises()
      expect(FakeSocket.all).toHaveLength(1)
      await vi.advanceTimersByTimeAsync(1_000)
      expect(FakeSocket.all).toHaveLength(2)
    } finally { wrapper.unmount() }
  })

  it('keeps scrollback and the retry budget while a dropped socket waits for a running probe', async () => {
    const dispose = vi.spyOn(Terminal.prototype, 'dispose')
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    try {
      await flushPromises()
      await wrapper.setProps({ sandbox: null, sandboxUnavailable: { id: 4, kind: 'unknown' } })
      FakeSocket.all[0]!.drop()
      await vi.advanceTimersByTimeAsync(10_000)
      expect(FakeSocket.all).toHaveLength(1)
      expect(dispose).not.toHaveBeenCalled()
      await wrapper.setProps({ sandbox: { id: 4 }, sandboxUnavailable: undefined })
      await flushPromises()
      expect(FakeSocket.all).toHaveLength(2)
      expect(dispose).not.toHaveBeenCalled()
      FakeSocket.all[1]!.drop()
      await vi.advanceTimersByTimeAsync(9_999)
      expect(FakeSocket.all).toHaveLength(2)
      await vi.advanceTimersByTimeAsync(1)
      expect(FakeSocket.all).toHaveLength(3)
    } finally {
      wrapper.unmount()
      dispose.mockRestore()
    }
  })

  it('drops a deferred terminal retry when the project changes during an unknown probe', async () => {
    const dispose = vi.spyOn(Terminal.prototype, 'dispose')
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 }, projectId: 'first' })
    try {
      await flushPromises()
      expect(FakeSocket.all[0]!.url).toContain('projectId=first')
      await wrapper.setProps({ sandbox: null, sandboxUnavailable: { id: 4, kind: 'unknown' } })
      FakeSocket.all[0]!.drop()
      await vi.advanceTimersByTimeAsync(5_000)
      await wrapper.setProps({ projectId: 'second' })
      await flushPromises()
      expect(FakeSocket.all).toHaveLength(1)
      expect(dispose).toHaveBeenCalledTimes(1)
      await wrapper.setProps({ sandbox: { id: 4 }, sandboxUnavailable: undefined })
      await flushPromises()
      expect(FakeSocket.all).toHaveLength(2)
      expect(FakeSocket.all[1]!.url).toContain('projectId=second')
    } finally {
      wrapper.unmount()
      dispose.mockRestore()
    }
  })

  it('connects to a new sandbox id at once and drops the pending retry', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    await flushPromises()
    FakeSocket.all[0]!.drop()
    await wrapper.setProps({ sandbox: { id: 5 } })
    await flushPromises()
    expect(FakeSocket.all.at(-1)!.url).toContain('/sandboxes/5/')
    const count = FakeSocket.all.length
    await vi.advanceTimersByTimeAsync(30_000)
    expect(FakeSocket.all).toHaveLength(count)
    wrapper.unmount()
  })

  it('ends a cached page PTY and cancels retries until the terminal is shown again', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    await flushPromises()
    const restore = () => window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    window.dispatchEvent(new Event('pagehide'))
    expect(FakeSocket.all[0]!.readyState).toBe(3)
    expect(wrapper.emitted('lost')).toBeUndefined()
    restore()
    expect(FakeSocket.all).toHaveLength(2)
    FakeSocket.all[1]!.drop()
    window.dispatchEvent(new Event('pagehide'))
    await vi.advanceTimersByTimeAsync(35_000)
    expect(FakeSocket.all).toHaveLength(2)
    await wrapper.setProps({ active: false, sandbox: { id: 5 } })
    restore()
    expect(FakeSocket.all).toHaveLength(2)
    await wrapper.setProps({ active: true })
    await flushPromises()
    expect(FakeSocket.all).toHaveLength(3)
    expect(FakeSocket.all[2]!.url).toContain('/sandboxes/5/')
    wrapper.unmount()
  })

  it('does not report or retry when it closes the socket itself', async () => {
    const wrapper = mountSurface({ kind: 'terminal', sandbox: { id: 4 } })
    await flushPromises()
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(30_000)
    expect(FakeSocket.all).toHaveLength(1)
    expect(wrapper.emitted('lost')).toBeUndefined()
  })

  it('points the IDE frame at a rebuilt sandbox', async () => {
    const wrapper = mountSurface({ kind: 'ide', workDir: '/root/workspace/task', sandbox: { id: 4, hasCodeServer: true } })
    await flushPromises()
    expect(wrapper.get('iframe').attributes('src')).toContain('ide-4/root/workspace/task')
    const first = wrapper.get('iframe').element
    await wrapper.setProps({ sandbox: { id: 6, hasCodeServer: true } })
    expect(wrapper.get('iframe').attributes('src')).toContain('ide-6/root/workspace/task')
    expect(wrapper.get('iframe').element).not.toBe(first)
    wrapper.unmount()
  })
})
