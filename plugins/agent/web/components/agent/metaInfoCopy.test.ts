// @vitest-environment happy-dom
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import zhCommon from '@/locales/zh-CN/common.json'
import zhPages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import AgentMetaPanel from './AgentMetaPanel.vue'
import InstallationSharedAgentPanel from '../installation/InstallationSharedAgentPanel.vue'
import { toDraft } from '../../lib/agent/agentStudioDraft'
const mocks = vi.hoisted(() => ({ getSharedAgentConfig: vi.fn(), listCredentials: vi.fn(), listModelConfigurations: vi.fn(), listModelConnections: vi.fn(), listToolCapabilities: vi.fn() }))
vi.mock('@plugins/agent/web/contracts/client', () => ({ api: mocks }))
function i18n(locale: string) { return createI18n({ legacy: false, locale, messages: { 'zh-CN': { ...zhCommon, ...zhPages }, en: { ...enCommon, ...enPages } } }) }
beforeEach(() => { mocks.getSharedAgentConfig.mockResolvedValue({ files: [], mcp: [], env: {}, layout: {} }); for (const method of ['listCredentials', 'listModelConfigurations', 'listModelConnections', 'listToolCapabilities'] as const) mocks[method].mockResolvedValue({ items: [] }) })
describe('model and shared settings copy', () => {
 it.each(['zh-CN', 'en'])('offers model controls only for individual Agents (%s)', async locale => {
  mocks.listModelConfigurations.mockResolvedValue({ items: [{ id: 'cfg', name: 'Team Cursor model', backend: 'cursor', state: 'active', binding: { kind: 'platform', credentialId: 'key', modelId: 'auto' } }] })
  mocks.listCredentials.mockResolvedValue({ items: [{ id: 'key', purpose: 'tool_auth', toolId: 'cursor', configured: true }] })
  const meta = mount(AgentMetaPanel, { props: { draft: toDraft({ name: 'dev', acpBackend: 'cursor' }), agentName: 'dev' }, global: { plugins: [i18n(locale)], stubs: { RouterLink: true, EnvCredentialHelpModal: true, Teleport: true } } }); await flushPromises()
  expect(meta.find('[data-testid="coding-tool-picker"]').exists()).toBe(false)
  expect(meta.find('[data-testid="model-binding-configuration-select"]').exists()).toBe(true)
  expect(meta.find('[data-testid="git-credential-add"]').exists()).toBe(false)
  expect(meta.find('[data-testid="meta-config-root"]').exists()).toBe(false)
  expect(meta.find('[data-testid="meta-workspace-dir"]').exists()).toBe(false)
  expect(meta.find('router-link-stub[to="/settings/credentials"]').exists()).toBe(false)
  expect(meta.find('[data-testid="agent-credential-bindings"]').exists()).toBe(false)
  expect(meta.find('[data-testid="model-binding-inherit"]').exists()).toBe(false)
  expect(meta.find('[data-testid="model-binding-advanced"]').exists()).toBe(false)
  expect(meta.find('[data-testid="derived-paths-table"]').exists()).toBe(false); meta.unmount()
  const shared = mount(InstallationSharedAgentPanel, { global: { plugins: [i18n(locale)], stubs: { AgentFilesPanel: true, AgentMcpPanel: true, AgentEnvPanel: true } } }); await flushPromises()
  expect(shared.find('[data-testid="model-binding-editor"]').exists()).toBe(false)
  expect(shared.find('[data-testid="agent-git-credential-picker"]').exists()).toBe(false)
  expect(shared.find('[data-testid="agent-inherit-model"]').exists()).toBe(false)
  expect(shared.find('[data-testid="meta-config-root"]').exists()).toBe(false)
  expect(shared.find('[data-testid="meta-workspace-dir"]').exists()).toBe(false)
  expect(shared.find('a[href="/settings/credentials"]').exists()).toBe(false); shared.unmount()
 })
})
