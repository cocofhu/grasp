// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import WorkspaceSharedAgentPanel from './WorkspaceSharedAgentPanel.vue'

const apiMocks = vi.hoisted(() => ({
  getSharedAgentConfig: vi.fn(),
  listAgents: vi.fn(),
  putSharedAgentConfig: vi.fn(),
}))

vi.mock('@/lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api/api')>('@/lib/api/api')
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
  return mount(WorkspaceSharedAgentPanel, {
    global: {
      plugins: [i18n],
      stubs: {
        Icon: true,
        WorkspaceModelDefaults: true,
        RepoAccessPicker: true,
        AgentFilesPanel: true,
        AgentMcpPanel: true,
        AgentEnvPanel: true,
      },
    },
  })
}

describe('WorkspaceSharedAgentPanel', () => {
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
    expect(wrapper.find('[data-testid="shared-agent-subtab-meta"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="shared-agent-help-text"]').text()).toContain('Run 与 Solo 会话')
    wrapper.unmount()
  })
})
