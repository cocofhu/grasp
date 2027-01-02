// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import BrandCharacterMark from './BrandCharacterMark.vue'

function stubReducedMotion(matches: boolean) {
  let changeListener: (() => void) | undefined
  const queryList = {
    matches,
    media: '(prefers-reduced-motion: reduce)',
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn((_event: string, listener: () => void) => { changeListener = listener }),
    removeEventListener: vi.fn((_event: string, listener: () => void) => {
      if (changeListener === listener) changeListener = undefined
    }),
    dispatchEvent: vi.fn(),
  }
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => queryList),
  )
  return {
    queryList,
    setMatches(value: boolean) {
      queryList.matches = value
      changeListener?.()
    },
  }
}

describe('BrandCharacterMark', () => {
  beforeEach(() => {
    stubReducedMotion(false)
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('renders the black-and-white mark at the requested size without stars', () => {
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 } })
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    expect(root.attributes('data-size')).toBe('28')
    expect(root.attributes('style')).toContain('width: 28px')
    expect(root.attributes('style')).toContain('height: 28px')
    expect(root.attributes('aria-hidden')).toBe('true')
    expect(root.attributes('role')).toBeUndefined()
    expect(root.attributes('tabindex')).toBeUndefined()
    expect(wrapper.find('.brand-character__eye').exists()).toBe(true)
    expect(wrapper.html()).toMatch(/#1a1a1a/)
    expect(wrapper.html()).toMatch(/#c8c8c8/)
    expect(wrapper.html()).toMatch(/fill="#fff"|fill="#ffffff"/i)
    expect(wrapper.find('.c-star').exists()).toBe(false)
    expect(wrapper.html()).not.toMatch(/c-star|drop-shadow/)
    wrapper.unmount()
  })

  it('adds the jump class on pointer down', async () => {
    const wrapper = mount(BrandCharacterMark, { props: { size: 48 }, attachTo: document.body })
    await flushPromises()
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    expect(root.classes()).not.toContain('jump')
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).toContain('jump')
    vi.advanceTimersByTime(799)
    await flushPromises()
    expect(root.classes()).toContain('jump')
    vi.advanceTimersByTime(1)
    await flushPromises()
    expect(root.classes()).not.toContain('jump')
    wrapper.unmount()
  })

  it('does not jump when reduced motion is on', async () => {
    stubReducedMotion(true)
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 }, attachTo: document.body })
    await flushPromises()
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    expect(root.classes()).toContain('brand-character--static')
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).not.toContain('jump')
    wrapper.unmount()
  })

  it('stops an active response when motion preference changes and clears timers on unmount', async () => {
    const motion = stubReducedMotion(false)
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 } })
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    const baseline = vi.getTimerCount()
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).toContain('jump')
    expect(vi.getTimerCount()).toBe(baseline + 1)

    motion.setMatches(true)
    await wrapper.vm.$nextTick()
    expect(root.classes()).toContain('brand-character--static')
    expect(root.classes()).not.toContain('jump')
    expect(vi.getTimerCount()).toBe(0)
    await root.trigger('pointerdown', { pointerType: 'touch', button: 0 })
    expect(root.classes()).not.toContain('jump')

    motion.setMatches(false)
    await wrapper.vm.$nextTick()
    expect(root.classes()).not.toContain('brand-character--static')
    await root.trigger('pointerdown', { pointerType: 'touch', button: 0 })
    expect(root.classes()).toContain('jump')
    expect(vi.getTimerCount()).toBe(baseline + 1)
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
    expect(motion.queryList.removeEventListener).toHaveBeenCalledWith('change', expect.any(Function))
  })

  it('ignores secondary mouse input and keeps the fixed size during the response', async () => {
    const wrapper = mount(BrandCharacterMark, { props: { size: 48 } })
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    const baseline = vi.getTimerCount()
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 2 })
    expect(root.classes()).not.toContain('jump')
    expect(vi.getTimerCount()).toBe(baseline)
    await root.trigger('pointerdown', { pointerType: 'pen', button: 0 })
    expect(root.classes()).toContain('jump')
    expect(root.attributes('style')).toContain('width: 48px; height: 48px')
    vi.advanceTimersByTime(800)
    await wrapper.vm.$nextTick()
    expect(root.classes()).not.toContain('jump')
    expect(vi.getTimerCount()).toBe(baseline)
    wrapper.unmount()
  })

  const idleClasses = (classes: string[]) => classes.filter((c) => c.startsWith('idle-'))

  it('yields a timed pose to the pointer, and ignores touch, cancel and reduced motion for gaze', async () => {
    const motion = stubReducedMotion(false)
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 } })
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    vi.spyOn(root.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(100, 200, 28, 28))
    await vi.advanceTimersByTimeAsync(8000)
    expect(idleClasses(root.classes())).toEqual(['idle-look'])
    const point = { pointerType: 'mouse', clientX: 127, clientY: 200 }
    await root.trigger('pointerenter', point)
    expect(idleClasses(root.classes())).toEqual([])
    expect(root.attributes('style')).toContain('--gaze-x: 6px')
    expect(root.attributes('style')).toContain('--gaze-y: -5px')
    await root.trigger('pointermove', { ...point, clientX: 100 })
    expect(root.attributes('style')).toContain('--gaze-x: -6px')
    await root.trigger('pointercancel')
    expect(root.attributes('style')).not.toContain('--gaze')
    await root.trigger('pointermove', { ...point, pointerType: 'touch' })
    expect(root.attributes('style')).not.toContain('--gaze')
    await root.trigger('pointerenter', point)
    motion.setMatches(true)
    await root.trigger('pointermove', point)
    expect(root.attributes('style')).not.toContain('--gaze')
    wrapper.unmount()
  })

  it('plays the expression set in order every 8–14s and skips while hovered', async () => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 }, attachTo: document.body })
    await flushPromises()
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    await vi.advanceTimersByTimeAsync(7999)
    expect(idleClasses(root.classes())).toEqual([])
    await vi.advanceTimersByTimeAsync(1)
    expect(idleClasses(root.classes())).toEqual(['idle-look'])
    await vi.advanceTimersByTimeAsync(1400)
    expect(idleClasses(root.classes())).toEqual([])
    await vi.advanceTimersByTimeAsync(8000 - 1400)
    expect(idleClasses(root.classes())).toEqual(['idle-wag'])
    await vi.advanceTimersByTimeAsync(1600)
    expect(idleClasses(root.classes())).toEqual([])

    await root.trigger('pointerenter')
    await vi.advanceTimersByTimeAsync(30_000)
    expect(idleClasses(root.classes())).toEqual([])
    await root.trigger('pointerleave')
    // Hovered slots at 24s/32s/40s were skipped; the next one lands at 48s and keeps the order.
    await vi.advanceTimersByTimeAsync(400)
    expect(idleClasses(root.classes())).toEqual(['idle-tilt'])
    for (const expected of ['idle-surprised', 'idle-blink', 'idle-sleepy', 'idle-look']) {
      await vi.advanceTimersByTimeAsync(8000)
      expect(idleClasses(root.classes())).toEqual([expected])
    }
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('uses two matching eyes without the wink or open smile', () => {
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 } })
    expect(wrapper.findAll('.bc-dot.on .brand-character__eye')).toHaveLength(2)
    expect(wrapper.find('.bc-arc, .bc-open').exists()).toBe(false)
    for (const part of ['.bc-shut', '.bc-mouth.on', '.bc-o']) {
      expect(wrapper.find(part).exists(), part).toBe(true)
    }
    wrapper.unmount()
  })

  it('flips on a rapid second tap and keeps its fixed size', async () => {
    const wrapper = mount(BrandCharacterMark, { props: { size: 48 }, attachTo: document.body })
    await flushPromises()
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).toContain('jump')
    await vi.advanceTimersByTimeAsync(200)
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).toContain('flip')
    expect(root.classes()).not.toContain('jump')
    expect(root.attributes('style')).toContain('width: 48px; height: 48px')
    await vi.advanceTimersByTimeAsync(800)
    expect(root.classes()).not.toContain('flip')

    await vi.advanceTimersByTimeAsync(800)
    await root.trigger('pointerdown', { pointerType: 'mouse', button: 0 })
    expect(root.classes()).toContain('jump')
    expect(root.classes()).not.toContain('flip')
    expect(wrapper.html()).not.toMatch(/c-star|c-zz|c-heart/)
    wrapper.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('schedules no idle motion under reduced motion', async () => {
    stubReducedMotion(true)
    const wrapper = mount(BrandCharacterMark, { props: { size: 28 }, attachTo: document.body })
    await flushPromises()
    const root = wrapper.get('[data-testid="brand-character-mark"]')
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(30_000)
    expect(idleClasses(root.classes())).toEqual([])
    wrapper.unmount()
  })
})
