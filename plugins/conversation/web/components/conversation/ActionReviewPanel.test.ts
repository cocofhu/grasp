// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { components } from '@/plugins/api/schemas'
import en from '../../../locales/en.json'
import ActionReviewPanel from './ActionReviewPanel.vue'

function panel(waiting: number) {
  const review: components['schemas']['ConversationActionReview'] = {
    turnId: 'turn-a',
    waiting,
    actions: [{ kind: 'send', callId: 'call-1' }, { kind: 'publish', callId: 'call-2' }],
  }
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en } })
  return mount(ActionReviewPanel, { props: { review, deciding: false }, global: { plugins: [i18n] } })
}

it('identifies each pending action and disables both decisions while submitting', async () => {
  const wrapper = panel(2)
  expect(wrapper.findAll('code').map(node => node.text())).toEqual(['call-1', 'call-2'])
  expect(wrapper.text()).toContain(en.pages.conversation.review.reason)
  const buttons = wrapper.findAll('button')
  expect(buttons.map(button => button.text())).toEqual(['Continue chat', 'Cancel held messages'])
  await buttons[1].trigger('click')
  await wrapper.setProps({ deciding: true })
  expect(buttons.every(button => button.element.disabled)).toBe(true)
  await buttons[0].trigger('click')
  expect(wrapper.emitted('decide')).toEqual([['cancel']])
  wrapper.unmount()
})

it('allows an owner to resume an empty queue without offering to discard future work', async () => {
  const wrapper = panel(0)
  expect(wrapper.findAll('button')).toHaveLength(1)
  await wrapper.get('button').trigger('click')
  expect(wrapper.emitted('decide')).toEqual([['continue']])
  wrapper.unmount()
})
