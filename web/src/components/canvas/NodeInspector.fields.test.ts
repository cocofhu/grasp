// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount, RouterLinkStub } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import canvas from '@/locales/zh-CN/canvas.json'
import common from '@/locales/zh-CN/common.json'
import nodes from '@/locales/zh-CN/nodes.json'
import pages from '@/locales/zh-CN/pages.json'
import type { WFEdge, WFNode } from '@/lib/shared/types'
import NodeInspector from './NodeInspector.vue'

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': { ...common, ...nodes, ...pages, ...canvas } },
})
const t = i18n.global.t as (k: string, n?: Record<string, unknown>) => string

function node(type: string, config: Record<string, any> = {}, id = type, label = type): WFNode {
  return { id, type, label, position: { x: 0, y: 0 }, config } as WFNode
}

function mountInspector(target: WFNode, allNodes: WFNode[] = [target], edges: WFEdge[] = []) {
  return mount(NodeInspector, {
    props: { node: target, allNodes, edges, agents: [], agentsLoaded: true },
    global: {
      plugins: [i18n],
      stubs: {
        Icon: true,
        RouterLink: RouterLinkStub,
        AppButton: { template: '<button type="button" class="app-btn"><slot /></button>' },
        OutputSourcesEditor: { template: '<div data-testid="output-sources" />' },
      },
    },
  })
}

const buttonByText = (w: ReturnType<typeof mountInspector>, text: string) =>
  w.findAll('button').find((b) => b.text().includes(text))!

describe('NodeInspector · control and collaboration fields', () => {
  it.each(['branch', 'set_var', 'human_gate'])('lets users delete an obsolete %s without rewriting its config', async (type) => {
    const original = { actions: [], assignments: [], cases: [], body_template: 'legacy.md' }
    const target = node(type, { ...original })
    const w = mountInspector(target)
    expect(w.find('[data-testid="agent-picker"]').exists()).toBe(false)
    expect(w.find('[data-testid="inspector-capabilities"]').exists()).toBe(false)
    expect(w.find('[data-testid^="field-"]').exists()).toBe(false)
    expect(target.config).toEqual(original)
    await w.get('[data-testid="inspector-delete"]').trigger('click')
    expect(w.emitted('delete')).toHaveLength(1)
  })

  it('edits input variables', async () => {
    const target = node('input', {})
    const w = mountInspector(target)
    expect(w.find('[data-testid="field-variables"]').exists()).toBe(true)
    await buttonByText(w, t('pages.workflowEditor.inspector.variables.add')).trigger('click')
    expect(target.config.variables).toHaveLength(1)
    await w.find('[data-testid="field-variables"] input').setValue('feature')
    expect(target.config.variables[0].name).toBe('feature')
  })

  it('renders only the output sources editor for output', () => {
    const w = mountInspector(node('output', { results: [] }))
    expect(w.find('[data-testid="output-sources"]').exists()).toBe(true)
    expect(w.find('[data-testid^="node-switch-"]').exists()).toBe(false)
  })

  it('offers declared input variables as goal variables to agents', async () => {
    const input = node('input', { variables: [{ name: 'action' }, { name: 'notes' }] }, 'g')
    const target = node('agent', { agent_profile: '', prompt: '' }, 'a')
    const w = mountInspector(target, [input, target])
    const ta = w.find('[data-testid="goal-input"]')
    const el = ta.element as HTMLTextAreaElement
    el.value = '{{'
    el.setSelectionRange(2, 2)
    await ta.trigger('input')
    const text = w.find('[data-testid="goal-suggest"]').text()
    for (const v of ['action', 'notes']) expect(text).toContain(`{{vars.${v}}}`)
  })
})
