// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/plugins/registry.generated', () => ({
  featurePlugins: { reference: undefined, toolbarWidgets: [], composerWidgets: [] },
}))

import ComposerReferenceChips from './ComposerReferenceChips.vue'

describe('ComposerReferenceChips without the reference plugin', () => {
  it('still renders the composer input passed as its slot', () => {
    const wrapper = mount(ComposerReferenceChips, {
      props: { composer: {}, testId: 'chips' },
      slots: { default: '<textarea data-testid="composer-input" />' },
    })
    expect(wrapper.find('[data-testid="composer-input"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="chips"]').exists()).toBe(false)
  })
})
