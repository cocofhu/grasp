// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { notification, type SessionEvent } from '@/test/notification'
import type { NotificationListItem } from '@/plugins/api/transport/apiTypes'

const authUser = ref<{ username: string; expiresAt: string } | null>({
  username: 'alice',
  expiresAt: 't',
})
const authReady = ref(true)

const serverItems = ref<NotificationListItem[]>([])

vi.mock('@plugins/conversation/web/contracts/client', () => ({
  api: {
    listNotifications: vi.fn(
      async (opts?: { page?: number; pageSize?: number; filter?: 'all' | 'unread' | 'read'; signal?: AbortSignal }) => {
        const all = serverItems.value.map((x) => ({ ...x }))
        const allCount = all.length
        const unreadCount = all.filter((x) => x.unread).length
        const readCount = allCount - unreadCount
        const filter = opts?.filter ?? 'all'
        let filtered = all
        if (filter === 'unread') filtered = all.filter((x) => x.unread)
        else if (filter === 'read') filtered = all.filter((x) => !x.unread)
        const page = opts?.page ?? 1
        const pageSize = opts?.pageSize ?? 20
        const start = (page - 1) * pageSize
        return {
          items: filtered.slice(start, start + pageSize),
          page,
          pageSize,
          total: filtered.length,
          allCount,
          unreadCount,
          readCount,
        }
      },
    ),
    markNotificationRead: vi.fn(async (sessionId: string) => {
      serverItems.value = serverItems.value.map((x) => (x.sessionId === sessionId ? { ...x, unread: false } : x))
      return { status: 'ok' }
    }),
    markAllNotificationsRead: vi.fn(async () => {
      serverItems.value = serverItems.value.map((x) => ({ ...x, unread: false }))
      return { status: 'ok' }
    }),
  },
}))

vi.mock('@/plugins/api/composables/useAuth', () => ({
  useAuth: () => ({
    user: authUser,
    ready: authReady,
  }),
}))

import { api } from '@plugins/conversation/web/contracts/client'
import {
  __resetSessionNotificationsForTests,
  formatUnreadBadge,
  isBeforeBaseline,
  NOTIFICATION_PAGE_SIZE,
  NOTIFICATION_PANEL_LIMIT,
  useSessionNotifications,
} from './useSessionNotifications'
import type { SessionNotificationItem } from './useSessionNotifications'

function run(partial: Partial<SessionEvent> & Pick<SessionEvent, 'id' | 'status'>): SessionEvent {
  return {
    title: partial.title ?? `Run ${partial.id}`,
    startedAt: partial.startedAt ?? '2026-08-10T12:00:00Z',
    durationSec: partial.durationSec ?? 1,
    ...partial,
  }
}

function item(r: SessionEvent, extra: Partial<SessionNotificationItem> = {}): SessionNotificationItem {
  const n = notification(r)
  return { ...n, unread: true, beforeBaseline: false, ...extra }
}

function seedList(items: SessionNotificationItem[]) {
  serverItems.value = items.map((x) => ({ ...x }))
}

describe('formatUnreadBadge', () => {
  it('hides zero, shows 1–98, caps at 99+', () => {
    expect(formatUnreadBadge(0)).toBe('')
    expect(formatUnreadBadge(1)).toBe('1')
    expect(formatUnreadBadge(98)).toBe('98')
    expect(formatUnreadBadge(99)).toBe('99+')
    expect(formatUnreadBadge(120)).toBe('99+')
  })
})

describe('useSessionNotifications', () => {
  beforeEach(() => {
    localStorage.clear()
    authUser.value = { username: 'alice', expiresAt: 't' }
    authReady.value = true
    seedList([])
    __resetSessionNotificationsForTests()
    vi.mocked(api.listNotifications).mockClear()
    vi.mocked(api.markNotificationRead).mockClear()
    vi.mocked(api.markAllNotificationsRead).mockClear()
  })

  it('signals only unread increases after hydration, sharing the event across chrome remounts', async () => {
    seedList([item(run({ id: 'old', status: 'completed' }))])
    const first = useSessionNotifications()
    await first.refresh({ source: 'mount' })
    expect(first.notificationMotionKey.value).toBe(0)
    await first.refresh({ source: 'sidebar-poll' })
    expect(first.notificationMotionKey.value).toBe(0)

    seedList([item(run({ id: 'new', status: 'failed' })), item(run({ id: 'old', status: 'completed' }))])
    await first.refresh({ source: 'sidebar-poll' })
    expect(first.notificationMotionKey.value).toBe(1)
    const remounted = useSessionNotifications()
    await remounted.refresh({ source: 'mount' })
    expect(remounted.notificationMotionKey.value).toBe(1)
    first.markAllRead()
    await first.refresh({ source: 'sidebar-poll' })
    expect(first.notificationMotionKey.value).toBe(1)
  })

  it('announces a new unread after a local read even when the total returns to its old value', async () => {
    seedList([item(run({ id: 'old', status: 'completed' }))])
    const notifications = useSessionNotifications()
    await notifications.refresh({ source: 'mount' })
    notifications.markRead('old')
    seedList([
      item(run({ id: 'new', status: 'failed' })),
      item(run({ id: 'old', status: 'completed' }), { unread: false }),
    ])
    await notifications.refresh({ source: 'sidebar-poll' })
    expect(notifications.unreadCount.value).toBe(1)
    expect(notifications.notificationMotionKey.value).toBe(1)
  })

  it('merges a burst of new unread counts into one finite bell swing', async () => {
    vi.useFakeTimers()
    try {
      vi.setSystemTime(1000)
      const notifications = useSessionNotifications()
      await notifications.refresh({ source: 'mount' })
      seedList([item(run({ id: 'new-a', status: 'completed' }))])
      await notifications.refresh({ source: 'sidebar-poll' })
      expect(notifications.notificationMotionKey.value).toBe(1)
      vi.setSystemTime(1200)
      seedList([item(run({ id: 'new-b', status: 'completed' })), item(run({ id: 'new-a', status: 'completed' }))])
      await notifications.refresh({ source: 'sidebar-poll' })
      expect(notifications.notificationMotionKey.value).toBe(1)
      vi.setSystemTime(1700)
      notifications.markAllRead()
      seedList([item(run({ id: 'after-read-all', status: 'failed' }))])
      await notifications.refresh({ source: 'sidebar-poll' })
      expect(notifications.notificationMotionKey.value).toBe(2)
    } finally {
      vi.useRealTimers()
    }
  })

  it('hydrates a changed identity without announcing its existing unread history', async () => {
    const notifications = useSessionNotifications()
    await notifications.refresh({ source: 'mount' })
    seedList([item(run({ id: 'bob-history', status: 'completed' }))])
    authUser.value = { username: 'bob', expiresAt: 't' }
    await notifications.refresh({ source: 'auth' })
    expect(notifications.unreadCount.value).toBe(1)
    expect(notifications.notificationMotionKey.value).toBe(0)
  })

  it('loads pool via listNotifications and consumes server unread flags', async () => {
    seedList([
      item(run({ id: 'b', status: 'failed', startedAt: '2026-08-10T13:00:00Z', durationSec: 60 })),
      item(run({ id: 'a', status: 'completed', startedAt: '2026-08-10T12:00:00Z', durationSec: 3600 })),
    ])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(api.listNotifications).toHaveBeenCalled()
    expect(n.pool.value.map((x) => x.sessionId)).toEqual(['b', 'a'])
    expect(n.unreadCount.value).toBe(2)
    expect(n.badgeLabel.value).toBe('2')
    expect(n.hasUnreadFailed.value).toBe(true)
  })

  it('treats pre-enable history as read so badge is not inventory', async () => {
    seedList(
      Array.from({ length: 7 }, (_, i) =>
        item(run({ id: `r${i}`, status: 'completed', startedAt: '2026-08-01T12:00:00Z' }), {
          unread: false,
          beforeBaseline: true,
        }),
      ),
    )
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.poolTotal.value).toBe(7)
    expect(n.unreadCount.value).toBe(0)
    expect(n.badgeLabel.value).toBe('')
    expect(n.listItems.value.every((x) => x.unread === false)).toBe(true)
    expect(n.listItems.value.every((x) => x.beforeBaseline === true)).toBe(true)
    expect(
      isBeforeBaseline(
        { finishedApprox: '2026-08-01T12:00:00Z', startedAt: '2026-08-01T12:00:00Z' },
        new Date().toISOString(),
      ),
    ).toBe(true)
  })

  it('computes unread from GET item flags after baseline', async () => {
    seedList([
      item(run({ id: 'a', status: 'completed' }), { unread: false }),
      item(run({ id: 'b', status: 'completed' })),
    ])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.unreadCount.value).toBe(1)
    expect(n.badgeLabel.value).toBe('1')
    expect(n.hasUnreadFailed.value).toBe(false)
    expect(n.previewItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false)
    expect(n.previewItems.value.find((x) => x.sessionId === 'b')?.unread).toBe(true)
  })

  it('markRead updates only that run and posts to server', async () => {
    seedList([item(run({ id: 'a', status: 'failed' })), item(run({ id: 'b', status: 'completed' }))])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.unreadCount.value).toBe(2)
    n.markRead('a')
    expect(n.unreadCount.value).toBe(1)
    expect(n.hasUnreadFailed.value).toBe(false)
    await vi.waitFor(() => {
      expect(api.markNotificationRead).toHaveBeenCalledWith('a')
      expect(serverItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false)
    })
    expect(n.previewItems.value.find((x) => x.sessionId === 'b')?.unread).toBe(true)
  })

  it('markAllRead clears badge and posts without an id list', async () => {
    seedList([item(run({ id: 'a', status: 'failed' })), item(run({ id: 'b', status: 'completed' }))])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.unreadCount.value).toBe(2)
    n.markAllRead()
    expect(n.unreadCount.value).toBe(0)
    expect(n.badgeLabel.value).toBe('')
    await vi.waitFor(() => {
      expect(api.markAllNotificationsRead).toHaveBeenCalledWith()
      expect(serverItems.value.every((x) => x.unread === false)).toBe(true)
    })
  })

  it('previewItems caps at 5 and remainingCount is T-5', async () => {
    seedList(
      Array.from({ length: 12 }, (_, i) => item(run({ id: `r${i}`, status: i % 2 === 0 ? 'completed' : 'failed' }))),
    )
    const n = useSessionNotifications()
    await n.refresh({ source: 'manual' })
    expect(n.previewItems.value).toHaveLength(NOTIFICATION_PANEL_LIMIT)
    expect(NOTIFICATION_PANEL_LIMIT).toBe(5)
    expect(n.remainingCount.value).toBe(7)
    expect(n.poolTotal.value).toBe(12)
    expect(NOTIFICATION_PAGE_SIZE).toBe(20)
  })

  it('refreshPage loads server-paginated list slice', async () => {
    seedList(Array.from({ length: 25 }, (_, i) => item(run({ id: `r${i}`, status: 'completed' }))))
    const n = useSessionNotifications()
    await n.refreshPage({ page: 2, filter: 'all', source: 'page' })
    expect(n.listItems.value).toHaveLength(5)
    expect(n.listTotal.value).toBe(25)
    expect(n.allCount.value).toBe(25)
  })

  it('marks post-baseline items without beforeBaseline and keeps them unread until read', async () => {
    seedList([
      item(run({ id: 'new', status: 'completed', startedAt: '2026-08-10T12:00:00Z' })),
      item(run({ id: 'old', status: 'completed', startedAt: '2019-06-01T12:00:00Z' }), {
        unread: false,
        beforeBaseline: true,
      }),
    ])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    await n.refreshPage({ page: 1, filter: 'all', source: 'page' })
    const newer = n.listItems.value.find((x) => x.sessionId === 'new')
    const older = n.listItems.value.find((x) => x.sessionId === 'old')
    expect(newer?.beforeBaseline).toBe(false)
    expect(newer?.unread).toBe(true)
    expect(older?.beforeBaseline).toBe(true)
    expect(older?.unread).toBe(false)
    expect(n.unreadCount.value).toBe(1)
    expect(n.listItems.value.map((x) => x.sessionId)).toEqual(expect.arrayContaining(['new', 'old']))
  })

  it('badge is empty when unread is 0', async () => {
    seedList([item(run({ id: 'a', status: 'completed' }))])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    n.markRead('a')
    expect(n.unreadCount.value).toBe(0)
    expect(n.badgeLabel.value).toBe('')
  })

  it('does not use localStorage as unread authority', async () => {
    seedList([item(run({ id: 'read-1', status: 'completed' }), { unread: false })])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.unreadCount.value).toBe(0)
    expect(n.previewItems.value.find((x) => x.sessionId === 'read-1')?.unread).toBe(false)
    localStorage.clear()
    expect(n.unreadCount.value).toBe(0)
  })

  it('does not hydrate before auth; rehydrates on user settle without focus', async () => {
    authReady.value = false
    authUser.value = null
    seedList([
      item(run({ id: 'a', status: 'completed' })),
      item(run({ id: 'b', status: 'failed' })),
      item(run({ id: 'c', status: 'completed' })),
    ])
    vi.mocked(api.listNotifications).mockClear()

    const n = useSessionNotifications()
    n.startPolling()
    expect(n.ensureUsername()).toBe(false)
    expect(n.unreadCount.value).toBe(0)
    expect(n.badgeLabel.value).toBe('')
    expect(api.listNotifications).not.toHaveBeenCalled()

    authUser.value = { username: 'alice', expiresAt: 't' }
    authReady.value = true
    await vi.waitFor(() => {
      expect(n.unreadCount.value).toBe(3)
      expect(n.badgeLabel.value).toBe('3')
    })
    expect(localStorage.length).toBe(0)
    n.stopPolling()
  })

  it('markRead survives module reset + auth rehydrate (page refresh)', async () => {
    seedList([item(run({ id: 'a', status: 'failed' })), item(run({ id: 'b', status: 'completed' }))])
    const n1 = useSessionNotifications()
    await n1.refresh({ source: 'mount' })
    expect(n1.unreadCount.value).toBe(2)
    n1.markRead('a')
    await vi.waitFor(() => expect(serverItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false))
    expect(n1.unreadCount.value).toBe(1)

    __resetSessionNotificationsForTests()
    authReady.value = false
    authUser.value = null

    const n2 = useSessionNotifications()
    n2.startPolling()
    expect(n2.ensureUsername()).toBe(false)
    expect(n2.unreadCount.value).toBe(0)

    authUser.value = { username: 'alice', expiresAt: 't' }
    authReady.value = true
    await vi.waitFor(() => {
      expect(n2.unreadCount.value).toBe(1)
      expect(n2.badgeLabel.value).toBe('1')
    })
    expect(n2.previewItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false)
    expect(n2.previewItems.value.find((x) => x.sessionId === 'b')?.unread).toBe(true)
    n2.stopPolling()
  })

  it('markAllRead survives logout and same-account re-login', async () => {
    seedList([item(run({ id: 'a', status: 'failed' })), item(run({ id: 'b', status: 'completed' }))])
    const n1 = useSessionNotifications()
    await n1.refresh({ source: 'mount' })
    expect(n1.unreadCount.value).toBe(2)
    n1.markAllRead()
    await vi.waitFor(() => expect(serverItems.value.every((x) => x.unread === false)).toBe(true))
    expect(n1.unreadCount.value).toBe(0)

    authUser.value = null
    authReady.value = true
    __resetSessionNotificationsForTests()

    const n2 = useSessionNotifications()
    n2.startPolling()
    await vi.waitFor(() => {
      expect(n2.ensureUsername()).toBe(true)
    })
    authUser.value = { username: 'alice', expiresAt: 't' }
    await vi.waitFor(() => {
      expect(n2.unreadCount.value).toBe(0)
      expect(n2.badgeLabel.value).toBe('')
    })
    expect(serverItems.value.every((x) => x.unread === false)).toBe(true)
    n2.stopPolling()
  })

  it('markRead before auth settle does not call server or stamp anonymous prefs', async () => {
    authReady.value = false
    authUser.value = null

    const n = useSessionNotifications()
    n.markRead('ghost')
    expect(api.markNotificationRead).not.toHaveBeenCalled()
    expect(localStorage.length).toBe(0)
  })

  it('markAllRead before auth settle does not call server or stamp anonymous prefs', async () => {
    authReady.value = false
    authUser.value = null

    const n = useSessionNotifications()
    n.markAllRead()
    expect(api.markAllNotificationsRead).not.toHaveBeenCalled()
    expect(localStorage.length).toBe(0)
  })

  it('new terminal events after markAllRead still count as unread', async () => {
    seedList([item(run({ id: 'a', status: 'completed' }))])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(n.unreadCount.value).toBe(1)
    n.markAllRead()
    await vi.waitFor(() => expect(serverItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false))
    expect(n.unreadCount.value).toBe(0)

    seedList([
      item(run({ id: 'new', status: 'failed', startedAt: '2026-08-10T14:00:00Z' })),
      item(run({ id: 'a', status: 'completed' }), { unread: false }),
    ])
    await n.refresh({ source: 'manual' })
    expect(n.unreadCount.value).toBe(1)
    expect(n.previewItems.value.find((x) => x.sessionId === 'new')?.unread).toBe(true)
    expect(n.previewItems.value.find((x) => x.sessionId === 'a')?.unread).toBe(false)
  })

  it('empty pool refresh does not POST mark-all', async () => {
    seedList([])
    const n = useSessionNotifications()
    await n.refresh({ source: 'mount' })
    expect(api.markNotificationRead).not.toHaveBeenCalled()
    expect(api.markAllNotificationsRead).not.toHaveBeenCalled()
    __resetSessionNotificationsForTests()
    await n.refresh({ source: 'manual' })
    expect(api.markAllNotificationsRead).not.toHaveBeenCalled()
    expect(n.poolTotal.value).toBe(0)
  })
})
