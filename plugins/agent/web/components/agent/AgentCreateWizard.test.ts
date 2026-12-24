// @vitest-environment happy-dom
import type { Agent } from '@/plugins/api/transport/apiTypes'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import commonZh from '@/locales/zh-CN/common.json'
import pagesZh from '@/locales/zh-CN/pages.json'
import commonEn from '@/locales/en/common.json'
import pagesEn from '@/locales/en/pages.json'
import AgentCreateWizard from './AgentCreateWizard.vue'
import { WIZARD_STEPS } from '../../lib/agent/agentCreateWizard'

const createAgent = vi.fn(async (payload: Agent) => payload)
const listCredentials = vi.fn(async () => ({ items: [] as Array<Record<string, unknown>> }))
const listModelConfigurations = vi.fn(async () => ({ items: [] as Array<Record<string, unknown>> }))
const listModelConnections = vi.fn(async () => ({ items: [] as Array<Record<string, unknown>> }))
const platformTools = ['cursor', 'claude_code', 'codebuddy', 'trae', 'codex']
const defaultCredentials = [
  ...platformTools.map((toolId) => ({ id: `key-${toolId}`, name: `${toolId}团队授权`, type: 'ai', purpose: 'tool_auth', toolId, configured: true })),
  { id: 'model-key', name: '模型服务密钥', type: 'ai', purpose: 'model_api', issuer: 'deepseek', configured: true },
]
const defaultConfigurations = [
  ...platformTools.map((backend) => ({ id: `cfg-${backend}`, name: `${backend}日常模型`, backend, state: 'active', revision: 1, binding: { kind: 'platform', credentialId: `key-${backend}`, modelId: `${backend}-main` } })),
  { id: 'cfg-opencode', name: 'OpenCode日常模型', backend: 'opencode', state: 'active', revision: 1, binding: { kind: 'connection', connectionId: 'service-opencode', modelId: 'vendor/main' } },
]
const defaultConnections = [{ id: 'service-opencode', name: 'OpenCode模型服务', providerId: 'deepseek', protocol: 'openai-chat-completions', baseUrl: 'https://models.example.test/v1', credentialId: 'model-key', auth: { scheme: 'bearer' }, models: [{ id: 'vendor/main', source: 'manual' }], state: 'active', revision: 1 }]
vi.mock('@plugins/agent/web/contracts/client', () => ({
  api: {
    createAgent: (payload: Agent) => createAgent(payload),
    listModelConnections: () => listModelConnections(),
    listModelConfigurations: () => listModelConfigurations(),
        listToolCapabilities: async () => ({ items: ['cursor','claude_code','codebuddy','trae','codex'].map((toolId) => ({ toolId, modes: ['platform'], protocols: [] as string[], adapterState: 'existing' })).concat([{ toolId: 'opencode', modes: ['connection'], protocols: ['openai-chat-completions'], adapterState: 'existing' }]) }),
    listCredentials: () => listCredentials(),
  },
}))
vi.mock('../../contracts/cliCatalog', () => ({ loadCliModels: async () => [], cliCatalogFailed: () => false }))

function mountWizard(locale: 'zh-CN' | 'en' = 'zh-CN') {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: {
      'zh-CN': { ...commonZh, ...pagesZh },
      en: { ...commonEn, ...pagesEn },
    },
  })
  return mount(AgentCreateWizard, {
    attachTo: document.body,
    props: { open: true, existingNames: [] },
    global: { plugins: [i18n], stubs: { RouterLink: { template: '<a><slot/></a>' } } },
  })
}

function buttonByText(text: string) {
  const button = Array.from(document.body.querySelectorAll('button')).find(
    (item) => item.textContent?.trim().startsWith(text),
  )
  if (!button) throw new Error(`button not found: ${text}`)
  return button
}

function fillName(value: string) {
  const input = document.body.querySelector('#wiz-name-input') as HTMLInputElement
  input.value = value
  input.dispatchEvent(new Event('input', { bubbles: true }))
}

function railLabels(): string[] {
  return Array.from(document.body.querySelectorAll('.rail-item .lbl strong')).map(
    (el) => el.textContent?.trim() || '',
  )
}

async function openSelect(testId: string) {
  await flushPromises()
  const trigger = document.body.querySelector<HTMLButtonElement>(`[data-testid="${testId}"] [data-test="app-select-trigger"]`)
  expect(trigger).toBeTruthy()
  trigger!.click()
  await flushPromises()
}

async function chooseOpenOption(value: string) {
  const option = Array.from(document.body.querySelectorAll<HTMLButtonElement>('[role="option"]'))
    .find((item) => item.dataset.test === `app-select-option-${value}`)
  expect(option).toBeTruthy()
  option!.click()
  await flushPromises()
}

async function chooseSelect(testId: string, value: string) {
  await openSelect(testId)
  await chooseOpenOption(value)
}

async function chooseModel(id = 'cfg-cursor') {
  await flushPromises()
  await chooseSelect('model-binding-configuration-select', id)
  expect(buttonByText('下一步').disabled).toBe(false)
}


beforeEach(() => {
  createAgent.mockClear()
  listCredentials.mockResolvedValue({ items: structuredClone(defaultCredentials) })
  listModelConfigurations.mockResolvedValue({ items: structuredClone(defaultConfigurations) })
  listModelConnections.mockResolvedValue({ items: structuredClone(defaultConnections) })
})
afterEach(() => { document.body.innerHTML = '' })

describe('AgentCreateWizard 3-step IA', () => {
  it('combines coding tool and model selection in one runtime step', () => {
    expect(WIZARD_STEPS.map((s) => s.id)).toEqual(['basics', 'acp', 'review'])
  })

  it('renders a combined tool-and-model sidebar item without ENV/ACP/capability steps', async () => {
    const wrapper = mountWizard()
    const labels = railLabels()
    expect(labels).toEqual(['基础信息', '工具与模型', '确认创建'])
    expect(labels.join(' ')).not.toContain('ACP')
    expect(labels.join(' ')).not.toContain('ENV')
    expect(labels.join(' ')).not.toMatch(/MCP|Rules|Skills|Commands|Prompts/)
    wrapper.unmount()
  })

  it('leaves basics once a valid name is entered', async () => {
    const wrapper = mountWizard()
    await flushPromises()
    fillName('workspace-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('#wiz-name-input')).toBeNull()
    expect(document.body.querySelector('[data-testid="agent-tool-model-step"]')).toBeTruthy()
    expect(document.body.querySelector('[data-testid="coding-tool-picker"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="model-binding-editor"]')).toBeTruthy()
    wrapper.unmount()
  })

  it('leaves the CodeBuddy site to the model group and keeps the international default', async () => {
    const wrapper = mountWizard()
    fillName('region-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()

    await chooseModel('cfg-codebuddy')
    expect(document.body.querySelector('[data-testid="coding-tool-picker"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="agent-model-region"]')).toBeNull()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    buttonByText('创建并进入 Studio').click()
    await vi.waitFor(() => expect(createAgent).toHaveBeenCalled())
    expect(createAgent.mock.calls.at(-1)?.[0]).toMatchObject({ acpBackend: 'codebuddy', env: { GRASP_CODEBUDDY_REGION: 'public' } })
    wrapper.unmount()
  })

  it('requires a model choice and offers no runtime-step skip or direct credential controls', async () => {
    const wrapper = mountWizard()
    fillName('key-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="model-binding-configuration-select"]')).toBeTruthy()
    expect(document.body.textContent).not.toContain('如何获取')
    expect(document.body.querySelector('[data-test="api-key-input"]')).toBeNull()
    expect(document.body.textContent).not.toContain('CURSOR_API_KEY')
    expect(document.body.querySelector('[data-testid="model-binding-advanced"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="model-binding-platform"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="model-binding-inherit"]')).toBeNull()
    expect(Array.from(document.body.querySelectorAll('button')).some((button) => button.textContent?.trim() === '跳过')).toBe(false)
    expect(buttonByText('下一步').disabled).toBe(true)
    buttonByText('下一步').click()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="agent-tool-model-step"]')).toBeTruthy()
    expect(document.body.querySelector('[data-testid="git-credential-help"]')).toBeNull()
    expect(createAgent).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('uses the selected tool and submits only an explicitly selected model reference', async () => {
    const wrapper = mountWizard()
    fillName('default-opencode')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('[data-testid="coding-tool-picker"]')).toBeNull()
    expect(document.body.textContent).not.toContain('CURSOR_API_KEY')
    await chooseModel()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    buttonByText('创建并进入 Studio').click()
    await wrapper.vm.$nextTick()
    await vi.waitFor(() => {
      expect(createAgent).toHaveBeenCalled()
    })
    const payload = createAgent.mock.calls[0][0]
    expect(payload.acpBackend).toBe('cursor')
    expect(payload.layout?.configRoot).toBe('/root/.cursor')
    expect(payload).toHaveProperty('modelBinding', { kind: 'configuration', configurationId: 'cfg-cursor' })
    expect(payload).not.toHaveProperty('aiCredentialId')
    expect(payload).not.toHaveProperty('openCodeCredentialId')
    expect(payload).not.toHaveProperty('gitCredentialId')
    wrapper.unmount()
  })

  it('reviews an explicit model without inheritance or a false missing-key reminder', async () => {
    const wrapper = mountWizard()
    fillName('skip-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    await chooseModel()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()

    expect(document.body.textContent).toContain('确认创建')
    expect(document.body.textContent).toContain('编程工具')
    expect(document.body.textContent).not.toContain('pages.agentStudio.')
    expect(document.body.textContent).not.toContain('鉴权提醒')
    expect(document.body.textContent).toContain('cursor日常模型')
    expect(document.body.textContent).not.toContain('继承')
    expect(railLabels()).not.toContain('ENV')
    expect(railLabels()).not.toContain('MCP')
    expect(railLabels()).toContain('工具与模型')
    expect(railLabels()).not.toContain('ACP')

    buttonByText('创建并进入 Studio').click()
    await wrapper.vm.$nextTick()
    await vi.waitFor(() => {
      expect(createAgent).toHaveBeenCalled()
    })
    wrapper.unmount()
  })

  it('renders a combined English step label without an Agent site picker', async () => {
    const wrapper = mountWizard('en')
    expect(railLabels()).toEqual(['Basics', 'Tool & model', 'Confirm'])
    fillName('region-agent')
    await wrapper.vm.$nextTick()
    buttonByText('Next').click()
    await wrapper.vm.$nextTick()
    await chooseSelect('model-binding-configuration-select', 'cfg-trae')
    expect(document.body.querySelector('[data-testid="coding-tool-picker"]')).toBeNull()
    expect(document.body.querySelector('[data-testid="agent-model-region"]')).toBeNull()
    wrapper.unmount()
  })

  it('selects a saved model, then posts only its reference without secrets or Git authorization', async () => {
    listCredentials.mockResolvedValue({ items: [{ id: 'c1', name: '团队共享', type: 'ai', purpose: 'tool_auth', toolId: 'cursor', provider: 'cursor', envKey: 'GRASP_CURSOR_API_KEY', configured: true }] })
    listModelConfigurations.mockResolvedValue({ items: [{ id: 'cfg-creds', name: '团队模型', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'c1', modelId: 'composer-1' } }] })
    createAgent.mockClear()
    const wrapper = mountWizard()
    await flushPromises()
    fillName('cred-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    await chooseModel('cfg-creds')
    expect(document.body.querySelector('[data-testid="model-binding-credential"]')).toBeNull()
    expect(document.body.querySelector('[data-test="api-key-input"]')).toBeNull()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('[data-testid="agent-git-credential-picker"]')).toBeNull()
    expect(document.body.textContent).toContain('团队模型')
    buttonByText('创建并进入 Studio').click()
    await vi.waitFor(() => expect(createAgent).toHaveBeenCalled())
    const payload = createAgent.mock.calls.at(-1)?.[0] as Record<string, any>
    expect(payload).toHaveProperty('modelBinding', { kind: 'configuration', configurationId: 'cfg-creds' })
    for (const field of ['aiCredentialId', 'openCodeCredentialId', 'gitBindings', 'inheritGit', 'gitCredentialId'])
      expect(payload).not.toHaveProperty(field)
    expect(payload.env).not.toHaveProperty('GRASP_CURSOR_API_KEY')
    listCredentials.mockResolvedValue({ items: [] })
    wrapper.unmount()
  })
})


describe('AgentCreateWizard reusable model configurations', () => {
  it('keeps the combined-page draft when going back, reviews it and stores only its reference', async () => {
    listCredentials.mockResolvedValue({ items: [{ id: 'tool-key', name: '工作账号', purpose: 'tool_auth', toolId: 'cursor', configured: true }] })
    listModelConfigurations.mockResolvedValue({ items: [{ id: 'cfg-prod', name: '日常开发', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'tool-key', modelId: 'composer-1' } }] })
    const wrapper = mountWizard()
    await flushPromises()
    fillName('configured-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('[data-testid="model-binding-configuration"]')).toBeNull()
    await chooseSelect('model-binding-configuration-select', 'cfg-prod')
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('[data-testid="agent-inherit-git"]')).toBeNull()
    buttonByText('上一步').click()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="model-binding-configuration-select"] [data-test="app-select-trigger"]')?.textContent).toContain('日常开发')
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(document.body.textContent).toContain('日常开发')
    expect(document.body.textContent).not.toContain('鉴权提醒')
    buttonByText('创建并进入 Studio').click()
    await vi.waitFor(() => expect(createAgent).toHaveBeenCalled())
    expect(createAgent.mock.calls.at(-1)?.[0]).toMatchObject({ acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'cfg-prod' } })
    expect(createAgent.mock.calls.at(-1)?.[0]).not.toHaveProperty('aiCredentialId')
    wrapper.unmount()
  })

  it('selects among saved models and derives the coding tool from the selected configuration', async () => {
    listCredentials.mockResolvedValue({ items: [
      { id: 'cursor-key', name: 'Cursor授权', purpose: 'tool_auth', toolId: 'cursor', configured: true },
      { id: 'claude-key', name: 'Claude授权', purpose: 'tool_auth', toolId: 'claude_code', configured: true },
    ] })
    listModelConfigurations.mockResolvedValue({ items: [
      { id: 'cfg-cursor', name: 'Cursor日常', backend: 'cursor', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'cursor-key', modelId: 'composer-1' } },
      { id: 'cfg-claude', name: 'Claude日常', backend: 'claude_code', state: 'active', revision: 1, binding: { kind: 'platform', credentialId: 'claude-key', modelId: 'claude-main' } },
      { id: 'cfg-disabled', name: '停用配置', backend: 'cursor', state: 'disabled', revision: 1, binding: { kind: 'platform', credentialId: 'cursor-key' } },
    ] })
    const wrapper = mountWizard()
    await flushPromises()
    fillName('filtered-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await flushPromises()
    await openSelect('model-binding-configuration-select')
    expect(document.body.querySelector('[data-test="app-select-option-cfg-cursor"]')).toBeTruthy()
    expect(document.body.querySelector('[data-test="app-select-option-cfg-claude"]')).toBeTruthy()
    expect(document.body.querySelector('[data-test="app-select-option-cfg-disabled"]')).toBeNull()
    await chooseOpenOption('cfg-cursor')

    await openSelect('model-binding-configuration-select')
    expect(document.body.querySelector('[data-test="app-select-option-cfg-claude"]')).toBeTruthy()
    expect(document.body.querySelector('[data-test="app-select-option-cfg-cursor"]')).toBeTruthy()
    await chooseOpenOption('cfg-claude')
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    buttonByText('创建并进入 Studio').click()
    await vi.waitFor(() => expect(createAgent).toHaveBeenCalled())
    expect(createAgent.mock.calls.at(-1)?.[0]).toMatchObject({ acpBackend: 'claude_code', modelBinding: { kind: 'configuration', configurationId: 'cfg-claude' } })
    expect(JSON.stringify(createAgent.mock.calls.at(-1)?.[0])).not.toContain('cfg-cursor')
    wrapper.unmount()
  })

  it('blocks a selected model whose credential was revoked while the user was on the review step', async () => {
    const wrapper = mountWizard()
    await flushPromises()
    fillName('revoked-agent')
    await wrapper.vm.$nextTick()
    buttonByText('下一步').click()
    await flushPromises()
    await chooseModel('cfg-cursor')
    buttonByText('下一步').click()
    await wrapper.vm.$nextTick()
    expect(buttonByText('创建并进入 Studio')).toBeTruthy()
    listCredentials.mockResolvedValue({ items: defaultCredentials.map((key) => key.id === 'key-cursor' ? { ...key, revokedAt: '2026-10-24T00:00:00Z' } : key) })
    buttonByText('上一步').click()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="model-binding-configuration-select"] [data-test="app-select-trigger"]')?.textContent).toContain('cursor日常模型')
    expect(buttonByText('下一步').disabled).toBe(true)
    buttonByText('下一步').click()
    await flushPromises()
    expect(document.body.querySelector('[data-testid="agent-tool-model-step"]')).toBeTruthy()
    expect(document.body.querySelector('[data-testid="model-binding-inherit"]')).toBeNull()
    expect(createAgent).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
