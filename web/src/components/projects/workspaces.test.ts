// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { vHoverInk } from '@/lib/shared/hoverInkDirective'
import { i18n } from '@/lib/shared/i18n'
import { api } from '@/lib/api/api'
import type { Project, Space } from '@/lib/api/clients/projectsClient'
import type { Conversation } from '@/lib/api/apiTypes'
import { resetProjects, useProjects } from '@/lib/conversation/useProjects'
import ProjectManager from './ProjectManager.vue'
import RepoReview from './RepoReview.vue'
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
  id: 'root',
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
  parentId: 'root',
  repos: root.repos.map((row) => ({ ...row, branch: 'cart' })),
}
const partial: Space = {
  ...child,
  id: 'partial',
  name: 'Fix',
  parentId: child.id,
  ready: false,
  repos: [child.repos[0]!, { ...child.repos[1]!, ready: false, error: 'branchConflict' }],
}
const project: Project = { id: 'f', name: 'Shop', defaultSpaceId: 'root', spaces: [root, child] }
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
  vi.spyOn(api, 'listProjects').mockResolvedValue({ projects: [structuredClone(project)] })
  vi.spyOn(api, 'listConversations').mockResolvedValue({ sessions: [session], maxSandboxes: 4, usedSandboxes: 1 })
  vi.spyOn(api, 'reviewSpace').mockRejectedValue(new Error('unavailable'))
  vi.spyOn(api, 'previewSpaceRemoval').mockResolvedValue({
    sessions: [
      { id: 'source', spaceId: child.id, title: 'Cart logic' },
      { id: 'sibling', spaceId: root.id, title: 'Unaffected' },
      { id: 'old-chat', spaceId: 'deep', title: 'Older than sidebar' },
    ],
  })
  vi.spyOn(api, 'listAgents').mockResolvedValue([
    { name: 'Owner' },
    { name: 'Tester', capabilities: { tools: ['read_artifact'] } },
  ] as never)
  vi.spyOn(api, 'listRepositories').mockResolvedValue(['api', 'web', 'docs'].map((id) => ({ id, name: id })) as never)
  vi.spyOn(api, 'listModelConfigurations').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listModelConnections').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'listCredentials').mockResolvedValue({ items: [] })
  vi.spyOn(api, 'createConversation').mockRejectedValue(new Error('unexpected create'))
  vi.spyOn(api, 'sendConversationTurn').mockRejectedValue(new Error('unexpected send'))
})
afterEach(() => {
  vi.restoreAllMocks()
})

describe('default workspace checkout', () => {
  const repo = { ...root.repos[0]!, branch: 'typo', ready: false, error: 'cloneFailed' }
  const incomplete = { ...root, ready: false, repos: [repo] }

  it('opens the failed checkout after project creation and sends only a corrected branch', async () => {
    const next = { ...root, repos: [root.repos[0]!] }
    vi.spyOn(api, 'createProject').mockResolvedValue({ ...project, spaces: [incomplete] })
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue(next)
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
    expect(tree.home.value?.spaces).toEqual([next])
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    w.unmount()
  })

  it('can exclude the last failed repository and keep an empty project', async () => {
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...root, repos: [] })
    const w = mount(SpaceRetry, { props: { space: incomplete }, global })
    await w.get('[data-testid=exclude-api]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(incomplete, undefined, ['api'])
    w.unmount()
  })
})

describe('child workspaces', () => {
  it('inherits parent repositories, supports overrides and retries only failed checkouts', async () => {
    const create = vi.spyOn(api, 'createSpace').mockResolvedValue(partial)
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...partial, ready: true, repos: child.repos })
    tree.manager.value = { kind: 'child', projectId: 'f', spaceId: 'child' }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid="workspace-name"]').setValue('Fix')
    const checkboxes = w.findAll<HTMLInputElement>('input[type=checkbox]')
    expect(checkboxes.map((row) => row.element.checked)).toEqual([true, true, false])
    await checkboxes[2]!.setValue(true)
    await checkboxes[2]!.setValue(false)
    expect(w.get('[data-testid="workspace-create"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="workspace-branch"]').setValue('fix')
    const inputs = w.findAll('input:not([type=checkbox]):not([data-testid])')
    await inputs[0]!.setValue('stable')
    await inputs[3]!.setValue('cart')
    await w.get('[data-testid="workspace-create"]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith('f', {
      parentId: 'child',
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
    expect(api.createConversation).not.toHaveBeenCalled()
    expect(w.findAllComponents(RepoReview)).toHaveLength(2)
    w.unmount()
  })
  it.each([false, true])('uses refreshed values and submits only user edits (edited=%s)', async (edited) => {
    const updated = structuredClone(partial)
    Object.assign(updated.repos[1]!, { branch: 'fixed', baseRef: 'release' })
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue(updated)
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
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...space, ready: true, repos: child.repos })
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

  it('lists both default checkouts without offering an unsupported review or merge', async () => {
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: root.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.findAllComponents(RepoReview)).toHaveLength(2)
    for (const repo of root.repos) expect(w.text()).toContain(repo.name)
    expect(w.find('select').exists()).toBe(false)
    for (const key of ['reviewNeeded', 'review', 'noTarget']) expect(w.text()).not.toContain(t(key))
    w.unmount()
  })

  it('omits branch and start reference so nested workspaces use the repository defaults', async () => {
    const create = vi.spyOn(api, 'createSpace').mockResolvedValue(child)
    tree.manager.value = { kind: 'child', projectId: project.id, spaceId: child.id }
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=workspace-name]').setValue('Test cart')
    await w.get('[data-testid=workspace-create]').trigger('click')
    await flushPromises()
    expect(create).toHaveBeenCalledWith('f', {
      parentId: 'child',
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
    const retry = vi.spyOn(api, 'retrySpace').mockResolvedValue({ ...space, repos: [space.repos[0]!] })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=space-retry]').text()).toContain(t('optionalNotice'))
    expect(w.findAll('button').find((button) => button.text() === t('chat'))?.element.disabled).toBe(false)
    await w.get('[data-testid=exclude-web]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, undefined, ['web'])
    expect(w.find('[data-testid=space-retry]').exists()).toBe(false)
    expect(w.findAllComponents(RepoReview)).toHaveLength(1)
    w.unmount()
  })

  it('saves commands per repository, renders logs as text and retries a failed setup independently', async () => {
    const space = structuredClone(child)
    space.repos[0]!.setup = { state: 'failed', startedAt: '2026-12-18T00:00:00Z', log: '<em>error</em>' }
    tree.save(space)
    tree.manager.value = { kind: 'inspect', projectId: project.id, spaceId: space.id }
    const configure = vi.spyOn(api, 'configureSetup').mockResolvedValue({
      ...project,
      spaces: [root, space],
      setupScripts: { api: 'npm ci' },
    })
    const retry = vi.spyOn(api, 'retrySetup').mockResolvedValue(child)
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('pre').text()).toBe('<em>error</em>')
    expect(w.find('em').exists()).toBe(false)
    await w.get('textarea').setValue('npm ci')
    expect(w.get('[data-testid=retry-setup]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid=save-setup]').trigger('click')
    await flushPromises()
    expect(configure).toHaveBeenCalledWith('f', { repositoryId: 'api', script: 'npm ci' })
    await w.get('[data-testid=retry-setup]').trigger('click')
    await flushPromises()
    expect(retry).toHaveBeenCalledWith(space, 'api')
    expect(w.find('[data-testid=retry-setup]').exists()).toBe(false)
    expect(api.sendConversationTurn).not.toHaveBeenCalled()
    w.unmount()
  })

  it.each([false, true])('previews exactly the workspaces to remove, cascade = %s', async (cascade) => {
    tree.save({ ...partial, hidden: true })
    tree.save({ ...partial, id: 'deep', name: 'Deep', parentId: partial.id })
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    const remove = vi.spyOn(api, 'deleteSpace').mockResolvedValue({ ...project, spaces: [root] })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=delete-list]').text()).toBe('Shop / Cart')
    expect(w.text()).toContain(t('promote'))
    expect(w.text()).toContain(t('readOnly'))
    expect(w.text()).toContain('Cart logic')
    expect(w.text()).not.toContain('Older than sidebar')
    if (cascade) {
      await w.get('[data-testid=delete-children]').setValue(true)
      await w.get('[data-testid=delete-sessions]').setValue(true)
      expect(w.get('[data-testid=delete-list]').text()).toContain('Shop / Cart / Fix / Deep')
      expect(w.text()).not.toContain(t('promote'))
      expect(w.text()).toContain('Older than sidebar')
      expect(w.text()).not.toContain('Unaffected')
    }
    tree.save({ ...partial, id: 'later', name: 'Later' })
    await w.get('[data-testid=confirm-delete-space]').trigger('click')
    await flushPromises()
    expect(remove).toHaveBeenCalledWith(child, {
      deleteChildren: cascade,
      deleteSessions: cascade,
      ...(cascade && { expectedSessionIds: ['source', 'old-chat'] }),
      expectedSpaceIds: cascade ? ['child', 'partial', 'deep'] : ['child'],
    })
    expect(tree.manager.value).toBeUndefined()
    w.unmount()
  })

  it('requires a complete preview even if the sidebar already has conversations', async () => {
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    vi.mocked(api.previewSpaceRemoval).mockRejectedValueOnce(new Error('offline'))
    const w = mount(ProjectManager, { global })
    await flushPromises()
    expect(w.get('[data-testid=confirm-delete-space]').attributes('disabled')).toBeDefined()
    expect(w.find('[role=alert]').exists()).toBe(true)
    w.unmount()
  })

  it('retains the preview on local changes and does not remove the workspace from the tree', async () => {
    tree.manager.value = { kind: 'delete', projectId: project.id, spaceId: child.id }
    vi.spyOn(api, 'deleteSpace').mockRejectedValue({ status: 409 })
    const w = mount(ProjectManager, { global })
    await flushPromises()
    await w.get('[data-testid=confirm-delete-space]').trigger('click')
    await flushPromises()
    expect(w.get('[role=alert]').text()).toContain(t('deleteBlocked'))
    expect(tree.projects.value[0]?.spaces).toHaveLength(2)
    w.unmount()
  })
})
