// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import { toReferenceInput } from '@plugins/conversation/web/contracts/referenceTokens'
import { featurePlugins } from './registry.generated'
import pages from '@/locales/zh-CN/pages.json'
import response from './guide-result.json'

it('renders the Go candidate and submits the selected guide without server-only fields', async () => {
  vi.useFakeTimers()
  const feature = featurePlugins.reference!
  const global = {
    plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })],
    stubs: { Icon: true },
  }
  const scopedSearch = vi.fn(async () => response)
  const picker = mount(feature.picker, {
    props: { scope: { sessionId: 'chat' }, query: 'workspace', full: false, taken: [], scopedSearch }, global,
  })
  try {
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(scopedSearch).toHaveBeenCalledTimes(1)
    expect(scopedSearch).toHaveBeenCalledWith('chat', expect.objectContaining({ lane: 'x_guide' }), expect.anything())
    expect(picker.get('[data-testid="conversation-reference-tab-x_guide"]').text()).toContain('指南')
    const option = picker.get('[role="option"]')
    expect(option.text()).toContain('Workspace quick start')
    await option.trigger('click')
    const ref = picker.emitted('pick')![0][0] as Parameters<typeof toReferenceInput>[0]
    expect(toReferenceInput(ref)).toEqual({ kind: 'x_guide', target: 'onboarding' })
    const chip = mount(feature.chip, { props: { reference: ref }, global })
    expect(chip.text()).toContain('Workspace quick start')
    chip.unmount()
    await picker.setProps({ taken: ['x_guide:onboarding'] })
    expect(picker.find('[role="option"]').exists()).toBe(false)
  } finally {
    picker.unmount()
    vi.useRealTimers()
  }
})
