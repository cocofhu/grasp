// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import { useWorkspaceContext } from '@/lib/composables/useWorkspaceContext'
import { discardDrafts } from '@/lib/solo/sessionDrafts'
import { resetProjects, useProjects } from '@/lib/solo/useProjects'
import type { Project, Space } from '@/lib/api/clients/projectsClient'
import type { SoloSession } from '@/lib/api/apiTypes'
import DashboardView from './DashboardView.vue'
import ProjectTree from '@/components/projects/ProjectTree.vue'
import ProjectManager from '@/components/projects/ProjectManager.vue'

beforeAll(() => loadAppMessages())
const root: Space = { id: 'root', projectId: 'shop', name: 'main', ready: true, repos: [] }
const personal = { ...root, id: 'home', projectId: 'personal' }
const shop: Project = {
  id: 'shop',
  name: 'Shop',
  personal: false,
  defaultSpaceId: root.id,
  spaces: [
    root,
    { ...root, id: 'mobile', parentId: root.id, name: 'Mobile' },
    { ...root, id: 'checkout', parentId: 'mobile', name: 'Checkout' },
  ],
}
const projects: Project[] = [
  shop,
  { id: 'personal', name: '', personal: true, defaultSpaceId: 'home', spaces: [personal] },
]
const chat = {
  id: 'chat',
  projectId: 'shop',
  spaceId: 'root',
  title: 'Audit',
  agentName: 'Solo',
  backend: 'opencode',
  status: 'running',
} as SoloSession

async function render() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', component: DashboardView },
      { path: '/solo/:id?', component: { render: () => null } },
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
  vi.spyOn(api, 'listSoloSessions').mockResolvedValue({ sessions: [chat], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(api, 'listAgents').mockResolvedValue([{ name: 'Solo' }] as never)
  vi.spyOn(api, 'listRepositories').mockResolvedValue([])
  vi.spyOn(api, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'createSoloSession').mockResolvedValue({ ...chat, id: 'new' })
  vi.spyOn(api, 'sendSoloTurn').mockResolvedValue({ userMsgId: 'queued' } as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('project dashboard', () => {
  it('localizes the default group, preserves custom names and keeps the full model in the tooltip', async () => {
    const { workspace } = useWorkspaceContext()
    const original = workspace.value
    const locale = i18n.global.locale.value
    await loadAppMessages('en')
    vi.spyOn(api, 'getWorkspace').mockResolvedValue({ name: '工作区', description: '' })
    vi.spyOn(api, 'listSoloSessions').mockResolvedValue({
      sessions: [{ ...chat, initialModelId: 'deepseek/deepseek-flash' }],
      maxSandboxes: 4,
    })
    const { wrapper } = await render()
    try {
      workspace.value = { name: '工作区', description: '' }
      await flushPromises()
      const group = wrapper.get('[data-testid="project-group"]')
      expect(group.text()).toContain('Workspace')
      workspace.value = { name: 'Local Mac', description: '' }
      await flushPromises()
      expect(group.text()).toContain('Local Mac')
      const link = wrapper.get('[data-testid="project-chat-chat"]')
      expect(link.get('.chat-model').text()).toBe('flash')
      expect(link.attributes('title')).toContain('deepseek/deepseek-flash')
    } finally {
      wrapper.unmount()
      workspace.value = original
      i18n.global.locale.value = locale
    }
  })

  it('marks the current chat and its workspace, keeping the tool name on the chat link', async () => {
    const { wrapper: w, router } = await render()
    const group = w.get('[data-testid="project-group"]')
    expect(group.text()).toContain('2')
    expect(w.find('.space-heading.current').exists()).toBe(false)
    await router.push('/solo/chat')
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
    expect(useProjects().home.value?.personal).toBe(true)
    expect((input.element as HTMLTextAreaElement).value).toBe('Check this')
    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(api.createSoloSession).toHaveBeenCalledWith(
      expect.objectContaining({
        projectId: 'personal',
        spaceId: 'home',
        agentName: 'Solo',
        requestId: expect.any(String),
      }),
    )
    expect(vi.mocked(api.createSoloSession).mock.calls[0]?.[0]).not.toHaveProperty('text')
    expect(api.sendSoloTurn).toHaveBeenCalledWith(
      'new',
      expect.objectContaining({ text: 'Check this', clientMessageId: expect.any(String) }),
    )
    expect(router.currentRoute.value.path).toBe('/solo/new')
    w.unmount()
  })

  it('returns to the correct draft when switching the composer between projects', async () => {
    const { wrapper: w } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Notes')
    const picker = w.get('[data-testid="composer-shell-toolbar"] [data-testid="home-project-trigger"]')
    expect(picker.find('[data-icon="globe"]').exists()).toBe(true)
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
    useProjects().selection.value = 'personal'
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Notes')
    expect(api.createSoloSession).not.toHaveBeenCalled()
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
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledTimes(2)
    expect(create.mock.calls[0]?.[0]).toEqual({ name: 'Empty', repos: [], requestId: expect.any(String) })
    expect(create.mock.calls[1]).toEqual(create.mock.calls[0])
    expect(useProjects().selection.value).toBe('empty')
    expect(api.createSoloSession).not.toHaveBeenCalled()
    w.unmount()
  })
})
