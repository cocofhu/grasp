// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import * as clipboard from '@/plugins/api/shared/copyToClipboard'
import { vHoverInk } from '@/plugins/api/shared/hoverInkDirective'
import { i18n } from '@/plugins/api/shared/i18n'
import { api as agentApi } from '@plugins/agent/web/contracts/client'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import type { Project, Space } from '../../api/projectsClient'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { resetProjects, useProjects } from '../../contracts/useProjects'
import ProjectManager from '../../contracts/ProjectManager.vue'
import ProjectNameSetting from '../../views/ProjectNameSetting.vue'
import TaskRow from './TaskRow.vue'
import WorktreeSetup from './WorktreeSetup.vue'
import SpaceRetry from './SpaceRetry.vue'

const router = createRouter({
  history: createMemoryHistory(),
  routes: [
    { path: '/conversations/:id', component: { render: () => null } },
    { path: '/dashboard', component: { render: () => null } },
  ],
})
const global = { plugins: [i18n, router], directives: { 'hover-ink': vHoverInk }, stubs: { teleport: true } }
const t = (key: string) => i18n.global.t('projects.' + key)
const root: Space = {
  id: 'root', kind: 'default', taskId:'baseline', revision: 1,
  projectId: 'f',
  name: 'Default',
  ready: true,
  repos: ['api', 'web'].map((repositoryId) => ({
    repositoryId,
    name: repositoryId,
    repoDirName: repositoryId,
    ready: true,
    branch: 'main',
  })),
}
const child: Space = {
  ...root,
  id: 'child',
  name: 'Cart',
  taskId: 'cart',
  repos: root.repos.map((row) => ({ ...row, branch: 'cart' })),
}
const partial: Space = {
  ...child,
  id: 'partial',
  name: 'Fix',
  taskId: 'fix',
  ready: false,
  repos: [child.repos[0]!, { ...child.repos[1]!, ready: false, error: 'branchConflict' }],
}
const project: Project = { revision: 1, id: 'f', name: 'Shop', defaultSpaceId: 'root', spaces: [root, child] }
const repositories = ['api', 'web', 'docs'].map((id) => ({
  id,
  name: id,
  repoUrl: `https://example.org/${id}`,
  defaultBranch: id === 'api' ? 'release' : 'stable',
  createdAt: '2026-12-18T00:00:00Z',
  updatedAt: '2026-12-18T00:00:00Z',
}))
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (cause: unknown) => void
  const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail })
  return { promise, resolve, reject }
}
const session = {
  id: 'source',
  agentName: 'Owner',
  spaceId: child.id,
  projectId: project.id,
  status: 'running',
} as Conversation
const tree = useProjects()
beforeAll(() => loadAppMessages())
beforeEach(async () => {
  await router.push('/conversations/source')
  resetProjects()
  tree.save(structuredClone(project))
  vi.spyOn(projectsApi, 'listProjects').mockResolvedValue({ projects: [structuredClone(project)] })
  vi.spyOn(conversationApi, 'listConversations').mockResolvedValue({ sessions: [session], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(projectsApi, 'previewSpaceRemoval').mockResolvedValue({
    sessions: [
      { id: 'source', spaceId: child.id, title: 'Cart logic' },
      { id: 'sibling', spaceId: root.id, title: 'Unaffected' },
      { id: 'old-chat', spaceId: 'deep', title: 'Older than sidebar' },
    ],
  })
  vi.spyOn(agentApi, 'listAgents').mockResolvedValue([
    { name: 'Owner' },
    { name: 'Tester', capabilities: { tools: ['get_artifact'] } },
  ] as never)
  vi.spyOn(projectsApi, 'listRepositories').mockResolvedValue(repositories)
  vi.spyOn(agentApi, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(agentApi, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(agentApi, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(conversationApi, 'createConversation').mockRejectedValue(new Error('unexpected create'))
  vi.spyOn(conversationApi, 'sendConversationTurn').mockRejectedValue(new Error('unexpected send'))
})
afterEach(() => {
  vi.restoreAllMocks()
})

describe('renaming projects', () => {
  it('keeps the draft on conflict and requires a second save with the refreshed revision', async () => {
    const current = { ...project, revision: 2, name: 'Latest' }
    vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({ projects: [current] })
    const rename = vi.spyOn(projectsApi, 'renameProject')
      .mockRejectedValueOnce({ status: 409 })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ ...project, name: 'Saved', revision: 3 })
    const view = mount(() => h(ProjectNameSetting, { project: tree.projects.value[0]! }), { global })
    await view.get('button').trigger('click')
    const input = view.get('input')
    const submit = async () => {
      await view.get('form').trigger('submit')
      await flushPromises()
    }
    await input.setValue('🚀'.repeat(161))
    await submit()
    expect(rename).not.toHaveBeenCalled()
    expect(view.get('[role=alert]').text()).toBe(t('invalidName'))
    await input.setValue('🚀'.repeat(160))
    expect(view.get('[type=submit]').attributes('disabled')).toBeUndefined()
    await input.setValue(' Saved ')
    await submit()
    expect(view.get('[role=alert]').text()).toContain('Latest')
    expect(input.element.value).toBe(' Saved ')
    expect(rename).toHaveBeenCalledTimes(1)
    expect(rename).toHaveBeenCalledWith('f', { name: 'Saved', revision: 1 })
    await submit()
    expect(view.get('[role=alert]').text()).toBe(t('renameProjectFailed'))
    expect(tree.projects.value[0]?.name).toBe('Latest')
    await submit()
    expect(rename).toHaveBeenLastCalledWith('f', { name: 'Saved', revision: 2 })
    expect(view.find('form').exists()).toBe(false)
    expect(tree.projects.value[0]?.name).toBe('Saved')
    view.unmount()
  })

  it('retries only the read after a conflict if the project list was unavailable', async () => {
    vi.mocked(projectsApi.listProjects)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ projects: [{ ...project, revision: 2, name: 'Latest' }] })
    const rename = vi.spyOn(projectsApi, 'renameProject')
      .mockRejectedValueOnce({ status: 409 })
      .mockResolvedValueOnce({ ...project, revision: 3, name: 'Draft' })
    const view = mount(() => h(ProjectNameSetting, { project: tree.projects.value[0]! }), { global })
    await view.get('button').trigger('click')
    await view.get('input').setValue('Draft')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toBe(t('renameRefreshFailed'))
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(rename).toHaveBeenCalledTimes(1)
    expect(view.get('input').element.value).toBe('Draft')
    expect(view.get('[role=alert]').text()).toContain('Latest')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(rename).toHaveBeenLastCalledWith('f', { name: 'Draft', revision: 2 })
    expect(view.find('form').exists()).toBe(false)
    view.unmount()
  })

  it('keeps newer workspaces and discards an old list refresh after a rename', async () => {
    const list = deferred<{ projects: Project[] }>()
    vi.mocked(projectsApi.listProjects).mockReturnValueOnce(list.promise)
    const pending = tree.refresh()
    const newer = { ...child, name: 'Later', revision: 2 }
    tree.projects.value[0]!.spaces[1] = newer
    vi.spyOn(projectsApi, 'renameProject').mockResolvedValueOnce({ ...project, name: 'Saved', revision: 2 })
    await tree.renameProject('f', { name: 'Saved', revision: 1 })
    list.resolve({ projects: [project] })
    await pending
    expect(tree.projects.value[0]).toMatchObject({ name: 'Saved', revision: 2, spaces: [root, newer] })
  })

  it.each(['reset', 'newer revision'])('ignores a late project rename after a %s', async (reason) => {
    const first = deferred<Project>()
    vi.spyOn(projectsApi, 'renameProject').mockReturnValueOnce(first.promise)
    const pending = tree.renameProject('f', { name: 'Old', revision: 1 })
    if (reason === 'reset') resetProjects()
    tree.save({ ...project, name: 'Current', revision: reason === 'reset' ? 1 : 3 })
    first.resolve({ ...project, name: 'Old', revision: 2 })
    await pending
    expect(tree.projects.value[0]?.name).toBe('Current')
  })
})

describe('workspace inspection', () => {
  it('hides checkout metadata and targets the workspace whose menu opened', async () => {
    const other: Space = { ...child, kind: 'isolated', id: 'other', repos: [
      { ...child.repos[0]!, branch: 'web-dev' },
      { ...child.repos[1]!, branch: 'release' },
    ] }
    tree.save(structuredClone({ ...project, spaces: [root, child, other] }))
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: child.id }
    const copy = vi.spyOn(clipboard, 'copyToClipboard').mockResolvedValueOnce(true).mockResolvedValueOnce(false)
    const panel = mount(ProjectManager, { global })
    await flushPromises()
    expect(panel.findAll('[data-testid^=workspace-row-]')).toHaveLength(2)
    expect(panel.text()).not.toMatch(/web-dev|release|\.grasp-spaces/)
    expect(panel.text()).not.toContain(t('setup'))
    expect(panel.find('[data-testid=copy-workspace-path]').exists()).toBe(false)
    await panel.get('[data-testid=workspace-actions-child-trigger]').trigger('click')
    expect(panel.find('[data-testid=delete-space-child]').exists()).toBe(false)
    await panel.get('[data-testid=copy-workspace-path]').trigger('click')
    await flushPromises()
    expect(copy).toHaveBeenLastCalledWith('.grasp-spaces/child')
    expect(panel.get('[data-testid=workspace-row-child]').text()).toContain(t('pathCopied'))
    const otherRow = panel.get('[data-testid=workspace-row-other]')
    expect(otherRow.text()).not.toContain(t('pathCopied'))
    await panel.get('[data-testid=workspace-actions-other-trigger]').trigger('click')
    await panel.get('[data-testid=copy-workspace-path]').trigger('click')
    await flushPromises()
    expect(copy).toHaveBeenLastCalledWith('.grasp-spaces/other')
    expect(otherRow.get('[role=alert]').text()).toContain(t('pathCopyFailed'))
    expect(otherRow.get('[role=alert]').text()).toContain('.grasp-spaces/other')
    await panel.get('[data-testid=workspace-actions-other-trigger]').trigger('click')
    await panel.get('[data-testid=delete-space-other]').trigger('click')
    expect(tree.manager.value).toMatchObject({ kind: 'delete', spaceId: 'other' })
    panel.unmount()
  })

  it('links only a bound running web IDE to the chat directory', async () => {
    const { sessions } = useConversations()
    const previous = sessions.value
    const chat = { ...session, workDir: '/root/workspace/a & b', sandboxId: 4,
      sandbox: { id: 4, status: 'running', hasCodeServer: true } } as Conversation
    sessions.value = [chat]
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: child.id }
    const w = mount(ProjectManager, { global })
    try {
      await flushPromises()
      expect(w.get('a[target=_blank]').attributes('href')).toContain('/sandbox/4/?folder=/root/workspace/a%20%26%20b')
      for (const change of [{ sandboxId: 7 }, { status: 'closed' as const }, { shared: true, userId: 'someone-else' },
        { sandbox: { ...chat.sandbox!, paused: true } }, { workspaceDeleted: true }]) {
        sessions.value = [{ ...chat, ...change }]
        await flushPromises()
        expect(w.find('a[target=_blank]').exists()).toBe(false)
      }
    } finally {
      w.unmount()
      sessions.value = previous
    }
  })
})

describe('renaming tasks and workspaces', () => {
  it('cancels with Escape and saves a trimmed task name on blur', async () => {
    const rename = vi.spyOn(projectsApi, 'renameSpace').mockResolvedValue({ ...root, name: '收银台', revision: 2 })
    const row = tree.projects.value[0]!
    const space = row.spaces[0]!
    const w = mount(TaskRow, { global, props: { project: row, space, current: false } })
    const edit = () => w.get('[data-testid=space-toggle-root]').trigger('keydown', { key: 'F2' })
    await edit()
    const input = w.get('[data-testid=space-name-root]')
    await input.setValue('discard')
    await input.trigger('keydown', { key: 'Escape' })
    expect(rename).not.toHaveBeenCalled()
    await edit()
    const field = w.get('[data-testid=space-name-root]')
    await field.setValue('  收银台  ')
    await field.trigger('blur')
    await flushPromises()
    expect(rename).toHaveBeenCalledWith(space, { name: '收银台', revision: 1 })
    expect(w.get('[data-testid=space-toggle-root]').text()).toContain('收银台')
    expect(row.name).toBe('Shop')
    expect(space.revision).toBe(2)
    w.unmount()
  })

  it('keeps a failed edit open and updates the isolated workspace in the tree on save', async () => {
    const copy = { ...child, kind: 'isolated' as const, taskId: root.taskId }
    tree.save(structuredClone({ ...project, spaces: [root, copy] }))
    const rename = vi.spyOn(projectsApi, 'renameSpace').mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue({ ...copy, name: 'Checkout', revision: 2 })
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: child.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=rename-space-child]').trigger('click')
    const input = w.get('[data-testid=space-name-child]')
    const submit = () => w.get('form').trigger('submit')
    await input.setValue('  ')
    await submit()
    expect(rename).not.toHaveBeenCalled()
    await input.setValue('Checkout')
    await submit()
    await flushPromises()
    expect(w.text()).toContain(t('renameSpaceFailed'))
    expect(tree.projects.value[0]!.spaces[1]!.name).toBe('Cart')
    await submit()
    await flushPromises()
    expect(rename).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid=space-name-child]').exists()).toBe(false)
    expect(w.find('[data-testid=rename-space-child]').exists()).toBe(true)
    expect(w.text()).toContain('Checkout')
    expect(tree.projects.value[0]!.spaces[1]).toMatchObject({ name: 'Checkout', revision: 2 })
    w.unmount()
  })
})

describe('default workspace checkout', () => {
  const repo = { ...root.repos[0]!, branch: 'typo', ready: false, error: 'cloneFailed' as const }
  const incomplete = { ...root, ready: false, repos: [repo] }

  it('filters a large catalog by URL and applies bulk changes to all matches without losing other selections', async () => {
    const catalog = Array.from({ length: 100 }, (_, index) => ({
      ...repositories[1]!, id: 'id-' + index, name: 'lib-' + index, repoUrl: 'git@example.org:Studio/lib-' + index + '.git',
    }))
    vi.mocked(projectsApi.listRepositories).mockResolvedValue([...repositories, ...catalog])
    const create = vi.spyOn(projectsApi, 'createProject').mockResolvedValue(project)
    tree.manager.value = { kind: 'project', repositoryId: 'api' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const field = (id: string) => w.get<HTMLInputElement>(`[data-testid="${id}"]`)
    const search = field('repository-search')
    const bulk = () => field('repository-bulk').trigger('click')
    await field('workspace-name').setValue('Shop')
    await field('repository-branch-api').setValue('feature/shop')
    expect(w.findAll('[role=switch]').length).toBeLessThan(catalog.length)
    expect(w.find('[data-testid=repository-switch-id-99]').exists()).toBe(false)
    await search.setValue('EXAMPLE.ORG/studio/')
    expect(w.text()).toContain('example.org/Studio/lib-0')
    await bulk()
    await search.setValue('lib-99')
    expect(field('repository-switch-id-99').attributes('aria-checked')).toBe('true')
    await field('repository-branch-id-99').setValue('topic')
    await search.setValue('studio/')
    await bulk()
    await search.setValue('lib-99')
    await field('repository-switch-id-99').trigger('click')
    await search.trigger('keydown', { key: 'Escape' })
    expect(search.element.value).toBe('')
    await field('repository-selected-only').trigger('click')
    expect(w.findAll('[role=switch]')).toHaveLength(2)
    await field('workspace-create').trigger('click')
    await flushPromises()
    expect(create.mock.calls[0]![0].repos).toEqual([
      { repositoryId: 'api', branch: 'feature/shop' },
      { repositoryId: 'id-99', branch: 'topic' },
    ])
    w.unmount()
  })

  it('identifies same-name repositories and keeps rapid selections when leaving selected-only mode', async () => {
    const repos = ['design', 'docs'].map(org => ({
      ...repositories[1]!, id: org, name: 'web', repoUrl: `https://example.org/${org}/web.git`,
    }))
    vi.mocked(projectsApi.listRepositories).mockResolvedValue([...repos, repositories[0]!])
    tree.manager.value = { kind: 'project' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=repository-search]').isVisible()).toBe(true)
    for (const { id } of repos) {
      expect(w.text()).toContain('example.org/' + id + '/web')
      w.get<HTMLButtonElement>(`[data-testid=repository-switch-${id}]`).element.click()
    }
    await flushPromises()
    const selected = w.get('[data-testid=repository-selected-only]')
    await selected.trigger('click')
    expect(w.findAll('[role=switch]')).toHaveLength(2)
    await w.get('[data-testid=repository-bulk]').trigger('click')
    expect(selected.attributes('aria-pressed')).toBe('false')
    expect(w.findAll('[role=switch]')).toHaveLength(3)
    w.unmount()
  })

  it('retains selected branches across search, bulk selection, and a background disconnect', async () => {
    const catalog = [...repositories, ...repositories.map(row => ({ ...row, id: row.id + '2', name: row.name + '2' }))]
    vi.mocked(projectsApi.listRepositories).mockResolvedValue(catalog)
    const pending = deferred<Project>()
    const create = vi.spyOn(projectsApi, 'createProject').mockReturnValueOnce(pending.promise).mockResolvedValue(project)
    tree.manager.value = { kind: 'project' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const field = (id: string) => w.get<HTMLInputElement>(`[data-testid="${id}"]`)
    const byText = (key: string) => w.findAll('button').find(button => button.text() === t(key))!
    await field('workspace-name').setValue('Shop')
    await byText('creation.selectAll').trigger('click')
    await field('repository-branch-web').setValue('feature/ui')
    await byText('creation.clear').trigger('click')
    const search = w.get('input[type=search]')
    await search.setValue('WEB')
    expect(w.findAll('[role=switch]')).toHaveLength(2)
    await field('repository-switch-web').trigger('click')
    expect(field('repository-branch-web').element.value).toBe('feature/ui')
    await search.trigger('keydown', { key: 'Enter' })
    await search.setValue('no match')
    expect(w.find('[role=switch]').exists()).toBe(false)
    expect(create).not.toHaveBeenCalled()
    await search.setValue('')
    await field('workspace-create').trigger('click')
    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      repos: [{ repositoryId: 'web', branch: 'feature/ui' }],
    }))
    await field('project-background').trigger('click')
    expect(tree.manager.value).toBeUndefined()
    w.unmount()
    pending.reject(new Error('offline'))
    await flushPromises()
    const reopened = mount(ProjectManager, { global })
    await reopened.get('[data-testid=project-creation-notice]').trigger('click')
    await flushPromises()
    expect(reopened.get('[role=alert]').text()).toContain('offline')
    expect(reopened.get<HTMLInputElement>('[data-testid=repository-branch-web]').element.value).toBe('feature/ui')
    await reopened.get('[data-testid=workspace-create]').trigger('click')
    await flushPromises()
    expect(create.mock.calls[1]).toEqual(create.mock.calls[0])
    expect(tree.creation.value).toBeUndefined()
    expect(tree.creations.size).toBe(0)
    reopened.unmount()
  })

  it('starts a fresh checkout from another repository and only resumes a failure from its notice', async () => {
    const first = deferred<Project>()
    const create = vi.spyOn(projectsApi, 'createProject').mockReturnValueOnce(first.promise).mockResolvedValue(project)
    tree.manager.value = { kind: 'project', repositoryId: 'api' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const name = () => w.get<HTMLInputElement>('[data-testid=workspace-name]')
    const submit = () => w.get('[data-testid=workspace-create]').trigger('click')
    await name().setValue('Backend')
    await submit()
    await w.get('[data-testid=project-background]').trigger('click')
    first.reject(new Error('offline'))
    await flushPromises()

    tree.manager.value = { kind: 'project', repositoryId: 'web' }
    await flushPromises()
    expect(name().element.value).toBe('')
    expect(w.find('[role=alert]').exists()).toBe(false)
    await name().setValue('Shop')
    await submit()
    await flushPromises()
    const next = create.mock.calls[1]![0]
    expect(next.requestId).not.toBe(create.mock.calls[0]![0].requestId)
    expect(next.repos).toEqual([{ repositoryId: 'web', branch: 'stable' }])
    expect(tree.creations.size).toBe(1)
    await w.get('[data-testid=project-creation-notice]').trigger('click')
    await flushPromises()
    expect(name().element.value).toBe('Backend')
    expect(w.get('[role=alert]').text()).toContain('offline')
    expect(w.get('[data-testid=repository-switch-api]').attributes('aria-checked')).toBe('true')
    w.unmount()
  })

  it('keeps the second checkout active when a background request finishes', async () => {
    const first = deferred<Project>()
    const second = deferred<Project>()
    vi.spyOn(projectsApi, 'createProject').mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    tree.selection.value = project.id
    tree.manager.value = { kind: 'project', repositoryId: 'api' }
    const w = mount(ProjectManager, { global })
    const submit = async (name: string) => {
      await flushPromises()
      await w.get('[data-testid=workspace-name]').setValue(name)
      await w.get('[data-testid=workspace-create]').trigger('click')
    }
    await submit('Backend')
    await w.get('[data-testid=project-background]').trigger('click')
    tree.manager.value = { kind: 'project', repositoryId: 'web' }
    await submit('Frontend')
    first.resolve({ ...project, id: 'backend', name: 'Backend', spaces: [{ ...root, projectId: 'backend' }] })
    await flushPromises()
    expect(tree.creation.value?.request.name).toBe('Frontend')
    expect(tree.selection.value).toBe(project.id)
    expect(router.currentRoute.value.path).toBe('/conversations/source')
    await w.get('[data-testid=project-background]').trigger('click')
    expect(w.findAll('[data-testid=project-creation-notice]')).toHaveLength(2)
    second.reject(new Error('offline'))
    await flushPromises()
    const backend = w.findAll('[data-testid=project-creation-notice]').find(button => button.text().includes('Backend'))!
    await backend.trigger('click')
    await flushPromises()
    expect(tree.selection.value).toBe('backend')
    expect(w.get('[data-testid=project-creation-notice]').text()).toContain('Frontend')
    w.unmount()
  })

  it('replays the original request after reordering switches but uses a fresh ID for a branch change', async () => {
    const create = vi.spyOn(projectsApi, 'createProject').mockRejectedValue(new Error('offline'))
    tree.manager.value = { kind: 'project', repositoryId: 'web' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const submit = async () => {
      await w.get('[data-testid=workspace-create]').trigger('click')
      await flushPromises()
    }
    await w.get('[data-testid=workspace-name]').setValue('Shop')
    await w.get('[data-testid=repository-branch-web]').setValue('')
    await w.get('[data-testid=repository-switch-api]').trigger('click')
    await w.get('[data-testid=repository-switch-docs]').trigger('click')
    await submit()
    const original = create.mock.calls[0]![0]
    expect(original.repos?.map(repo => repo.repositoryId)).toEqual(['web', 'api', 'docs'])
    for (const action of ['creation.clear', 'creation.selectAll']) {
      await w.findAll('button').find(button => button.text() === t(action))!.trigger('click')
    }
    await submit()
    expect(create.mock.calls[1]![0]).toEqual(original)
    await w.get('[data-testid=repository-branch-web]').setValue('topic')
    await submit()
    const edited = create.mock.calls[2]![0]
    expect(edited.requestId).not.toBe(original.requestId)
    expect([...tree.creations.keys()]).toEqual([edited.requestId])
    w.unmount()
  })

  it('ignores a pending creation after switching accounts', async () => {
    const pending = deferred<Project>()
    vi.spyOn(projectsApi, 'createProject').mockReturnValueOnce(pending.promise)
    tree.manager.value = { kind: 'project' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Shop')
    await w.get('[data-testid=workspace-create]').trigger('click')
    resetProjects()
    pending.resolve(project)
    await flushPromises()
    expect(tree.projects.value).toEqual([])
    expect(tree.creation.value).toBeUndefined()
    expect(tree.creations.size).toBe(0)
    expect(router.currentRoute.value.path).toBe('/conversations/source')
    w.unmount()
  })

  it('prefills registered branches for root checkouts and lets users edit or clear them', async () => {
    const create = vi.spyOn(projectsApi, 'createProject').mockResolvedValue(project)
    tree.manager.value = { kind: 'project', repositoryId: 'api' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Shop')
    const web = w.get('[data-testid=repository-switch-web]')
    expect(w.get('[data-testid=repository-switch-api]').attributes('aria-checked')).toBe('true')
    expect(web.attributes('aria-checked')).toBe('false')
    expect(w.get('[data-testid=repository-branch-web]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid=repository-switch-docs]').trigger('click')
    await web.trigger('keydown', { key: ' ' })
    const inputs = w.findAll<HTMLInputElement>('[data-testid^=repository-branch-]')
    expect(inputs.map((field) => field.element.value)).toEqual(['release', 'stable', 'stable'])
    await inputs[1]!.setValue('')
    expect(inputs[1]!.element.placeholder).toBe(t('baseDefault'))
    await web.trigger('click')
    expect(inputs[1]!.element.disabled).toBe(true)
    await web.trigger('click')
    expect(inputs[1]!.element.value).toBe('')
    await inputs[2]!.setValue('topic')
    await w.get('[data-testid=workspace-create]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith({
      name: 'Shop',
      icon: expect.objectContaining({type:'preset'}),
      requestId: expect.any(String),
      repos: [
        { repositoryId: 'api', branch: 'release' },
        { repositoryId: 'docs', branch: 'topic' },
        { repositoryId: 'web' },
      ],
    })
    w.unmount()
  })

  it('does not submit a preselection before loading its branch or overwrite a pending edit', async () => {
    const list = deferred<typeof repositories>()
    vi.mocked(projectsApi.listRepositories).mockReturnValueOnce(list.promise)
    tree.manager.value = { kind: 'project', repositoryId: 'api' }
    const w = mount(ProjectManager, { global })
    await w.get('[data-testid=workspace-name]').setValue('Shop')
    const create = w.get('[data-testid=workspace-create]')
    expect(create.attributes('disabled')).toBeDefined()
    const branch = w.get<HTMLInputElement>('[data-testid=repository-branch-api]')
    await branch.setValue('topic')
    list.resolve(repositories)
    await flushPromises()
    expect(branch.element.value).toBe('topic')
    expect(create.attributes('disabled')).toBeUndefined()
    w.unmount()
  })

  it.each(['zh-CN', 'en'] as const)('shows the checkout error for each repository in %s', async (locale) => {
    const previous = i18n.global.locale.value
    await loadAppMessages(locale)
    const errors = [
      'branchConflict', 'invalidBranch', 'ambiguousBase', 'missingBase',
      'unsafeDirectory', 'cloneFailed', 'unavailable', 'gitFailed',
    ] as const
    const repos = errors.map((error) => ({ ...repo, repositoryId: error, error }))
    const w = mount(SpaceRetry, { props: { space: { ...incomplete, repos } }, global })
    try {
      for (const error of errors) {
        expect(i18n.global.te('projects.' + error, locale)).toBe(true)
        expect(w.text()).toContain(t(error))
      }
    } finally {
      w.unmount()
      i18n.global.locale.value = previous
    }
  })

  it('explains why a chat could not update Source', () => {
    const space: Space = { ...partial, kind: 'isolated', repos: [
      { ...repo, ready: false, error: 'sourceChanged' },
    ] }
    const w = mount(SpaceRetry, { props: { space }, global })
    expect(w.text()).toContain(t('sourceChanged'))
    expect(w.find('input').exists()).toBe(false)
    w.unmount()
  })

  it.each([false, true])('distinguishes an unchanged branch from an explicit clear on retry, clear = %s', async (clear) => {
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue(root)
    const w = mount(SpaceRetry, { props: { space: incomplete, baseline:true }, global })
    if (clear) await w.get('input').setValue('')
    await w.get('[data-testid=retry-checkouts]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(incomplete, [{ repositoryId: 'api', ...(clear && { branch: '' }) }], undefined)
    w.unmount()
  })

  it('opens the failed checkout after project creation and sends only a corrected branch', async () => {
    const next = { ...root, repos: [root.repos[0]!] }
    vi.spyOn(projectsApi, 'createProject').mockResolvedValue({ ...project, spaces: [incomplete] })
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue(next)
    tree.manager.value = { kind: 'project', repositoryId: repo.repositoryId }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Shop')
    await w.get('[data-testid=workspace-create]').trigger('click')
    await flushPromises()
    const panel = w.get('[data-testid=space-retry]')
    expect(panel.text()).toContain(t('cloneFailed'))
    expect(panel.findAll('input')).toHaveLength(1)
    await panel.get('input').setValue('main')
    await panel.get('[data-testid=retry-checkouts]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(incomplete, [{ repositoryId: 'api', branch: 'main' }], undefined)
    expect(tree.home.value?.spaces).toEqual([next, child])
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    w.unmount()
  })

  it('can exclude the last failed repository and keep an empty project', async () => {
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue({ ...root, repos: [] })
    const w = mount(SpaceRetry, { props: { space: incomplete, baseline:true }, global })
    await w.get('[data-testid=exclude-api]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(incomplete, undefined, ['api'])
    w.unmount()
  })
})

describe('late workspace responses', () => {
  const checkedOut = { ...partial, revision: 2, ready: true, repos: [child.repos[0]!, { ...child.repos[1]!, branch: 'fixed' }] }

  it('keeps a successful retry when the original child creation responds after refresh', async () => {
    const create = deferred<Space>()
    vi.spyOn(projectsApi, 'createSpace').mockReturnValue(create.promise)
    tree.manager.value = { kind: 'workspace', projectId: 'f' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Fix')
    await w.get('[data-testid=workspace-create]').trigger('click')
    expect(projectsApi.createSpace).toHaveBeenCalledOnce()
    vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({
      projects: [structuredClone({ ...project, spaces: [...project.spaces, checkedOut] })],
    })
    await tree.refresh()
    create.resolve(structuredClone(partial))
    await flushPromises()
    expect(tree.home.value?.spaces.find((row) => row.id === partial.id)).toEqual(checkedOut)
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    expect(w.findAll('button').find((button) => button.text() === t('chat'))?.element.disabled).toBe(false)
    w.unmount()
  })

  it.each(['checkout', 'optional checkout', 'exclusion'])('keeps a refreshed %s after a late failed retry', async (action) => {
    const previous = structuredClone(partial)
    const current = structuredClone(checkedOut)
    if (action !== 'checkout') {
      previous.ready = true
      previous.repos[1]!.required = false
      current.repos[1]!.required = false
    }
    if (action === 'exclusion') current.repos.pop()
    tree.save(structuredClone(previous))
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: partial.id }
    const retry = deferred<Space>()
    vi.spyOn(projectsApi, 'retrySpace').mockReturnValue(retry.promise)
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=retry-checkouts]').trigger('click')
    vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({
      projects: [structuredClone({ ...project, spaces: [...project.spaces, current] })],
    })
    await tree.refresh()
    retry.resolve(previous)
    await flushPromises()
    expect(tree.home.value?.spaces.find((row) => row.id === partial.id)).toEqual(current)
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    expect(w.findAll('button').find((button) => button.text() === t('chat'))?.element.disabled).toBe(false)
    w.unmount()
  })

  it.each(['project','workspace'] as const)('applies the final %s checkout after a list saw its reservation', async kind => {
    const rootCreation = kind === 'project'
    const pendingProject = deferred<Project>()
    const pendingSpace = deferred<Space>()
    vi.spyOn(projectsApi,'createProject').mockReturnValue(pendingProject.promise)
    vi.spyOn(projectsApi,'createSpace').mockReturnValue(pendingSpace.promise)
    tree.manager.value = rootCreation ? {kind} : {kind,projectId:'f'}
    const w=mount(ProjectManager,{global})
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Fix')
    await w.get('[data-testid=workspace-create]').trigger('click')
    const id=rootCreation ? root.id : partial.id
    const waiting={...partial,id,ready:false,revision:1}
    vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({ projects:[{...project,spaces:rootCreation ? [waiting] : [root,waiting]}] })
    await tree.refresh()
    const ready={...checkedOut,id}
    if(rootCreation) pendingProject.resolve({...project,spaces:[ready]})
    else pendingSpace.resolve(ready)
    await flushPromises()
    expect(tree.home.value?.spaces.find(row=>row.id===id)).toEqual(ready)
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    w.unmount()
  })
})

describe('project setup scripts', () => {
  it.each([true, false])('merges concurrent checkout and setup retries, setup first = %s', async (setupFirst) => {
    const space = structuredClone(partial)
    space.repos[0]!.setup = { state: 'failed', startedAt: '2026-12-18T00:00:00Z' }
    const checkedOut = { ...structuredClone(space), ready: true }
    checkedOut.repos[1] = structuredClone(child.repos[1]!)
    const installed = structuredClone(space)
    installed.repos[0]!.setup = { state: 'succeeded', startedAt: '2026-12-18T00:00:01Z' }
    tree.save(space)
    const checkout = deferred<Space>()
    const setup = deferred<Space>()
    vi.spyOn(projectsApi, 'retrySpace').mockReturnValue(checkout.promise)
    vi.spyOn(projectsApi, 'retrySetup').mockReturnValue(setup.promise)
    const retry = tree.retrySpace(space, [{ repositoryId: 'web' }])
    const install = tree.retrySetup(space, space.repos[0]!)
    if (setupFirst) {
      setup.resolve(installed)
      await install
      checkout.resolve(checkedOut)
    } else {
      checkout.resolve(checkedOut)
      await retry
      setup.resolve(installed)
    }
    await Promise.all([install, retry])
    const current = tree.projects.value[0]?.spaces.find((row) => row.id === space.id)
    expect(current).toEqual({ ...checkedOut, repos: [installed.repos[0], checkedOut.repos[1]] })
  })

  it('keeps a successful checkout when an earlier setup save returns a project with a failed checkout', async () => {
    const failed = structuredClone(root)
    failed.ready = false
    Object.assign(failed.repos[1]!, { branch: 'typo', ready: false, error: 'cloneFailed' })
    tree.save(failed)
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: root.id }
    const save = deferred<Project>()
    vi.spyOn(projectsApi, 'configureSetup').mockReturnValue(save.promise)
    vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue(root)
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const pending = tree.configureSetup(project.id, 'api', 'npm ci')
    await w.get('[data-testid=space-retry] input').setValue('main')
    await w.get('[data-testid=retry-checkouts]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    save.resolve({ ...project, spaces: [failed], setupScripts: { api: 'npm ci' } })
    await pending
    expect(tree.projects.value[0]).toEqual({ ...project, setupScripts: { api: 'npm ci' } })
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    expect(w.findAll('button').some((button) => button.text() === t('chat'))).toBe(false)
    w.unmount()
  })

  it('keeps the newer script when a refresh overtakes a save', async () => {
    const save = deferred<Project>()
    vi.spyOn(projectsApi, 'configureSetup').mockReturnValue(save.promise)
    const pending = tree.configureSetup('f', 'api', 'old')
    const latest = { ...project, revision: 3, setupScripts: { api: 'new' } }
    vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({ projects: [latest] })
    await tree.refresh()
    save.resolve({ ...project, revision: 2, setupScripts: { api: 'old' } })
    expect(await pending).toBe('new')
    expect(tree.projects.value[0]).toEqual(latest)
  })

  it('accepts only the latest save per repository and removes only the cleared script', async () => {
    tree.save({ ...project, setupScripts: { api: 'old' } })
    const first = deferred<Project>()
    vi.spyOn(projectsApi, 'configureSetup')
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce({ ...project, setupScripts: { web: 'npm ci', api: 'old' } })
      .mockResolvedValueOnce(project)
    const delayed = tree.configureSetup('f', 'api', 'stale')
    await tree.configureSetup('f', 'web', 'npm ci')
    await tree.configureSetup('f', 'api', '')
    first.resolve({ ...project, setupScripts: { api: 'stale' } })
    await delayed
    expect(tree.projects.value[0]?.setupScripts).toEqual({ web: 'npm ci' })
  })

  it.each(['remove', 'reset'])('ignores a late response after a project list %s', async (action) => {
    const save = deferred<Project>()
    vi.spyOn(projectsApi, 'configureSetup').mockReturnValue(save.promise)
    const pending = tree.configureSetup('f', 'api', 'old')
    if (action === 'reset') {
      resetProjects()
      tree.save(structuredClone(project))
    } else {
      vi.mocked(projectsApi.listProjects).mockResolvedValueOnce({ projects: [] })
      await tree.refresh()
    }
    save.resolve({ ...project, setupScripts: { api: 'old' } })
    await pending
    expect(tree.projects.value).toEqual(action === 'reset' ? [project] : [])
  })
})

describe('child workspaces', () => {
  it('inherits project repositories, supports overrides and retries only failed checkouts', async () => {
    const create = vi.spyOn(projectsApi, 'createSpace').mockResolvedValue(partial)
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue({ ...partial, ready: true, repos: child.repos })
    tree.manager.value = { kind: 'workspace', projectId: 'f' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid="workspace-name"]').setValue('Fix')
    const switches = w.findAll('[data-testid^=repository-switch-]')
    expect(switches.map((row) => row.attributes('aria-checked'))).toEqual(['true', 'true', 'false'])
    await switches[2]!.trigger('click')
    expect(w.get('[data-testid=repository-base-docs]').attributes('disabled')).toBeUndefined()
    await switches[2]!.trigger('click')
    expect(w.get('[data-testid=repository-base-docs]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid="workspace-create"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="workspace-branch"]').setValue('fix')
    await w.get('[data-testid=repository-base-api]').setValue('stable')
    await w.get('[data-testid=repository-branch-web]').setValue('cart')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith('f', {
      name: 'Fix',
      branch: 'fix',
      requestId: expect.any(String),
      repos: [
        { repositoryId: 'api', baseRef: 'stable' },
        { repositoryId: 'web', branch: 'cart' },
      ],
    })
    const panel = w.get('[data-testid="space-retry"]')
    expect(panel.text()).toContain(t('branchConflict'))
    expect(panel.findAll('input')).toHaveLength(2)
    await panel.findAll('input')[1]!.setValue('fix-web')
    await panel.get('[data-testid=retry-checkouts]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(partial, [{ repositoryId: 'web', branch: 'fix-web' }], undefined)
    expect(w.find('[data-testid="space-retry"]').exists()).toBe(false)
    expect(conversationApi.createConversation).not.toHaveBeenCalled()
    expect(tree.projects.value[0]!.spaces.find(s => s.id === partial.id)?.repos.filter(r => r.ready)).toHaveLength(2)
    expect(w.find('[data-testid=workspace-row-partial]').exists()).toBe(true)
    w.unmount()
  })
  it.each([false, true])('uses refreshed values and submits only user edits (edited=%s)', async (edited) => {
    const updated = structuredClone(partial)
    Object.assign(updated.repos[1]!, { branch: 'fixed', baseRef: 'release' })
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue(updated)
    const w = mount(SpaceRetry, { props: { space: partial }, global })
    const [base, branch] = w.findAll('input')
    if (edited) await branch!.setValue('my-branch')
    await w.setProps({ space: updated })
    expect(base!.element.value).toBe('release')
    expect(branch!.element.value).toBe(edited ? 'my-branch' : 'fixed')
    await w.get('[data-testid=retry-checkouts]').trigger('click')
    expect(retry).toHaveBeenCalledWith(updated, [{ repositoryId: 'web', ...(edited && { branch: 'my-branch' }) }], undefined)
    w.unmount()
  })

  it('forgets a correction once it is reflected in a refreshed checkout', async () => {
    const w = mount(SpaceRetry, { props: { space: partial }, global })
    const branch = w.findAll('input')[1]!
    await branch.setValue('fixed')
    const updated = structuredClone(partial)
    updated.repos[1]!.branch = 'fixed'
    await w.setProps({ space: updated })
    await w.setProps({ space: partial })
    expect(branch.element.value).toBe('cart')
    await branch.setValue('again')
    await w.setProps({ space: { ...partial, id: 'other' } })
    expect(branch.element.value).toBe('cart')
    w.unmount()
  })

  it('submits an explicit empty base after the user removes an ambiguous ref', async () => {
    const space = structuredClone(partial)
    const failed = space.repos[1]!
    failed.baseRef = 'main'
    failed.error = 'ambiguousBase'
    tree.save(space)
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: space.id }
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue({ ...space, ready: true, repos: child.repos })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    const panel = w.get('[data-testid="space-retry"]')
    expect(panel.text()).toContain(t('ambiguousBase'))
    const base = panel.get<HTMLInputElement>('input')
    expect(base.element.value).toBe('main')
    await base.setValue('')
    await panel.get('[data-testid=retry-checkouts]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, [{ repositoryId: 'web', baseRef: '' }], undefined)
    w.unmount()
  })

  it('lists the selected upstream branches without a target picker', async () => {
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: root.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.findAll('.branch')).toHaveLength(2)
    expect(w.find('textarea').exists()).toBe(false)
    for (const repo of root.repos) expect(w.text()).toContain(repo.name)
    expect(w.text()).toContain(t('sourceBranch'))
    expect(w.find('select').exists()).toBe(false)
    w.unmount()
  })

  it('offers only ready project repositories to a shared workspace', async () => {
    tree.save({ ...project, shared: true, spaces: [{ ...root, repos: partial.repos }] })
    tree.manager.value = { kind: 'workspace', projectId: project.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(projectsApi.listRepositories).not.toHaveBeenCalled()
    expect(w.text()).not.toContain(t('attachRepo'))
    const choices = w.findAll('[role=switch]')
    expect(choices.map(choice => choice.attributes('aria-label'))).toEqual(['api'])
    await choices[0]!.trigger('click')
    expect(w.get('[data-testid=workspace-branch]').attributes('disabled')).toBeDefined()
    expect(w.get('[data-testid=repository-branch-api]').attributes('disabled')).toBeDefined()
    w.unmount()
  })

  it('omits branch and start reference so project workspaces use the repository defaults', async () => {
    const create = vi.spyOn(projectsApi, 'createSpace').mockResolvedValue(child)
    tree.manager.value = { kind: 'workspace', projectId: project.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Test cart')
    await w.get('[data-testid=workspace-create]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith('f', {
      name: 'Test cart',
      requestId: expect.any(String),
      repos: [{ repositoryId: 'api' }, { repositoryId: 'web' }],
    })
    w.unmount()
  })

  it('keeps an optional failure visible, lets the user chat and excludes it without another checkout', async () => {
    const space = structuredClone(partial)
    space.repos[1]!.required = false
    space.ready = true
    tree.save(space)
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: space.id }
    const retry = vi.spyOn(projectsApi, 'retrySpace').mockResolvedValue({ ...space, repos: [space.repos[0]!] })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=space-retry]').text()).toContain(t('optionalNotice'))
    expect(w.findAll('button').find((button) => button.text() === t('chat'))?.element.disabled).toBe(false)
    await w.get('[data-testid=exclude-web]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, undefined, ['web'])
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    expect(tree.projects.value[0]!.spaces.find(s => s.id === partial.id)?.repos).toEqual([space.repos[0]])
    w.unmount()
  })

  it('edits only the selected project repository and confirms discarding unsaved commands', async () => {
    const configure = vi.spyOn(projectsApi, 'configureSetup').mockResolvedValue({
      ...project, setupScripts: { api: 'npm ci' },
    })
    const w = mount(WorktreeSetup, { global, props: { project, repo: root.repos[0]! } })
    await w.get('textarea').setValue('npm ci')
    await w.get('[aria-label="' + i18n.global.t('common.buttons.close') + '"]').trigger('click')
    expect(w.get('[role=alert]').text()).toBe(t('setupUnsaved'))
    await w.get('form').trigger('submit')
    expect(configure).not.toHaveBeenCalled()
    await w.findAll('button').find(b => b.text() === t('keepEditing'))!.trigger('click')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(configure).toHaveBeenCalledWith('f', { repositoryId: 'api', script: 'npm ci' })
    expect(w.emitted('done')).toHaveLength(1)
    w.unmount()
  })

  it('renders logs as text and retries failures without offering an editor', async () => {
    const space = structuredClone(child)
    space.repos[0]!.setup = { state: 'failed', startedAt: '2026-12-18T00:00:00Z', log: '<em>error</em>' }
    tree.save(space)
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: space.id }
    const configure = vi.spyOn(projectsApi, 'configureSetup')
    const retry = vi.spyOn(projectsApi, 'retrySetup').mockResolvedValue(child)
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('pre').text()).toBe('<em>error</em>')
    expect(w.find('em').exists()).toBe(false)
    expect(w.find('textarea').exists()).toBe(false)
    expect(w.find('[data-testid=edit-setup]').exists()).toBe(false)
    await w.get('[data-testid=retry-setup]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, 'api')
    expect(configure).not.toHaveBeenCalled()
    expect(w.find('[data-testid=retry-setup]').exists()).toBe(false)
    expect(conversationApi.sendConversationTurn).not.toHaveBeenCalled()
    w.unmount()
  })

  it.each([false, true])('requires confirmation of all isolated copies, delete sessions = %s', async (deleteSessions) => {
    tree.save({ ...partial, taskId:child.taskId,kind:'isolated',sourceSpaceId:child.id })
    tree.save({ ...partial, id: 'deep', name: 'Deep', taskId:child.taskId,kind:'isolated',sourceSpaceId:partial.id })
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    const remove = vi.spyOn(projectsApi, 'deleteSpace').mockResolvedValue({ ...project, spaces: [root] })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=confirm-delete-space]').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain(t('readOnly'))
    expect(w.text()).toContain('Cart logic')
    expect(w.text()).toContain('Older than sidebar')
    expect(w.text()).not.toContain('Unaffected')
    const copies = w.get('[data-testid=delete-task]')
    const sessions = w.get('[data-testid=delete-sessions]')
    for (const toggle of [copies, sessions]) {
      expect(toggle.attributes('role')).toBe('switch')
      expect(toggle.attributes('aria-checked')).toBe('false')
    }
    await copies.trigger('keydown', { key: ' ' })
    expect(copies.attributes('aria-checked')).toBe('true')
    if (deleteSessions) await sessions.trigger('click')
    expect(sessions.attributes('aria-checked')).toBe(String(deleteSessions))
    expect(w.get('[aria-live=polite] [aria-hidden=false]').text()).toBe(t(deleteSessions ? 'deleteHistoryWarning' : 'readOnly'))
    const list = w.get('[data-testid=delete-list]')
    expect(list.findAll('li > span').map(row => row.text())).toEqual(['Shop / Cart', 'Shop / Fix', 'Shop / Deep'])
    expect(list.findAll('li > code').map(row => row.text())).toEqual(['partial', 'deep'])
    tree.save({ ...partial, id: 'later', name: 'Later' })
    await w.get('[data-testid=confirm-delete-space]').trigger('click')
    await flushPromises()
    expect(remove).toHaveBeenCalledWith(child, {
      deleteTask: true,
      deleteSessions,
      closeSessions: true,
      expectedSessionIds: ['source', 'old-chat'],
      expectedSpaceIds: ['child', 'partial', 'deep'],
    })
    expect(tree.manager.value).toBeUndefined()
    w.unmount()
  })

  it('requires a complete preview even if the sidebar already has conversations', async () => {
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    vi.mocked(projectsApi.previewSpaceRemoval).mockRejectedValueOnce(new Error('offline'))
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=confirm-delete-space]').attributes('disabled')).toBeDefined()
    expect(w.find('[role=alert]').exists()).toBe(true)
    w.unmount()
  })

  it.each([
    [{ status: 409 }, 'deleteBlocked'],
    [{ status: 409, code: 'request_conflict', params: { reason: 'local' } }, 'deleteReason.local'],
    [{ status: 409, code: 'request_conflict', params: { reason: 'services' } }, 'deleteReason.services'],
  ] as const)('retains the preview on conflict and shows %o as %s', async (failure, key) => {
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    vi.spyOn(projectsApi, 'deleteSpace').mockRejectedValue(failure)
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=confirm-delete-space]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain(t(key))
    expect(tree.projects.value[0]?.spaces).toHaveLength(2)
    w.unmount()
  })
})

describe('rename regression checks', () => {
  it('applies a successful commit even if the second editor hits 409', async () => {
    const row = tree.projects.value[0]!.spaces[1]!
    const first = deferred<Space>()
    vi.spyOn(projectsApi, 'renameSpace').mockReturnValueOnce(first.promise).mockRejectedValueOnce(new Error('409'))
    const pending = tree.renameSpace(row, { name: 'Saved', revision: 1 })
    await expect(tree.renameSpace(row, { name: 'too late', revision: 1 })).rejects.toThrow()
    first.resolve({ ...child, name: 'Saved', revision: 2 })
    await pending
    expect(tree.projects.value[0]!.spaces[1]!.name).toBe('Saved')
  })

  it('reflects a rename committed before retry checkout', async () => {
    tree.save(structuredClone(partial))
    const row = tree.projects.value[0]!.spaces[2]!
    const first = deferred<Space>()
    vi.spyOn(projectsApi, 'renameSpace').mockReturnValueOnce(first.promise)
    const pending = tree.renameSpace(row, { name: 'Saved', revision: 1 })
    vi.spyOn(projectsApi, 'retrySpace').mockResolvedValueOnce({
      ...partial, ready: true, repos: child.repos, name: 'Saved', revision: 5,
    })
    await tree.retrySpace(row, [{ repositoryId: 'web' }])
    first.resolve({ ...partial, name: 'Saved', revision: 2 })
    await pending
    expect(tree.projects.value[0]!.spaces[2]!.name).toBe('Saved')
  })

  it('retains the visible chat title when a task gets the same name', async () => {
    const project = tree.projects.value[0]!
    const space = project.spaces[1]!
    const store = useConversations()
    const previous = store.sessions.value
    store.sessions.value = [{ ...session, title: 'Debug', taskId: space.taskId }]
    const w = mount(TaskRow, { global, props: { project, space, current: false } })
    try {
      const title = () => w.get('[data-testid=project-chat-source] .chat-title').text()
      expect(title()).toBe('Debug')
      vi.spyOn(projectsApi, 'renameSpace').mockResolvedValueOnce({ ...child, name: 'Debug', revision: 2 })
      await tree.renameSpace(space, { name: 'Debug', revision: 1 })
      await flushPromises()
      expect(store.sessions.value[0]!.title).toBe('Debug')
      expect(title()).toBe('Debug')
    } finally {
      w.unmount()
      store.sessions.value = previous
    }
  })
})
