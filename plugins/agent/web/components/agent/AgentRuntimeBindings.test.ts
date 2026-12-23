// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { fromDraft, toDraft } from '../../lib/agent/agentStudioDraft'
import AgentRuntimeBindings from './AgentRuntimeBindings.vue'

const mocks = vi.hoisted(() => ({ getSharedAgentConfig: vi.fn(), listCredentials: vi.fn(), listModelConfigurations: vi.fn(), listModelConnections: vi.fn(), listToolCapabilities: vi.fn() }))
vi.mock('@plugins/agent/web/contracts/client', () => ({ api: mocks }))
const binding = { kind: 'configuration' as const, configurationId: 'local-model' }
const model = { id: 'local-model', name: 'Local Cursor', backend: 'cursor', state: 'active', binding: { kind: 'platform', credentialId: 'key' } }
function setup(overrides = {}) {
  const draft = reactive(toDraft({ name: 'a', acpBackend: 'cursor', modelBinding: binding, ...overrides }))
  const wrapper = mount(AgentRuntimeBindings, { props: { draft }, global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })], stubs: { RouterLink: { template: '<a><slot /></a>' }, Teleport: true } } })
  return { wrapper, draft }
}
beforeEach(() => {
  vi.clearAllMocks()
  mocks.listCredentials.mockResolvedValue({ items: [{ id: 'key', name: 'Cursor key', purpose: 'tool_auth', toolId: 'cursor', configured: true }] })
  mocks.listModelConfigurations.mockResolvedValue({ items: [model] })
  mocks.listModelConnections.mockResolvedValue({ items: [] })
  mocks.listToolCapabilities.mockResolvedValue({ items: [] })
})
describe('Agent model binding', () => {
  it('edits the saved configuration without reading installation settings', async () => {
    const { wrapper, draft } = setup()
    await flushPromises()
    expect(wrapper.get('[data-testid="model-binding-configuration-select"]').text()).toContain(model.name)
    expect(wrapper.emitted('modelValidity')?.at(-1)).toEqual([true])
    expect(mocks.getSharedAgentConfig).not.toHaveBeenCalled()
    expect(fromDraft(draft).modelBinding).toEqual(binding)
    expect(fromDraft(draft)).not.toHaveProperty('inheritModel')
    wrapper.unmount()
  })
  it.each([undefined, { kind: 'configuration', configurationId: 'removed' }])('keeps an unavailable selection invalid (%s)', async modelBinding => {
    const { wrapper, draft } = setup({ modelBinding })
    await flushPromises()
    expect(wrapper.emitted('modelValidity')?.at(-1)).toEqual([false])
    expect(draft.modelBinding).toEqual(modelBinding)
    expect(mocks.getSharedAgentConfig).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
