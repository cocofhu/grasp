// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import { useAuth } from '@/lib/composables/useAuth'
import { discardDrafts } from '@/lib/solo/sessionDrafts'
import { resetFolders, useFolders } from '@/lib/solo/useFolders'
import type { Folder, Space } from '@/lib/api/clients/foldersClient'
import type { SoloSession } from '@/lib/api/apiTypes'
import DashboardView from './DashboardView.vue'
import FolderTree from '@/components/folders/FolderTree.vue'
import FolderManager from '@/components/folders/FolderManager.vue'

beforeAll(() => loadAppMessages())
const root: Space = { id: 'root', folderId: 'shop', name: 'main', ready: true, repos: [] }
const personal = { ...root, id: 'home', folderId: 'personal' }
const shop: Folder = {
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
const folders: Folder[] = [
  shop,
  { id: 'personal', name: '', personal: true, defaultSpaceId: 'home', spaces: [personal] },
]
const chat = {
  id: 'chat',
  folderId: 'shop',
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
      components: { DashboardView, FolderTree, FolderManager },
      template: '<main><FolderTree/><DashboardView/><FolderManager/></main>',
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
  resetFolders()
  discardDrafts()
  vi.spyOn(api, 'listFolders').mockResolvedValue({ folders: structuredClone(folders) })
  vi.spyOn(api, 'listSoloSessions').mockResolvedValue({ sessions: [chat], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(api, 'listAgents').mockResolvedValue([{ name: 'Solo' }] as never)
  vi.spyOn(api, 'listProjects').mockResolvedValue([])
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

describe('folder dashboard', () => {
  it('marks the current chat and its workspace, keeping the tool name on the chat link', async () => {
    const { wrapper: w, router } = await render()
    expect(w.find('.space-heading.current').exists()).toBe(false)
    await router.push('/solo/chat')
    await flushPromises()
    expect(w.get('.space-heading.current .space-name').text()).toBe('Shop')
    const link = w.get('[data-testid="folder-chat-chat"]')
    expect(link.attributes('aria-current')).toBe('page')
    expect(link.attributes('title')).toBe('Audit · OpenCode')
    w.unmount()
  })

  it('keeps folder expansion independent of the send target and draft', async () => {
    const { wrapper: w, router } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Check this')
    expect(w.get('[data-testid="folder-chat-chat"]').text()).toContain('Audit')
    const toggle = w.get('[data-testid="space-toggle-root"]')
    expect(toggle.text()).toBe('Shop')
    expect(w.get('[data-testid="space-toggle-checkout"]').attributes('title')).toContain('Mobile')
    await toggle.trigger('click')
    expect(w.find('[data-testid="folder-chat-chat"]').exists()).toBe(false)
    expect(useFolders().home.value?.personal).toBe(true)
    expect((input.element as HTMLTextAreaElement).value).toBe('Check this')
    await w.get('[data-testid="home-send"]').trigger('click')
    await flushPromises()
    expect(api.createSoloSession).toHaveBeenCalledWith(
      expect.objectContaining({
        folderId: 'personal',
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

  it('returns to the correct draft when switching the composer between folders', async () => {
    const { wrapper: w } = await render()
    const input = w.get('[data-testid="home-input"]')
    await input.setValue('Notes')
    const picker = w.get('[data-testid="composer-shell-toolbar"] [data-testid="home-folder-trigger"]')
    expect(picker.find('[data-icon="folder"]').exists()).toBe(true)
    await picker.trigger('click')
    await flushPromises()
    const panel = () => w.get('[data-testid="home-folder-panel"]')
    expect(panel().findAll('[aria-selected="true"]')).toHaveLength(1)
    await panel().get('input').setValue('absent')
    expect(panel().findAll('[role=option]')).toHaveLength(0)
    expect(panel().get('[role=status]').text()).toBe(i18n.global.t('folders.noMatch'))
    await panel().get('input').setValue('SHOP')
    expect(panel().findAll('[role=option]')).toHaveLength(1)
    expect(panel().get('[role=option]').text()).toContain(i18n.global.t('folders.count', { count: 1 }))
    await panel().get('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(picker.text()).toContain('Shop')
    expect(picker.attributes('aria-expanded')).toBe('false')
    expect((input.element as HTMLTextAreaElement).value).toBe('')
    await input.setValue('Shop task')
    useFolders().selection.value = 'personal'
    await flushPromises()
    expect((input.element as HTMLTextAreaElement).value).toBe('Notes')
    expect(api.createSoloSession).not.toHaveBeenCalled()
    w.unmount()
  })

  it('creates an empty folder independently of chat, preserving a retry key on disconnect', async () => {
    const create = vi
      .spyOn(api, 'createFolder')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ ...shop, id: 'empty', name: 'Empty' })
    const { wrapper: w } = await render()
    await w.get('[data-testid="new-folder-action"]').trigger('click')
    await w.get('[data-testid="workspace-name"]').setValue('Empty')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain('offline')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledTimes(2)
    expect(create.mock.calls[0]?.[0]).toEqual({ name: 'Empty', repos: [], requestId: expect.any(String) })
    expect(create.mock.calls[1]).toEqual(create.mock.calls[0])
    expect(useFolders().selection.value).toBe('empty')
    expect(api.createSoloSession).not.toHaveBeenCalled()
    w.unmount()
  })
})
