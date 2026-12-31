// @vitest-environment happy-dom
import { mount, flushPromises } from '@vue/test-utils'
import { modelSettingsMessages } from '../../test/modelSettingsMessages'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ModelBindingEditor from './ModelBindingEditor.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import type { ModelBinding } from '@/plugins/api/transport/apiTypes'
import { invalidateModelCatalog } from '@/plugins/api/transport/modelCatalogEvents'
const mocks = vi.hoisted(() => ({ listCredentials: vi.fn(), listModelConnections: vi.fn(), listModelConfigurations: vi.fn(), listToolCapabilities: vi.fn() }))
vi.mock('@plugins/agent/web/contracts/client', () => ({ api: mocks }))
const key = { id: 'key', name: 'Team key', purpose: 'model_api', configured: true }
const connection = { id: 'service', protocol: 'anthropic-messages', credentialId: 'key', auth: { scheme: 'bearer' }, models: [{ id: 'vendor/main' }], state: 'active' }
const configuration = { id: 'profile', name: 'Team Claude', backend: 'claude_code', binding: { kind: 'connection', connectionId: 'service', modelId: 'vendor/main' }, state: 'active' }
function setup(backend = 'claude_code', binding?: ModelBinding) {
  return mount(ModelBindingEditor, { props: { backend, modelValue: binding }, global: { plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: modelSettingsMessages.en } })], stubs: { Teleport: true } } })
}
beforeEach(() => {
  vi.clearAllMocks()
  mocks.listCredentials.mockResolvedValue({ items: [key] })
  mocks.listModelConnections.mockResolvedValue({ items: [connection] })
  mocks.listModelConfigurations.mockResolvedValue({ items: [configuration, { ...configuration, id: 'disabled', name: 'Disabled group', state: 'disabled' }, { ...configuration, id: 'other', name: 'OpenCode model', backend: 'opencode' }] })
  mocks.listToolCapabilities.mockResolvedValue({ items: [{ toolId: 'claude_code', modes: ['connection'], protocols: ['anthropic-messages'], adapterState: 'existing' }] })
})
describe('named Agent model selector', () => {
  it('requires explicit selection and searches only active models for this tool, with logos', async () => {
    const w = setup(); await flushPromises()
    expect(w.find('select').exists()).toBe(false)
    expect(w.emitted('validity')?.at(-1)).toEqual([false])
    const field = w.getComponent(AppSelect)
    await field.get('[data-test="app-select-trigger"]').trigger('click')
    expect(field.findAll('[role="option"]').map(row => row.text())).toEqual(['Team Claude'])
    expect(field.find('[data-provider-logo="claude"]').exists()).toBe(true)
    await field.get('[data-test="app-select-search"]').setValue('Team')
    await field.get('[data-test="app-select-option-profile"]').trigger('click')
    expect(w.emitted('update:modelValue')).toEqual([[{ kind: 'configuration', configurationId: 'profile' }]])
    await w.setProps({ modelValue: { kind: 'configuration', configurationId: 'profile' } })
    expect(w.emitted('validity')?.at(-1)).toEqual([true]); w.unmount()
  })
  it('offers models across tools when onboarding has not chosen a tool', async () => {
    const w = setup(''); await flushPromises()
    await w.get('[data-test="app-select-trigger"]').trigger('click')
    expect(w.findAll('[role="option"]').map(row => row.text())).toEqual(['Team Claude', 'OpenCode model']); w.unmount()
  })
  it('keeps missing references invalid without substituting a model', async () => {
    const w = setup('claude_code', { kind: 'configuration', configurationId: 'deleted' }); await flushPromises()
    expect(w.get('[data-test="app-select-trigger"]').text()).toContain('deleted')
    expect(w.get('[data-testid="model-binding-problem"]').text()).toContain('missing or disabled')
    expect(w.emitted('validity')?.at(-1)).toEqual([false])
    for (const id of ['', 'disabled', 'other', 'missing']) w.getComponent(AppSelect).vm.$emit('update:modelValue', id)
    expect(w.emitted('update:modelValue')).toBeUndefined(); w.unmount()
  })
  it('reports tool mismatches and revoked underlying keys', async () => {
    const w = setup('cursor', { kind: 'configuration', configurationId: 'profile' }); await flushPromises()
    expect(w.get('[role="status"]').text()).toContain('different coding tool')
    await w.setProps({ backend: 'claude_code' }); expect(w.emitted('validity')?.at(-1)).toEqual([true])
    w.unmount()
    mocks.listCredentials.mockResolvedValue({ items: [{ ...key, configured: false }] })
    const revoked = setup('claude_code', { kind: 'configuration', configurationId: 'profile' }); await flushPromises()
    expect(revoked.get('[role="status"]').text()).toContain('key is missing')
    expect(revoked.emitted('validity')?.at(-1)).toEqual([false]); revoked.unmount()
  })
  it('shows actual load failures and retries without selecting an available replacement', async () => {
    mocks.listModelConfigurations.mockRejectedValueOnce(new Error('offline'))
    const w = setup(); await flushPromises(); expect(w.get('[role="alert"]').text()).toContain('offline')
    await w.get('[role="alert"] button').trigger('click'); await flushPromises()
    expect(w.find('[role="alert"]').exists()).toBe(false)
    expect(w.emitted('update:modelValue')).toBeUndefined(); w.unmount()
  })
  it('adds a group from another tool and only changes the CLI when making it the default', async () => {
    mocks.listModelConnections.mockResolvedValue({ items: [{ ...connection, auth: { scheme: 'x-api-key' } }] })
    mocks.listToolCapabilities.mockResolvedValue({ items: [
      { toolId: 'claude_code', modes: ['connection'], protocols: ['anthropic-messages'], adapterState: 'existing' },
      { toolId: 'opencode', modes: ['connection'], protocols: ['anthropic-messages'], adapterState: 'existing' },
    ] })
    const w = setup('', { kind: 'configuration', configurationId: 'profile' }); await flushPromises()
    w.findAllComponents(AppSelect).at(-1)!.vm.$emit('update:modelValue', 'other')
    const binding = { kind: 'configuration' as const, configurationId: 'profile', configurationIds: ['profile', 'other'] }
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([binding])
    expect(w.emitted('selectConfiguration')).toBeUndefined()
    await w.setProps({ modelValue: binding })
    expect(w.emitted('validity')?.at(-1)).toEqual([true])
    await w.get('[data-testid="model-binding-default-other"]').trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([{ ...binding, configurationId: 'other' }])
    expect(w.emitted('selectConfiguration')?.at(-1)?.[0]).toMatchObject({ id: 'other', backend: 'opencode' })
    await w.get('[data-testid="model-binding-remove-other"]').trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([{ kind: 'configuration', configurationId: 'profile' }])
    w.unmount()
  })

  it('uses all model groups without serializing a snapshot and restores manual groups when turned off', async () => {
    const manual = { kind: 'configuration' as const, configurationId: 'profile', configurationIds: ['profile', 'other'] }
    const w = setup('', manual); await flushPromises()
    const scope = w.get('[data-testid="model-binding-scope"]')
    expect(scope.attributes('role')).toBe('radiogroup')
    expect(scope.attributes('aria-label')).toBe('Configuration switching scope')
    expect(scope.findAll('[role="radio"]').map(row => [row.text(), row.attributes('aria-checked')])).toEqual([['All active configurations', 'false'], ['Selected configurations', 'true']])
    expect(w.find('[role="switch"]').exists()).toBe(false)
    await w.get('[data-testid="model-binding-scope-selected"]').trigger('click')
    expect(w.emitted('update:modelValue')).toBeUndefined()
    await w.get('[data-testid="model-binding-all-configurations"]').trigger('click')
    const all = { kind: 'configuration' as const, configurationId: 'profile', allConfigurations: true }
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([all])
    expect(w.emitted('selectConfiguration')).toBeUndefined()
    await w.setProps({ modelValue: all })
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('aria-checked')).toBe('true')
    expect(w.get('[data-testid="model-binding-scope-selected"]').attributes('aria-checked')).toBe('false')
    await w.get('[data-testid="model-binding-all-configurations"]').trigger('click')
    expect(w.emitted('update:modelValue')).toHaveLength(1)
    expect(w.find('[data-testid="model-binding-add-select"]').exists()).toBe(false)
    expect(w.find('[data-testid="model-binding-remove-other"]').exists()).toBe(false)
    const groups = w.get('[data-testid="model-binding-all-groups"]')
    expect(groups.find('[data-icon="layers"]').exists()).toBe(true)
    expect(groups.find('[data-provider-logo]').exists()).toBe(false)
    expect(groups.text()).not.toContain('Team Claude')
    expect(groups.text()).not.toContain('OpenCode model')
    expect(groups.text()).not.toContain('Disabled group')
    expect(groups.text()).toContain('Use all active configurations')
    expect(w.find('[data-testid="model-binding-groups"]').exists()).toBe(false)
    const startupDefault = w.get('[data-testid="model-binding-startup-default"]')
    expect(startupDefault.text()).toContain('Default model configuration')
    expect(startupDefault.get('[data-testid="model-binding-configuration-select"]').text()).toContain('Team Claude')
    expect(startupDefault.find('[data-provider-logo="claude"]').exists()).toBe(true)
    expect(w.get('[data-testid="model-binding-all-hint"]').text()).toBe('Includes every active model configuration in the system, across coding tools. Newly added configurations are included automatically.')
    // A broken additional group must not prevent using the valid explicit default.
    expect(w.emitted('validity')?.at(-1)).toEqual([true])
    await w.get('[data-testid="model-binding-scope-selected"]').trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([manual])
    await w.setProps({ modelValue: manual })
    expect(w.find('[data-testid="model-binding-remove-other"]').exists()).toBe(true)
    w.unmount()
  })

  it('keeps all mode and the explicit default when the default or catalog changes', async () => {
    const all = { kind: 'configuration' as const, configurationId: 'profile', allConfigurations: true }
    const w = setup('', all); await flushPromises()
    expect(w.get('[data-testid="model-binding-all-groups"]').text()).not.toContain('OpenCode model')
    mocks.listModelConfigurations.mockResolvedValue({ items: [configuration, { ...configuration, id: 'new', name: 'New review group' }] })
    invalidateModelCatalog(); await flushPromises()
    expect(w.emitted('update:modelValue')).toBeUndefined()
    expect(w.get('[data-testid="model-binding-all-groups"]').text()).not.toContain('New review group')
    expect(w.get('[data-testid="model-binding-all-groups"]').text()).not.toContain('OpenCode model')
    expect(w.get('[data-testid="model-binding-startup-default"]').get('[data-testid="model-binding-configuration-select"]').text()).toContain('Team Claude')
    w.getComponent(AppSelect).vm.$emit('update:modelValue', 'new')
    const updated = { ...all, configurationId: 'new' }
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([updated])
    expect(w.emitted('selectConfiguration')?.at(-1)?.[0]).toMatchObject({ id: 'new' })
    await w.setProps({ modelValue: updated })
    expect(w.get('[data-testid="model-binding-startup-default"]').get('[data-testid="model-binding-configuration-select"]').text()).toContain('New review group')
    await w.get('[data-testid="model-binding-scope-selected"]').trigger('click')
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([{ kind: 'configuration', configurationId: 'new' }])
    w.unmount()
  })

  it('lays out the startup default first and keeps it as a fixed member of selected groups', async () => {
    const w = setup('', { kind: 'configuration', configurationId: 'profile', configurationIds: ['profile', 'other'] }); await flushPromises()
    const startup = w.get('[data-testid="model-binding-startup-default"]')
    expect(startup.text()).toContain('Default model configuration')
    expect(startup.text()).not.toContain('New chats use the tool and model from this configuration by default.')
    expect(startup.get('[data-test="app-select-trigger"]').attributes('aria-label')).toBe('Default model configuration')
    expect(startup.get('[data-testid="model-binding-configuration-meta"]').text()).toBe('Claude Code · vendor/main')
    expect(w.get('[data-testid="model-binding-available"]').text()).toContain('Configurations allowed for switching')
    expect(w.get('[data-testid="model-binding-available"]').text()).not.toContain('Model configurations a session can switch to, including other coding tools.')
    const fixed = w.get('[data-testid="model-binding-default-row"]')
    expect(fixed.text()).toContain('Team Claude')
    expect(fixed.get('[data-testid="model-binding-startup-tag"]').text()).toBe('Default')
    expect(fixed.find('button').exists()).toBe(false)
    expect(w.find('[data-testid="model-binding-remove-profile"]').exists()).toBe(false)
    expect(w.find('[data-testid="model-binding-default-profile"]').exists()).toBe(false)
    const other = w.get('[data-testid="model-binding-row-other"]')
    expect(other.text()).toContain('OpenCode model')
    expect(other.get('.model-binding-row-actions').classes()).toEqual(expect.arrayContaining(['opacity-0', 'group-hover:opacity-100', 'group-focus-within:opacity-100']))
    expect(other.find('[data-testid="model-binding-default-other"]').exists()).toBe(true)
    expect(other.find('[data-testid="model-binding-remove-other"]').exists()).toBe(true)
    expect(w.findAll('[data-testid="model-binding-groups"] [data-testid^="model-binding-row-"], [data-testid="model-binding-default-row"]')).toHaveLength(2)
    w.unmount()
  })

  it('switches scope with arrow keys like a radio group', async () => {
    const manual = { kind: 'configuration' as const, configurationId: 'profile', configurationIds: ['profile', 'other'] }
    const w = setup('', manual); await flushPromises()
    const scope = w.get('[data-testid="model-binding-scope"]')
    expect(w.get('[data-testid="model-binding-scope-selected"]').attributes('tabindex')).toBe('0')
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('tabindex')).toBe('-1')
    await scope.trigger('keydown', { key: 'ArrowLeft' })
    const all = { kind: 'configuration' as const, configurationId: 'profile', allConfigurations: true }
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([all])
    await w.setProps({ modelValue: all })
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('tabindex')).toBe('0')
    await scope.trigger('keydown', { key: 'ArrowRight' })
    expect(w.emitted('update:modelValue')?.at(-1)).toEqual([manual])
    w.unmount()
  })

  it('describes the default configuration and cross-tool switching scope in Chinese', async () => {
    const w = mount(ModelBindingEditor, { props: { backend: '', modelValue: { kind: 'configuration', configurationId: 'profile', allConfigurations: true } }, global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': modelSettingsMessages['zh-CN'] } })], stubs: { Teleport: true } } })
    await flushPromises()
    expect(w.get('[data-testid="model-binding-scope"]').attributes('aria-label')).toBe('允许切换的配置范围')
    expect(w.findAll('[role="radio"]').map(row => row.text())).toEqual(['全部已启用配置', '仅选定配置'])
    expect(w.get('[data-testid="model-binding-all-groups"]').text()).toContain('使用全部已启用配置')
    expect(w.get('[data-testid="model-binding-all-hint"]').text()).toBe('包含系统中所有已启用的模型配置，可跨工具切换；之后新增的配置也会自动加入。')
    expect(w.text()).not.toContain('新会话默认使用此配置中的工具和模型。')
    expect(w.text()).not.toContain('选择会话中可切换到的模型配置，可包含不同工具。')
    expect(w.text()).not.toContain('继承')
    w.unmount()
  })

  it('requires an explicit default and supports read-only or restricted forms', async () => {
    const w = setup(''); await flushPromises()
    const useAll = w.get('[data-testid="model-binding-all-configurations"]')
    expect(useAll.attributes('disabled')).toBeDefined()
    expect(useAll.attributes('title')).toBe('Choose a default model configuration first')
    await useAll.trigger('click')
    expect(w.emitted('update:modelValue')).toBeUndefined()
    expect(w.get('[data-testid="model-binding-no-default"]').text()).toBe('After choosing a default model configuration, you can add other configurations or use all active configurations in the system.')
    expect(w.find('[data-testid="model-binding-groups"]').exists()).toBe(false)
    expect(w.find('[data-testid="model-binding-all-groups"]').exists()).toBe(false)
    await w.setProps({ modelValue: { kind: 'configuration', configurationId: 'profile' }, disabled: true })
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="model-binding-all-configurations"]').trigger('click')
    expect(w.emitted('update:modelValue')).toBeUndefined()
    await w.setProps({ disabled: false })
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('disabled')).toBeUndefined()
    expect(w.get('[data-testid="model-binding-all-configurations"]').attributes('title')).toBeUndefined()
    await w.setProps({ allowAllConfigurations: false })
    for (const id of ['model-binding-all-configurations', 'model-binding-scope', 'model-binding-available', 'model-binding-startup-default']) expect(w.find(`[data-testid="${id}"]`).exists()).toBe(false)
    expect(w.text()).not.toContain('Configurations allowed for switching')
    expect(w.get('[data-test="app-select-trigger"]').attributes('aria-label')).toBe('Model configuration')
    expect(w.get('[data-testid="model-binding-default-row"]').text()).toContain('Team Claude')
    w.unmount()
  })

})
