// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import AgentEnvPanel from './AgentEnvPanel.vue'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'

function draft(partial: Partial<AgentStudioDraft> = {}): AgentStudioDraft {
  return {
    name: 'test-agent',
    env: [],
    mcp: [],
    files: [],
    capabilities: null,
    acpBackend: 'cursor',
    layout: { configRoot: '/tmp/agent', workspaceDir: '/tmp/workspace' },
    ...partial,
  }
}

function mountPanel(d: AgentStudioDraft, context: 'agent' | 'shared' = 'agent') {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(AgentEnvPanel, {
    props: { draft: d, context },
    global: {
      plugins: [i18n],
      stubs: { CodeEditor: true, EnvCredentialHelpModal: true, RouterLink: true },
    },
  })
}

describe('AgentEnvPanel secret key hint', () => {
  const RouterLinkStub = { props: ['to'], template: '<a :data-to="JSON.stringify(to)"><slot /></a>' }

  function mountWithLink(d: AgentStudioDraft, context: 'agent' | 'shared' = 'agent') {
    const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
    return mount(AgentEnvPanel, {
      props: { draft: d, context },
      global: {
        plugins: [i18n],
        stubs: { CodeEditor: true, EnvCredentialHelpModal: true, AgentGitGuide: true, RouterLink: RouterLinkStub },
      },
    })
  }

  it.each(['GIT_SSH_PRIVATE_KEY', 'GITHUB_TOKEN', 'GRASP_CURSOR_API_KEY', 'ANTHROPIC_API_KEY', 'GRASP_DEEPSEEK_API_KEY', 'DEEPSEEK_API_KEY', 'ACP_DEEPSEEK_API_KEY', 'ACP_DEEPSEEK_HARNESS_API_KEY'])(
    'shows an inline hint linking to the installation credentials tab when %s is typed',
    async (key) => {
      const d = draft({ env: [{ k: '', v: '' }] })
      const wrapper = mountWithLink(d)
      expect(wrapper.find('[data-test="env-secret-hint"]').exists()).toBe(false)

      await wrapper.get('input[placeholder="KEY"]').setValue(key)
      expect(d.env[0].k).toBe(key)
      const hint = wrapper.get('[data-test="env-secret-hint"]')
      expect(hint.text()).toContain(catalogText(pages, 'pages.agentStudio.env.secretCredentialsOnly'))
      const link = hint.get('[data-test="env-secret-credentials-link"]')
      expect(JSON.parse(link.attributes('data-to')!)).toEqual({ path: '/settings/credentials' })

      await wrapper.get('input[placeholder="KEY"]').setValue('FOO')
      expect(wrapper.find('[data-test="env-secret-hint"]').exists()).toBe(false)
    },
  )

  it.each(['ACP_DEEPSEEK_API_KEY', 'ACP_DEEPSEEK_HARNESS_API_KEY'])(
    'flags DeepSeek alias %s pasted into the JSON env editor',
    async (key) => {
      const d = draft({ acpBackend: 'deepseek_harness', layout: { configRoot: '/root/.dsh', workspaceDir: '/root/workspace' } })
      const wrapper = mountWithLink(d)
      const jsonButton = wrapper.findAll('button').find((button) => button.text() === catalogText(pages, 'pages.agentStudio.mcp.rawJson'))!
      await jsonButton.trigger('click')
      wrapper.getComponent({ name: 'CodeEditor' }).vm.$emit('update:modelValue', JSON.stringify({ [key]: 'pasted-example-key' }))
      await wrapper.vm.$nextTick()
      expect(wrapper.get('[data-test="env-secret-hint"]').text()).toContain(catalogText(pages, 'pages.agentStudio.env.secretCredentialsOnly'))
      expect(wrapper.find('[data-test="env-secret-credentials-link"]').exists()).toBe(true)
      const formButton = wrapper.findAll('button').find((button) => button.text() === catalogText(pages, 'pages.agentStudio.mcp.formEdit'))!
      await formButton.trigger('click')
      expect((wrapper.get('input[placeholder="KEY"]').element as HTMLInputElement).value).toBe(key)
      const link = wrapper.get('[data-test="env-secret-credentials-link"]')
      expect(JSON.parse(link.attributes('data-to')!)).toEqual({ path: '/settings/credentials' })
      expect(wrapper.text()).not.toContain('settings.json')
      expect(d.files).toEqual([])
      wrapper.unmount()
    },
  )

  it('links to installation credentials from both shared and Agent editors', async () => {
    const shared = mountWithLink(draft({ env: [{ k: 'GIT_SSH_KNOWN_HOSTS', v: 'x' }] }), 'shared')
    expect(shared.find('[data-test="env-secret-hint"] [data-test="env-secret-credentials-link"]').exists()).toBe(true)

    const agentEditor = mountWithLink(draft({ env: [{ k: 'GITLAB_TOKEN', v: 'x' }] }))
    expect(agentEditor.find('[data-test="env-secret-hint"]').exists()).toBe(true)
    expect(agentEditor.find('[data-test="env-secret-credentials-link"]').exists()).toBe(true)
  })

  it('does not flag non-secret git env such as GIT_SSH_COMMAND or GITLAB_URL', () => {
    const wrapper = mountWithLink(draft({ env: [{ k: 'GIT_SSH_COMMAND', v: 'x' }, { k: 'GITLAB_URL', v: 'u' }] }))
    expect(wrapper.find('[data-test="env-secret-hint"]').exists()).toBe(false)
  })

  it('warns that a hand-written official site var overrides the model group site for its own tool only', () => {
    const codebuddy = mountPanel(draft({ acpBackend: 'codebuddy', env: [{ k: 'CODEBUDDY_INTERNET_ENVIRONMENT', v: 'internal' }] }))
    expect(codebuddy.get('[data-test="env-site-override-hint"]').text()).toContain('CODEBUDDY_INTERNET_ENVIRONMENT')
    const trae = mountPanel(draft({ acpBackend: 'trae', env: [{ k: 'TRAECLI_HOST', v: 'https://corp.example' }] }))
    expect(trae.find('[data-test="env-site-override-hint"]').exists()).toBe(true)
    const empty = mountPanel(draft({ acpBackend: 'codebuddy', env: [{ k: 'CODEBUDDY_INTERNET_ENVIRONMENT', v: ' ' }] }))
    expect(empty.find('[data-test="env-site-override-hint"]').exists()).toBe(false)
    const otherTool = mountPanel(draft({ acpBackend: 'cursor', env: [{ k: 'TRAECLI_HOST', v: 'https://corp.example' }] }))
    expect(otherTool.find('[data-test="env-site-override-hint"]').exists()).toBe(false)
  })
})
