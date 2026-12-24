import { formatUnreadBadge } from '@/plugins/api/shared/format'
export { formatUnreadBadge } from '@/plugins/api/shared/format'
import { useI18n } from 'vue-i18n'
import { computed, effectScope, ref, shallowReactive, watch } from 'vue'
import { api } from '@plugins/conversation/web/contracts/client'
import type { NotificationListItem, NotificationListResponse } from '@/plugins/api/transport/apiTypes'
import type { NotificationReadFilter } from '../api/notificationsClient'
import { runWithTimeout } from '@/plugins/api/shared/loadingRequest'
import { useAuth } from '@/plugins/api/composables/useAuth'

/** Notifications page default page size (matches server). */
export const NOTIFICATION_PAGE_SIZE = 20
/** Dropdown preview hard limit (5 per clarified requirement / Demo). */
export const NOTIFICATION_PANEL_LIMIT = 5
const NOTIFICATION_POLL_MS = 15_000

export type SessionNotification = Omit<NotificationListItem, 'unread' | 'beforeBaseline'>
export type SessionNotificationItem = NotificationListItem

type NotificationRefreshSource = 'mount' | 'sidebar-poll' | 'visibility' | 'focus' | 'manual' | 'auth' | 'page'

/** True when terminal time is at/before enable baseline (history, not unread). */
export function isBeforeBaseline(
  n: Pick<SessionNotification, 'finishedApprox' | 'startedAt'>,
  baselineIso: string,
): boolean {
  if (!baselineIso) return false
  const finished = n.finishedApprox || n.startedAt
  if (!finished) return false
  const ft = Date.parse(finished)
  const bt = Date.parse(baselineIso)
  if (Number.isNaN(ft) || Number.isNaN(bt)) return false
  return ft <= bt
}

/** Older servers sent the session state directly. Unrecognized states carry no success signal. */
export function notificationStatus(status: unknown) {
  if (status === 'completed' || status === 'closed') return 'completed'
  if (status === 'failed' || status === 'error') return 'failed'
  return 'unknown'
}

export function useNotificationLabels() {
  const { t } = useI18n()
  const statusLabel = (status: string) => t(`shell.notifications.status.${notificationStatus(status)}`)
  const statusIcon = (status: string) => ({ completed: 'lock', failed: 'alert', unknown: 'help' })[notificationStatus(status)]
  function itemTitle(item: NotificationListItem) {
    return item.titleNeutral
      ? t('shell.notifications.neutralTitle', { name: item.sessionId, status: statusLabel(item.status) })
      : item.title
  }
  return { statusLabel, statusIcon, itemTitle }
}

const previewRows = ref<SessionNotificationItem[]>([])
const pageRows = ref<SessionNotificationItem[]>([])
const pageTotal = ref(0)
const pageNumber = ref(1)
const pageFilter = ref<NotificationReadFilter>('all')
const allCount = ref(0)
const serverUnreadCount = ref(0)
const serverReadCount = ref(0)
const notificationMotionKey = ref(0)
const lastRefreshSource = ref<NotificationRefreshSource | null>(null)
const lastPeekAt = ref(0)
const writeError = ref<string | null>(null)
let unreadCountHydrated = false
let lastNotificationMotionAt = Number.NEGATIVE_INFINITY
let username = ''
let pollTimer: number | undefined
let polling: ReturnType<typeof effectScope> | undefined
let sequence = 0
let countsSequence = 0
let pageActive = false

// Keep the server snapshot intact until a read marker is acknowledged. A failed
// write drops its own optimistic change without undoing other concurrent writes.
const ALL = ''
const writes = shallowReactive(new Map<string, Promise<void>>())
const pendingCount = computed(() => writes.has(ALL)
  ? serverUnreadCount.value : Math.min(serverUnreadCount.value, writes.size))
const unreadCount = computed(() => serverUnreadCount.value - pendingCount.value)
const readCount = computed(() => serverReadCount.value + pendingCount.value)
const badgeLabel = computed(() => formatUnreadBadge(unreadCount.value))
const remainingCount = computed(() => Math.max(allCount.value - NOTIFICATION_PANEL_LIMIT, 0))

function withReadMarkers(items: SessionNotificationItem[]) {
  if (!writes.size) return items
  return items.map(item => item.unread && (writes.has(ALL) || writes.has(item.sessionId))
    ? { ...item, unread: false } : item)
}

const previewPool = computed(() => withReadMarkers(previewRows.value))
const previewItems = computed(() => previewPool.value.slice(0, NOTIFICATION_PANEL_LIMIT))
const hasUnreadFailed = computed(() => previewItems.value.some(item =>
  item.unread && notificationStatus(item.status) === 'failed'))
const listItems = computed(() => {
  const rows = withReadMarkers(pageRows.value)
  return pageFilter.value === 'unread' ? rows.filter(item => item.unread) : rows
})
const listTotal = computed(() => {
  if (pageFilter.value !== 'unread') return pageTotal.value
  return writes.has(ALL) ? 0 : Math.max(0, pageTotal.value - pendingCount.value)
})

function applyCounts(data: NotificationListResponse, order: number) {
  // Page and bell requests can finish out of order, but share one badge.
  if (order < countsSequence) return
  countsSequence = order
  if (unreadCountHydrated && data.unreadCount > serverUnreadCount.value) {
    const now = Date.now()
    if (now - lastNotificationMotionAt >= 650) {
      notificationMotionKey.value++
      lastNotificationMotionAt = now
    }
  }
  unreadCountHydrated = true
  serverUnreadCount.value = data.unreadCount
  allCount.value = data.allCount
  serverReadCount.value = data.readCount
}

type Query = { page: number; pageSize: number; filter: NotificationReadFilter }

/** The bell and page each cancel superseded queries and deduplicate identical requests. */
function notificationRequests() {
  const loading = ref(false)
  const error = ref<string | null>(null)
  let active: { key: string; controller: AbortController; promise: Promise<void> } | undefined

  function cancel() {
    active?.controller.abort()
    active = undefined
    loading.value = false
    error.value = null
  }

  function load(query: Query, source: NotificationRefreshSource, apply: (data: NotificationListResponse) => void) {
    const key = JSON.stringify(query)
    if (active?.key === key) return active.promise
    cancel()
    const controller = new AbortController()
    const order = ++sequence
    loading.value = true
    async function request() {
      if (writes.size) await Promise.all(writes.values())
      if (controller.signal.aborted || !ensureUsername() || !username) return
      const result = await runWithTimeout(signal => api.listNotifications({ ...query, signal }), { signal: controller.signal })
      if (!ensureUsername() || controller.signal.aborted) return
      if (result.status === 'error') {
        error.value = String(result.error)
      } else if (result.value) {
        apply(result.value)
        applyCounts(result.value, order)
        lastRefreshSource.value = source
        lastPeekAt.value = Date.now()
      }
    }
    const promise = request().finally(() => {
      if (active?.controller !== controller) return
      active = undefined
      loading.value = false
    })
    active = { key, controller, promise }
    return promise
  }
  return { loading, error, load, cancel }
}

const preview = notificationRequests()
const pageRequests = notificationRequests()
const error = computed(() => writeError.value ?? pageRequests.error.value ?? preview.error.value)

function clearInbox() {
  preview.cancel()
  pageRequests.cancel()
  writes.clear()
  previewRows.value = []
  pageRows.value = []
  pageTotal.value = 0
  pageNumber.value = 1
  pageFilter.value = 'all'
  allCount.value = 0
  serverUnreadCount.value = 0
  serverReadCount.value = 0
  unreadCountHydrated = false
  lastNotificationMotionAt = Number.NEGATIVE_INFINITY
  notificationMotionKey.value = 0
  writeError.value = null
  lastRefreshSource.value = null
  lastPeekAt.value = 0
  pageActive = false
}

/** Never send an inbox request while the session probe is pending or after logout. */
function ensureUsername(): boolean {
  const { user, ready } = useAuth()
  const name = ready.value ? user.value?.username.trim() ?? '' : ''
  if (name !== username) {
    clearInbox()
    username = name
  }
  return ready.value
}

function refreshPreview(source: NotificationRefreshSource) {
  return preview.load({ page: 1, pageSize: NOTIFICATION_PANEL_LIMIT, filter: 'all' }, source,
    data => { previewRows.value = data.items })
}

async function refresh(opts?: { source?: NotificationRefreshSource }) {
  if (!ensureUsername() || !username) return
  const source = opts?.source ?? 'manual'
  if (!pageActive) return refreshPreview(source)
  // Another window can change which conversations are unread without changing
  // the count. Refresh the visible slice even when the badge stays the same.
  if (pageNumber.value === 1 && pageFilter.value === 'all') return refreshPage({ source })
  await Promise.all([refreshPreview(source), refreshPage({ source })])
}

async function refreshPage(opts?: { page?: number; filter?: NotificationReadFilter; source?: NotificationRefreshSource }) {
  if (!ensureUsername() || !username) return
  const page = opts?.page ?? pageNumber.value
  const filter = opts?.filter ?? pageFilter.value
  if (page !== pageNumber.value || filter !== pageFilter.value) pageRows.value = []
  if (filter !== pageFilter.value) pageTotal.value = 0
  pageActive = true
  pageNumber.value = page
  pageFilter.value = filter
  return pageRequests.load({ page, pageSize: NOTIFICATION_PAGE_SIZE, filter }, opts?.source ?? 'page', data => {
    pageRows.value = data.items
    pageTotal.value = data.total
    if (page === 1 && filter === 'all') {
      // One server snapshot supplies both the first page and the bell.
      preview.cancel()
      previewRows.value = data.items.slice(0, NOTIFICATION_PANEL_LIMIT)
    }
  })
}

function leavePage() {
  pageActive = false
  pageRequests.cancel()
}

function acknowledge(id: string) {
  const mark = (row: SessionNotificationItem) => row.unread && (id === ALL || row.sessionId === id)
    ? { ...row, unread: false } : row
  previewRows.value = previewRows.value.map(mark)
  pageRows.value = pageRows.value.map(mark)
  const count = id === ALL ? serverUnreadCount.value : Math.min(1, serverUnreadCount.value)
  serverUnreadCount.value -= count
  serverReadCount.value += count
  if (pageFilter.value === 'unread') {
    pageRows.value = pageRows.value.filter(item => item.unread)
    pageTotal.value = id === ALL ? 0 : Math.max(0, pageTotal.value - count)
  }
}

function saveRead(id: string) {
  if (writes.has(ALL) || writes.has(id)) return
  writeError.value = null
  const write = runWithTimeout(signal => id === ALL
    ? api.markAllNotificationsRead(signal)
    : api.markNotificationRead(id, signal)
  ).then(result => {
    if (!ensureUsername() || writes.get(id) !== write) return
    writes.delete(id)
    if (result.status === 'success') {
      if (id === ALL) writes.clear()
      acknowledge(id)
    } else {
      writeError.value = String(result.error)
    }
  })
  writes.set(id, write)

  // A GET started before the mutation cannot safely restore the previous flags.
  // Reissue it after the write, or refill a filtered page whose membership changed.
  if (pageActive || preview.loading.value) {
    // An idempotent write from an old page might not reduce the count. Keep
    // this reconciliation alive when clicking a row navigates away.
    preview.cancel()
    void refreshPreview('manual')
  }
  if (pageActive && (pageRequests.loading.value || pageFilter.value !== 'all')) {
    pageRequests.cancel()
    void refreshPage()
  }
  return write
}

function markRead(sessionId: string) {
  if (!sessionId || !ensureUsername() || !username) return
  const matches = (row: SessionNotificationItem) => row.sessionId === sessionId && row.unread
  if (previewRows.value.some(matches) || (pageActive && pageRows.value.some(matches))) return saveRead(sessionId)
}

function markAllRead() {
  if (!ensureUsername() || !username || !unreadCount.value) return
  return saveRead(ALL)
}

function onVisibility() {
  if (document.visibilityState === 'visible') void refresh({ source: 'visibility' })
}

function onFocus() {
  void refresh({ source: 'focus' })
}

function startPolling() {
  if (polling || typeof window === 'undefined') return
  // The desktop and mobile shells may overlap. Bind auth to the polling lifetime.
  polling = effectScope(true)
  polling.run(() => {
    const { user, ready } = useAuth()
    watch(() => ready.value ? user.value?.username : undefined, () => {
      void refresh({ source: 'auth' })
    }, { flush: 'sync' })
  })
  void refresh({ source: 'mount' })
  pollTimer = window.setInterval(() => { void refresh({ source: 'sidebar-poll' }) }, NOTIFICATION_POLL_MS)
  document.addEventListener('visibilitychange', onVisibility)
  window.addEventListener('focus', onFocus)
}

function stopPolling() {
  polling?.stop()
  polling = undefined
  if (pollTimer != null) {
    window.clearInterval(pollTimer)
    pollTimer = undefined
    document.removeEventListener('visibilitychange', onVisibility)
    window.removeEventListener('focus', onFocus)
  }
  preview.cancel()
}

/** Test helper: reset module singleton state. */
export function __resetSessionNotificationsForTests() {
  stopPolling()
  clearInbox()
  username = ''
}

export function useSessionNotifications() {
  return {
    pool: previewPool,
    poolTotal: allCount,
    previewItems,
    listItems,
    listTotal,
    remainingCount,
    unreadCount,
    notificationMotionKey,
    allCount,
    readCount,
    hasUnreadFailed,
    badgeLabel,
    error,
    previewError: preview.error,
    pageError: pageRequests.error,
    writeError,
    loading: preview.loading,
    pageLoading: pageRequests.loading,
    lastRefreshSource,
    lastPeekAt,
    markRead,
    markAllRead,
    refresh,
    refreshPage,
    leavePage,
    startPolling,
    stopPolling,
    ensureUsername,
  }
}
