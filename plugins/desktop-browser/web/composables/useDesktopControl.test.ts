// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { mount, flushPromises } from '@vue/test-utils'

const sandboxDesktop = vi.fn()
const setSandboxDesktopControl = vi.fn()
vi.mock('../client', () => ({
  api: {
    sandboxDesktop: (...a: unknown[]) => sandboxDesktop(...a),
    setSandboxDesktopControl: (...a: unknown[]) => setSandboxDesktopControl(...a),
  },
}))

import { DESKTOP_HEARTBEAT_MS, DESKTOP_POLL_MAX_FAILURES, DESKTOP_POLL_MS, useDesktopControl } from './useDesktopControl'

const desktop = { mode: 'desktop', shellReady: true, agentActive: true, holder: 'agent', apps: [] }

function harness(id: number | undefined, on = false) {
  const sandboxId = ref(id)
  const control = ref(on)
  let api!: ReturnType<typeof useDesktopControl>
  const w = mount(
    defineComponent({
      setup() {
        api = useDesktopControl(() => sandboxId.value, control)
        return () => h('div')
      },
    }),
  )
  return { w, control, sandboxId, api: () => api }
}

describe('useDesktopControl', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    sandboxDesktop.mockReset().mockResolvedValue(desktop)
    setSandboxDesktopControl
      .mockReset()
      .mockImplementation((_id: number, holder: string) => Promise.resolve({ ...desktop, holder }))
  })
  afterEach(() => vi.useRealTimers())

  it('polls status and takes, renews and returns control', async () => {
    const { w, control, api } = harness(7)
    await flushPromises()
    expect(api().isDesktop.value).toBe(true)
    expect(api().agentBusy.value).toBe(true)
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS)
    expect(sandboxDesktop).toHaveBeenCalledTimes(2)

    control.value = true
    await nextTick()
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(7, 'user', expect.any(String), undefined)
    expect(api().userHolds.value).toBe(true)
    await vi.advanceTimersByTimeAsync(DESKTOP_HEARTBEAT_MS)
    expect(setSandboxDesktopControl.mock.calls.filter((c) => c[1] === 'user').length).toBe(2)

    control.value = false
    await nextTick()
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(7, 'agent', expect.any(String), undefined)
    w.unmount()
    expect(setSandboxDesktopControl.mock.calls.filter((c) => c[1] === 'agent').length).toBe(1)
  })

  it('takes control once the desktop is detected and releases with keepalive on pagehide', async () => {
    harness(3, true)
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenCalledWith(3, 'user', expect.any(String), undefined)
    window.dispatchEvent(new Event('pagehide'))
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(3, 'agent', expect.any(String), { keepalive: true })
  })

  it('drops control when the tab is hidden and releases on unmount', async () => {
    const { w, control } = harness(4, true)
    await flushPromises()
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
    await nextTick()
    expect(control.value).toBe(false)
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' })
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(4, 'agent', expect.any(String), undefined)
    control.value = true
    await nextTick()
    w.unmount()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(4, 'agent', expect.any(String), { keepalive: true })
  })

  it('stops polling on the browser image and ignores errors', async () => {
    sandboxDesktop.mockResolvedValueOnce({ mode: 'browser', shellReady: false, agentActive: false, holder: 'agent', apps: [] })
    const { control, api } = harness(5)
    await flushPromises()
    expect(api().isDesktop.value).toBe(false)
    control.value = true
    await nextTick()
    expect(setSandboxDesktopControl).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS * 2)
    expect(sandboxDesktop).toHaveBeenCalledTimes(1)

    sandboxDesktop.mockRejectedValueOnce(new Error('down'))
    await api().refresh()
    expect(api().isDesktop.value).toBe(false)
  })

  it('releases the old sandbox and ignores its late status after switching', async () => {
    const { w, control, sandboxId, api } = harness(3, true)
    await flushPromises()
    let finishOld!: (value: typeof desktop) => void
    sandboxDesktop.mockReturnValueOnce(new Promise(resolve => { finishOld = resolve }))
    const olderRead = api().refresh()
    sandboxDesktop.mockResolvedValueOnce({ ...desktop, agentActive: false })
    sandboxId.value = 5
    await flushPromises()
    finishOld(desktop)
    await olderRead
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(3, 'agent', expect.any(String), { keepalive: true })
    expect(control.value).toBe(false)
    expect(api().agentBusy.value).toBe(false)
    expect(sandboxDesktop).toHaveBeenLastCalledWith(5)
    w.unmount()
  })

  it('ignores late reports and uses a fresh client after re-entering the same sandbox', async () => {
    let finish!: (value: typeof desktop) => void
    setSandboxDesktopControl.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const { w, control, api } = harness(3, true)
    await flushPromises()
    const old = setSandboxDesktopControl.mock.calls[0]![2]
    api().pause()
    api().resume()
    await flushPromises()
    finish({ ...desktop, holder: 'user' })
    await flushPromises()
    expect(control.value).toBe(false)
    expect(api().userHolds.value).toBe(false)
    expect(setSandboxDesktopControl.mock.calls).toEqual([
      [3, 'user', old, undefined],
      [3, 'agent', old, undefined],
    ])
    control.value = true
    await nextTick()
    const current = setSandboxDesktopControl.mock.calls[2]![2]
    expect(current).not.toBe(old)
    await vi.advanceTimersByTimeAsync(DESKTOP_HEARTBEAT_MS)
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(3, 'user', current, undefined)
    w.unmount()
    expect(setSandboxDesktopControl).toHaveBeenLastCalledWith(3, 'agent', current, { keepalive: true })
  })

  it('keeps noVNC control on the browser image when the tab is hidden', async () => {
    sandboxDesktop.mockResolvedValueOnce({ mode: 'browser', shellReady: false, agentActive: false, holder: 'agent', apps: [] })
    const { w, control } = harness(8, true)
    await flushPromises()
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'hidden' })
    document.dispatchEvent(new Event('visibilitychange'))
    await nextTick()
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' })
    expect(control.value).toBe(true)
    w.unmount()
    expect(setSandboxDesktopControl).not.toHaveBeenCalled()
  })

  it('stops polling after repeated status failures', async () => {
    sandboxDesktop.mockReset().mockRejectedValue(new Error('502'))
    harness(9)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 3))
    expect(sandboxDesktop).toHaveBeenCalledTimes(DESKTOP_POLL_MAX_FAILURES)
  })

  it('reports unavailable after giving up and polls again on resume', async () => {
    sandboxDesktop.mockReset().mockRejectedValue(new Error('502'))
    const { api } = harness(9)
    await flushPromises()
    api().resume()
    expect(api().unavailable.value).toBe(false)
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 1))
    expect(api().unavailable.value).toBe(true)
    expect(sandboxDesktop).toHaveBeenCalledTimes(DESKTOP_POLL_MAX_FAILURES)

    sandboxDesktop.mockResolvedValue(desktop)
    api().resume()
    await flushPromises()
    expect(api().unavailable.value).toBe(false)
    expect(api().isDesktop.value).toBe(true)
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS)
    expect(sandboxDesktop).toHaveBeenCalledTimes(DESKTOP_POLL_MAX_FAILURES + 2)
  })

  it('is not unavailable when failures follow a known status', async () => {
    sandboxDesktop.mockResolvedValueOnce(desktop).mockRejectedValue(new Error('502'))
    const { api } = harness(9)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 1))
    expect(api().isDesktop.value).toBe(true)
    expect(api().unavailable.value).toBe(false)
  })

  it('keeps polling when a failure is followed by success', async () => {
    sandboxDesktop.mockRejectedValueOnce(new Error('blip')).mockRejectedValueOnce(new Error('blip'))
    harness(10)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(DESKTOP_POLL_MS * (DESKTOP_POLL_MAX_FAILURES + 2))
    expect(sandboxDesktop.mock.calls.length).toBeGreaterThan(DESKTOP_POLL_MAX_FAILURES + 2)
  })

  it('swallows control errors and does nothing without a sandbox', async () => {
    setSandboxDesktopControl.mockRejectedValue(new Error('down'))
    const { control } = harness(6)
    await flushPromises()
    control.value = true
    await nextTick()
    await flushPromises()
    expect(setSandboxDesktopControl).toHaveBeenCalled()

    sandboxDesktop.mockClear()
    const none = harness(undefined)
    await flushPromises()
    await none.api().refresh()
    expect(sandboxDesktop).not.toHaveBeenCalled()
  })
})
