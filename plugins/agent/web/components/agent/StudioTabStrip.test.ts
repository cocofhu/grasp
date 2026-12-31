// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import pages from '@/locales/zh-CN/pages.json'
import { STUDIO_TABS } from '../../lib/agent/agentStudioTabs'
import { toDraft } from '../../lib/agent/agentStudioDraft'
import StudioTabStrip from './StudioTabStrip.vue'

function setup(touch = false) {
  const draft = toDraft({ name: 'test', acpBackend: 'cursor', mcp: [{ name: 'test' }] })
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })
  return mount(StudioTabStrip, {
    props: { tabs: STUDIO_TABS, draft, modelValue: 'mcp', touch },
    global: { plugins: [i18n] },
    attachTo: document.body,
  })
}

describe('StudioTabStrip', () => {
  it('only counts populated sections and keeps the selected tab in the keyboard order', async () => {
    const wrapper = setup()
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs.map(b => b.text())).toEqual(['主指令', 'Skills', 'MCP1', '环境变量', '工具权限', '模型组'])
    expect(wrapper.get('[role="tab"][aria-selected="true"]').attributes('data-studio-tab')).toBe('mcp')
    expect(wrapper.findAll('[role="tab"][tabindex="0"]')).toHaveLength(1)
    await tabs[1]!.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toEqual([['skills']])
    wrapper.unmount()
  })

  it('reveals the last and first tab with one click when less than one page remains', async () => {
    const wrapper = setup()
    const strip = wrapper.get('[data-test="studio-tab-strip"]')
    Object.defineProperties(strip.element, { clientWidth: { value: 328 }, scrollWidth: { value: 606 } })
    await strip.trigger('scroll')
    await wrapper.get('[data-test="tab-fade-right"] button').trigger('click')
    expect(strip.element.scrollLeft).toBe(278)
    await strip.trigger('scroll')
    expect(wrapper.find('[data-test="tab-fade-right"]').exists()).toBe(false)
    await wrapper.get('[data-test="tab-fade-left"] button').trigger('click')
    expect(strip.element.scrollLeft).toBe(0)
    wrapper.unmount()
  })

  it('uses touch-sized targets and wraps keyboard navigation within the available tabs', async () => {
    const wrapper = setup(true)
    const tabs = wrapper.findAll('[role="tab"]')
    expect(tabs).toHaveLength(STUDIO_TABS.length)
    expect(tabs[0]!.classes()).toContain('min-h-11')
    await tabs[0]!.trigger('keydown', { key: 'ArrowLeft' })
    expect(document.activeElement).toBe(tabs.at(-1)!.element)
    await tabs.at(-1)!.trigger('keydown', { key: 'Home' })
    expect(wrapper.emitted('update:modelValue')).toEqual([['meta'], ['instructions']])
    wrapper.unmount()
  })
})
