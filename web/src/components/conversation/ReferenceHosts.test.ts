// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/plugins/registry.generated', () => ({
  featurePlugins: { reference: undefined, toolbarWidgets: [], composerWidgets: [] },
}))

import ComposerReferenceChipsHost from './ComposerReferenceChipsHost.vue'
import ReferenceChipHost from './ReferenceChipHost.vue'
import ReferencePickerHost from './ReferencePickerHost.vue'

describe('reference hosts without the reference plugin', () => {
  it('leaves the picker empty', () => {
    const wrapper = mount(ReferencePickerHost)
    expect(wrapper.find('*').exists()).toBe(false)
    expect(wrapper.text()).toBe('')
  })

  it('renders the reference label as text', () => {
    const wrapper = mount(ReferenceChipHost, {
      props: { reference: { kind: 'conversation', target: 's1', title: 'Planning' } },
    })
    expect(wrapper.get('[data-testid="conversation-reference-text"]').text()).toBe('@Planning')
    expect(wrapper.find('a, button').exists()).toBe(false)
  })

  it('still renders the composer input passed as its slot', async () => {
    const wrapper = mount(ComposerReferenceChipsHost, {
      props: { composer: {}, testId: 'chips' },
      slots: { default: '<textarea data-testid="composer-input" />' },
    })
    expect(wrapper.find('[data-testid="composer-input"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="chips"]').exists()).toBe(false)
    const input = wrapper.get('textarea')
    await input.setValue('Draft')
    expect(input.element.value).toBe('Draft')
  })
})
