// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import { discardDrafts } from '@/lib/conversation/sessionDrafts'
import { resetProjects, useProjects } from '@/lib/conversation/useProjects'
import type { Project, Space } from '@/lib/api/clients/projectsClient'
import type { Conversation } from '@/lib/api/apiTypes'
import ConversationModelSelect from '@/components/conversation/ConversationModelSelect.vue'
import DashboardView from './DashboardView.vue'
import ProjectTree from '@/components/projects/ProjectTree.vue'
import ProjectManager from '@/components/projects/ProjectManager.vue'

beforeAll(() => loadAppMessages())
const root: Space = { id: 'root', projectId: 'shop', name: 'main', ready: true, repos: [] }
const notes = { ...root, id: 'home', name: 'Notes', projectId: 'notes' }
const shop: Project = {
  id: 'shop',
  name: 'Shop',
  defaultSpaceId: root.id,
  spaces: [
    root,
    { ...root, id: 'mobile', parentId: root.id, name: 'Mobile' },
    { ...root, id: 'checkout', parentId: 'mobile', name: 'Checkout' },
  ],
}
const projects: Project[] = [
  { id: 'notes', name: 'Notes', defaultSpaceId: notes.id, spaces: [notes] },
  shop,
]
const chat = {
  id: 'chat',
  projectId: 'shop',
  spaceId: 'root',
  title: 'Audit',
  agentName: 'Conversation',
  backend: 'opencode',
  status: 'running',
} as Conversation

async function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', component: DashboardView },
      { path: '/conversations/:id?', component: { render: () => null } },
      { path: '/agents', component: { render: () => null } },
    ],
  })
  await router.push('/dashboard')
  const wrapper = mount(
    {
      components: { DashboardView, ProjectTree, ProjectManager },
      template: '<main><ProjectTree/><DashboardView/><ProjectManager/></main>',
    },
    {
      attachTo: document.body,
      global: { plugins: [i18n, router], stubs: { HomeYumeCharacter: true, teleport: true } },
    },
  )
  await flushPromises()
  return { wrapper, router }
}

beforeEach(() => {
  localStorage.clear()
  useAuth().setUser({ username: 'alice', expiresAt: '2099-01-01T00:00:00Z' })
  resetProjects()
  discardDrafts()
  vi.spyOn(api, 'listProjects').mockResolvedValue({ projects: structuredClone(projects) })
  vi.spyOn(api, 'listConversations').mockResolvedValue({ sessions: [chat], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(api, 'cliModels').mockResolvedValue({ models: [] })
  vi.spyOn(api, 'listAgents').mockResolvedValue([{ name: 'Conversation' }] as never)
  vi.spyOn(api, 'listRepositories').mockResolvedValue([])
  vi.spyOn(api, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'createConversation').mockResolvedValue({ ...chat, id: 'new' })
  vi.spyOn(api, 'sendConversationTurn').mockResolvedValue({ userMsgId: 'queued' } as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('project dashboard', () => {
  it('lists peer projects and omits models and vendor logos from chat rows and tooltips', async () => {
    vi.spyOn(api, 'listConversations').mockResolvedValue({
      sessions: [{ ...chat, initialModelId: 'deepseek/deepseek-flash', currentModelId: 'openai/gpt-5' }],
      maxSandboxes: 4,
    })
    const { wrapper } = await render()
    const tree = wrapper.getComponent(ProjectTree)
    expect(tree.find('[data-testid="project-group"]').exists()).toBe(false)
    expect(tree.element.children[1]?.classList.contains('project-branch')).toBe(true)
    const roots = tree.findAll('.space-heading:not(.nested) .space-name')
    expect(roots.map((row) => row.text())).toEqual(['Notes', 'Shop'])
    for (const row of roots) expect(row.get('svg').attributes('data-icon')).toBe('project')
    const link = wrapper.get('[data-testid="project-chat-chat"]')
    const home = wrapper.get('[data-testid="dashboard"]')
    expect(home.text()).not.toContain(chat.title)
    expect(home.find('a[href="/conversations"]').exists()).toBe(false)
    expect(home.find('.recent').exists()).toBe(false)
    expect(link.attributes('title')).toBe('Audit · OpenCode')
    expect(link.html()).not.toMatch(/deepseek|flash|openai|gpt-5|vendor-mark/i)
    expect(link.find('.conversation-dot').exists()).toBe(true)
    wrapper.unmount()
  })

  it('omits the primary branch regardless of its name, even without child workspaces', async () => {
    const repos = [{ repositoryId: 'web', name: 'web', repoDirName: 'web', ready: true, branch: 'trunk' }]
    const project = { ...shop, spaces: [{ ...root, repos }] }
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [project] })
    const { wrapper } = await render()
    const toggle = wrapper.get('[data-testid="space-toggle-root"]')
    expect(toggle.text()).toBe(shop.name)
    expect(toggle.find('.space-branch').exists()).toBe(false)
    expect(toggle.html()).not.toContain('trunk')
    wrapper.unmount()
  })

  it('summarizes distinct branches only on child workspaces', async () => {
    const repos = ['web', 'api', 'docs'].map((name, index) => ({
      repositoryId: name, name, repoDirName: name, ready: true, branch: index === 1 ? 'release' : 'main',
    }))
    const project = { ...shop, spaces: [{ ...root, repos }, { ...notes, projectId: shop.id, parentId: root.id, repos }] }
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [project] })
    const { wrapper } = await render()
    const child = wrapper.get('[data-testid="space-toggle-home"]')
    const summary = child.get('[data-testid="space-branches-home"]')
    expect(summary.text()).toBe('2')
    expect(summary.attributes('title')).toContain('web · main\napi · release\ndocs · main')
    expect(child.attributes('aria-description')).toBe(summary.attributes('title'))
    expect(child.attributes('aria-expanded')).toBeUndefined()
    expect(child.find('[data-icon="chevron-down"]').exists()).toBe(false)
    const toggle = wrapper.get('[data-testid="space-toggle-root"]')
    expect(toggle.text()).toBe(shop.name)
    expect(toggle.find('[data-icon="git"]').exists()).toBe(false)
    await toggle.trigger('click')
    expect(wrapper.find('[data-testid="space-branches-root"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="space-toggle-home"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('offers to create the first project without creating one on page load', async () => {
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [] })
    vi.mocked(api.listConversations).mockResolvedValue({ sessions: [], maxSandboxes: 4 })
    const create = vi.spyOn(api, 'createProject').mockResolvedValue(shop)
    const { wrapper } = await render()
    expect(create).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="home-input"]').exists()).toBe(false)
    expect(wrapper.findAll('.project-branch')).toHaveLength(0)
    await wrapper.get('[data-testid="home-new-project"]').trigger('click')
    await wrapper.get('[data-testid="workspace-name"]').setValue('Shop')
    await wrapper.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith({ name: 'Shop', repos: [], requestId: expect.any(String) })
    expect(wrapper.get('[data-testid="home-project-trigger"]').text()).toContain('Shop')
    expect(wrapper.get('[data-testid="home-input"]').attributes('disabled')).toBeUndefined()
    expect(api.createConversation).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the destination of a draft when another tab creates a project', async () => {
    const { wrapper } = await render()
    const input = wrapper.get<HTMLInputElement>('[data-testid="home-input"]')
    await input.setValue('Notes draft')
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [...projects].reverse() })
    await useProjects().refresh()
    await flushPromises()
    expect(useProjects().home.value?.id).toBe('notes')
    expect(input.element.value).toBe('Notes draft')
    wrapper.unmount()
  })

  it('marks the current chat and its workspace, keeping the tool name on the chat link', async () => {
    const { wrapper: w, router } = await render()
    expect(w.find('.space-heading.current').exists()).toBe(false)
    await router.push('/conversations/chat')
    await flushPromises()
    expect(w.get('.space-heading.current .space-name').text()).toBe('Shop')
    const link = w.get('[data-testid="project-chat-chat"]')
    expect(link.attributes('aria-current')).toBe('page')
    expect(link.attributes('title')).toBe('Audit · OpenCode')
    w.unmount()
  })

  it('keeps project expansion independent of the send target and draft', async () => {
    const { wrapper: w, router } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Check this')
    expect(w.get('[data-testid="project-chat-chat"]').text()).toContain('Audit')
    const toggle = w.get('[data-testid="space-toggle-root"]')
    expect(toggle.text()).toBe('Shop')
    expect(w.get('[data-testid="space-toggle-checkout"]').attributes('title')).toContain('Mobile')
    await toggle.trigger('click')
    expect(w.find('[data-testid="project-chat-chat"]').exists()).toBe(false)
    expect(useProjects().home.value?.id).toBe('notes')
    expect((input.element as HTMLTextAreaElement).value).toBe('Check this')
    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(api.createConversation).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: 'notes',
        spaceId: 'home',
        agentName: 'Conversation',
        requestId: expect.any(String),
      }),
    )
    expect(vi.mocked(api.createConversation).mock.calls[0]?.[0]).not.toHaveProperty('text')
    expect(api.sendConversationTurn).toHaveBeenCalledWith(
      'new',
      expect.objectContaining({ text: 'Check this', clientMessageId: expect.any(String) }),
    )
    expect(router.currentRoute.value.path).toBe('/conversations/new')
    w.unmount()
  })

  it.each([false, true])('keeps one submission through remount and preserves newer edits (%s)', async (edit) => {
    let finish!: () => void
    vi.mocked(api.sendConversationTurn).mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve({ userMsgId: 'first' } as never)
    }))
    const first = await render()
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper, router } = await render()
    const input = wrapper.get<HTMLTextAreaElement>('[data-testid="home-input"]')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    expect(api.createConversation).toHaveBeenCalledTimes(1)
    if (edit) {
      await input.setValue('New draft')
      useProjects().selection.value = 'shop'
      await flushPromises()
    }
    finish()
    await flushPromises()
    useProjects().selection.value = 'notes'
    await flushPromises()
    expect(input.element.value).toBe(edit ? 'New draft' : '')
    expect(router.currentRoute.value.path).toBe('/dashboard')
    if (!edit) await wrapper.get('[data-testid="home-send"]').trigger('click')
    expect(api.sendConversationTurn).toHaveBeenCalledTimes(1)
    expect(api.sendConversationTurn).toHaveBeenCalledWith('new', expect.objectContaining({ text: 'Original' }))
    wrapper.unmount()
  })

  it.each([true, false])('recovers the selected model and create ID unless explicitly changed (change=%s)', async (change) => {
    vi.mocked(api.listAgents).mockResolvedValue([{
      name: 'Conversation', acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'config' },
    }] as never)
    vi.mocked(api.listModelConfigurations).mockResolvedValue({ items: [{
      id: 'config', backend: 'codex', state: 'active', name: 'Example',
      binding: { kind: 'connection', connectionId: 'provider', modelId: 'primary', auxiliaryModelIds: ['aux'] },
    }] } as never)
    vi.mocked(api.listCredentials).mockResolvedValue({ items: [{ id: 'key', configured: true }] } as never)
    vi.mocked(api.listModelConnections).mockResolvedValue({ items: [{
      id: 'provider', state: 'active', credentialId: 'key', models: [{ id: 'primary' }, { id: 'aux', reasoningEfforts: ['low', 'high'] }],
      modelServiceTiers: { aux: ['fast'] },
    }] } as never)
    vi.mocked(api.createConversation).mockRejectedValueOnce(new Error('lost response'))
    const first = await render()
    const picker = first.wrapper.getComponent(ConversationModelSelect)
    picker.vm.$emit('update:modelValue', 'aux')
    picker.vm.$emit('update:reasoningEffort', 'low')
    picker.vm.$emit('update:serviceTier', 'fast')
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper } = await render()
    const restored = wrapper.getComponent(ConversationModelSelect)
    expect(restored.props()).toMatchObject({ modelValue: 'aux', reasoningEffort: 'low', serviceTier: 'fast' })
    if (change) restored.vm.$emit('update:reasoningEffort', 'high')
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const calls = vi.mocked(api.createConversation).mock.calls
    expect(calls).toHaveLength(2)
    expect(calls[0]![0]).toMatchObject({ initialModelId: 'aux', reasoningEffort: 'low', serviceTier: 'fast' })
    if (change) {
      expect(calls[1]![0].requestId).not.toBe(calls[0]![0].requestId)
      expect(calls[1]![0].reasoningEffort).toBe('high')
    } else expect(calls[1]).toEqual(calls[0])
    expect(api.sendConversationTurn).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('retries an unchanged home draft with its original creation ID after navigation', async () => {
    vi.mocked(api.createConversation).mockRejectedValueOnce(new Error('lost response'))
    const first = await render()
    await first.wrapper.get('[data-testid="home-input"]').setValue('Original')
    await first.wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    first.wrapper.unmount()
    const { wrapper } = await render()
    await wrapper.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    const calls = vi.mocked(api.createConversation).mock.calls
    expect(calls).toHaveLength(2)
    expect(calls[1]).toEqual(calls[0])
    expect(api.sendConversationTurn).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('returns to the correct draft when switching the composer between projects', async () => {
    const { wrapper: w } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Notes')
    const picker = w.get('[data-testid="composer-shell-toolbar"] [data-testid="home-project-trigger"]')
    expect(picker.find('[data-icon="project"]').exists()).toBe(true)
    await picker.trigger('click')
    await flushPromises()
    const panel = () => w.get('[data-testid="home-project-panel"]')
    expect(panel().findAll('[aria-selected="true"]')).toHaveLength(1)
    await panel().get('input').setValue('absent')
    expect(panel().findAll('[role=option]')).toHaveLength(0)
    expect(panel().get('[role=status]').text()).toBe(i18n.global.t('projects.noMatch'))
    await panel().get('input').setValue('SHOP')
    expect(panel().findAll('[role=option]')).toHaveLength(1)
    expect(panel().get('[role=option]').text()).toContain(i18n.global.t('projects.count', { count: 1 }))
    await panel().get('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(picker.text()).toContain('Shop')
    expect(picker.find('[data-icon=project]').exists()).toBe(true)
    expect(picker.attributes('aria-expanded')).toBe('false')
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    await input.setValue('Shop task')
    useProjects().selection.value = 'notes'
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Notes')
    expect(api.createConversation).not.toHaveBeenCalled()
    w.unmount()
  })

  it('creates an empty project independently of chat, preserving a retry key on disconnect', async () => {
    const create = vi
      .spyOn(api, 'createProject')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ ...shop, id: 'empty', name: 'Empty' })
    const { wrapper: w } = await render()
    await w.get('[data-testid="new-project-action"]').trigger('click')
    await w.get('[data-testid="workspace-name"]').setValue('Empty')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('offline')
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [{ ...shop, id: 'empty', name: 'Empty' }, ...projects] })
    await useProjects().refresh()
    expect(useProjects().selection.value).toBe('notes')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledTimes(2)
    expect(create.mock.calls[0]?.[0]).toEqual({ name: 'Empty', repos: [], requestId: expect.any(String) })
    expect(create.mock.calls[1]).toEqual(create.mock.calls[0])
    expect(useProjects().selection.value).toBe('empty')
    expect(api.createConversation).not.toHaveBeenCalled()
    w.unmount()
  })
})
