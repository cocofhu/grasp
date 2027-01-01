// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineComponent, h, nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import capabilities from 'virtual:grasp/plugin-messages/zh-CN'
import nav from '@/locales/zh-CN/nav.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import type { Agent } from '@/plugins/api/transport/apiTypes'

const mocks = vi.hoisted(() => ({
  listAgents: vi.fn(),
  saveAgent: vi.fn(),
  renameAgent: vi.fn(),
  deleteAgent: vi.fn(),
  exportInstallationAgents: vi.fn(),
}))

const breakpointMocks = await vi.hoisted(async () => {
  const vue = await import('vue')
  return { isMobile: vue.ref(false) }
})

vi.mock('@plugins/agent/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/agent/web/contracts/client')>('@plugins/agent/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      listCredentials: async () => ({ items: [] }),
      listModelConfigurations: async () => ({ items: [] }),
      listModelConnections: async () => ({ items: [] }),
      listToolCapabilities: async () => ({ items: [] }),
      listMcpPresets: async () => ({
        presets: [
          { id: 'grasp-tool', requiresDesktop: false, server: { name: 'grasp-tool', url: '${GRASP_ARTIFACT_URL}' } },
          { id: 'browser', requiresDesktop: false, server: { name: 'chrome-devtools', command: 'chrome-devtools-mcp' } },
        ],
      }),
      listAgents: mocks.listAgents,
      saveAgent: mocks.saveAgent,
      renameAgent: mocks.renameAgent,
      deleteAgent: mocks.deleteAgent,
      exportInstallationAgents: mocks.exportInstallationAgents,
    },
  }
})

vi.mock('@plugins/identity/web/contracts/useInstallationContext', async () => {
  const { ref } = await import('vue')
  const installation = ref({ name: 'Default', description: '', variables: [] })
  return { useInstallationContext: () => ({ installation, ensureLoaded: vi.fn(async () => installation.value), reload: vi.fn(async () => installation.value) }) }
})

vi.mock('@/plugins/api/composables/useBreakpoint', () => ({
  useBreakpoint: () => ({ isMobile: breakpointMocks.isMobile }),
}))

import AgentStudioView from './AgentStudioView.vue'

const ButtonStub = defineComponent({
  inheritAttrs: false,
  template: '<button v-bind="$attrs"><slot /></button>',
})
const CodeEditorStub = defineComponent({
  props: { modelValue: String },
  emits: ['update:modelValue'],
  template: '<textarea data-test="code-editor" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
})

function agent(region?: string): Agent {
  return {
    name: 'legacy',
    acpBackend: 'codebuddy',
    files: [],
    mcp: [],
    env: region === undefined ? {} : { GRASP_CODEBUDDY_REGION: region },
    layout: { configRoot: '/root/.codebuddy', workspaceDir: '/root/workspace' },
  }
}

async function createStudioRouter(query: Record<string, string> = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/agents', component: { render: () => h('div') } },
    ],
  })
  await router.push({ path: '/agents', query })
  await router.isReady()
  return router
}

const mountedWrappers: Array<{ unmount: () => void }> = []

function trackMount<T extends { unmount: () => void }>(wrapper: T): T {
  mountedWrappers.push(wrapper)
  return wrapper
}

function removeStudioToasts() {
  document.querySelectorAll('[data-test="studio-toast"]').forEach((el) => el.remove())
}

async function mountStudio(query: Record<string, string> = {}, { stubSidebar = true } = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  const router = await createStudioRouter(query)
  return trackMount(
    mount(AgentStudioView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          AppButton: ButtonStub,
          Icon: true,
          AppModal: { props: { open: Boolean }, template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
          CodeEditor: CodeEditorStub,
          MarkdownSplitEditor: true,
          AgentGitGuide: true,
          AgentCreateWizard: true,
          AgentSidebar: stubSidebar,
        },
      },
    }),
  )
}

async function editCustomEnvironment(wrapper: Awaited<ReturnType<typeof mountStudio>>, value: string) {
  await wrapper.findAll('button').find(button => button.text().startsWith('环境变量'))!.trigger('click')
  await wrapper.findAll('button').find(button => button.text() === '原始 JSON')!.trigger('click')
  await wrapper.get('[data-test="code-editor"]').setValue(JSON.stringify({ STUDIO_FEATURE: value }))
  await wrapper.findAll('button').find(button => button.text() === '模型组')!.trigger('click')
}

beforeEach(() => {
  removeStudioToasts()
  vi.clearAllMocks()
  breakpointMocks.isMobile.value = false
  mocks.saveAgent.mockImplementation(async (payload: Agent) => payload)
  mocks.deleteAgent.mockResolvedValue({ status: 'ok' })
})

afterEach(() => {
  while (mountedWrappers.length) {
    mountedWrappers.pop()?.unmount()
  }
  removeStudioToasts()
})

describe('Agent Studio save feedback', () => {
  it('focuses new environment rows and keeps incomplete and duplicate rows out of saves', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agent(), acpBackend: 'codex', env: { FLAG: 'saved' } }])
    const wrapper = await mountStudio({ agent: 'legacy', studioTab: 'env' })
    await flushPromises()
    await wrapper.get('[data-test="env-add"]').trigger('click')
    const name = wrapper.findAll('[data-test="env-key"]')[1]!
    await wrapper.findAll('input[placeholder="value"]')[1]!.setValue('saved')
    await wrapper.get('[data-test="studio-save"]').trigger('click')
    expect(wrapper.text()).toContain('补上变量名')
    await name.setValue(' FLAG ')
    await wrapper.get('[data-test="studio-save"]').trigger('click')
    expect(wrapper.text()).toContain('变量名重复')
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    await name.setValue('NEW_FLAG')
    expect(wrapper.text()).not.toContain('变量名重复')
    await name.trigger('keydown', { key: 's', metaKey: true })
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0].env).toEqual({ FLAG: 'saved', NEW_FLAG: 'saved' })
  })

  it.each(['mcp', 'env'])('retains invalid %s JSON across tabs and blocks saving stale values', async tab => {
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio({ agent: 'legacy', studioTab: tab })
    await flushPromises()
    await wrapper.get(`[data-test="${tab}-toggle-raw"]`).trigger('click')
    const editor = () => wrapper.get('[data-test="code-editor"]')
    const valid = tab === 'env' ? '{"EXAMPLE":"value"}' : '[{"name":"docs","url":"https://docs.example.test"}]'
    await editor().setValue(valid)
    await editor().setValue(valid.slice(0, -1))
    await wrapper.get('[data-studio-tab="instructions"]').trigger('click')
    await flushPromises()
    expect(wrapper.find(`[data-studio-tab="${tab}"] [data-test="tab-unsaved"]`).exists()).toBe(true)
    await wrapper.get('[data-test="studio-save"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('请先修正')
    expect(editor().element).toMatchObject({ value: valid.slice(0, -1) })
    await editor().setValue(valid)
    await editor().trigger('keydown', { key: 's', ctrlKey: true })
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    expect(mocks.saveAgent.mock.calls[0][0][tab]).toMatchObject(JSON.parse(valid))
    expect(wrapper.find('[data-test="tab-unsaved"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="studio-save"]').text()).toBe('已保存')
  })

  it('retries a failed permission without sending the environment draft', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agent(), capabilities: {} }])
    mocks.saveAgent.mockRejectedValueOnce(new Error('offline'))
    const wrapper = await mountStudio()
    await flushPromises()
    await editCustomEnvironment(wrapper, 'not ready')
    await wrapper.get('[data-studio-tab="capabilities"]').trigger('click')
    await flushPromises()
    const toggle = wrapper.get('[data-testid="caps-tool-send_message"]')
    await toggle.trigger('click')
    await flushPromises()
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(wrapper.get('[data-test="studio-autosave-error"]').text()).toContain('offline')
    expect(wrapper.findAll('[data-test="tab-unsaved"]')).toHaveLength(2)
    await wrapper.get('[data-test="studio-retry"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(2)
    expect(mocks.saveAgent.mock.calls[1][0].env).not.toHaveProperty('STUDIO_FEATURE')
    expect(mocks.saveAgent.mock.calls[1][0].capabilities.tools).toEqual(['send_message'])
    expect(wrapper.find('[data-test="studio-autosave-error"]').exists()).toBe(false)
    expect(wrapper.get('[data-studio-tab="env"]').find('[data-test="tab-unsaved"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="tab-unsaved"]')).toHaveLength(1)
  })
})

describe('AgentStudio region UI', () => {
  it('does not offer a site picker; the model group owns the site', async () => {
    mocks.listAgents.mockResolvedValue([agent('ioa')])
    const wrapper = await mountStudio()
    await flushPromises()
    await wrapper.findAll('button').find((item) => item.text() === '模型组')!.trigger('click')

    expect(wrapper.find('[data-testid="agent-model-region"]').exists()).toBe(false)
  })

  it('preserves special CodeBuddy region when saving without site interaction', async () => {
    mocks.listAgents.mockResolvedValue([agent('ioa')])
    const wrapper = await mountStudio()
    await flushPromises()
    await wrapper.findAll('button').find((item) => item.text() === '模型组')!.trigger('click')

    await editCustomEnvironment(wrapper, 'preserve-region')
    await wrapper.findAll('button').find((item) => item.text() === '保存')!.trigger('click')
    await flushPromises()

    expect(mocks.saveAgent).toHaveBeenCalledWith(
      expect.objectContaining({
        env: { GRASP_CODEBUDDY_REGION: 'ioa', STUDIO_FEATURE: 'preserve-region' },
        layout: expect.objectContaining({ workspaceDir: '/root/workspace' }),
      }),
    )
  })

  it('hydrates a missing region without false dirty; later save still writes international default', async () => {
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio()
    await flushPromises()

    expect(wrapper.text()).not.toContain('未保存')
    await wrapper.findAll('button').find((item) => item.text() === '模型组')!.trigger('click')
    await editCustomEnvironment(wrapper, 'hydrated-region')
    expect(wrapper.text()).toContain('未保存')
    await wrapper.findAll('button').find((item) => item.text() === '保存')!.trigger('click')
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledWith(
      expect.objectContaining({
        env: { GRASP_CODEBUDDY_REGION: 'public', STUDIO_FEATURE: 'hydrated-region' },
        layout: expect.objectContaining({ workspaceDir: '/root/workspace' }),
      }),
    )
  })

  it('normalizes Raw JSON conflicts without overriding the ACP site selection', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudio()
    await flushPromises()
    await wrapper.get('[data-studio-tab="env"]').trigger('click')
    await wrapper.findAll('button').find((item) => item.text() === '原始 JSON')!.trigger('click')
    await wrapper.get('[data-test="code-editor"]').setValue(
      JSON.stringify({
        GRASP_CODEBUDDY_REGION: 'internal',
        GRASP_TRAE_REGION: 'cn',
        OTHER: 'ok',
      }),
    )
    await wrapper.findAll('button').find((item) => item.text() === '保存')!.trigger('click')
    await flushPromises()

    expect(mocks.saveAgent).toHaveBeenCalledWith(
      expect.objectContaining({
        env: { GRASP_CODEBUDDY_REGION: 'public', OTHER: 'ok' },
      }),
    )
  })
})

describe('AgentStudio MCP tab', () => {
  async function openMcpTab(wrapper: Awaited<ReturnType<typeof mountStudio>>) {
    await wrapper.findAll('button').find((item) => item.text().startsWith('MCP'))!.trigger('click')
    await flushPromises()
  }

  it('saves the preset alone and keeps other tabs dirty until their own save', async () => {
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio()
    await flushPromises()
    await editCustomEnvironment(wrapper, 'draft')
    await openMcpTab(wrapper)

    await wrapper.get('[data-test="mcp-add"]').trigger('click')
    await wrapper.get('[data-test="mcp-add-browser"]').trigger('click')
    await flushPromises()
    const browser = { name: 'chrome-devtools', command: 'chrome-devtools-mcp' }
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    expect(mocks.saveAgent.mock.calls[0][0].mcp).toMatchObject([browser])
    expect(mocks.saveAgent.mock.calls[0][0].env).not.toHaveProperty('STUDIO_FEATURE')
    expect(wrapper.get('[data-test="studio-save"]').attributes('disabled')).toBeUndefined()

    await wrapper.get('[data-test="studio-save"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[1][0]).toMatchObject({
      env: { STUDIO_FEATURE: 'draft' }, mcp: [browser],
    })
    expect(wrapper.get('[data-test="studio-save"]').attributes('disabled')).toBeDefined()
  })

  it('waits for a confirmed write and retains the custom form on failure for retry', async () => {
    mocks.listAgents.mockResolvedValue([agent()])
    let rejectSave!: (error: Error) => void
    mocks.saveAgent.mockReturnValueOnce(new Promise((_, reject) => { rejectSave = reject }))
    const wrapper = await mountStudio()
    await flushPromises()
    await openMcpTab(wrapper)
    await wrapper.get('[data-test="mcp-add"]').trigger('click')
    await wrapper.get('[data-test="mcp-mode-custom"]').trigger('click')
    await wrapper.get('[data-test="mcp-custom-name"]').setValue('docs')
    await wrapper.get('[data-test="mcp-url"]').setValue('https://docs.example.test/mcp')
    const apply = wrapper.get('[data-test="mcp-apply"]')
    expect(apply.text()).toBe('添加并保存')
    await apply.trigger('click')
    expect(apply.attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-mcp-name="docs"]').exists()).toBe(false)
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)

    rejectSave(new Error('write denied'))
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('write denied')
    expect(wrapper.find('[data-mcp-name="docs"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="mcp-url"]').element).toMatchObject({ value: 'https://docs.example.test/mcp' })
    await apply.trigger('click')
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-test="mcp-apply"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-mcp-name="docs"]')).toHaveLength(1)
    expect(wrapper.get('[data-test="studio-save"]').text()).toBe('已保存')
  })

  it('preserves exact pasted command arguments and rejects invalid array edits', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agent(), mcp: [] }])
    const wrapper = await mountStudio({ agent: 'legacy', studioTab: 'mcp' })
    await flushPromises()
    await wrapper.get('[data-test="mcp-add"]').trigger('click')
    await wrapper.get('[data-test="mcp-mode-custom"]').trigger('click')
    const args = ['--name', '  spaced  ', '', '--text', 'line1\nline2']
    const text = JSON.stringify({ mcpServers: { demo: { command: 'example', args } } })
    await wrapper.get('[data-test="mcp-custom-name"]').trigger('paste', { clipboardData: { getData: () => text } })
    const field = wrapper.get('[data-test="mcp-args"]')
    const apply = wrapper.get('[data-test="mcp-apply"]')
    expect(JSON.parse((field.element as HTMLTextAreaElement).value)).toEqual(args)
    await field.setValue('["bad", 1]')
    expect(apply.attributes('disabled')).toBeDefined()
    await field.setValue(JSON.stringify(args))
    await apply.trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0].mcp[0].args).toEqual(args)
    expect(wrapper.get('[data-mcp-name="demo"]').text()).toContain('5 个参数')
  })

  it('previews pasted mcpServers JSON in the custom form before saving alongside existing servers', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agent(), mcp: [{ name: 'existing', command: 'existing' }] }])
    const wrapper = await mountStudio({ agent: 'legacy', studioTab: 'mcp' })
    await flushPromises()
    await wrapper.get('[data-test="mcp-add"]').trigger('click')
    await wrapper.get('[data-test="mcp-mode-custom"]').trigger('click')
    const name = wrapper.get('[data-test="mcp-custom-name"]')
    const paste = (text: string) => name.trigger('paste', { clipboardData: { getData: () => text } })
    const logs = { url: 'https://logs.example.test/mcp', headers: { Authorization: 'Bearer demo' } }
    await paste(JSON.stringify({ mcpServers: { one: logs, two: logs } }))
    expect(wrapper.text()).toContain('只包含一个')
    expect(name.element).toMatchObject({ value: '' })
    await paste(JSON.stringify({ mcpServers: { logs } }))
    expect(name.element).toMatchObject({ value: 'logs' })
    expect(wrapper.get('[data-test="mcp-url"]').element).toMatchObject({ value: logs.url })
    expect(wrapper.get('[data-test="mcp-pair"] input[type="password"]').element).toMatchObject({ value: logs.headers.Authorization })
    expect(wrapper.text()).not.toContain('Bearer demo')
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    await paste(JSON.stringify({ mcpServers: { other: logs } }))
    expect(name.element).toMatchObject({ value: 'logs' })
    await wrapper.get('[data-test="mcp-apply"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0].mcp).toMatchObject([{ name: 'existing' }, { name: 'logs', ...logs }])
  })

  it('offers quick-add services with names and descriptions inside Add', async () => {
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio()
    await flushPromises()
    await openMcpTab(wrapper)

    expect(wrapper.find('[data-test="mcp-ops-bar"]').exists()).toBe(false)
    await wrapper.get('[data-test="mcp-add"]').trigger('click')
    const btn = wrapper.get('[data-test="mcp-add-grasp-tool"]')
    expect(btn.attributes('aria-label')).toBe('添加 Grasp Tool')
    expect(btn.text()).toContain('管理产物和文件')
    expect(wrapper.get('[data-test="mcp-add-browser"]').text()).toContain('浏览器')
    for (const retired of ['mcp-add-memory', 'mcp-add-context', 'mcp-add-scheduler']) {
      expect(wrapper.find(`[data-test="${retired}"]`).exists()).toBe(false)
    }
  })

  it('renders grasp-tool as a platform card', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        ...agent(),
        mcp: [
          {
            name: 'grasp-tool',
            url: '${GRASP_ARTIFACT_URL}',
            headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' },
          },
        ],
      },
    ])
    const wrapper = await mountStudio()
    await flushPromises()
    await openMcpTab(wrapper)

    expect(wrapper.text()).not.toContain('Agent 通用平台 MCP')
    expect(wrapper.text()).not.toContain('GRASP_MEMORY_URL')
    expect(wrapper.text()).not.toContain('会话启动时，所选服务写入')
    expect(wrapper.text()).not.toContain('会话级变量(运行时替换')
    expect(wrapper.get('[data-test="mcp-help-link"]').text()).toBe('帮助')
    expect(wrapper.find('[data-test="mcp-add-grasp-tool"]').exists()).toBe(false)
    expect(wrapper.get('[data-mcp-name="grasp-tool"] [data-test="mcp-display-name"]').text()).toBe('Grasp Tool')
    expect(wrapper.get('[data-mcp-name="grasp-tool"] [data-test="mcp-preset-key"]').text()).toBe('grasp-tool')
    expect(wrapper.get('[data-mcp-name="grasp-tool"] [data-test="mcp-scope-note"]').text()).toContain('当前会话的产物服务')
    expect(wrapper.findAll('input').filter((el) => (el.element as HTMLInputElement).value === 'grasp-tool')).toHaveLength(0)
  })

  it('drops platform display after renaming grasp-tool in raw JSON', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        ...agent(),
        mcp: [
          {
            name: 'grasp-tool',
            url: '${GRASP_ARTIFACT_URL}',
            headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' },
          },
        ],
      },
    ])
    const wrapper = await mountStudio()
    await flushPromises()
    await openMcpTab(wrapper)

    expect(wrapper.find('[data-mcp-name="grasp-tool"] [data-test="mcp-scope-note"]').exists()).toBe(true)
    expect(wrapper.get('[data-mcp-name="grasp-tool"] [data-test="mcp-display-name"]').text()).toBe('Grasp Tool')
    await wrapper.findAll('button').find((item) => item.text() === '原始 JSON')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="mcp-help-link"]').exists()).toBe(false)
    await wrapper.get('[data-test="code-editor"]').setValue(
      JSON.stringify([
        {
          name: 'grasp_tool',
          url: '${GRASP_ARTIFACT_URL}',
          headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' },
        },
      ]),
    )
    await wrapper.findAll('button').find((item) => item.text() === '返回卡片')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-mcp-name="grasp-tool"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="mcp-scope-note"]').exists()).toBe(false)
    expect(wrapper.get('[data-mcp-name="grasp_tool"] [data-test="mcp-display-name"]').text()).toBe('grasp_tool')
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    expect(wrapper.find('[data-test="mcp-help-link"]').exists()).toBe(true)
  })

  it('removing a custom MCP keeps grasp-tool intact', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        ...agent(),
        mcp: [
          {
            name: 'grasp-tool',
            url: '${GRASP_ARTIFACT_URL}',
            headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' },
          },
          {
            name: 'docs',
            url: 'https://docs.example.test/mcp',
          },
        ],
      },
    ])
    const wrapper = await mountStudio()
    await flushPromises()
    await openMcpTab(wrapper)

    await wrapper.get('[data-mcp-name="docs"]').trigger('click')
    await wrapper.get('[data-test="mcp-remove"]').trigger('click')
    expect(wrapper.find('[data-mcp-name="docs"]').exists()).toBe(true)
    await wrapper.get('[data-test="mcp-confirm-remove"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-mcp-name="docs"]').exists()).toBe(false)
    expect(wrapper.find('[data-mcp-name="grasp-tool"]').exists()).toBe(true)
    expect(mocks.saveAgent.mock.calls[0][0].mcp).toMatchObject([{ name: 'grasp-tool' }])
  })
})

describe('AgentStudio MCP config help', () => {
  const HelpAppModalStub = defineComponent({
    props: { open: Boolean, title: String, width: Number },
    emits: ['close'],
    template:
      '<div v-if="open" data-test="help-modal" :data-width="width">' +
      '<h2>{{ title }}</h2><div data-test="help-scroll"><slot /></div><slot name="footer" />' +
      '</div>',
  })

  async function mountStudioWithMcpHelp() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: HelpAppModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: true,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: true,
          },
        },
      }),
    )
  }

  async function openMcpTab(wrapper: Awaited<ReturnType<typeof mountStudioWithMcpHelp>>) {
    await wrapper.findAll('button').find((item) => item.text().startsWith('MCP'))!.trigger('click')
    await flushPromises()
  }

  it('hides variable docs until help opens on run', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        ...agent(),
        mcp: [
          {
            name: 'grasp-tool',
            url: '${GRASP_ARTIFACT_URL}',
            headers: { Authorization: 'Bearer ${GRASP_ARTIFACT_TOKEN}' },
          },
        ],
      },
    ])
    const wrapper = await mountStudioWithMcpHelp()
    await flushPromises()
    await openMcpTab(wrapper)

    expect(wrapper.get('[data-test="mcp-help-link"]').text()).toBe('帮助')
    expect(wrapper.text()).not.toContain('会话启动时，所选服务写入')
    expect(wrapper.text()).not.toContain('Agent 通用平台 MCP')
    expect(wrapper.text()).not.toContain('GRASP_MEMORY_URL')

    await wrapper.get('[data-test="mcp-help-link"]').trigger('click')
    await flushPromises()
    const modal = wrapper.get('[data-test="help-modal"]')
    expect(modal.attributes('data-width')).toBe('640')
    expect(modal.text()).toContain('MCP 配置帮助')
    expect(modal.text()).toContain('会话启动时，所选服务写入')
    expect(modal.text()).toContain('/root/.codebuddy/mcp.json')
    expect(modal.text()).toContain('GRASP_ARTIFACT_URL')
    expect(wrapper.find('[data-test="mcp-help-session"]').exists()).toBe(true)
    expect(modal.text()).not.toContain('GRASP_MEMORY_URL')
    expect(wrapper.find('[data-help-chip]').exists()).toBe(false)
  })

  it('hides help in raw JSON and keeps mcp draft after closing help', async () => {
    mocks.listAgents.mockResolvedValue([
      {
        ...agent(),
        mcp: [
          {
            name: 'custom-draft',
            url: 'https://example.test/sse',
          },
        ],
      },
    ])
    const wrapper = await mountStudioWithMcpHelp()
    await flushPromises()
    await openMcpTab(wrapper)

    await wrapper.get('[data-mcp-name="custom-draft"]').trigger('click')
    const nameInput = wrapper.get('[data-test="mcp-custom-name"]')
    await nameInput.setValue('custom-kept')
    expect((nameInput.element as HTMLInputElement).value).toBe('custom-kept')
    await wrapper.get('[data-test="mcp-apply"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0].mcp).toMatchObject([{ name: 'custom-kept' }])

    await wrapper.findAll('button').find((item) => item.text() === '原始 JSON')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="mcp-help-link"]').exists()).toBe(false)

    await wrapper.findAll('button').find((item) => item.text() === '返回卡片')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="mcp-help-link"]').exists()).toBe(true)

    await wrapper.get('[data-test="mcp-help-link"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="help-modal"]').exists()).toBe(true)
    await wrapper.get('[data-test="mcp-help-got-it"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="help-modal"]').exists()).toBe(false)
    expect(wrapper.get('[data-mcp-name="custom-kept"] [data-test="mcp-display-name"]').text()).toBe('custom-kept')
  })
})

describe('AgentStudio list context actions', () => {
  const ModalStub = defineComponent({
    props: { open: Boolean, title: String },
    emits: ['close'],
    template: '<div v-if="open" data-test="modal"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>',
  })

  async function mountRenameStudio() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: ModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: true,
            AgentGitGuide: true,
            AgentCreateWizard: true,
          },
        },
      }),
    )
  }

  async function openRowAction(wrapper: Awaited<ReturnType<typeof mountRenameStudio>>, name: string, action: 'rename' | 'delete') {
    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 36, clientY: 48 })
    wrapper.get(`[data-resource-key="${name}"]`).element.dispatchEvent(event)
    await flushPromises()
    expect(event.defaultPrevented).toBe(true)
    const item = document.querySelector<HTMLButtonElement>(`[data-testid="agent-row-${action}"]`)
    expect(item).toBeTruthy()
    item!.click()
    await flushPromises()
  }

  it('does not render Agent management and keeps the header name read-only', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountRenameStudio()
    await flushPromises()

    expect(wrapper.text()).not.toContain('Agent 管理')
    expect(wrapper.find('[data-test="manage-search"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agent-tree-manage"]').exists()).toBe(false)

    await wrapper.findAll('button').find((item) => item.text() === '模型组')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('名称请在 Agent 管理中重命名')
    expect(wrapper.text()).not.toContain('Rename this agent in Agent management')
    expect(wrapper.get('[data-testid="agent-switcher-trigger"]').text()).toBe('legacy')
  })

  it('offers regular editing actions for existing role names', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agent('public'), name: '需求澄清' },
      { ...agent('public'), name: '自建' },
    ])
    const wrapper = await mountRenameStudio()
    await flushPromises()
    await openRowAction(wrapper, '需求澄清', 'rename')
    expect(wrapper.text()).toContain('重命名 Agent')
    expect(wrapper.find('[data-test="modal"] input').element).toHaveProperty('value', '需求澄清')
  })

  it('rename from the row menu shows the cascade hint and cancel does not rename', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountRenameStudio()
    await flushPromises()
    expect(wrapper.get('[data-resource-key="legacy"]').attributes('aria-current')).toBe('true')

    await openRowAction(wrapper, 'legacy', 'rename')
    expect(wrapper.get('[data-resource-key="legacy"]').attributes('aria-current')).toBe('true')
    expect(wrapper.text()).toContain('同时更新助手目录')
    await wrapper.findAll('button').find((b) => b.text() === '取消')!.trigger('click')
    await flushPromises()
    expect(mocks.renameAgent).not.toHaveBeenCalled()
  })

  it('renaming a row that is not selected does not switch the open agent', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agent('public'), name: 'legacy' },
      { ...agent('public'), name: 'other' },
    ])
    mocks.renameAgent.mockResolvedValueOnce({ ...agent('public'), name: 'other2' })
    const wrapper = await mountRenameStudio()
    await flushPromises()
    expect(wrapper.get('[data-resource-key="legacy"]').attributes('aria-current')).toBe('true')

    await openRowAction(wrapper, 'other', 'rename')
    const input = wrapper.findAll('input').find((el) => (el.element as HTMLInputElement).value === 'other')!
    await input.setValue('other2')
    await wrapper.findAll('button').find((b) => b.text() === '确定')!.trigger('click')
    await flushPromises()

    expect(mocks.renameAgent).toHaveBeenCalledWith('other', 'other2')
    expect(wrapper.get('[data-resource-key="legacy"]').attributes('aria-current')).toBe('true')
    expect(wrapper.get('[data-resource-key="other2"]').attributes('aria-current')).toBeUndefined()
    expect(wrapper.get('[data-testid="agent-switcher-trigger"]').text()).toBe('legacy')
  })

  it('shows a confirmation after each successful rename', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    mocks.renameAgent
      .mockResolvedValueOnce({ ...agent('public'), name: 'legacy2' })
      .mockResolvedValueOnce({ ...agent('public'), name: 'legacy3' })

    const wrapper = await mountRenameStudio()
    await flushPromises()

    const renameInput = () =>
      wrapper.findAll('input').find((el) => {
        const node = el.element as HTMLInputElement
        return node.type !== 'file' && (node.value === 'legacy' || node.value === 'legacy2' || node.value === 'legacy3')
      })!

    await openRowAction(wrapper, 'legacy', 'rename')
    await renameInput().setValue('legacy2')
    await wrapper.findAll('button').find((b) => b.text() === '确定')!.trigger('click')
    await flushPromises()
    expect(mocks.renameAgent).toHaveBeenCalledWith('legacy', 'legacy2')
    expect(document.body.textContent || '').toContain('改名成功')

    await openRowAction(wrapper, 'legacy2', 'rename')
    await renameInput().setValue('legacy3')
    await wrapper.findAll('button').find((b) => b.text() === '确定')!.trigger('click')
    await flushPromises()
    expect(mocks.renameAgent).toHaveBeenCalledWith('legacy2', 'legacy3')
    const body = document.body.textContent || ''
    expect(body).toContain('改名成功')
  })

  it('delete confirm names the agent, and deleting the open agent clears selection', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agent('public'), name: 'legacy' },
      { ...agent('public'), name: 'other' },
    ])
    const wrapper = await mountRenameStudio()
    await flushPromises()

    await openRowAction(wrapper, 'other', 'delete')
    expect(wrapper.text()).toContain('other')
    expect(wrapper.text()).toContain('不可恢复')
    const confirm = wrapper.findAll('button').find((b) => b.text() === '删除')!
    expect(confirm.attributes('variant')).toBe('danger')
    await wrapper.findAll('button').find((b) => b.text() === '取消')!.trigger('click')
    await flushPromises()
    expect(mocks.deleteAgent).not.toHaveBeenCalled()
    expect(wrapper.find('[data-resource-key="other"]').exists()).toBe(true)

    await openRowAction(wrapper, 'legacy', 'delete')
    await wrapper.findAll('button').find((b) => b.text() === '删除')!.trigger('click')
    await flushPromises()
    expect(mocks.deleteAgent).toHaveBeenCalledWith('legacy')
    expect(wrapper.find('[data-resource-key="legacy"]').exists()).toBe(false)
    expect(wrapper.get('[data-resource-key="other"]').attributes('aria-current')).toBeUndefined()
    expect(wrapper.text()).toContain('未选中 Agent。')
    expect(wrapper.get('[data-testid="agent-switcher-trigger"]').text()).toBe('选择智能体')
  })
})

describe('AgentStudio mobile core path', () => {
  const ModalStub = defineComponent({
    props: { open: Boolean, title: String },
    emits: ['close'],
    template: '<div v-if="open" data-test="modal"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>',
  })
  const MdStub = defineComponent({
    props: { modelValue: String, filePath: String, variant: String },
    emits: ['update:modelValue'],
    template:
      '<div data-test="md-editor" :data-variant="variant">' +
      '<textarea :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />' +
      '</div>',
  })

  function agentWithFiles(): Agent {
    return {
      ...agent('public'),
      files: [
        { path: 'AGENTS.md', content: '# hello\n' },
        { path: 'rules/system.md', content: '---\ntitle: system\n---\n\n# rule\n' },
      ],
    }
  }

  async function mountMobileStudio() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: ModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: MdStub,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: true,
          },
        },
      }),
    )
  }

  beforeEach(() => {
    breakpointMocks.isMobile.value = true
  })

  it('opens AGENTS.md directly with the stacked editor and no root file explorer', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()
    expect(wrapper.get('[data-test="md-editor"]').attributes('data-variant')).toBe('stack')
    expect(wrapper.get('textarea').element.value).toBe('# hello\n')
    expect(wrapper.text()).not.toContain('AGENTS.md')
    expect(wrapper.text()).not.toContain('rules')
    expect(wrapper.find('[data-studio-tab="files"]').exists()).toBe(false)
  })

  it('preserves existing custom files and the instruction draft through tabs and save', async () => {
    const original = agentWithFiles()
    mocks.listAgents.mockResolvedValue([original])
    const wrapper = await mountMobileStudio()
    await flushPromises()
    await wrapper.get('[data-test="md-editor"] textarea').setValue('# revised')
    await wrapper.get('[data-studio-tab="mcp"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="agent-mcp"]').exists()).toBe(true)
    await wrapper.get('[data-studio-tab="instructions"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('textarea').element.value).toBe('# revised')
    await wrapper.get('[data-test="studio-save"]').trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls.at(-1)?.[0].files).toEqual([
      { path: 'AGENTS.md', content: '# revised' }, original.files![1],
    ])
    expect(wrapper.text()).toContain('已保存')
  })

  it('keeps the draft and switch prompt when saving instructions fails', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agentWithFiles(), name: 'alpha' }, { ...agentWithFiles(), name: 'beta' }])
    mocks.saveAgent.mockRejectedValueOnce(new Error('save failed'))
    const wrapper = await mountMobileStudio()
    await flushPromises()
    await wrapper.get('[data-test="md-editor"] textarea').setValue('# dirty')
    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    sheetAgent('beta').click()
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === '保存并切换')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('有未保存的修改')
    expect(wrapper.text()).toContain('save failed')
    expect(wrapper.get('textarea').element.value).toBe('# dirty')
  })

  it('shows desktop-only tip for non-core tabs including meta', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.findAll('button').find((b) => b.text() === '模型组')!.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('建议在桌面使用')
    expect(wrapper.text()).not.toContain('ACP 后端')
    expect(wrapper.find('[data-testid="studio-mobile-back-instructions"]').exists()).toBe(true)
    await wrapper.get('[data-testid="studio-mobile-back-instructions"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).not.toContain('建议在桌面使用')
  })

  it('offers MCP cards on mobile and keeps the environment editor desktop-only', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    for (const label of ['MCP', '环境变量']) {
      const btn = wrapper.findAll('button').find((b) => b.text().startsWith(label))
      expect(btn).toBeTruthy()
      await btn!.trigger('click')
      await flushPromises()
      expect(wrapper.text().includes('建议在桌面使用')).toBe(label === '环境变量')
    }
  })

  it('auto-saves tool permissions on mobile and retains changes across tabs', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agentWithFiles(), name: 'alpha', capabilities: { tools: ['send_message'] } }])
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages, ...capabilities } },
    })
    const router = await createStudioRouter({ agent: 'alpha', studioTab: 'capabilities' })
    const wrapper = trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: ModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: MdStub,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: true,
          },
        },
      }),
    )
    await flushPromises()
    expect(wrapper.text()).not.toContain('建议在桌面使用')
    const handoff = '[data-testid="caps-tool-send_message"]'
    expect(wrapper.get(handoff).attributes('aria-checked')).toBe('true')
    await wrapper.get(handoff).trigger('click')
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-studio-tab="instructions"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-studio-tab="capabilities"]').trigger('click')
    await flushPromises()
    expect(wrapper.get(handoff).attributes('aria-checked')).toBe('false')
    expect(mocks.saveAgent.mock.calls.at(-1)?.[0]).toMatchObject({ name: 'alpha', capabilities: {} })
    expect(wrapper.find('[data-test="studio-save"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows switch entry and opens the sidebar sheet tree', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agentWithFiles(), name: 'alpha' },
      { ...agentWithFiles(), name: 'beta' },
    ])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    const switchBtn = wrapper.get('[data-test="sidebar-switch"]')
    expect(switchBtn.attributes('title')).toContain('切换')
    await switchBtn.trigger('click')
    await flushPromises()

    const sheet = document.querySelector('[data-test="sidebar-sheet"]')
    expect(sheet).toBeTruthy()
    expect(sheet!.textContent).toContain('Agent')
    expect(sheet!.querySelector('[data-resource-key="alpha"]')).toBeTruthy()
    expect(sheet!.querySelector('[data-resource-key="beta"]')).toBeTruthy()
    wrapper.unmount()
  })

  function sheetAgent(name: string) {
    return document.querySelector(
      `[data-test="sidebar-sheet"] [data-resource-key="${name}"]`,
    ) as HTMLElement
  }

  it('switches agent without dirty and closes sheet', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agentWithFiles(), name: 'alpha' },
      {
        ...agentWithFiles(),
        name: 'beta',
        files: [{ path: 'AGENTS.md', content: '# beta\n' }],
      },
    ])
    const wrapper = await mountMobileStudio()
    await flushPromises()
    expect(wrapper.text()).toContain('alpha')

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    const betaBtn = sheetAgent('beta')
    expect(betaBtn).toBeTruthy()
    betaBtn.click()
    await flushPromises()

    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeNull()
    expect(wrapper.text()).toContain('beta')
    expect(wrapper.get('textarea').element.value).toBe('# beta\n')
    wrapper.unmount()
  })

  it('dirty switch shows three actions; cancel keeps sheet and dirty state', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agentWithFiles(), name: 'alpha' },
      { ...agentWithFiles(), name: 'beta' },
    ])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="md-editor"] textarea').setValue('# dirty\n')
    await flushPromises()
    expect(wrapper.text()).toContain('未保存')

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    const betaBtn = sheetAgent('beta')
    betaBtn.click()
    await flushPromises()

    expect(wrapper.text()).toContain('保存并切换')
    expect(wrapper.text()).toContain('丢弃并切换')
    expect(wrapper.text()).toContain('取消')
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeTruthy()

    await wrapper.findAll('button').find((b) => b.text() === '取消')!.trigger('click')
    await flushPromises()

    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeTruthy()
    expect(wrapper.text()).toContain('未保存')
    expect(wrapper.text()).toContain('alpha')
    wrapper.unmount()
  })

  it('dirty switch save-and-switch closes sheet and selects target agent', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agentWithFiles(), name: 'alpha' },
      {
        ...agentWithFiles(),
        name: 'beta',
        files: [{ path: 'AGENTS.md', content: '# beta\n' }],
      },
    ])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="md-editor"] textarea').setValue('# dirty save\n')
    await flushPromises()
    expect(wrapper.text()).toContain('未保存')

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    const betaBtn = sheetAgent('beta')
    betaBtn.click()
    await flushPromises()

    await wrapper.findAll('button').find((b) => b.text() === '保存并切换')!.trigger('click')
    await flushPromises()

    expect(mocks.saveAgent).toHaveBeenCalled()
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeNull()
    expect(wrapper.text()).toContain('beta')
    expect(wrapper.get('textarea').element.value).toBe('# beta\n')
    expect(wrapper.text()).not.toContain('未保存')
    wrapper.unmount()
  })

  it('dirty switch discard-and-switch closes sheet and selects target agent', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agentWithFiles(), name: 'alpha' },
      {
        ...agentWithFiles(),
        name: 'beta',
        files: [{ path: 'AGENTS.md', content: '# beta\n' }],
      },
    ])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="md-editor"] textarea').setValue('# dirty discard\n')
    await flushPromises()
    expect(wrapper.text()).toContain('未保存')

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    const betaBtn = sheetAgent('beta')
    betaBtn.click()
    await flushPromises()

    await wrapper.findAll('button').find((b) => b.text() === '丢弃并切换')!.trigger('click')
    await flushPromises()

    expect(mocks.saveAgent).not.toHaveBeenCalled()
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeNull()
    expect(wrapper.text()).toContain('beta')
    expect(wrapper.get('textarea').element.value).toBe('# beta\n')
    wrapper.unmount()
  })

  it('sidebar sheet has no manage button and no rename or delete menu', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    const sheet = document.querySelector('[data-test="sidebar-sheet"]')!
    expect(sheet.querySelector('[data-test="sidebar-sheet-manage"]')).toBeNull()
    expect(sheet.querySelector('[data-test="sidebar-sheet-import"]')).toBeTruthy()
    expect(sheet.querySelector('[data-test="sidebar-sheet-create-agent"]')).toBeTruthy()
    expect(sheet.textContent).not.toContain('Agent 管理')
    const row = sheet.querySelector('[data-resource-key]')!
    row.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }))
    await flushPromises()
    expect(document.querySelector('[data-testid="agent-row-menu"]')).toBeNull()
    expect(sheet.textContent).not.toContain('重命名')
    expect(sheet.textContent).not.toContain('删除')
    wrapper.unmount()
  })

  it('closes sidebar sheet when breakpoint flips to desktop', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeTruthy()

    breakpointMocks.isMobile.value = false
    await nextTick()
    await flushPromises()
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeNull()
    wrapper.unmount()
  })

  it('keeps switch and exposes import/new via sidebar sheet header', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    expect(wrapper.find('[data-test="sidebar-switch"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-studio-action-row"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('配置可复用的 Agent')
    expect(wrapper.text()).not.toContain('复制进沙箱')

    await wrapper.get('[data-test="sidebar-switch"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-test="sidebar-sheet"]')).toBeTruthy()
    expect(document.querySelector('[data-test="sidebar-sheet-import"]')).toBeTruthy()
    expect(document.querySelector('[data-test="sidebar-sheet-create-agent"]')).toBeTruthy()
    wrapper.unmount()
  })
})

describe('AgentStudio mobile chrome', () => {
  const ModalStub = defineComponent({
    props: { open: Boolean, title: String },
    emits: ['close'],
    template: '<div v-if="open" data-test="modal"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>',
  })
  const MdStub = defineComponent({
    props: { modelValue: String, filePath: String, variant: String },
    emits: ['update:modelValue'],
    template:
      '<div data-test="md-editor" :data-variant="variant">' +
      '<textarea :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />' +
      '</div>',
  })

  function agentWithFiles(): Agent {
    return {
      ...agent('public'),
      files: [
        { path: 'AGENTS.md', content: '# hello\n' },
        { path: 'rules/system.md', content: '---\ntitle: system\n---\n\n# rule\n' },
      ],
    }
  }

  async function mountMobileStudio() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: ModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: MdStub,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: true,
          },
        },
      }),
    )
  }

  beforeEach(() => {
    breakpointMocks.isMobile.value = true
  })

  it('keeps mobile actions in one row and hides the save button when clean', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agentWithFiles(), name: 'Grasp代办助手' }])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    expect(wrapper.find('[data-test="studio-name-bar"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="studio-name-row-bottom"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="agent-name"]').text()).toContain('Grasp代办助手')
    expect(wrapper.get('[data-test="sidebar-switch"]').classes().join(' ')).toMatch(/min-h-11/)
    expect(wrapper.get('[data-test="studio-export"]').classes().join(' ')).toMatch(/min-h-11/)
    expect(wrapper.find('[data-test="studio-save"]').exists()).toBe(false)
    expect(wrapper.findAll('button').filter((b) => b.text() === '已保存').length).toBe(0)
    wrapper.unmount()
  })

  it('marks unsaved edits and offers save in the same row', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    await wrapper.get('[data-test="md-editor"] textarea').setValue('# dirty chrome\n')
    await flushPromises()

    expect(wrapper.get('[data-test="studio-name-bar"]').text()).toContain('未保存')
    const save = wrapper.get('[data-test="studio-save"]')
    expect(save.text()).toContain('保存')
    expect(save.classes().join(' ')).toMatch(/min-h-11/)
    wrapper.unmount()
  })

  it('opens full name tip only when the name is truncated', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agentWithFiles(), name: 'Grasp代办助手超长名称' }])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    const nameBtn = wrapper.get('[data-test="agent-name"]')
    await nameBtn.trigger('click')
    await nextTick()
    expect(document.querySelector('[data-test="agent-name-tip"]')).toBeNull()

    Object.defineProperty(nameBtn.element, 'scrollWidth', { configurable: true, get: () => 240 })
    Object.defineProperty(nameBtn.element, 'clientWidth', { configurable: true, get: () => 80 })
    await nameBtn.trigger('click')
    await nextTick()
    const tip = document.querySelector('[data-test="agent-name-tip"]')
    expect(tip).toBeTruthy()
    expect(tip!.textContent).toContain('Grasp代办助手超长名称')
    expect(tip!.textContent).toContain('完整名称')

    ;(document.querySelector('[data-test="agent-name-tip-backdrop"]') as HTMLElement).click()
    await nextTick()
    expect(document.querySelector('[data-test="agent-name-tip"]')).toBeNull()
    wrapper.unmount()
  })

  it('shows tab edge fades from scrollLeft and hides them at the ends', async () => {
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountMobileStudio()
    await flushPromises()

    const strip = wrapper.get('[data-test="studio-tab-strip"]')
    const el = strip.element as HTMLElement
    let scrollLeft = 0
    Object.defineProperty(el, 'scrollWidth', { configurable: true, get: () => 900 })
    Object.defineProperty(el, 'clientWidth', { configurable: true, get: () => 320 })
    Object.defineProperty(el, 'scrollLeft', {
      configurable: true,
      get: () => scrollLeft,
      set: (v: number) => {
        scrollLeft = v
      },
    })

    await strip.trigger('scroll')
    await nextTick()
    expect(wrapper.find('[data-test="tab-fade-right"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="tab-fade-left"]').exists()).toBe(false)

    scrollLeft = 40
    await strip.trigger('scroll')
    await nextTick()
    expect(wrapper.find('[data-test="tab-fade-left"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="tab-fade-right"]').exists()).toBe(true)

    scrollLeft = 580
    await strip.trigger('scroll')
    await nextTick()
    expect(wrapper.find('[data-test="tab-fade-right"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="tab-fade-left"]').exists()).toBe(true)
    wrapper.unmount()
  })

})

describe('AgentStudio desktop toolbar', () => {
  function agentWithFiles(): Agent {
    return {
      ...agent('public'),
      files: [
        { path: 'AGENTS.md', content: '# hello\n' },
        { path: 'rules/system.md', content: '---\ntitle: system\n---\n\n# rule\n' },
      ],
    }
  }

  it('keeps single-row name bar, disabled save, and version history', async () => {
    breakpointMocks.isMobile.value = false
    mocks.listAgents.mockResolvedValue([agentWithFiles()])
    const wrapper = await mountStudio()
    await flushPromises()

    expect(wrapper.find('[data-test="studio-name-bar"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="studio-name-row-bottom"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="sidebar-switch"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="file-row-more"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="tab-fade-right"]').exists()).toBe(false)
    const save = wrapper.get('[data-test="studio-save"]')
    expect(save.text()).toContain('已保存')
    expect(save.attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="studio-history"]').exists()).toBe(true)
    wrapper.unmount()
  })
})

describe('AgentStudio copy removal (subtitle + toolbar)', () => {
  const subtitleZh = ['配置可复用的 Agent', '复制进沙箱', '/root/.cursor']
  const subtitleEn = ['Reusable agents', 'copied to', '/root/.cursor']
  const demoShell = [
    '可复用 Agent 配置 · 组织与 Agent 配置引用',
    'clearToast',
  ]

  async function mountStudioEn() {
    const i18n = createI18n({
      legacy: false,
      locale: 'en',
      messages: { en: { ...enCommon, ...enPages } },
    })
    const router = await createStudioRouter()
    return mount(AgentStudioView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          AppButton: ButtonStub,
          Icon: true,
          AppModal: true,
          CodeEditor: CodeEditorStub,
          MarkdownSplitEditor: true,
          AgentGitGuide: true,
          AgentCreateWizard: true,
          AgentSidebar: {
            template:
              '<div data-test="sidebar">' +
              '<button data-testid="agent-tree-import" aria-label="Import">Import</button>' +
              '<button data-testid="agent-tree-create-agent" aria-label="New agent">New agent</button>' +
              '</div>',
          },
        },
      },
    })
  }

  async function mountStudioWithSidebar() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return mount(AgentStudioView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          AppButton: ButtonStub,
          Icon: true,
          AppModal: true,
          CodeEditor: CodeEditorStub,
          MarkdownSplitEditor: true,
          AgentGitGuide: true,
          AgentCreateWizard: true,
          AgentSidebar: {
            template:
              '<div data-test="sidebar">' +
              '<button data-testid="agent-tree-import" aria-label="导入">导入</button>' +
              '<button data-testid="agent-tree-create-agent" aria-label="新建 Agent">新建 Agent</button>' +
              '</div>',
          },
        },
      },
    })
  }

  it('hides zh subtitle, drops action row, and keeps import/new on sidebar header', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudioWithSidebar()
    await flushPromises()

    const text = wrapper.text()
    for (const s of subtitleZh) expect(text).not.toContain(s)
    for (const s of demoShell) expect(text).not.toContain(s)
    expect(text).not.toMatch(/改前|改后/)
    expect(wrapper.findAll('h1,h2').some((el) => /Agent\s*(管理|Studio)/i.test(el.text()))).toBe(false)

    expect(wrapper.find('[data-testid="agent-studio-action-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agent-tree-import"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-tree-create-agent"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-tree-import"]').attributes('aria-label')).toBe('导入')
    expect(wrapper.find('[data-testid="agent-tree-create-agent"]').attributes('aria-label')).toBe('新建 Agent')
    wrapper.unmount()
  })

  it('hides en subtitle and keeps Import / New agent via sidebar', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudioEn()
    await flushPromises()

    const text = wrapper.text()
    for (const s of subtitleEn) expect(text).not.toContain(s)
    expect(wrapper.find('[data-testid="agent-studio-action-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agent-tree-import"]').attributes('aria-label')).toBe('Import')
    expect(wrapper.find('[data-testid="agent-tree-create-agent"]').attributes('aria-label')).toBe('New agent')
    wrapper.unmount()
  })
})

describe('AgentStudio remaining hints', () => {
  const ModalStub = defineComponent({
    props: { open: Boolean, title: String },
    emits: ['close'],
    template: '<div v-if="open" data-test="modal"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>',
  })
  const SidebarStub = defineComponent({
    emits: ['select'],
    template: '<div data-test="sidebar"></div>',
  })

  async function mountHintStudio() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return mount(AgentStudioView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          AppButton: ButtonStub,
          Icon: true,
          AppModal: ModalStub,
          CodeEditor: CodeEditorStub,
          MarkdownSplitEditor: true,
          AgentGitGuide: true,
          AgentCreateWizard: true,
          AgentSidebar: SidebarStub,
        },
      },
    })
  }

  beforeEach(() => {
    mocks.listAgents.mockResolvedValue([agent('public')])
  })

  it('keeps MCP hint and meta tab without the management dialog', async () => {
    const wrapper = await mountHintStudio()
    await flushPromises()

    expect(wrapper.findAll('button').some((b) => b.text() === '数据')).toBe(false)
    expect(wrapper.text()).toContain('模型组')
    expect(wrapper.text()).not.toContain('可复用 Agent 配置 · 组织与 Agent 配置引用')
    expect(wrapper.text()).not.toMatch(/改前|改后/)
    expect(wrapper.text()).not.toContain('列出全部 Agent。此处「Rename」修改身份名称')
    expect(wrapper.text()).not.toContain('Agent 管理')

    await wrapper.findAll('button').find((item) => item.text().startsWith('MCP'))!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="mcp-help-link"]').text()).toBe('帮助')
    expect(wrapper.text()).not.toContain('会话启动时，所选服务写入')
    expect(wrapper.text()).not.toContain('/root/.codebuddy/mcp.json')
    wrapper.unmount()
  })
})

describe('AgentStudio env credential help', () => {
  const HelpAppModalStub = defineComponent({
    props: { open: Boolean, title: String, width: Number },
    emits: ['close'],
    template:
      '<div v-if="open" data-test="env-help-modal" :data-width="width">' +
      '<h2>{{ title }}</h2><div data-test="env-help-scroll"><slot /></div><slot name="footer" />' +
      '</div>',
  })
  async function mountStudioWithHelp() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return mount(AgentStudioView, {
      global: {
        plugins: [i18n, router],
        stubs: {
          AppButton: ButtonStub,
          Icon: true,
          AppModal: HelpAppModalStub,
          CodeEditor: CodeEditorStub,
          MarkdownSplitEditor: true,
          AgentCreateWizard: true,
          AgentSidebar: true,
        },
      },
    })
  }

  async function openEnvTab(wrapper: Awaited<ReturnType<typeof mountStudioWithHelp>>) {
    await wrapper.findAll('button').find((item) => item.text().startsWith('环境变量'))!.trigger('click')
    await flushPromises()
  }

  it('keeps generic env help without offering raw model authorization', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudioWithHelp()
    await flushPromises()
    await openEnvTab(wrapper)

    expect(wrapper.get('[data-test="env-help-inject"]').text()).toBe('帮助')
    expect(wrapper.find('[data-test="env-help-acp"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="git-help"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="git-guide"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="git-apply-recommended"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('GRASP_CODEBUDDY_API_KEY')
    expect(wrapper.text()).not.toContain('环境变量会注入该 Agent 的沙箱容器')
    expect(wrapper.text()).not.toContain('请在下方添加对应 Key')
    expect(wrapper.text()).not.toContain('保存后写入 agent.json')

    await wrapper.get('[data-test="env-help-inject"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-test="env-help-modal"]')).toHaveLength(1)
    expect(wrapper.get('[data-test="env-help-modal"]').attributes('data-width')).toBe('640')
    expect(wrapper.get('[data-test="env-help-modal"]').text()).toContain('环境变量与凭据')
    expect(wrapper.get('[data-help-chip="inject"]').classes().join(' ')).toContain('border-accent')
    expect(wrapper.get('[data-test="env-help-modal"]').text()).toContain('环境变量会注入该 Agent 的沙箱容器')

    wrapper.unmount()
  })

  it('keeps unsaved env draft after closing help', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudioWithHelp()
    await flushPromises()
    await openEnvTab(wrapper)

    await wrapper.findAll('button').find((item) => item.text() === '添加环境变量')!.trigger('click')
    await flushPromises()
    const keyInput = wrapper.findAll('input').find((el) => {
      const node = el.element as HTMLInputElement
      return node.placeholder === 'KEY' && !node.readOnly && node.value === ''
    })!
    await keyInput.setValue('MY_DRAFT_KEY')
    expect((keyInput.element as HTMLInputElement).value).toBe('MY_DRAFT_KEY')

    await wrapper.get('[data-test="env-help-inject"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-test="env-help-modal"]').exists()).toBe(true)
    await wrapper.get('[data-test="env-help-got-it"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="env-help-modal"]').exists()).toBe(false)
    const kept = wrapper.findAll('input').find((el) => (el.element as HTMLInputElement).value === 'MY_DRAFT_KEY')
    expect(kept).toBeTruthy()
    wrapper.unmount()
  })

  it('opens generic environment help in the injection tab', async () => {
    mocks.listAgents.mockResolvedValue([agent('public')])
    const wrapper = await mountStudioWithHelp()
    await flushPromises()
    await openEnvTab(wrapper)

    await wrapper.get('[data-test="env-help-inject"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="env-help-modal"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="env-help-modal"]').text()).toContain('环境变量与凭据')
    expect(wrapper.get('[data-help-chip="inject"]').classes().join(' ')).toContain('border-accent')
    wrapper.unmount()
  })
})

describe('AgentStudio sidebar actions', () => {
  const ModalStub = defineComponent({
    props: { open: Boolean, title: String },
    emits: ['close'],
    template: '<div v-if="open" data-test="modal"><h2>{{ title }}</h2><slot /><slot name="footer" /></div>',
  })
  const SidebarStub = defineComponent({
    props: { nodes: Array, activeKey: String },
    emits: ['create-agent', 'import', 'export-installation-agents', 'select'],
    template:
      '<div data-test="sidebar" :data-active-key="activeKey" :data-nodes="nodes.map((n) => n.id).join(\',\')">' +
      '<button data-test="header-create" @click="$emit(\'create-agent\')">create</button>' +
      '<button data-test="header-import" @click="$emit(\'import\')">import</button>' +
      '<button data-test="header-export" @click="$emit(\'export-installation-agents\')">export</button>' +
      '</div>',
  })
  const WizardStub = defineComponent({
    props: { open: Boolean, existingNames: Array },
    template: '<div v-if="open" data-test="create-wizard" :data-existing-names="existingNames.join(\',\')" />',
  })

  async function mountTreeStudio() {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    return trackMount(
      mount(AgentStudioView, {
        attachTo: document.body,
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: ModalStub,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: true,
            AgentGitGuide: true,
            AgentCreateWizard: WizardStub,
            AgentSidebar: SidebarStub,
          },
        },
      }),
    )
  }

  beforeEach(() => {
    mocks.listAgents.mockResolvedValue([agent('public')])
  })

  it('feeds the sidebar agent nodes and the active agent key', async () => {
    const wrapper = await mountTreeStudio()
    await flushPromises()
    const sidebar = wrapper.get('[data-test="sidebar"]')
    expect(sidebar.attributes('data-nodes')).toBe('legacy')
    expect(sidebar.attributes('data-active-key')).toBe('legacy')
  })

  it('sidebar create opens the wizard with the existing agent names', async () => {
    const wrapper = await mountTreeStudio()
    await flushPromises()
    expect(wrapper.find('[data-test="create-wizard"]').exists()).toBe(false)
    await wrapper.get('[data-test="header-create"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="create-wizard"]').attributes('data-existing-names')).toBe('legacy')
  })

  it('opens the file picker directly for installation import', async () => {
    const wrapper = await mountTreeStudio()
    await flushPromises()
    const fileInput = wrapper.get('input[type="file"][accept=".zip"]').element as HTMLInputElement
    const click = vi.spyOn(fileInput, 'click').mockImplementation(() => {})
    await wrapper.get('[data-test="header-import"]').trigger('click')
    await flushPromises()
    expect(click).toHaveBeenCalledTimes(1)
  })

  it('exports an installation bundle after the secrets warning', async () => {
    mocks.exportInstallationAgents.mockResolvedValue({ blob: new Blob(['zip']), filename: 'installation-agents.zip' })
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:x'), revokeObjectURL: vi.fn() }))
    const wrapper = await mountTreeStudio()
    await flushPromises()
    await wrapper.get('[data-test="header-export"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('导出全部 Agent 会包含密钥')
    expect(mocks.exportInstallationAgents).not.toHaveBeenCalled()
    await wrapper.findAll('button').find((b) => b.text() === '确认并下载')!.trigger('click')
    await flushPromises()
    expect(mocks.exportInstallationAgents).toHaveBeenCalledWith()
    vi.unstubAllGlobals()
  })
})

describe('AgentStudioView loading / four-state', () => {
  it('first load shows the tree skeleton, not centered 加载中…', async () => {
    let release!: (v: unknown) => void
    mocks.listAgents.mockReturnValue(new Promise((resolve) => { release = resolve }))
    const wrapper = await mountStudio()
    await flushPromises()
    expect(wrapper.find('[data-testid="agent-studio-skeleton"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('加载中')
    release!([])
    await flushPromises()
    wrapper.unmount()
  })

  it('failure does not show creation action', async () => {
    mocks.listAgents.mockRejectedValue(Object.assign(new Error('down'), { status: 500 }))
    const wrapper = await mountStudio()
    await flushPromises()
    expect(wrapper.find('[data-testid="agent-studio-failed"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-studio-empty"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('加载失败')
    expect(wrapper.text()).toContain('重试')
    expect(wrapper.text()).not.toContain('用一个入口拉起整支团队')
    wrapper.unmount()
  })

  it('empty state keeps primary CTA and secondary import (standalone)', async () => {
    mocks.listAgents.mockResolvedValue([])
    const wrapper = await mountStudio()
    await flushPromises()
    expect(wrapper.find('[data-testid="agent-studio-action-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agent-studio-empty"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-studio-empty-create"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-studio-empty-import"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('新建 Agent')
    expect(wrapper.text()).toContain('导入')
    wrapper.unmount()
  })

  it('embedded empty state keeps new-agent CTA and secondary import', async () => {
    mocks.listAgents.mockResolvedValue([])
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages } },
    })
    const router = await createStudioRouter()
    const wrapper = trackMount(
      mount(AgentStudioView, {
        props: { embedded: true },
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: true,
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: true,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: true,
          },
        },
      }),
    )
    await flushPromises()
    expect(wrapper.find('[data-testid="agent-studio-action-row"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="agent-studio-empty-create"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-studio-empty-import"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('新建 Agent')
    expect(wrapper.text()).not.toContain('创建 Agent 团队')
    wrapper.unmount()
  })
})

describe('AgentStudioView entry assembly (g3 / Demo main path)', () => {
  it('assembles Demo tabs via independent panels and keeps route/tab wiring', () => {
    const viewSrc = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'AgentStudioView.vue'), 'utf8')
    const orchestrationSrc = readFileSync(
      join(dirname(fileURLToPath(import.meta.url)), '../lib/agent/useAgentStudio.ts'),
      'utf8',
    )
    const src = viewSrc + '\n' + orchestrationSrc
    for (const panel of [
      'AgentSwitcher',
      'AgentInstructionsPanel',
      'AgentSkillsPanel',
      'AgentWorkspaceHistoryPanel',
      'AgentMcpPanel',
      'AgentEnvPanel',
      'AgentCapabilitiesPanel',
      'AgentMetaPanel',
    ]) {
      expect(viewSrc).toContain(panel)
    }
    expect(src).toMatch(/STUDIO_TABS/)
    expect(src).toMatch(/requestStudioTab/)
    expect(viewSrc).not.toContain('AgentFilesPanel')
    expect(src).toMatch(/name="ui-fade"/)
    expect(src).toMatch(/v-else-if="tab === 'mcp'/)
    expect(src).toMatch(/v-else-if="tab === 'env'/)
    expect(src).toMatch(/v-else-if="tab === 'capabilities'/)
    expect(src).toMatch(/tab === 'meta'/)
    expect(viewSrc).toContain('v-if="isMobile && (tab === \'env\' || tab === \'meta\')"')
    expect(viewSrc).not.toContain('AgentDataPanel')
  })

  it('switches between configuration sections via the tab strip', async () => {
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio({ agent: 'legacy' })
    await flushPromises()
    expect(wrapper.text()).toContain('模型组')
    const mcpBtn = wrapper.findAll('button').find((b) => /MCP/i.test(b.text()))
    expect(mcpBtn).toBeTruthy()
    await mcpBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.exists()).toBe(true)
    const envBtn = wrapper.findAll('button').find((b) => b.text().includes('环境'))
    expect(envBtn).toBeTruthy()
    await envBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toMatch(/环境|MCP|文件/)
    wrapper.unmount()
  })
})

describe('AgentStudio agent switching', () => {
  const SidebarStub = defineComponent({
    name: 'AgentSidebar',
    props: { nodes: Array, activeKey: String },
    emits: ['select'],
    template: '<div data-test="sidebar-stub" :data-active="activeKey"><button v-for="n in nodes" :key="n.id" :data-key="n.id" @click="$emit(\'select\', n.id)">{{ n.label }}</button></div>',
  })
  const agents = (): Agent[] => [
    { ...agent('public'), name: 'alpha' },
    { ...agent('public'), name: 'beta' },
  ]

  async function mountSwitcher(query: Record<string, string> = {}) {
    const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages, ...nav } } })
    const router = await createStudioRouter(query)
    const wrapper = trackMount(
      mount(AgentStudioView, {
        global: {
          plugins: [i18n, router],
          stubs: {
            AppButton: ButtonStub,
            Icon: true,
            AppModal: { props: { open: Boolean }, template: '<div v-if="open"><slot /><slot name="footer" /></div>' },
            CodeEditor: CodeEditorStub,
            MarkdownSplitEditor: true,
            AgentGitGuide: true,
            AgentCreateWizard: true,
            AgentSidebar: SidebarStub,
          },
        },
      }),
    )
    await flushPromises()
    return { wrapper, router }
  }
  const pick = async (wrapper: Awaited<ReturnType<typeof mountSwitcher>>['wrapper'], key: string) => {
    await wrapper.get(`[data-test="sidebar-stub"] [data-key="${key}"]`).trigger('click')
    await flushPromises()
  }
  it('lists actual agents and selects the first one on entry', async () => {
    mocks.listAgents.mockResolvedValue(agents())
    const { wrapper, router } = await mountSwitcher()
    expect(wrapper.findAll('[data-test="sidebar-stub"] button').map(b => b.text())).toEqual(['alpha', 'beta'])
    expect(router.currentRoute.value.query).toEqual({ agent: 'alpha' })
  })

  it('keeps create and import available for an empty catalog', async () => {
    mocks.listAgents.mockResolvedValue([])
    const { wrapper } = await mountSwitcher()
    expect(wrapper.get('[data-testid="agent-studio-empty"]').findAll('button')).toHaveLength(2)
  })

  it('keeps the tab when switching directly between Agents', async () => {
    mocks.listAgents.mockResolvedValue(agents())
    const { wrapper, router } = await mountSwitcher({ agent: 'alpha', studioTab: 'env' })
    await pick(wrapper, 'beta')
    expect(router.currentRoute.value.query).toEqual({ agent: 'beta', studioTab: 'env' })
  })

  it('offers desktop users a save-and-switch choice with a draft', async () => {
    mocks.listAgents.mockResolvedValue(agents())
    const { wrapper, router } = await mountSwitcher({ agent: 'alpha', studioTab: 'env' })
    await wrapper.get('[data-test="env-toggle-raw"]').trigger('click')
    await wrapper.get('[data-test="code-editor"]').setValue('{"FLAG":"yes"}')
    await pick(wrapper, 'beta')
    expect(router.currentRoute.value.query.agent).toBe('alpha')
    await wrapper.findAll('button').find(button => button.text() === '保存并切换')!.trigger('click')
    await flushPromises()
    expect(mocks.saveAgent.mock.calls[0][0]).toMatchObject({ name: 'alpha', env: { FLAG: 'yes' } })
    expect(router.currentRoute.value.query).toEqual({ agent: 'beta', studioTab: 'env' })
  })

})

describe('Agent studio identity icon', () => {
  it('matches each switcher row to its identity and marks only the current agent', async () => {
    mocks.listAgents.mockResolvedValue([
      { ...agent(), name: 'Writer', icon: { iconId: 'book', color: 'blue' } },
      { ...agent(), name: 'Reviewer' },
    ])
    const wrapper = await mountStudio({ agent: 'Writer' }, { stubSidebar: false })
    await flushPromises()
    await wrapper.get('[data-testid="agent-switcher-trigger"]').trigger('click')
    const current = wrapper.get('[data-resource-key="Writer"]')
    expect(current.attributes('aria-current')).toBe('true')
    expect(current.find('.identity-glyph').exists()).toBe(true)
    expect(wrapper.get('[data-resource-key="Reviewer"] [data-letter]').attributes('data-letter')).toBe('R')
    expect(wrapper.findAll('[data-resource-key][aria-current="true"]')).toHaveLength(1)
    wrapper.unmount()
  })

  it('saves the name-bar mark on selection and reset, not while previewing colors', async () => {
    mocks.listAgents.mockResolvedValue([{ ...agent(), icon: { iconId: 'book', color: 'black' } }])
    const wrapper = await mountStudio()
    await flushPromises()
    const mark = () => wrapper.get('[data-test="agent-identity-mark"]')
    expect(mark().find('svg').exists()).toBe(true)
    expect(mocks.saveAgent).not.toHaveBeenCalled()

    await mark().trigger('click')
    await flushPromises()
    document.querySelector<HTMLButtonElement>('[data-test="agent-identity-color-blue"]')!.click()
    await flushPromises()
    expect(mocks.saveAgent).not.toHaveBeenCalled()
    document.querySelector<HTMLButtonElement>('[data-test="agent-identity-icon-plane"]')!.click()
    await flushPromises()
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="studio-save"]').text()).toBe('已保存')
    expect(mocks.saveAgent).toHaveBeenCalledWith(expect.objectContaining({
      icon: { iconId: 'plane', color: 'blue' },
    }))

    mocks.saveAgent.mockClear()
    await mark().trigger('click')
    await flushPromises()
    document.querySelector<HTMLButtonElement>('[data-test="agent-identity-clear"]')!.click()
    await flushPromises()
    expect(mark().text()).toContain('L')
    expect(mocks.saveAgent).toHaveBeenCalledTimes(1)
    expect(mocks.saveAgent.mock.calls.at(-1)![0]).not.toHaveProperty('icon')
    wrapper.unmount()
  })

  it('opens the same mark from the narrow name bar', async () => {
    breakpointMocks.isMobile.value = true
    mocks.listAgents.mockResolvedValue([agent()])
    const wrapper = await mountStudio()
    await flushPromises()
    const mark = wrapper.get('[data-test="agent-identity-mark"]')
    expect(mark.text()).toContain('L')
    await mark.trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-test="agent-identity-picker"]')).toBeTruthy()
    expect(document.querySelector('[data-test="agent-identity-search"]')).toBeTruthy()
    wrapper.unmount()
  })
})
