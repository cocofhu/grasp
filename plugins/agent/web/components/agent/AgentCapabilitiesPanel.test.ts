// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import capabilityLabels from '@/locales/zh-CN/agentCapabilities.json'
import pages from '@/locales/zh-CN/pages.json'
import type { AgentCapabilities } from '@/plugins/api/transport/apiTypes'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import { GRANTABLE_TOOLS } from '../../contracts/agentCapabilities'
import AgentCapabilitiesPanel from './AgentCapabilitiesPanel.vue'

function mountPanel(capabilities: AgentCapabilities | null) {
  const draft = reactive({ capabilities }) as unknown as AgentStudioDraft
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...capabilityLabels, ...pages } },
  })
  const wrapper = mount(AgentCapabilitiesPanel, { props: { draft }, global: { plugins: [i18n] } })
  return { wrapper, draft }
}

async function check(wrapper: ReturnType<typeof mountPanel>['wrapper'], testid: string, on: boolean) {
  const el = wrapper.get(`[data-testid="${testid}"]`)
  if (el.attributes('aria-checked') !== String(on)) await el.trigger('click')
  expect(el.attributes('aria-checked')).toBe(String(on))
}

describe('Agent tool permissions', () => {
  it('allows each combination independently, starting with no permissions', async () => {
    const { draft, wrapper } = mountPanel(null)
    await wrapper.get('[data-testid="caps-declare"]').trigger('click')
    expect(draft.capabilities).toEqual({})
    for (const [workspace, handoff] of [[true, false], [true, true], [false, true], [false, false]]) {
      await check(wrapper, 'caps-tool-workspace_create', workspace!)
      await check(wrapper, 'caps-tool-agent_handoff', handoff!)
      expect(draft.capabilities?.tools).toEqual([workspace && 'workspace_create', handoff && 'agent_handoff'].filter(Boolean))
    }
    wrapper.unmount()
  })

  it('shows every grant once and keeps tool IDs out of the visible labels', () => {
    const { wrapper } = mountPanel({})
    const switches = wrapper.findAll('[role="switch"]')
    expect(switches.map(el => el.attributes('data-testid')).sort()).toEqual(
      GRANTABLE_TOOLS.map(name => 'caps-tool-' + name).sort(),
    )
    for (const name of GRANTABLE_TOOLS) {
      const label = catalogText(capabilityLabels, `agentCapabilities.tools.${name}.label`)
      const desc = catalogText(capabilityLabels, `agentCapabilities.tools.${name}.desc`)
      const control = wrapper.get('[data-testid="caps-tool-' + name + '"]')
      expect(control.attributes('aria-label')).toBe(label)
      expect(wrapper.get('#' + control.attributes('aria-describedby')).text()).toBe(desc)
      expect(control.element.closest('label')?.title).toBe(name)
      expect(wrapper.text()).not.toContain(name)
    }
    wrapper.unmount()
  })

  it('filters grants without editing the draft and updates counts after changes', async () => {
    const { wrapper, draft } = mountPanel({ tools: ['agent_handoff', 'get_history'] })
    const enabled = wrapper.get('[data-testid="caps-enabled"]')
    await enabled.trigger('click')
    expect(enabled.attributes('aria-pressed')).toBe('true')
    expect(enabled.text()).toContain('2')
    expect(wrapper.findAll('[role="switch"]')).toHaveLength(2)
    expect(draft.capabilities?.tools).toEqual(['agent_handoff', 'get_history'])
    await wrapper.get('[data-testid="caps-tool-agent_handoff"]').trigger('keydown', { key: ' ' })
    expect(wrapper.find('[data-testid="caps-tool-agent_handoff"]').exists()).toBe(false)
    expect(enabled.text()).toContain('1')
    await wrapper.get('[data-testid="caps-tool-get_history"]').trigger('click')
    expect(wrapper.get('[role="status"]').text()).toContain('还没有开启')
    await wrapper.get('[data-testid="caps-all"]').trigger('click')
    expect(wrapper.findAll('[role="switch"]')).toHaveLength(GRANTABLE_TOOLS.length)
    expect(draft.capabilities?.tools).toEqual([])
    wrapper.unmount()
  })

  it('reports unknown tools', () => {
    const { wrapper } = mountPanel({ tools: ['unsupported'] })
    expect(wrapper.get('[data-testid="caps-error"]').text()).toContain('unsupported')
    wrapper.unmount()
  })
})
