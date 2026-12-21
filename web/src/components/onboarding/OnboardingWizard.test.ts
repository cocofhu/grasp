// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { modelSettingsMessages } from '@/test/modelSettingsMessages'
import { mount, flushPromises } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import OnboardingWizard from './OnboardingWizard.vue'
import { isOnboardingSuppressed, shouldAutoOpenOnboarding } from '@/lib/onboarding/onboardingWizard'

const mocks = vi.hoisted(() => ({
  listModelConfigurations: vi.fn(),
  listCredentials: vi.fn(),
  listModelConnections: vi.fn(),
  listToolCapabilities: vi.fn(),
  bootstrapOnboarding: vi.fn(),
  openLaunch: vi.fn(),
  error: vi.fn(),
}))
vi.mock('@/lib/api/api', () => ({
  api: {
    listModelConfigurations: mocks.listModelConfigurations,
    listCredentials: mocks.listCredentials,
    listModelConnections: mocks.listModelConnections,
    listToolCapabilities: mocks.listToolCapabilities,
    bootstrapOnboarding: mocks.bootstrapOnboarding,
  },
}))
vi.mock('@/lib/composables/useToast', () => ({
  useToast: () => ({ success: vi.fn(), error: mocks.error, warn: vi.fn(), show: vi.fn() }),
}))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ locale: { value: 'zh-CN' }, t: (key: string) => key, te: () => false, tm: (key: string) => (key === 'common.routing' ? modelSettingsMessages['zh-CN'].common.routing : {}) }) }
})
const ModelPicker = {
  name: 'ModelBindingEditor',
  props: ['modelValue'],
  emits: ['update:modelValue', 'validity'],
  template: '<div class="model-picker-stub" />',
}
const githubToken = { id: 'gh', name: 'GitHub', purpose: 'git', provider: 'github', type: 'git', secretKind: 'token', configured: true, enabled: true }
const ResourcesPanel = {
  name: 'InstallationCredentialsPanel',
  props: { inline: Boolean, scope: String, view: String, setup: Boolean, configurationId: String },
  emits: ['changed', 'modelSaved', 'credentialSaved', 'editing'],
  template: '<section class="resources-panel-stub" />',
}
const modelRows = [
  {
    id: 'model-main',
    name: 'Main model',
    backend: 'opencode',
    binding: { kind: 'connection', connectionId: 'conn-main', modelId: 'coding' },
    state: 'active',
    revision: 1,
  },
  {
    id: 'model-review',
    name: 'Review model',
    backend: 'codex',
    binding: { kind: 'connection', connectionId: 'conn-review', modelId: 'review' },
    state: 'active',
    revision: 1,
  },
  {
    id: 'model-off',
    name: 'Retired model',
    backend: 'cursor',
    binding: { kind: 'connection', connectionId: 'conn-off', modelId: 'old' },
    state: 'disabled',
    revision: 1,
  },
]
async function mountWizard(props: Record<string, unknown> = {}) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: { template: '<div />' } },
      { path: '/dashboard', component: { template: '<div />' } },
      { path: '/agents', component: { template: '<div />' } },
    ],
  })
  await router.push('/')
  const wrapper = mount(OnboardingWizard, {
    props: { open: true, mode: 'firstInstall', ...props },
    global: {
      plugins: [router],
      stubs: {
        Teleport: true,
        Icon: true,
        AppButton: { props: { disabled: Boolean }, template: '<button type="button" :disabled="disabled" v-bind="$attrs"><slot /></button>' },
        ModelBindingEditor: ModelPicker,
        InstallationCredentialsPanel: ResourcesPanel,
      },
    },
  })
  await flushPromises()
  return Object.assign(wrapper, { router })
}
type Wrapper = Awaited<ReturnType<typeof mountWizard>>
async function next(w: Wrapper) {
  await w.get('[data-testid="onboarding-next"]').trigger('click')
  await flushPromises()
}
function activeStep(w: Wrapper) {
  return w.get('[data-active="1"]').attributes('data-testid')
}
async function chooseModel(w: Wrapper, id = 'model-main', valid = true) {
  w.findComponent(ModelPicker).vm.$emit('update:modelValue', { kind: 'configuration', configurationId: id })
  w.findComponent(ModelPicker).vm.$emit('validity', valid)
  await flushPromises()
}
async function toSummary(w: Wrapper) {
  await next(w)
  await next(w)
  await chooseModel(w)
  await next(w)
  expect(activeStep(w)).toBe('onboarding-rail-summary')
}
async function complete(w: Wrapper) {
  await toSummary(w)
  await next(w)
  expect(w.find('[data-testid="onboarding-success"]').exists()).toBe(true)
}
beforeEach(async () => {
  localStorage.clear()
  vi.clearAllMocks()
  vi.stubGlobal('navigator', { ...navigator, language: 'zh-CN' })
  const { locale } = await import('@/lib/shared/locale')
  locale.value = 'zh-CN'
  mocks.listModelConfigurations.mockResolvedValue({ items: modelRows })
  mocks.listCredentials.mockResolvedValue({ items: [{ id: 'model-key', purpose: 'model_api', configured: true }] })
  mocks.listModelConnections.mockResolvedValue({
    items: [
      {
        id: 'conn-main',
        state: 'active',
        credentialId: 'model-key',
        protocol: 'openai-chat-completions',
        auth: { scheme: 'bearer' },
        models: [{ id: 'coding' }],
      },
    ],
  })
  mocks.listToolCapabilities.mockResolvedValue({
    items: [
      { toolId: 'opencode', adapterState: 'existing', modes: ['connection'], protocols: ['openai-chat-completions'] },
    ],
  })
  mocks.bootstrapOnboarding.mockResolvedValue({
    defaultAgentId: 'Assistant',
  })
})
afterEach(() => {
  vi.unstubAllGlobals()
})
describe('OnboardingWizard', () => {
  it('shows credentials before model configuration in one outer onboarding dialog', async () => {
    const w = await mountWizard()
    expect(activeStep(w)).toBe('onboarding-rail-prefs')
    for (const id of ['prefs', 'credentials', 'model', 'summary', 'done'])
      expect(w.find(`[data-testid="onboarding-rail-${id}"]`).exists()).toBe(true)
    expect(w.find('[data-testid="onboarding-rail-key"]').exists()).toBe(false)
    expect(w.findAll('[role="dialog"]')).toHaveLength(1)
    expect(w.findAll('[aria-modal="true"]')).toHaveLength(1)
    expect(w.find('[data-testid="onboarding-backdrop"]').exists()).toBe(true)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-credentials')
    expect(w.getComponent(ResourcesPanel).props()).toMatchObject({ inline: true, scope: 'model', view: 'credentials' })
    expect(w.findComponent(ModelPicker).exists()).toBe(false)
    await next(w)
    expect(w.findComponent(ModelPicker).exists()).toBe(true)
    expect(w.find('[data-testid="onboarding-api-key"]').exists()).toBe(false)
    w.unmount()
  })
  it('requires a saved credential before model setup and selects a newly saved model', async () => {
    mocks.listModelConfigurations.mockResolvedValue({ items: [] })
    mocks.listCredentials.mockResolvedValue({ items: [] })
    const w = await mountWizard()
    await next(w)
    const credentialPanel = w.getComponent(ResourcesPanel)
    expect(credentialPanel.props()).toMatchObject({ inline: true, scope: 'model', view: 'credentials' })
    expect(w.findAll('[role="dialog"]')).toHaveLength(1)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-credentials')
    expect(w.findComponent(ModelPicker).exists()).toBe(false)
    mocks.listCredentials.mockResolvedValue({ items: [{ id: 'model-key', purpose: 'model_api', configured: true }] })
    w.getComponent(ResourcesPanel).vm.$emit('credentialSaved', { id: 'model-key', purpose: 'model_api', configured: true })
    await flushPromises()
    expect(activeStep(w)).toBe('onboarding-rail-model')
    const modelPanel = w.getComponent(ResourcesPanel)
    expect(modelPanel.props()).toMatchObject({ inline: true, scope: 'model', view: 'models', setup: true })
    mocks.listModelConfigurations.mockResolvedValue({ items: modelRows })
    modelPanel.vm.$emit('modelSaved', modelRows[0])
    await flushPromises()
    expect((w.vm as any).draft.modelConfigurationId).toBe('model-main')
    expect(activeStep(w)).toBe('onboarding-rail-summary')
    w.unmount()
  })
  it.each([
    { id: 'git-only', purpose: 'git', configured: true },
    { id: 'disabled-key', purpose: 'model_api', configured: true, enabled: false },
    { id: 'empty-key', purpose: 'tool_auth', configured: false },
  ])('does not advance credentials setup with unusable or unrelated $id', async (credential) => {
    mocks.listCredentials.mockResolvedValue({ items: [credential] })
    const w = await mountWizard()
    await next(w)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-credentials')
    expect(w.findComponent(ModelPicker).exists()).toBe(false)
    expect(mocks.bootstrapOnboarding).not.toHaveBeenCalled()
    w.unmount()
  })
  it('keeps the outer step in place while an inline form is being edited', async () => {
    mocks.listModelConfigurations.mockResolvedValue({ items: [] })
    const w = await mountWizard()
    await next(w)
    const panel = w.getComponent(ResourcesPanel)
    panel.vm.$emit('editing', true)
    await flushPromises()
    expect(w.get('[data-testid="onboarding-next"]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="onboarding-prev"]').attributes('disabled')).toBeDefined()
    w.getComponent(ResourcesPanel).vm.$emit('editing', false)
    await flushPromises()
    expect(w.get('[data-testid="onboarding-prev"]').attributes('disabled')).toBeUndefined()
    w.unmount()
  })
  it('blocks missing or invalid model configuration before confirmation', async () => {
    const w = await mountWizard()
    await next(w)
    await next(w)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-model')
    await chooseModel(w, 'model-main', false)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-model')
    await chooseModel(w)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-summary')
    w.unmount()
  })
  it('blocks a previously valid model when resource refresh fails', async () => {
    const w = await mountWizard()
    await toSummary(w)
    mocks.listCredentials.mockRejectedValueOnce(new Error('offline'))
    const vm = w.vm as any
    await vm.refreshResources()
    await flushPromises()
    expect(activeStep(w)).toBe('onboarding-rail-model')
    expect(vm.modelValid).toBe(false)
    await next(w)
    expect(activeStep(w)).toBe('onboarding-rail-model')
    expect(mocks.bootstrapOnboarding).not.toHaveBeenCalled()
    w.unmount()
  })
  it('submits configuration without a repository without inline secrets', async () => {
    mocks.listCredentials.mockResolvedValue({ items: [{ id: 'model-key', purpose: 'model_api', configured: true }, githubToken] })
    const w = await mountWizard()
    await toSummary(w)
    await next(w)
    const body = mocks.bootstrapOnboarding.mock.calls[0][0]
    expect(body).toMatchObject({
      modelConfigurationId: 'model-main',
    })
    for (const field of [
      'apiKey',
      'repoUrl','repoBranch','repoCredentialId','commitEmail','commitName','githubToken',
      'gitlabToken',
      'acpBackend',
      'cliModel',
      'openCodeModel',
      'gitCredentialType',
      'gitBindings',
      'gitUserName',
      'gitUserEmail',
    ])
      expect(body).not.toHaveProperty(field)
    expect(w.emitted('completed')).toHaveLength(1)
    w.unmount()
  })
  it('moves directly from the model to confirmation and provisions one Assistant', async () => {
    const w = await mountWizard()
    await toSummary(w)
    expect(w.get('[data-testid="onboarding-review-agents"]').text()).toContain('Assistant')
    expect(w.find('[data-testid="onboarding-rail-team"]').exists()).toBe(false)
    expect(mocks.bootstrapOnboarding).not.toHaveBeenCalled()
    await next(w)
    expect(mocks.bootstrapOnboarding).toHaveBeenCalledWith({ language: 'zh-CN', modelConfigurationId: 'model-main' })
    const agents = w.get('[data-testid="onboarding-success-agents"]')
    expect(agents.findAll('li')).toHaveLength(1)
    expect(agents.text()).toContain('Assistant')
    expect(w.emitted('completed')?.[0]?.[0]).toEqual({ defaultAgentId: 'Assistant' })
    w.unmount()
  })
  it('explains how to change the language of a customized Agent after onboarding', async () => {
    mocks.bootstrapOnboarding.mockResolvedValueOnce({
      defaultAgentId: 'Assistant', defaultAgentLanguageKept: true,
    })
    const w = await mountWizard()
    await complete(w)
    expect(w.get('[data-testid="onboarding-success-default-agent-language"]').text()).toContain('pages.onboarding.defaultAgent.languageKept')
    w.unmount()
  })
  it('surfaces bootstrap failures and does not emit completion', async () => {
    const w = await mountWizard()
    await toSummary(w)
    mocks.bootstrapOnboarding.mockRejectedValueOnce(new Error('configuration disabled'))
    await next(w)
    expect(w.get('[data-testid="onboarding-create-error"]').text()).toContain('configuration disabled')
    expect(w.emitted('completed')).toBeFalsy()
    expect(w.find('[data-testid="onboarding-success"]').exists()).toBe(false)
    w.unmount()
  })
  it('opens the dashboard and agent studio from success', async () => {
    const w = await mountWizard()
    await complete(w)
    await w.get('[data-testid="onboarding-start-chat"]').trigger('click')
    await flushPromises()
    expect(w.emitted('close')).toHaveLength(1)
    await w.get('[data-testid="onboarding-edit-agents"]').trigger('click')
    await flushPromises()
    expect(w.router.currentRoute.value.path).toBe('/agents')
    w.unmount()
  })
  it('closing or later stops automatic re-opening in this browser', async () => {
    for (const selector of ['onboarding-later', 'onboarding-backdrop', 'onboarding-close']) {
      localStorage.clear()
      const w = await mountWizard()
      await w.get(`[data-testid="${selector}"]`).trigger('click')
      expect(w.emitted('close')).toHaveLength(1)
      expect(isOnboardingSuppressed()).toBe(true)
      expect(shouldAutoOpenOnboarding([])).toBe(false)
      w.unmount()
    }
  })
  it('closing from the success page does not write the dismissal flag', async () => {
    const w = await mountWizard()
    await complete(w)
    await w.get('[data-testid="onboarding-success-close"]').trigger('click')
    expect(w.emitted('close')).toHaveLength(1)
    expect(isOnboardingSuppressed()).toBe(false)
    w.unmount()
  })
  it('a blocked close does not write the dismissal flag', async () => {
    const w = await mountWizard()
    await toSummary(w)
    mocks.bootstrapOnboarding.mockReturnValueOnce(new Promise(() => {}))
    await w.get('[data-testid="onboarding-next"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="onboarding-backdrop"]').trigger('click')
    expect(w.emitted('close')).toBeUndefined()
    expect(isOnboardingSuppressed()).toBe(false)
    w.unmount()
  })
  it('retry starts with preferences and keeps the selected model contract', async () => {
    const w = await mountWizard({ mode: 'retry' })
    expect(activeStep(w)).toBe('onboarding-rail-prefs')
    expect(w.get('[data-testid="onboarding-title"]').text()).toContain('titleRetry')
    await toSummary(w)
    await next(w)
    expect(mocks.bootstrapOnboarding.mock.calls[0][0].modelConfigurationId).toBe('model-main')
    w.unmount()
  })
})
