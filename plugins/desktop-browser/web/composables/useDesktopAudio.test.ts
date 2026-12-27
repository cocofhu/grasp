// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { mount } from '@vue/test-utils'

import { useDesktopAudio } from './useDesktopAudio'

function harness(initial: number | undefined) {
  const id = ref(initial)
  const send = vi.fn()
  const close = vi.fn(() => Promise.resolve())
  const deps = {
    createContext: () =>
      ({ currentTime: 0, resume: () => Promise.resolve(), close }) as unknown as AudioContext,
  }
  let audio!: ReturnType<typeof useDesktopAudio>
  const w = mount(
    defineComponent({
      setup() {
        audio = useDesktopAudio(() => id.value, send, deps)
        return () => h('div')
      },
    }),
  )
  return { w, id, send, close, audio: () => audio }
}

describe('useDesktopAudio', () => {
  it('toggles sound for the sandbox and stops on change and unmount', async () => {
    const { w, id, send, close, audio } = harness(3)
    expect(audio().available.value).toBe(false)
    audio().toggle()
    expect(send).not.toHaveBeenCalled()
    audio().bind('screen-3')
    expect(audio().available.value).toBe(true)
    audio().toggle()
    expect(send).toHaveBeenCalledWith({ type: 'audio', viewer: 'screen-3', id: 1, on: true })
    expect(audio().state.value).toBe('connecting')
    audio().status('screen-3', 1, true)
    expect(audio().state.value).toBe('on')
    audio().toggle()
    expect(send).toHaveBeenLastCalledWith({ type: 'audio', viewer: 'screen-3', id: 1, on: false })
    expect(close).toHaveBeenCalledTimes(1)
    expect(audio().state.value).toBe('off')

    audio().toggle()
    audio().status('screen-3', 2, false)
    expect(audio().state.value).toBe('error')
    audio().toggle() // retry after an error
    expect(send).toHaveBeenLastCalledWith({ type: 'audio', viewer: 'screen-3', id: 3, on: true })

    id.value = 4
    await nextTick()
    expect(send).toHaveBeenLastCalledWith({ type: 'audio', viewer: 'screen-3', id: 3, on: false })
    expect(close).toHaveBeenCalledTimes(3)
    expect(audio().state.value).toBe('off')

    expect(audio().available.value).toBe(false)
    audio().bind('screen-4')
    audio().toggle()
    expect(send).toHaveBeenLastCalledWith({ type: 'audio', viewer: 'screen-4', id: 1, on: true })
    w.unmount()
    expect(send).toHaveBeenLastCalledWith({ type: 'audio', viewer: 'screen-4', id: 1, on: false })
    expect(close).toHaveBeenCalledTimes(4)
  })

  it('is unavailable without a sandbox', () => {
    const { send, audio } = harness(undefined)
    expect(audio().available.value).toBe(false)
    audio().toggle()
    expect(send).not.toHaveBeenCalled()
    expect(audio().state.value).toBe('off')
  })
})
