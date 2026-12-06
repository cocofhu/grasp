// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import common from '@/locales/zh-CN/common.json'
import type { Agent } from '@/lib/api/apiTypes'
import type { WFNode } from '@/lib/shared/types'
import WorkflowLanguageSetting from './WorkflowLanguageSetting.vue'

const nodes = [{ id: 'n1', type: 'agent', label: 'n1', x: 0, y: 0, config: { agent_profile: '澄清' } }] as WFNode[]
const agents = [{ name: '澄清', acpBackend: 'cursor' }] as Agent[]

function render(language: string) {
  return mount(WorkflowLanguageSetting, {
    props: { nodes, agents, language },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': common } })] },
  })
}

describe('WorkflowLanguageSetting', () => {
  it('warns which Agents keep another language only when the workflow overrides them', async () => {
    const w = render('')
    expect(w.find('[data-testid="editor-language-overridden"]').exists()).toBe(false)
    await w.setProps({ language: 'en' })
    expect(w.get('[data-testid="editor-language-overridden"]').text()).toContain('澄清')
    await w.setProps({ language: 'zh-CN' })
    expect(w.find('[data-testid="editor-language-overridden"]').exists()).toBe(false)
  })
})
