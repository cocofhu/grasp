// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import { i18n } from '@/plugins/api/shared/i18n'
import { api, type Project } from '../contracts/client'
import { resetProjects, useProjects } from '../contracts/useProjects'
import ProjectMembers from './ProjectMembers.vue'
import ProjectView from './ProjectView.vue'

vi.mock('@/plugins/api/features', () => ({
  getFeatures: () => ({
    widgets: (target: string) => target === 'projects.shell'
      ? [{ id: 'shell', component: { template: '<aside data-testid="running-shell" />' } }]
      : [],
  }),
}))

const router = createRouter({
  history: createMemoryHistory(),
  routes: [{ path: '/project', component: { render: () => null } }],
})
const global = { plugins: [i18n, router], stubs: { teleport: true } }
const props = { projectId: 'shop' }
const joinedAt = '2026-12-29T00:00:00Z'
const shared: Project = {
  id: 'shop', name: 'Shop', revision: 2, defaultSpaceId: 'root', spaces: [],
  shared: true, execution: true, collaborative: true,
}
const roster: Awaited<ReturnType<typeof api.members>> = {
  role: 'owner', revision: 2, actor: 'owner',
  members: [
    { username: 'owner', role: 'owner', joinedAt },
    { username: 'alice', role: 'admin', joinedAt },
    { username: 'bob', role: 'developer', joinedAt },
    { username: 'tom', role: 'viewer', joinedAt },
  ],
}

beforeAll(() => loadAppMessages())
beforeEach(async () => {
  resetProjects()
  await router.push('/project?project=shop')
  vi.spyOn(api, 'listProjects').mockResolvedValue({ projects: [shared] })
  vi.spyOn(api, 'sharedProjects').mockResolvedValue([shared])
})
afterEach(() => {
  vi.restoreAllMocks()
  resetProjects()
})

describe('shared project grants', () => {
  it('checks exact candidates without granting access and starts with the viewer role', async () => {
    vi.spyOn(api, 'members').mockResolvedValue(roster)
    const change = vi.spyOn(api, 'changeMember').mockResolvedValueOnce({ ok: false }).mockResolvedValue({ ok: true })
    const view = mount(ProjectMembers, { global, props })
    await flushPromises()
    await view.get('.compact-button').trigger('click')
    const input = view.get('[role=dialog] input')
    const confirm = view.get('[data-testid=confirm-project-member]')
    await input.setValue('alice')
    expect(confirm.attributes('disabled')).toBeDefined()
    await input.setValue('unknown')
    await view.get('[data-testid=check-project-member]').trigger('click')
    await flushPromises()
    expect(change).toHaveBeenCalledWith('shop', { revision: 2, username: 'unknown', checkOnly: true })
    expect(confirm.attributes('disabled')).toBeDefined()
    await input.setValue('carol')
    await view.get('[data-testid=check-project-member]').trigger('click')
    await flushPromises()
    expect(change).toHaveBeenCalledWith('shop', { revision: 2, username: 'carol', checkOnly: true })
    expect(view.get('[role=dialog]').text()).toContain(i18n.global.t('projects.members.available'))
    expect(confirm.attributes('disabled')).toBeUndefined()
    await confirm.trigger('click')
    await flushPromises()
    expect(change).toHaveBeenLastCalledWith('shop', { revision: 2, username: 'carol', role: 'viewer' })
    view.unmount()
  })
  it('requires a second, explicit owner action for existing developers', async () => {
    vi.spyOn(api, 'members').mockResolvedValue(roster)
    const change = vi.spyOn(api, 'changeMember').mockResolvedValue({ ok: true })
    const view = mount(ProjectMembers, { global, props })
    await flushPromises()
    expect(view.find('[data-testid=project-access-tom]').exists()).toBe(false)
    await view.get('[data-testid=project-access-bob]').trigger('click')
    expect(view.get('[role=dialog]').text()).toContain(i18n.global.t('projects.members.risk'))
    expect(change).not.toHaveBeenCalled()
    await view.get('[data-testid=confirm-project-member]').trigger('click')
    await flushPromises()
    expect(change).toHaveBeenCalledWith('shop', { username: 'bob', role: 'developer', revision: 2, execution: true })
    view.unmount()
  })
  it('allows the owner to revoke execution without removing the developer', async () => {
    vi.spyOn(api, 'members').mockResolvedValue({
      ...roster, members: roster.members.map(m => ({ ...m, execution: m.username === 'bob' })),
    })
    const change = vi.spyOn(api, 'changeMember').mockResolvedValue({ ok: true })
    const view = mount(ProjectMembers, { global, props })
    await flushPromises()
    await view.get('[data-testid=project-access-bob]').trigger('click')
    expect(view.get('[role=dialog]').text()).toContain(i18n.global.t('projects.members.revoke'))
    await view.get('[data-testid=confirm-project-member]').trigger('click')
    await flushPromises()
    expect(change).toHaveBeenCalledWith('shop', { username: 'bob', role: 'developer', revision: 2 })
    view.unmount()
  })
  it('keeps execution grant controls away from project admins', async () => {
    vi.spyOn(api, 'members').mockResolvedValue({ ...roster, role: 'admin', actor: 'alice' })
    const view = mount(ProjectMembers, { global, props })
    await flushPromises()
    expect(view.find('[data-testid=project-access-bob]').exists()).toBe(false)
    expect(view.find('[data-testid=project-access-alice]').exists()).toBe(false)
    view.unmount()
  })
  it('shows a shared shell without owner controls, then unmounts it on grant loss', async () => {
    const view = mount(ProjectView, { global })
    await flushPromises()
    expect(view.get('[data-testid=edit-mark]').attributes('disabled')).toBeDefined()
    expect(view.get('[data-testid=shared-project-notice]').text()).toContain(i18n.global.t('projects.members.sharedNote'))
    expect(view.find('.tabs')?.text()).not.toContain(i18n.global.t('projects.life.title'))
    await view.get('.shell-button').trigger('click')
    expect(view.find('[data-testid=running-shell]').exists()).toBe(true)
    vi.mocked(api.listProjects).mockResolvedValue({ projects: [] })
    await useProjects().refresh()
    await flushPromises()
    expect(view.find('.shell-button').exists()).toBe(false)
    expect(view.find('[data-testid=running-shell]').exists()).toBe(false)
    view.unmount()
  })
})
