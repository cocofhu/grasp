// @vitest-environment happy-dom
import { ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import nav from '@/locales/zh-CN/nav.json'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { SoloSession } from '@/lib/api/apiTypes'

const mocks = vi.hoisted(() => {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const { ref } = require('vue') as typeof import('vue')
  const signedInWorkspace = { name: 'Workspace', description: '', variables: [] }
  return {
    signedInWorkspace,
    workspace: ref<typeof signedInWorkspace | null>(signedInWorkspace),
    listRuns: vi.fn(),
    listSoloSessions: vi.fn(),
    updateRunTitle: vi.fn(),
    deleteRun: vi.fn(),
    renameSoloSession: vi.fn(),
    deleteSoloSession: vi.fn(),
    toastError: vi.fn(),
  }
})
vi.mock('@/lib/api/api', () => ({ api: mocks }))
vi.mock('@/lib/composables/useWorkspaceContext', () => ({ useWorkspaceContext: () => ({ workspace: mocks.workspace, loading: ref(false), ensureLoaded: async () => mocks.workspace.value }) }))
vi.mock('@/lib/composables/useToast', () => ({ useToast: () => ({ error: mocks.toastError, success: vi.fn() }) }))
import SidebarWorkspaceLists from './SidebarWorkspaceLists.vue'
import { vHoverInk } from '@/lib/shared/hoverInkDirective'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { __resetSidebarSectionsForTests } from '@/lib/shared/sidebarSections'
import { useAuth } from '@/lib/composables/useAuth'
import { RECENT_POLL_MS } from '@/lib/run/recentRuns'

async function setup(path = '/') {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...nav, ...common, ...pages } } })
  const wrapper = mount(SidebarWorkspaceLists, { attachTo: document.body, global: { plugins: [router, i18n], directives: { 'hover-ink': vHoverInk } } })
  await flushPromises()
  return { wrapper, router }
}

const run = (id: string, status: string, lastActivityAt: string) => ({ id, title: `运行 ${id}`, workflowName: 'wf', workflowSession: { canWrite: true }, status, lastActivityAt })
const solo = (id: string, status: SoloSession['status'], at: Partial<SoloSession> = {}): SoloSession =>
  ({ id, userId: 'u', title: `会话 ${id}`, agentName: 'a', status, restarts: 0, createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-01T00:00:00Z', busy: false, waiting: 0, ...at })
const order = (w: Awaited<ReturnType<typeof setup>>['wrapper']) =>
  w.findAll('[data-testid="sidebar-recent-run"], [data-testid="sidebar-recent-solo"]').map((x) =>
    x.attributes('data-testid') === 'sidebar-recent-solo' ? `solo:${x.attributes('data-solo-id')}` : x.attributes('data-run-id'))
const httpError = (status: number, message: string, code?: string) => Object.assign(new Error(message), { status, code })

const $ = <T extends Element = HTMLElement>(sel: string) => document.querySelector<T>(sel)
const menuLabels = () => [...document.querySelectorAll('[data-testid="sidebar-recent-menu"] [role="menuitem"]')].map((el) => el.textContent?.trim())
async function openMenu(wrapper: Awaited<ReturnType<typeof setup>>['wrapper'], sel: string) {
  await wrapper.get(sel).trigger('contextmenu', { clientX: 20, clientY: 30 })
  await flushPromises()
}
async function click(sel: string) {
  $(sel)!.click()
  await flushPromises()
}

beforeEach(async () => {
  vi.clearAllMocks()
  __resetSidebarSectionsForTests()
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  mocks.workspace.value = mocks.signedInWorkspace
  mocks.listRuns.mockResolvedValue({ items: [run('r3', 'completed', '2026-11-03T10:00:00Z'), run('r1', 'failed', '2026-11-03T08:00:00Z')], total: 2 })
  mocks.listSoloSessions.mockResolvedValue({ sessions: [solo('closed', 'closed', { closedAt: '2026-11-03T09:00:00Z' })], maxSandboxes: 5 })
  await useSoloSessions().refresh()
})
afterEach(() => { vi.useRealTimers(); document.body.replaceChildren() })

describe('sidebar 历史执行 row menu', () => {
  it('limits historical cleanup to administrators and never offers rename', async () => {
    const archived = { ...run('old', 'failed', '2026-11-03T08:00:00Z'), workflowSession: undefined }
    mocks.listRuns.mockResolvedValue({ items: [archived], total: 1 })
    const { wrapper } = await setup('/')
    try {
      await openMenu(wrapper, '[data-run-id="old"]')
      expect(menuLabels()).toEqual(['工作流视图'])
      useAuth().setUser({ username: 'operator', expiresAt: '2099-01-01', isAdmin: true })
      await flushPromises()
      expect(menuLabels()).toEqual(['工作流视图', '删除'])
    } finally {
      useAuth().clearUser()
      wrapper.unmount()
    }
  })

  it('offers 工作流视图 / 重命名 / 删除 on runs and 重命名 / 删除 on Solo sessions', async () => {
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-run-id="r3"]')
    expect(menuLabels()).toEqual(['工作流视图', '重命名', '删除'])
    expect($('[data-testid="sidebar-recent-menu"] [role="separator"]')).not.toBeNull()
    expect($('[data-testid="sidebar-recent-menu-delete"]')!.classList).toContain('is-danger')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()

    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    wrapper.get('[data-solo-id="closed"]').element.dispatchEvent(event)
    await flushPromises()
    expect(event.defaultPrevented).toBe(true)
    expect(menuLabels()).toEqual(['重命名', '删除'])
    wrapper.unmount()
  })

  it('opens the Solo menu on touch long-press and swallows the click that ends it', async () => {
    const { wrapper, router } = await setup('/')
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] })
    const push = vi.spyOn(router, 'push')
    const row = wrapper.get('[data-solo-id="closed"]')
    row.element.dispatchEvent(Object.assign(new MouseEvent('pointerdown', { bubbles: true, clientX: 20, clientY: 30 }), { pointerType: 'touch' }))
    vi.advanceTimersByTime(500)
    await flushPromises()
    expect(menuLabels()).toEqual(['重命名', '删除'])
    await row.trigger('click')
    expect(push).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('deletes a run after confirmation and drops the row without leaving the page', async () => {
    mocks.deleteRun.mockResolvedValue({ status: 'deleted' })
    const { wrapper, router } = await setup('/workflows')
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    expect($('[data-testid="sidebar-recent-delete-dialog"]')!.textContent).toContain(pages.pages.runDetail.deleteWarning)
    expect(mocks.deleteRun).not.toHaveBeenCalled()
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect(mocks.deleteRun).toHaveBeenCalledWith('r3')
    expect(order(wrapper)).toEqual(['solo:closed', 'r1'])
    expect($('[data-testid="sidebar-recent-delete-dialog"]')).toBeNull()
    expect(router.currentRoute.value.path).toBe('/workflows')
    expect(wrapper.emitted('navigate')).toBeUndefined()
    wrapper.unmount()
  })

  it('deletes the open Solo session, clears it from the shared store and leaves for /dashboard', async () => {
    mocks.deleteSoloSession.mockResolvedValue(undefined)
    const { wrapper, router } = await setup('/solo/closed')
    await openMenu(wrapper, '[data-solo-id="closed"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    expect($('[data-testid="sidebar-recent-delete-dialog"]')!.textContent).toContain(pages.pages.solo.delete.body)
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect(mocks.deleteSoloSession).toHaveBeenCalledWith('closed')
    expect(order(wrapper)).toEqual(['r3', 'r1'])
    expect(useSoloSessions().sessions.value.some((s) => s.id === 'closed')).toBe(false)
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(wrapper.emitted('navigate')).toHaveLength(1)
    wrapper.unmount()
  })

  it('keeps the row and shows the reason when the server refuses, and cancel closes the dialog', async () => {
    mocks.deleteRun.mockRejectedValue(httpError(409, 'cannot delete run'))
    mocks.deleteSoloSession.mockRejectedValue(httpError(409, '请先关闭会话再删除', 'session_close_required'))
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect($('[data-testid="sidebar-recent-delete-error"]')!.textContent).toContain(pages.pages.runDetail.deleteErrorNotDeletable)
    expect(order(wrapper)).toEqual(['r3', 'solo:closed', 'r1'])
    const cancel = [...document.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.trim() === common.common.buttons.cancel)!
    cancel.click()
    await flushPromises()
    expect($('[data-testid="sidebar-recent-delete-dialog"]')).toBeNull()

    await openMenu(wrapper, '[data-solo-id="closed"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    expect($('[data-testid="sidebar-recent-delete-error"]')).toBeNull()
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect($('[data-testid="sidebar-recent-delete-error"]')!.textContent).toContain('请先关闭会话再删除')
    expect(order(wrapper)).toEqual(['r3', 'solo:closed', 'r1'])
    wrapper.unmount()
  })

  it('treats 404 as already deleted', async () => {
    mocks.deleteRun.mockRejectedValue(httpError(404, 'not found'))
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-run-id="r1"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect(order(wrapper)).toEqual(['r3', 'solo:closed'])
    expect($('[data-testid="sidebar-recent-delete-dialog"]')).toBeNull()
    wrapper.unmount()
  })

  it('removes the deleted row at once even while the pointer is on the list', async () => {
    mocks.deleteRun.mockResolvedValue({ status: 'deleted' })
    const { wrapper } = await setup('/')
    const list = wrapper.get('[data-testid="sidebar-recent-list"]').element as HTMLElement
    list.dispatchEvent(new Event('pointerenter'))
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    expect(order(wrapper)).toEqual(['solo:closed', 'r1'])
    wrapper.unmount()
  })

  it('renames a run inline: Enter saves, an empty name is refused, Escape cancels', async () => {
    mocks.updateRunTitle.mockResolvedValue({ id: 'r3', title: '新名字' })
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-rename"]')
    const input = wrapper.get<HTMLInputElement>('[data-testid="sidebar-recent-rename-input"]')
    expect(input.element.value).toBe('运行 r3')
    expect(document.activeElement).toBe(input.element)

    await input.setValue('   ')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(mocks.updateRunTitle).not.toHaveBeenCalled()
    expect(mocks.toastError).toHaveBeenCalledWith(nav.nav.pendingNameEmpty)

    await input.setValue('新名字')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(mocks.updateRunTitle).toHaveBeenCalledWith('r3', '新名字')
    expect(wrapper.find('[data-testid="sidebar-recent-rename-input"]').exists()).toBe(false)
    expect(wrapper.get('[data-run-id="r3"] .workspace-list-title').text()).toBe('新名字')

    await openMenu(wrapper, '[data-run-id="r1"]')
    await click('[data-testid="sidebar-recent-menu-rename"]')
    const again = wrapper.get('[data-testid="sidebar-recent-rename-input"]')
    await again.setValue('不保存')
    await again.trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(wrapper.find('[data-testid="sidebar-recent-rename-input"]').exists()).toBe(false)
    expect(mocks.updateRunTitle).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-run-id="r1"] .workspace-list-title').text()).toBe('运行 r1')
    wrapper.unmount()
  })

  it('renames a Solo session on blur and keeps the input open when saving fails', async () => {
    mocks.renameSoloSession.mockRejectedValueOnce(new Error('boom'))
    mocks.renameSoloSession.mockImplementation(async (id: string, title: string) => solo(id, 'closed', { closedAt: '2026-11-03T09:00:00Z', title }))
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-solo-id="closed"]')
    await click('[data-testid="sidebar-recent-menu-rename"]')
    const input = wrapper.get<HTMLInputElement>('[data-testid="sidebar-recent-rename-input"]')
    expect(input.element.value).toBe('会话 closed')

    await input.setValue('改名')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(mocks.toastError).toHaveBeenCalledWith(nav.nav.pendingRenameFailed)
    expect(wrapper.find('[data-testid="sidebar-recent-rename-input"]').exists()).toBe(true)

    input.element.blur()
    await new Promise((res) => setTimeout(res, 0))
    await flushPromises()
    expect(mocks.renameSoloSession).toHaveBeenLastCalledWith('closed', '改名')
    expect(wrapper.find('[data-testid="sidebar-recent-rename-input"]').exists()).toBe(false)
    expect(wrapper.get('[data-solo-id="closed"] .workspace-list-title').text()).toBe('改名')
    expect(useSoloSessions().sessions.value.find((s) => s.id === 'closed')?.title).toBe('改名')
    wrapper.unmount()
  })

  it('ignores a run list that was already in flight when the delete finished', async () => {
    mocks.deleteRun.mockResolvedValue({ status: 'deleted' })
    const { wrapper } = await setup('/')
    let resolveList!: (v: unknown) => void
    mocks.listRuns.mockReturnValueOnce(new Promise((r) => { resolveList = r }))
    vi.advanceTimersByTime(RECENT_POLL_MS)
    await flushPromises()
    expect(mocks.listRuns).toHaveBeenCalledTimes(2)
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-delete"]')
    await click('[data-testid="sidebar-recent-delete-confirm"]')
    resolveList({ items: [run('r3', 'completed', '2026-11-03T10:00:00Z'), run('r1', 'failed', '2026-11-03T08:00:00Z')], total: 2 })
    await flushPromises()
    expect(order(wrapper)).toEqual(['solo:closed', 'r1'])
    wrapper.unmount()
  })

  it('refuses a Solo name longer than the 60 characters the server keeps', async () => {
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-solo-id="closed"]')
    await click('[data-testid="sidebar-recent-menu-rename"]')
    const input = wrapper.get('[data-testid="sidebar-recent-rename-input"]')
    await input.setValue('长'.repeat(61))
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(mocks.renameSoloSession).not.toHaveBeenCalled()
    expect(mocks.toastError).toHaveBeenCalledWith(nav.nav.soloNameTooLong)
    wrapper.unmount()
  })

  it('updates a run title from the history menu', async () => {
    mocks.updateRunTitle.mockResolvedValue({ id: 'r3', title: '新名字' })
    const { wrapper } = await setup('/')
    await openMenu(wrapper, '[data-run-id="r3"]')
    await click('[data-testid="sidebar-recent-menu-rename"]')
    const input = wrapper.get('[data-testid="sidebar-recent-rename-input"]')
    await input.setValue('新名字')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(wrapper.get('[data-run-id="r3"]').text()).toContain('新名字')
    wrapper.unmount()
  })
})
