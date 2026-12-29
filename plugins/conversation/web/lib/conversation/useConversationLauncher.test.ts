// @vitest-environment happy-dom
import { createApp, defineComponent } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import pages from '@/locales/zh-CN/pages.json'
import errors from 'virtual:grasp/error-messages/zh-CN'
import type { ConversationCreateBody } from '@/plugins/api/transport/apiTypes'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  listAgents: vi.fn(async () => [{ name: 'coder' }]),
  sendConversationTurn: vi.fn(async (_sessionID: string, _body: { clientMessageId: string }) => ({ waiting: 1 })),
  listConversations: vi.fn(async () => ({ sessions: [], maxSandboxes: 8 })),
  listModelConfigurations: vi.fn(async () => ({ items: [] })),
  listModelConnections: vi.fn(async () => ({ items: [] })),
  cliModels: vi.fn(async () => ({ models: [] })),
  createConversation: vi.fn(async (_body: ConversationCreateBody) => ({ id: 's1', agentName: 'coder', status: 'starting', title: '', restarts: 0, busy: false, waiting: 0, createdAt: '', updatedAt: '', userId: 'u' })),
}))

vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.push }) }))
vi.mock('@plugins/agent/web/contracts/client', () => ({ api: mocks }))
vi.mock('@plugins/conversation/web/contracts/client', () => ({ api: mocks }))

import { useConversationLauncher } from './useConversationLauncher'
import { referenceSource } from '../../contracts/referenceSources'
import { conversationPrefs } from '../../contracts/conversationPrefs'
import { firstInstallCompletedAt } from '@plugins/agent/web/contracts/firstInstall'
import { resetCliCatalog } from '@plugins/agent/web/contracts/cliCatalog'

const mountedApps: ReturnType<typeof createApp>[] = []
function mountLauncher() {
  let launcher!: ReturnType<typeof useConversationLauncher>
  const app = createApp(defineComponent({
    setup() {
      launcher = useConversationLauncher()
      return () => null
    },
  }))
  app.use(createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...pages, ...errors } } }))
  app.mount(document.createElement('div'))
  mountedApps.push(app)
  return launcher
}

const space = { taskId: 'task', kind: 'default' as const, revision: 1, projectId: 'project', id: 'space', name: 'Workspace', ready: true, repos: [] }
const draft = (text: string) => ({ text, tokens: [], picks: [], images: [] })
describe('useConversationLauncher', () => {
  beforeAll(() => loadAppMessages())

  beforeEach(() => {
    resetCliCatalog()
    localStorage.clear()
    firstInstallCompletedAt.value = 0
    mocks.push.mockClear()
    mocks.createConversation.mockClear()
    mocks.sendConversationTurn.mockClear()
    mocks.listAgents.mockClear()
  })
  afterEach(() => { for (const app of mountedApps.splice(0)) app.unmount() })

  it.each(['', 'deleted-agent'])('defaults to Conversation when the remembered agent "%s" is unavailable', async (remembered) => {
    conversationPrefs.setLastAgent(remembered)
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Implement' }, { name: 'Clarify' }, { name: 'Assistant' }, { name: 'Deliver' }])
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.agentName.value).toBe('Assistant')
    expect(launcher.agent.value?.name).toBe('Assistant')
    expect(conversationPrefs.lastAgent()).toBe('Assistant')
    await launcher.start(space, draft('A standalone task'))
    expect(mocks.createConversation).toHaveBeenCalledWith(expect.objectContaining({ agentName: 'Assistant', spaceId: 'space' }))
  })

  it.each(['Implement', 'Assistant'])('preserves the valid remembered selection "%s" when Conversation exists', async (remembered) => {
    conversationPrefs.setLastAgent(remembered)
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant' }, { name: 'Implement' }])
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.agentName.value).toBe(remembered)
    expect(conversationPrefs.lastAgent()).toBe(remembered)
  })

  it.skipIf(!referenceSource('artifact'))('rejects a malformed saved pin before creating a conversation', async () => {
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    const file = { kind: 'artifact' as const, target: 'a1', title: 'file', anchor: '2.1' }
    const invalid = { ...draft('@file'), tokens: [{ start: 0, end: 5, ref: file }] }
    expect(await launcher.start(space, invalid)).toBeNull()
    expect(mocks.createConversation).not.toHaveBeenCalled()
    expect(launcher.error.value).toContain('2.1')
  })

  it('leaves multiple agents unselected when no Conversation agent exists', async () => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Implement' }, { name: 'Clarify' }])
    const launcher = mountLauncher()
    await launcher.load()
    expect(launcher.agentName.value).toBe('')
    expect(launcher.canStart.value).toBe(false)
  })

  it('refreshes an already loaded launcher when onboarding creates Conversation', async () => {
    mocks.listAgents.mockResolvedValueOnce([]).mockResolvedValueOnce([{ name: 'Implement' }, { name: 'Assistant' }])
    const launcher = mountLauncher()
    await launcher.load()
    expect(launcher.canStart.value).toBe(false)
    firstInstallCompletedAt.value = 1
    await flushPromises()
    expect(mocks.listAgents).toHaveBeenCalledTimes(2)
    expect(launcher.agentName.value).toBe('Assistant')
    expect(launcher.canStart.value).toBe(true)
  })

  it('keeps an unopened launcher lazy after onboarding completes', async () => {
    const launcher = mountLauncher()
    firstInstallCompletedAt.value = 1
    await flushPromises()
    expect(mocks.listAgents).not.toHaveBeenCalled()
    expect(launcher.loading.value).toBe(false)
  })

  it('ignores an older pending load after the onboarding refresh selects Conversation', async () => {
    let finishInitial!: (agents: { name: string }[]) => void
    mocks.listAgents.mockImplementationOnce(() => new Promise((resolve) => { finishInitial = resolve }))
      .mockResolvedValueOnce([{ name: 'Implement' }, { name: 'Assistant' }])
    const launcher = mountLauncher()
    const pending = launcher.load()
    firstInstallCompletedAt.value = 1
    await flushPromises()
    expect(launcher.agentName.value).toBe('Assistant')
    finishInitial([])
    await pending
    expect(launcher.agentName.value).toBe('Assistant')
    expect(launcher.loading.value).toBe(false)
  })

  it.each(['', 'kimi-k2.5'])('shows real model names instead of the configuration alias while starting with the upstream model choice "%s"', async (selected) => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'opencode', modelBinding: { kind: 'configuration', configurationId: 'kimi-config' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'kimi-config', name: 'TokenHub', backend: 'opencode', state: 'active', revision: 1,
      binding: { kind: 'connection', connectionId: 'kimi-service', modelId: 'kimi-k3.1-pro', auxiliaryModelIds: ['kimi-k2.5'] },
    }] } as never)
    mocks.listModelConnections.mockResolvedValueOnce({ items: [{
      id: 'kimi-service', name: 'Kimi API', providerId: 'moonshot', protocol: 'openai-chat-completions',
      baseUrl: 'https://api.example.test/v1', credentialId: 'kimi-key', auth: { scheme: 'bearer' }, state: 'active', revision: 1,
      models: [{ id: 'kimi-k3.1-pro' }, { id: 'kimi-k2.5', name: 'Kimi 2.5' }],
    }] } as never)
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.modelChoices.value.map(({ id, name }) => ({ id, name }))).toEqual([
      { id: 'kimi-k3.1-pro', name: 'kimi-k3.1-pro' },
      { id: 'kimi-k2.5', name: 'Kimi 2.5' },
    ])
    expect(launcher.modelChoices.value.map(({ vendor, backend }) => ({ vendor, backend }))).toEqual([
      { vendor: 'kimi', backend: false },
      { vendor: 'kimi', backend: false },
    ])
    launcher.initialModelId.value = selected
    await launcher.start(space, draft('Start a task'))
    const body = mocks.createConversation.mock.calls.at(-1)?.[0] as { initialModelId?: string; agentName: string }
    expect(body.agentName).toBe('Assistant')
    expect(body.initialModelId).toBe(selected || undefined)
    expect(body.initialModelId).not.toBe('TokenHub')
  })
  it('sends an advertised effort and clears it when switching to a model without effort support', async () => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'deepseek_harness', modelBinding: { kind: 'configuration', configurationId: 'kimi-config' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'kimi-config', name: 'TokenHub', backend: 'deepseek_harness', state: 'active', revision: 1,
      binding: { kind: 'connection', connectionId: 'kimi-service', modelId: 'kimi-k3.1-pro', auxiliaryModelIds: ['kimi-k2.5'] },
    }] } as never)
    mocks.listModelConnections.mockResolvedValueOnce({ items: [{
      id: 'kimi-service', name: 'TokenHub API', providerId: 'tokenhub', protocol: 'openai-chat-completions',
      baseUrl: 'https://api.example.test/v1', credentialId: 'kimi-key', auth: { scheme: 'bearer' }, state: 'active', revision: 1,
      models: [{ id: 'kimi-k3.1-pro', reasoningEfforts: ['low', 'high'] }, { id: 'kimi-k2.5', name: 'Kimi 2.5' }],
    }] } as never)
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.modelChoices.value[0]).toMatchObject({ id: 'kimi-k3.1-pro', name: 'kimi-k3.1-pro', vendor: 'kimi', backend: false, efforts: ['low', 'high'] })
    expect(launcher.modelChoices.value[0]?.name).not.toBe('TokenHub')
    launcher.reasoningEffort.value = 'high'
    await launcher.start(space, draft('Use the selected effort'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ agentName: 'Assistant', reasoningEffort: 'high' }))
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).not.toHaveProperty('initialModelId')
    launcher.initialModelId.value = 'kimi-k2.5'
    await flushPromises()
    expect(launcher.reasoningEffort.value).toBe('')
    await launcher.start(space, draft('Use the other model'))
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).toMatchObject({ initialModelId: 'kimi-k2.5' })
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).not.toHaveProperty('reasoningEffort')
  })

  it.each(['platform', 'connection'] as const)('launches with Fast independently of effort on a %s route and clears it for an unsupported model', async (kind) => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'codex-config' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'codex-config', name: 'Codex', backend: 'codex', state: 'active', revision: 1,
      binding: {
        kind, ...(kind === 'platform' ? { credentialId: 'codex-login' } : { connectionId: 'openai-api' }),
        modelId: 'gpt-6.2-sol', auxiliaryModelIds: ['custom-model'],
      },
    }] } as never)
    mocks.cliModels.mockResolvedValueOnce({ models: [
      { id: 'gpt-6.2-sol', name: 'GPT-6.2 Sol', vendor: 'openai', efforts: ['low', 'high', 'max', 'ultra'], serviceTiers: ['fast'] },
      { id: 'custom-model', name: 'Custom model', vendor: 'openai', efforts: ['low', 'high'] },
    ] } as never)
    if (kind === 'connection') {
      mocks.listModelConnections.mockResolvedValueOnce({ items: [{
        id: 'openai-api', name: 'OpenAI API', providerId: 'openai', protocol: 'openai-responses',
        baseUrl: 'https://api.openai.com/v1', state: 'active', revision: 1,
        models: [{ id: 'gpt-6.2-sol' }, { id: 'custom-model' }],
        modelServiceTiers: { 'gpt-6.2-sol': ['fast'] },
      }] } as never)
    }
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    await launcher.start(space, draft('Use the default effort'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ reasoningEffort: 'max' }))
    launcher.reasoningEffort.value = 'low'
    launcher.serviceTier.value = 'fast'
    await launcher.start(space, draft('Use Fast with low reasoning'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ serviceTier: 'fast', reasoningEffort: 'low' }))
    launcher.initialModelId.value = 'custom-model'
    await flushPromises()
    expect(launcher.serviceTier.value).toBe('')
    expect(launcher.reasoningEffort.value).toBe('low')
    await launcher.start(space, draft('Continue without Fast'))
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).not.toHaveProperty('serviceTier')
  })

  it('sends the highest Gemini 4 Argon effort when the slider is left untouched and keeps a saved lower level', async () => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'opencode', modelBinding: { kind: 'configuration', configurationId: 'argon-config' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'argon-config', name: 'Argon', backend: 'opencode', state: 'active', revision: 1,
      binding: { kind: 'connection', connectionId: 'argon-service', modelId: 'gemini-4-argon', auxiliaryModelIds: ['gemini-3.1-flash-lite-image'] },
    }] } as never)
    mocks.listModelConnections.mockResolvedValueOnce({ items: [{
      id: 'argon-service', name: 'Argon API', providerId: 'google', protocol: 'openai-chat-completions',
      baseUrl: 'https://api.example.test/v1', credentialId: 'argon-key', auth: { scheme: 'bearer' }, state: 'active', revision: 1,
      models: [
        { id: 'gemini-4-argon', name: 'Gemini 4 Argon' },
        { id: 'gemini-3.1-flash-lite-image', name: 'Lite image' },
      ],
    }] } as never)
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.modelChoices.value[0]).toMatchObject({ id: 'gemini-4-argon', efforts: ['low', 'medium', 'high'] })
    expect(launcher.reasoningEffort.value).toBe('')
    await launcher.start(space, draft('Start at the top'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ agentName: 'Assistant', reasoningEffort: 'high' }))
    expect(launcher.reasoningEffort.value).toBe('high')
    launcher.reasoningEffort.value = 'low'
    await launcher.start(space, draft('Stay low'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ reasoningEffort: 'low' }))
    launcher.initialModelId.value = 'gemini-3.1-flash-lite-image'
    await flushPromises()
    expect(launcher.modelChoices.value.find(choice => choice.id === 'gemini-3.1-flash-lite-image')?.efforts).toEqual(['minimal', 'high'])
    expect(launcher.reasoningEffort.value).toBe('high')
    expect(launcher.error.value).toBe('所选思考强度已不可用，已改用该模型的默认强度。')
  })

  it('starts Kimi Code with the selected CLI effort and clears it for K2.7', async () => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'kimi_code', modelBinding: { kind: 'configuration', configurationId: 'kimi-cli' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'kimi-cli', name: 'Kimi Code', backend: 'kimi_code', state: 'active', revision: 1,
      binding: { kind: 'platform', credentialId: 'kimi-key', modelId: 'k3.1-pro', auxiliaryModelIds: ['kimi-for-coding-highspeed'] },
    }] } as never)
    mocks.cliModels.mockResolvedValueOnce({ models: [
      { id: 'k3.1-pro', name: 'Kimi K3.1 Pro', vendor: 'kimi', efforts: ['low', 'high', 'max'] },
      { id: 'kimi-for-coding-highspeed', name: 'Kimi K2.7 Code Highspeed', vendor: 'kimi' },
    ] } as never)
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.modelChoices.value[0]).toMatchObject({ id: 'k3.1-pro', efforts: ['low', 'high', 'max'] })
    await launcher.start(space, draft('Use the displayed highest effort'))
    expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ reasoningEffort: 'max' }))
    for (const effort of ['low', 'high', 'max']) {
      launcher.reasoningEffort.value = effort
      await launcher.start(space, draft('Use Kimi Code with the selected effort'))
      expect(mocks.createConversation).toHaveBeenLastCalledWith(expect.objectContaining({ agentName: 'Assistant', reasoningEffort: effort }))
    }
    launcher.initialModelId.value = 'kimi-for-coding-highspeed'
    await flushPromises()
    expect(launcher.reasoningEffort.value).toBe('')
    await launcher.start(space, draft('Use Kimi Code without selectable effort'))
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).toMatchObject({ initialModelId: 'kimi-for-coding-highspeed' })
    expect(mocks.createConversation.mock.calls.at(-1)?.[0]).not.toHaveProperty('reasoningEffort')
  })

  it('keeps automatic platform selection on its coding-tool mark and omits a model override', async () => {
    mocks.listAgents.mockResolvedValueOnce([{ name: 'Assistant', acpBackend: 'cursor', modelBinding: { kind: 'configuration', configurationId: 'cursor-default' } }] as never)
    mocks.listModelConfigurations.mockResolvedValueOnce({ items: [{
      id: 'cursor-default', name: 'Cursor daily', backend: 'cursor', state: 'active', revision: 1,
      binding: { kind: 'platform', credentialId: 'cursor-account' },
    }] } as never)
    const launcher = mountLauncher()
    await launcher.load()
    await flushPromises()
    expect(launcher.modelChoices.value).toMatchObject([{ id: '', name: 'Cursor daily', hint: '交给编码工具选择', vendor: 'cursor', backend: true, unavailable: false }])
    await launcher.start(space, draft('Let the tool choose'))
    const body = mocks.createConversation.mock.calls.at(-1)?.[0]
    expect(body).toMatchObject({ agentName: 'Assistant', projectId: 'project' })
    expect(body).not.toHaveProperty('initialModelId')
    expect(body).not.toHaveProperty('reasoningEffort')
  })

  it('separates creation and delivery, carrying only the visible draft to the new session', async () => {
    const launcher = mountLauncher()
    await launcher.load()
    const visible = '    hello  \n'
    const row = await launcher.start(space, draft(visible))
    expect(row?.id).toBe('s1')
    const requestId = mocks.createConversation.mock.calls[0]![0].requestId
    expect(mocks.createConversation).toHaveBeenCalledWith({ requestId, expectedShared: false, agentName: 'coder', projectId: 'project', spaceId: 'space', title: undefined })
    expect(mocks.sendConversationTurn).toHaveBeenCalledWith('s1', { clientMessageId: expect.any(String), text: visible, references: [], images: [] })
    expect(mocks.sendConversationTurn.mock.calls[0]?.[1]?.clientMessageId).not.toBe(requestId)
  })

  it('reuses the creation id after a lost response and leaves an empty session idle', async () => {
    mocks.createConversation.mockRejectedValueOnce(new Error('offline'))
    const launcher = mountLauncher()
    await launcher.load()
    expect(await launcher.start(space)).toBeNull()
    expect((await launcher.start(space))?.id).toBe('s1')
    expect(mocks.createConversation.mock.calls[1]).toEqual(mocks.createConversation.mock.calls[0])
    expect(mocks.sendConversationTurn).not.toHaveBeenCalled()
  })

  it('keeps the original draft and receipt id after a lost delivery response', async () => {
    const { deliveries, discardDrafts } = await import('../../contracts/sessionDrafts')
    discardDrafts()
    mocks.sendConversationTurn.mockRejectedValueOnce(new Error('offline'))
    const launcher = mountLauncher()
    await launcher.load()
    const original = draft('test')
    expect((await launcher.start(space, original))?.id).toBe('s1')
    expect(deliveries.value.get('s1')).toMatchObject([{ unknown: true, draft: original }])
    expect(mocks.sendConversationTurn).toHaveBeenCalledTimes(1)
    discardDrafts()
  })
})
