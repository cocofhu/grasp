// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import { modelSettingsMessages } from '../../test/modelSettingsMessages'
import ModelConfigurationManager from './ModelConfigurationManager.vue'

vi.mock('@/plugins/api/shared/regionPolicy', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/plugins/api/shared/regionPolicy')>()
  return { ...actual, ACP_BACKENDS: actual.ACP_BACKENDS.filter((tool) => tool.id === 'codex') }
})
vi.mock('@plugins/agent/web/contracts/client', () => {
  const empty = async () => ({ items: [] })
  return { api: { listModelConfigurations: empty, listModelConnections: empty, listModelConnectionModels: async () => ({ models: [] }), listCredentials: empty, listToolCapabilities: empty } }
})
vi.mock('../../contracts/cliCatalog', () => ({ loadCliModels: async () => [] }))
vi.mock('@/plugins/api/composables/useToast', () => ({ useToast: () => ({ success: vi.fn() }) }))

describe('ModelConfigurationManager with a custom coding tool manifest', () => {
  it('starts a new configuration on the first tool the build ships', async () => {
    const wrapper = mount(ModelConfigurationManager, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: modelSettingsMessages.en } })],
        stubs: { Teleport: true, Icon: true },
      },
    })
    await flushPromises()
    await wrapper.get('[data-testid="model-configuration-add"]').trigger('click')
    const codex = wrapper.get('[data-testid="model-configuration-backend-codex"]')
    expect(codex.attributes('aria-checked')).toBe('true')
    expect(codex.attributes('tabindex')).toBe('0')
    expect(wrapper.find('[data-testid="model-configuration-backend-cursor"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
