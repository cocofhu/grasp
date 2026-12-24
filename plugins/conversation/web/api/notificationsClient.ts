import { req } from '@/plugins/api/transport/httpCore'
import type { NotificationListResponse } from '@/plugins/api/transport/apiTypes'
import type { components, operations } from '@/plugins/api/schemas'

export type NotificationReadFilter = NonNullable<operations['listNotifications']['parameters']['query']>['filter'] & string

type MarkNotificationReadInput = components['schemas']['MarkNotificationReadInput']
type NotificationMarkResult = components['schemas']['NotificationMarkResult']

export const notificationsClient = {
  listNotifications: (opts?: {
    signal?: AbortSignal
    page?: number
    pageSize?: number
    filter?: NotificationReadFilter
  }) => {
    const params = new URLSearchParams()
    if (opts?.page != null && opts.page > 0) params.set('page', String(opts.page))
    if (opts?.pageSize != null && opts.pageSize > 0) params.set('pageSize', String(opts.pageSize))
    if (opts?.filter) params.set('filter', opts.filter)
    const qs = params.toString()
    return req<NotificationListResponse>(
      `/notifications${qs ? `?${qs}` : ''}`,
      opts?.signal ? { signal: opts.signal } : undefined,
    )
  },
  markNotificationRead: (sessionId: string, signal?: AbortSignal) =>
    req<NotificationMarkResult>('/notifications/read', {
      method: 'POST',
      signal,
      body: JSON.stringify({ sessionId } satisfies MarkNotificationReadInput),
    }),
  markAllNotificationsRead: (signal?: AbortSignal) =>
    req<NotificationMarkResult>('/notifications/read-all', {
      method: 'POST',
      signal,
    }),
}
