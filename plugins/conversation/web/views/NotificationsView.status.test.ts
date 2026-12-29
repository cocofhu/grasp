// @vitest-environment happy-dom
import { i18n } from '@/plugins/api/shared/i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { expect, it, vi } from 'vitest'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { loadAppMessages } from '@/test/appMessages'
import SessionNotifications from '../components/shell/SessionNotifications.vue'
import { __resetSessionNotificationsForTests, useSessionNotifications } from '../contracts/useSessionNotifications'
import NotificationsView from './NotificationsView.vue'

it.each([
  ['zh-CN', '会话通知', '已关闭', '异常', '状态未知'],
  ['en', 'Conversation notifications', 'Closed', 'Error', 'Unknown status'],
] as const)('labels notification statuses, raw session states and unknown values consistently in %s', async (language, title, closed, error, unknown) => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/notifications', component: NotificationsView }],
  })
  await router.push('/notifications')
  await loadAppMessages(language)
  const global = { plugins: [i18n, router], stubs: { Icon: true } }
  // Exercise raw session states and unknown input outside the notification API enum.
  const labels = { completed: closed, failed: error, closed, error, other: unknown }
  const items = Object.keys(labels).map(status => ({
    sessionId: status, status, title: status, titleNeutral: true, startedAt: '', finishedApprox: '',
    unread: status === 'error', beforeBaseline: false,
  }))
  vi.stubGlobal('fetch', async (url: string) => {
    if (!url.startsWith('/api/notifications?')) throw new Error('Unexpected URL ' + url)
    return Response.json({ items, page: 1, pageSize: 5, total: 5, allCount: 5, unreadCount: 1, readCount: 4 })
  })
  const auth = useAuth()
  auth.clearUser()
  const page = mount(NotificationsView, { global })
  const bell = mount(SessionNotifications, { global })
  try {
    auth.setUser({ username: 'alice', expiresAt: '2099' })
    await flushPromises()
    await bell.get('[data-testid="session-notifications-bell"]').trigger('click')
    await flushPromises()
    expect(page.get('h1').text()).toBe(title)
    for (const [status, expected] of Object.entries(labels)) {
      const row = '[data-session-id="' + status + '"]'
      expect(page.get(row + ' .notification-status').text()).toBe(expected)
      expect(page.get(row + ' .notification-title').text()).toContain(expected)
      expect(document.querySelector(row + ' [data-testid="session-notifications-status"]')?.textContent?.trim()).toBe(expected)
    }
    expect(page.get('[data-session-id="other"]').attributes('data-status')).toBe('unknown')
    expect(useSessionNotifications().hasUnreadFailed.value).toBe(true)
  } finally {
    bell.unmount()
    page.unmount()
    __resetSessionNotificationsForTests()
    auth.clearUser()
    vi.unstubAllGlobals()
  }
})
