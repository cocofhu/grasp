// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { createWsReconnectController } from './wsReconnect'
describe('run event stream recovery', () => {
  it('g4: WS reconnect controller schedules connect when wanted', () => {
    const connect = vi.fn()
    const ctrl = createWsReconnectController({
      connect,
      shouldReconnect: () => true,
      baseDelayMs: 1,
      maxDelayMs: 1,
      schedule: (fn) => {
        fn()
        return 1 as unknown as ReturnType<typeof setTimeout>
      },
      clearSchedule: () => undefined,
    })
    expect(ctrl.onClose()).toBe(true)
    expect(connect).toHaveBeenCalled()
  })

})
