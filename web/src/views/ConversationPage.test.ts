// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'
import projects from '@/locales/zh-CN/projects.json'
import shell from '@/locales/zh-CN/shell.json'
import common from '@/locales/zh-CN/common.json'
import SidebarChatSearch from '@/components/projects/SidebarChatSearch.vue'

const store = vi.hoisted(() => {
  // eslint-disable-next-line @typescript-eslint/no-require-imports -- vi.hoisted runs before ESM imports
  const { ref } = require('vue') as typeof import('vue')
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
    sessions: ref(sessions),
    maxSandboxes: ref(15),
    usedSandboxes: ref(4),
    refresh: vi.fn(async () => {}),
  }
})

vi.mock('@/lib/conversation/useConversations', async () => {
  const actual = await vi.importActual<typeof import('@/lib/conversation/useConversations')>('@/lib/conversation/useConversations')
  return { ...actual, useConversations: () => store }
})
vi.mock('@/components/conversation/ConversationPane.vue', () => ({ default: { template: '<div data-testid="pane" />' } }))

import ConversationPage from './ConversationPage.vue'

async function mountAt(path: string, filter?: 'search' | 'running') {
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
  const wrapper = filter
    ? mount(SidebarChatSearch, { props: { running: filter === 'running' }, global })
    : mount(ConversationPage, { global })
  await flushPromises()
  return { router, wrapper }
}

describe('ConversationPage', () => {
  it('limits the running shortcut to active work and accepts searches for other sessions', async () => {
    const { wrapper } = await mountAt('/dashboard', 'running')
    expect(wrapper.findAll('a').map(a => a.attributes('href'))).toEqual(['/conversations/busy'])
    await wrapper.get('input[type="search"]').setValue('Reviewer')
    expect(wrapper.get('a').attributes('href')).toBe('/conversations/idle')
    await wrapper.get('input[type="search"]').setValue('website')
    expect(wrapper.get('a').attributes('href')).toBe('/conversations/busy')
    wrapper.unmount()
  })

  it('keeps closed and read-only chats reachable without repeating the project tree', async () => {
    const { wrapper } = await mountAt('/dashboard', 'search')
    expect(wrapper.findAll('a').map(a => a.attributes('href'))).toEqual(['/conversations/s-run','/conversations/retained','/conversations/s-end','/conversations/busy','/conversations/idle'])
    const input = wrapper.get('input[type="search"]')
    await input.setValue('design notes')
    const link = wrapper.get('[data-testid="chat-result-retained"]')
    expect(link.text()).toContain(pages.pages.conversation.closedBar.readOnly)
    expect(link.attributes('href')).toBe('/conversations/retained')
    expect(wrapper.findAll('a')).toHaveLength(1)
    await input.setValue('missing')
    expect(wrapper.get('[role=status]').text()).toBe(projects.projects.noMatch)
    await input.trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('opens the conversation for /conversations/:id', async () => {
    const { wrapper } = await mountAt('/conversations/s-run')
    expect(wrapper.find('[data-testid="pane"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="conversation-list"]').exists()).toBe(false)
  })
})
