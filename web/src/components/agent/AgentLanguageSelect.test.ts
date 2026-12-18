// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import common from '@/locales/zh-CN/common.json'
import AgentLanguageSelect from './AgentLanguageSelect.vue'

function render(props: Record<string, unknown>) {
  return mount(AgentLanguageSelect, {
    props,
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': common } })], stubs: { Icon: true, Teleport: true } },
  })
}

describe('AgentLanguageSelect', () => {
  it('shows an unset Agent language as Chinese and offers only the two languages', async () => {
    const w = render({ modelValue: '' })
    expect(w.get('[data-test="app-select-trigger"]').text()).toContain('中文')
    await w.get('[data-test="app-select-trigger"]').trigger('click')
    expect(w.findAll('[role="option"]').map((o) => o.text())).toEqual(['中文', 'English'])
    await w.get('[data-test="app-select-option-en"]').trigger('click')
    expect(w.emitted('update:modelValue')?.[0]).toEqual(['en'])
    w.unmount()
  })
})
