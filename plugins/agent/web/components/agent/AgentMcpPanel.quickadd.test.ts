// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { reactive } from 'vue'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { GRASP_TOOL, type AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import AgentMcpPanel from './AgentMcpPanel.vue'

vi.mock('../../lib/agent/mcpPresets', async (importOriginal) => {
  const real = await importOriginal<typeof import('../../lib/agent/mcpPresets')>()
  return {
    ...real,
    loadMcpPresets: async () => [
      { id: 'grasp-tool', requiresDesktop: false, server: { name: 'grasp-tool', url: '${GRASP_ARTIFACT_URL}', headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' } } },
      { id: 'browser', requiresDesktop: false, server: { name: 'chrome-devtools', command: 'chrome-devtools-mcp', args: ['--browser-url=http://127.0.0.1:9222'] } },
      { id: 'desktop', requiresDesktop: true, server: { name: 'desktop', command: '/opt/grasp-runtime/current/bin/grasp-desktop', args: ['mcp'] } },
      { id: 'blender', requiresDesktop: true, server: { name: 'blender', command: '/usr/local/bin/blender-mcp', env: { BLENDER_MCP_PORT: '6092' } } },
    ],
  }
})

/** Reactive so component-side mutations and test-side edits both re-render. */
function draft(over: Partial<AgentStudioDraft> = {}): AgentStudioDraft {
  return reactive({
    name: 'agent-a',
    acpBackend: 'cursor',
    files: [],
    mcp: [],
    env: [],
    layout: { configRoot: '/root/.cursor', workspaceDir: '/root/workspace' },
    capabilities: null,
    ...over,
  }) as AgentStudioDraft
}

function mountPanel(d: AgentStudioDraft) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(AgentMcpPanel, {
    props: {
      draft: d,
      saveMcp: async services => {
        d.mcp = services
        return true
      },
    },
    global: {
      plugins: [i18n],
      stubs: {
        Teleport: true,
        transition: true,
        Icon: true,
        AppButton: { template: '<button type="button" v-bind="$attrs"><slot /></button>' },
        McpConfigHelpModal: { props: ['open', 'configRoot'], template: '<div v-if="open" data-test="mcp-help-modal" />' },
        CodeEditor: {
          props: ['modelValue', 'language'],
          emits: ['update:modelValue'],
          template: '<textarea data-test="mcp-raw" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
        },
      },
    },
  })
}

describe('AgentMcpPanel', () => {
  it('summarizes a service without showing credentials or arguments, then saves transport changes', async () => {
    const d = draft({ mcp: [{ name: 'custom', transport: 'url', url: 'https://user:pass@mcp.example.test/private?token=abc', headers: [{ k: 'Authorization', v: 'Bearer sample' }], command: '/bin/npx', args: '-y\nexample-arg', env: [{ k: 'TEST', v: 'example-value' }] }] })
    const w = mountPanel(d)
    const card = w.get('[data-test="mcp-card"]')
    expect(card.text()).toContain('mcp.example.test')
    expect(card.html()).not.toMatch(/user:pass|private|token=|Bearer|example-arg|example-value/)
    await card.trigger('click')
    await w.get('[data-testid="mcp-transport-command"]').setValue()
    expect(w.get('[data-test="mcp-args"]').element).toMatchObject({ value: '-y\nexample-arg' })
    await w.get('[data-testid="mcp-transport-url"]').setValue()
    expect(w.get('[data-test="mcp-url"]').element).toMatchObject({ value: d.mcp[0].url })
    await w.get('[data-testid="mcp-transport-command"]').setValue()
    expect(d.mcp[0].transport).toBe('url')
    await w.get('[data-test="mcp-apply"]').trigger('click')
    expect(d.mcp[0]).toMatchObject({ transport: 'command', headers: [{ k: 'Authorization', v: 'Bearer sample' }] })
    expect(card.text()).toContain('npx')
    expect(card.html()).not.toMatch(/example-arg|example-value|\/bin\//)
    w.unmount()
  })

  it('adds a complete service and confirms removal without inserting blank cards', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()
    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(d.mcp).toHaveLength(0)
    await w.get('[data-test="mcp-mode-custom"]').trigger('click')
    expect(w.get('[data-test="mcp-apply"]').attributes('disabled')).toBeDefined()
    await w.get('[data-test="mcp-custom-name"]').setValue(' docs ')
    await w.get('[data-test="mcp-url"]').setValue('https://docs.example.test')
    await w.get('[data-test="mcp-mode-quick"]').trigger('click')
    expect(w.find('[data-test="mcp-apply"]').exists()).toBe(false)
    await w.get('[data-test="mcp-mode-custom"]').trigger('click')
    expect(w.get('[data-test="mcp-url"]').element).toMatchObject({ value: 'https://docs.example.test' })
    await w.get('[data-test="mcp-apply"]').trigger('click')
    await flushPromises()
    expect(d.mcp[0].name).toBe('docs')
    await w.get('[data-test="mcp-card"]').trigger('click')
    await w.get('[data-test="mcp-remove"]').trigger('click')
    await w.get('[data-test="mcp-confirm-remove"]').trigger('click')
    expect(d.mcp).toHaveLength(0)
    w.unmount()
  })

  it('keeps shortcuts inside Add and disables an already configured service', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()

    expect(w.find('[data-test="mcp-ops-bar"]').exists()).toBe(false)
    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(w.get('[role="dialog"]').find('[data-test="mcp-add-grasp-tool"]').exists()).toBe(true)
    await w.get('[data-test="mcp-add-grasp-tool"]').trigger('click')
    await flushPromises()

    expect(d.mcp[0].name).toBe(GRASP_TOOL)
    expect(d.mcp[0].headers[0].k).toBe('Authorization')
    expect(w.find('[data-test="mcp-add-grasp-tool"]').exists()).toBe(false)
    expect(w.get('[data-test="mcp-display-name"]').text()).toBe('Grasp Tool')
    expect(w.find('[data-test="mcp-scope-note"]').exists()).toBe(true)
    expect(w.find('[data-test="mcp-custom-name"]').exists()).toBe(false)

    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(w.get('[data-test="mcp-add-grasp-tool"]').attributes('disabled')).toBeDefined()
    // A direct second call is still a no-op.
    ;(w.vm as any).addPreset((w.vm as any).presets[0])
    expect(d.mcp).toHaveLength(1)
    w.unmount()
  })

  it('quick-adds browser, desktop and Blender presets with a desktop-image note', async () => {
    const d = draft({ mcp: [{ name: 'custom', transport: 'url', url: 'https://x', headers: [], command: '', args: '', env: [] }] })
    const w = mountPanel(d)
    await flushPromises()

    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(w.get('[data-test="mcp-add-desktop"]').text()).toContain('需要桌面镜像')
    expect(w.get('[data-test="mcp-add-browser"]').text()).not.toContain('需要桌面镜像')
    await w.get('[data-test="mcp-add-browser"]').trigger('click')
    await flushPromises()
    await w.get('[data-test="mcp-add"]').trigger('click')
    await w.get('[data-test="mcp-add-desktop"]').trigger('click')
    await flushPromises()
    await w.get('[data-test="mcp-add"]').trigger('click')
    await w.get('[data-test="mcp-add-blender"]').trigger('click')
    await flushPromises()

    expect(d.mcp.map((m) => m.name)).toEqual(['custom', 'chrome-devtools', 'desktop', 'blender'])
    expect(d.mcp[2]).toMatchObject({ transport: 'command', command: '/opt/grasp-runtime/current/bin/grasp-desktop', args: 'mcp' })
    expect(d.mcp[3].env).toEqual([{ k: 'BLENDER_MCP_PORT', v: '6092' }])
    expect(w.findAll('[data-test="mcp-desktop-note"]')).toHaveLength(2)
    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(w.get('[data-test="mcp-add-browser"]').attributes('disabled')).toBeDefined()
    await w.get('[data-test="mcp-add-grasp-tool"]').trigger('click')
    await flushPromises()
    expect(d.mcp[0].name).toBe(GRASP_TOOL)
    await w.get('[data-test="mcp-add"]').trigger('click')
    expect(w.get('[data-test="mcp-mode-custom"]').attributes('aria-pressed')).toBe('true')
    expect(w.find('[data-test="mcp-ops-bar"]').exists()).toBe(false)
    w.unmount()
  })

  it('round-trips the draft through the raw JSON editor', async () => {
    const d = draft({
      mcp: [
        { name: 'a', transport: 'url', url: 'https://a', headers: [{ k: 'H', v: '1' }], command: '', args: '', env: [] },
      ] as never,
    })
    const w = mountPanel(d)
    await flushPromises()
    const vm = w.vm as any

    expect(w.find('[data-test="mcp-raw"]').exists()).toBe(false)
    vm.toggleMcpRaw()
    await flushPromises()
    expect(vm.mcpRaw).toBe(true)
    expect(JSON.parse(vm.mcpRawText)).toEqual([{ name: 'a', url: 'https://a', headers: { H: '1' } }])
    expect(w.find('[data-test="mcp-raw"]').exists()).toBe(true)

    const next = JSON.stringify([{ name: 'b', command: 'npx', args: ['-y', 'pkg'], env: { K: 'v' } }])
    await w.get('[data-test="mcp-raw"]').setValue(next)
    await flushPromises()
    expect(vm.rawError).toBe('')
    expect(d.mcp).toHaveLength(1)
    expect(d.mcp[0].transport).toBe('command')
    expect(d.mcp[0].args).toBe('-y\npkg')
    expect(d.mcp[0].env).toEqual([{ k: 'K', v: 'v' }])
    w.unmount()
  })

  it('reports malformed and non-array raw JSON', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()
    const vm = w.vm as any
    vm.toggleMcpRaw()
    await flushPromises()

    vm.onMcpRaw('{ nope')
    await flushPromises()
    expect(vm.rawError).toBeTruthy()
    expect(w.text()).toContain(vm.rawError)

    vm.onMcpRaw('{"a":1}')
    await flushPromises()
    expect(vm.rawError).toBeTruthy()
    expect(d.mcp).toEqual([])

    for (const value of [null, { name: 1 }, { name: 'a', command: 1 }, { name: 'a', env: { k: false } }]) {
      vm.onMcpRaw(JSON.stringify([value]))
      expect(vm.rawError).toBeTruthy()
      expect(d.mcp).toEqual([])
    }
    vm.onMcpRaw('[]')
    await flushPromises()
    expect(vm.rawError).toBe('')
    w.unmount()
  })

  it('leaves raw mode when the edited agent changes', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()
    const vm = w.vm as any

    vm.toggleMcpRaw()
    vm.onMcpRaw('{ bad')
    await flushPromises()
    expect(vm.mcpRaw).toBe(true)

    d.name = 'agent-b'
    await flushPromises()
    expect(vm.mcpRaw).toBe(false)
    expect(vm.rawError).toBe('')

    // Toggling back off also clears the error.
    vm.toggleMcpRaw()
    vm.toggleMcpRaw()
    expect(vm.mcpRaw).toBe(false)
    w.unmount()
  })

  it('resets the raw buffer when discarding a draft of the same agent', async () => {
    const wrapper = mountPanel(draft())
    await flushPromises()
    const vm = wrapper.vm as any
    vm.toggleMcpRaw()
    vm.onMcpRaw('{ invalid')
    await wrapper.setProps({ draft: draft() })
    expect(vm.mcpRaw).toBe(false)
    expect(vm.rawError).toBe('')
    wrapper.unmount()
  })

  it('keeps header edits local, masks values, checks duplicates and cancels safely', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()
    await w.get('[data-test="mcp-add"]').trigger('click')
    await w.get('[data-test="mcp-add-grasp-tool"]').trigger('click')
    await w.get('[data-test="mcp-card"]').trigger('click')
    expect(w.get('[data-test="mcp-custom-name"]').attributes('readonly')).toBeDefined()
    const pair = w.get('[data-test="mcp-pair"]')
    const value = pair.get('input[type=password]')
    await pair.get('button').trigger('click')
    expect(value.attributes('type')).toBe('text')
    await value.setValue('test')
    await w.get('[data-test="mcp-add-row"]').trigger('click')
    await w.findAll('[data-test="mcp-pair"]')[1].get('input').setValue('Authorization')
    expect(w.find('[role=alert]').exists()).toBe(true)
    expect(w.get('[data-test="mcp-apply"]').attributes('disabled')).toBeDefined()
    await w.findAll('button').find(b => b.text() === '取消')!.trigger('click')
    expect(d.mcp[0].headers).toEqual([{ k: 'Authorization', v: 'Bearer ${GRASP_ARTIFACT_TOKEN}' }])
    w.unmount()
  })

  it('avoids duplicate service names and resets an open editor when switching agents', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()
    await w.get('[data-test="mcp-add"]').trigger('click')
    await w.get('[data-test="mcp-add-desktop"]').trigger('click')
    await w.get('[data-test="mcp-add"]').trigger('click')
    await w.get('[data-test="mcp-mode-custom"]').trigger('click')
    await w.get('[data-test="mcp-custom-name"]').setValue(' desktop ')
    await w.get('[data-test="mcp-url"]').setValue('https://example.com')
    expect(w.get('[data-test="mcp-apply"]').attributes('disabled')).toBeDefined()
    d.name = 'next'
    await flushPromises()
    expect(w.find('[role=dialog]').exists()).toBe(false)
    w.unmount()
  })

  it('opens the config help modal with the draft config root', async () => {
    const d = draft()
    const w = mountPanel(d)
    await flushPromises()

    expect(w.find('[data-test="mcp-help-modal"]').exists()).toBe(false)
    await w.get('[data-test="mcp-help-link"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-test="mcp-help-modal"]').exists()).toBe(true)
    w.unmount()
  })
})
