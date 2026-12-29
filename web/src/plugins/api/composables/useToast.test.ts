import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useToast } from './useToast'

describe('useToast', () => {
  const toast = useToast()

  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    toast.toasts.value = []
  })

  it('auto-dismisses ordinary toasts after 2600ms', () => {
    toast.success('ok')
    toast.error('err')
    toast.warn('warn')
    toast.show('info')
    vi.advanceTimersByTime(2599)
    expect(toast.toasts.value.map(item => item.type)).toEqual(['success', 'error', 'warn', 'default'])
    vi.advanceTimersByTime(1)
    expect(toast.toasts.value).toHaveLength(0)
  })

  it('runs an action once and expires untouched action toasts after 5000ms', () => {
    const action = { label: 'Retry', run: vi.fn() }
    const first = toast.show('failed', 'error', { action })
    const second = toast.show('interrupted', 'warn', { action })
    vi.advanceTimersByTime(4999)
    expect(toast.toasts.value).toHaveLength(2)
    toast.runAction(first)
    toast.runAction(first)
    expect(toast.toasts.value.map(item => item.id)).toEqual([second])
    vi.advanceTimersByTime(1)
    expect(toast.toasts.value).toHaveLength(0)
    expect(action.run).toHaveBeenCalledTimes(1)
  })
})
