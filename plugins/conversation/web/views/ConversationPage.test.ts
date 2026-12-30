// @vitest-environment happy-dom
import { catalogText } from '@/test/catalogText'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import projects from 'virtual:grasp/plugin-messages/zh-CN'
import shell from '@/locales/zh-CN/shell.json'
import common from '@/locales/zh-CN/common.json'
import SidebarChatSearch from '../contracts/SidebarChatSearch.vue'

const store = await vi.hoisted(async () => {
  const { ref } = await import('vue')
  const now = new Date().toISOString()
  const sessions = [
    { id: 's-run', title: '进行中的会话', agentName: 'dev', status: 'running', busy: false, waiting: 0, createdAt: now, lastActiveAt: now },
    { id: 'retained', title: 'Archived design notes', agentName: 'dev', status: 'closed', workspaceDeleted: true, busy: false, waiting: 0, createdAt: now, lastActiveAt: now },
    { id: 's-end', title: '已结束的会话', agentName: 'dev', status: 'closed', busy: false, waiting: 0, createdAt: now, lastActiveAt: now },
    { id: 'busy', title: 'In progress', agentName: 'Builder', status: 'running', busy: true, repos: [{ name: 'api' }, { name: 'website' }] },
    { id: 'idle', title: 'Idle', agentName: 'Reviewer', status: 'running', busy: false },
  ]
  return {
    loaded: ref(true),
    ended: ref(sessions.slice(1, 3)),
    sessions: ref([
      ...sessions.map(session => ({ ...session, projectId: 'project-a' })),
      { id: 'other', projectId: 'project-b', title: 'Other project', agentName: 'Builder', status: 'running', busy: true },
    ]),
    maxSandboxes: ref(15),
    usedSandboxes: ref(4),
    refresh: vi.fn(async () => {}),
  }
})

vi.mock('../contracts/useConversations', async () => {
  const actual = await vi.importActual<typeof import('../contracts/useConversations')>('../contracts/useConversations')
  return { ...actual, useConversations: () => store }
})
vi.mock('../components/conversation/ConversationPane.vue', () => ({ default: { template: '<div data-testid="pane" />' } }))

import ConversationPage from './ConversationPage.vue'

async function mountAt(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/conversations/:id', component: ConversationPage },
      { path: '/dashboard', component: { template: '<div />' } },
    ],
  })
  await router.push(path)
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...pages, ...projects, ...shell, ...common } } })
  const global = { plugins: [router, i18n] }
  const wrapper = path === '/dashboard'
    ? mount(SidebarChatSearch, { props: { project: { id: 'project-a', name: 'Selected project' } }, global })
    : mount(ConversationPage, { global })
  await flushPromises()
  return { router, wrapper }
}

describe('ConversationPage', () => {
  it('limits the running shortcut to active work and accepts searches for other sessions', async () => {
    const { wrapper } = await mountAt('/dashboard')
    expect(wrapper.get('h2').text()).toContain('Selected project')
    expect(wrapper.findAll('a').map(a => a.attributes('href'))).toEqual(['/conversations/busy'])
    await wrapper.get('input[type="search"]').setValue('Reviewer')
    expect(wrapper.get('a').attributes('href')).toBe('/conversations/idle')
    await wrapper.get('input[type="search"]').setValue('website')
    expect(wrapper.get('a').attributes('href')).toBe('/conversations/busy')
    wrapper.unmount()
  })

  it('finds closed and read-only chats and returns to running chats when cleared', async () => {
    const { wrapper } = await mountAt('/dashboard')
    const input = wrapper.get('input[type="search"]')
    await input.setValue('dev')
    expect(wrapper.findAll('a').map(a => a.attributes('href'))).toEqual(['/conversations/s-run', '/conversations/retained', '/conversations/s-end'])
    await input.setValue('design notes')
    const link = wrapper.get('[data-testid="chat-result-retained"]')
    expect(link.text()).toContain(catalogText(pages, 'pages.conversation.closedBar.readOnly'))
    expect(link.attributes('href')).toBe('/conversations/retained')
    expect(wrapper.findAll('a')).toHaveLength(1)
    await input.setValue('missing')
    expect(wrapper.get('[role=status]').text()).toBe(catalogText(projects, 'projects.noMatch'))
    await input.setValue('')
    expect(wrapper.findAll('a').map(a => a.attributes('href'))).toEqual(['/conversations/busy'])
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('resolves a cold shared-chat link before mounting either pane', async () => {
    const saved = store.sessions.value
    store.sessions.value = []
    store.loaded.value = false
    let ready!: () => void
    store.refresh.mockImplementationOnce(() => new Promise<void>(resolve => { ready = resolve }))
    const { wrapper, router } = await mountAt('/conversations/review')
    try {
      expect(wrapper.find('[data-testid="pane"]').exists()).toBe(false)
      const main = { ...saved[0]!, spaceId: 'one' }
      const side = { ...main, id: 'review', sourceSessionId: main.id }
      store.sessions.value = [side, main]
      ready()
      await flushPromises()
      expect(router.currentRoute.value.fullPath).toBe('/conversations/s-run?side=review')
      const pane = wrapper.get('[data-testid="pane"]')
      expect(pane.attributes('session-id')).toBe('s-run')
      expect(pane.attributes('side-id')).toBe('review')
    } finally {
      wrapper.unmount()
      store.loaded.value = true
      store.sessions.value = saved
    }
  })

  it('opens the conversation for /conversations/:id', async () => {
    const { wrapper } = await mountAt('/conversations/s-run')
    expect(wrapper.find('[data-testid="pane"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="conversation-list"]').exists()).toBe(false)
  })
})
