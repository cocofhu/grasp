// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { describe, expect, it } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import capabilityLabels from '@/locales/zh-CN/agentCapabilities.json'
import pages from '@/locales/zh-CN/pages.json'
import type { AgentCapabilities } from '@/lib/api/apiTypes'
import type { AgentStudioDraft } from '@/lib/agent/agentStudioDraft'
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
  ;(el.element as HTMLInputElement).checked = on
  await el.trigger('change')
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

  it('reports unknown tools', () => {
    const { wrapper } = mountPanel({ tools: ['unsupported'] })
    expect(wrapper.get('[data-testid="caps-error"]').text()).toContain('unsupported')
    wrapper.unmount()
  })
})
