// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import InstallationSharedAgentPanel from './InstallationSharedAgentPanel.vue'

const apiMocks = vi.hoisted(() => ({
  getSharedAgentConfig: vi.fn(),
  listAgents: vi.fn(),
  putSharedAgentConfig: vi.fn(),
}))

vi.mock('@plugins/agent/web/contracts/client', async () => {
  const actual = await vi.importActual<typeof import('@plugins/agent/web/contracts/client')>('@plugins/agent/web/contracts/client')
  return {
    ...actual,
    api: {
      ...actual.api,
      getSharedAgentConfig: apiMocks.getSharedAgentConfig,
      listAgents: apiMocks.listAgents,
      putSharedAgentConfig: apiMocks.putSharedAgentConfig,
    },
  }
})

const sharedCfg = {
  acpBackend: 'cursor',
  gitCredentialType: '',
  files: [],
  mcp: [],
  env: {},
  layout: {},
}

function mountPanel() {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(InstallationSharedAgentPanel, {
    global: {
      plugins: [i18n],
      stubs: {
        Icon: true,
        InstallationModelDefaults: true,
        RepoAccessPicker: true,
        AgentFilesPanel: true,
        AgentMcpPanel: true,
        AgentEnvPanel: true,
      },
    },
  })
}

describe('InstallationSharedAgentPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    apiMocks.getSharedAgentConfig.mockResolvedValue(sharedCfg)
    apiMocks.listAgents.mockResolvedValue([{ name: 'mine' }])
  })

  it('shows the config subtabs and the extend hint', async () => {
    const wrapper = mountPanel()
    await flushPromises()
    expect(wrapper.find('[data-testid="shared-agent-subtab-files"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="shared-agent-subtab-mcp"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="shared-agent-subtab-env"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="shared-agent-subtab-prompts"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="shared-agent-subtab-meta"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="shared-agent-help-text"]').text()).toContain('文件、MCP 和环境变量')
    wrapper.unmount()
  })
})
