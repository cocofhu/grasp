// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import ComposerPrimaryAction from './ComposerPrimaryAction.vue'

const stubs = { Icon: true }

describe('ComposerPrimaryAction', () => {
  it.each([
    ['send', 'chat-action-primary'],
    ['stop', 'chat-action-stop'],
  ] as const)('%s renders one button with the existing %s style', (kind, cls) => {
    const w = mount(ComposerPrimaryAction, { props: { kind, label: kind }, global: { stubs } })
    expect(w.findAll('button')).toHaveLength(1)
    expect(w.get('button').classes()).toContain(cls)
    expect(w.get('button').attributes('data-kind')).toBe(kind)
    expect(w.get('button').attributes('aria-label')).toBe(kind)
  })

  it('morphs in place: kind changes keep the same element and emit the current kind', async () => {
    const w = mount(ComposerPrimaryAction, { props: { kind: 'send', label: 'x' }, global: { stubs } })
    const el = w.get('button').element
    for (const kind of ['stop', 'send'] as const) {
      await w.setProps({ kind })
      expect(w.get('button').element).toBe(el)
      await w.get('button').trigger('click')
      expect(w.emitted('click')!.at(-1)).toEqual([kind])
    }
  })

  it('shows a busy indicator and guards disabled sends', async () => {
    const w = mount(ComposerPrimaryAction, { props: { kind: 'send', label: 'Send', busy: true, disabled: true } })
    await nextTick()
    expect(w.get('button').attributes('aria-busy')).toBe('true')
    expect(w.get('[data-icon="spinner"]').attributes('data-icon-motion')).toBe('busy')
    await w.get('button').trigger('click')
    expect(w.emitted('click')).toBeUndefined()
  })
})
