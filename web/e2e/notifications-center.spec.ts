import { expect, test, type Page } from '@playwright/test'
import { notification } from '../src/test/notification'
import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'

async function openNotifications(page: Page, count: number) {
  await mockInstallationApi(page)
  const items = Array.from({ length: count }, (_, index) => ({
    ...notification({ id: 's' + index, title: 'Conversation ' + index, status: index % 2 ? 'failed' : 'completed' }),
    unread: index !== 2,
    beforeBaseline: index === 2,
  }))
  await routeApi(page, '**/api/notifications**', route => {
    const url = new URL(route.request().url())
    const query = url.searchParams
    if (route.request().method() === 'POST') {
      const all = url.pathname.endsWith('read-all')
      for (const item of items) {
        if (all || route.request().postDataJSON()?.sessionId === item.sessionId) item.unread = false
      }
      return route.fulfill({ json: { status: 'ok' } })
    }
    const filter = query.get('filter')
    const filtered = items.filter(item => !filter || filter === 'all' || item.unread === (filter === 'unread'))
    const page = Number(query.get('page')) || 1
    const pageSize = Number(query.get('pageSize')) || 20
    const unreadCount = items.filter(item => item.unread).length
    return route.fulfill({ json: {
      page, pageSize, unreadCount, allCount: count, readCount: count - unreadCount, total: filtered.length,
      items: filtered.slice((page - 1) * pageSize, page * pageSize),
    } })
  })
  await page.goto('/installation-config.html?view=/notifications')
  await expect(page.getByTestId('notifications-page')).toBeVisible({ timeout: 15_000 })
}

test('the empty notification center disables mark all and shows no badge', async ({ page }) => {
  await openNotifications(page, 0)
  await expect(page.getByTestId('notifications-mark-all')).toBeDisabled()
  await page.getByTestId('session-notifications-bell').click()
  await expect(page.getByTestId('session-notifications-panel')).toBeVisible()
  await expect(page.getByTestId('session-notifications-badge')).toHaveCount(0)
})

test('the preview is capped and marking all applies to the whole list after a reload', async ({ page }) => {
  await openNotifications(page, 22)
  const rows = page.getByTestId('notifications-item')
  await expect(rows).toHaveCount(20)
  await expect(page.getByTestId('notifications-pagination')).toBeVisible()
  await expect(page.getByTestId('notifications-before-baseline')).toHaveCount(1)
  await page.getByTestId('session-notifications-bell').click()
  await expect(page.getByTestId('session-notifications-item')).toHaveCount(5)
  await page.keyboard.press('Escape')
  await page.getByTestId('notifications-filter-read').click()
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toHaveAttribute('data-session-id', 's2')
  const posted = page.waitForResponse('**/api/notifications/read-all')
  await page.getByTestId('notifications-mark-all').click()
  await posted
  await expect(rows).toHaveCount(20)
  await expect(page.getByTestId('notifications-filter-read')).toContainText('22')
  await page.reload()
  await expect(rows).toHaveCount(20)
  await expect(page.getByTestId('session-notifications-badge')).toHaveCount(0)
  await page.getByTestId('notifications-filter-unread').click()
  await expect(rows).toHaveCount(0)
})

for (const status of ['failed', 'completed']) {
  test(`opening a ${status} notification marks just that conversation read`, async ({ page }) => {
    await openNotifications(page, 3)
    const item = page.getByTestId('notifications-item').and(page.locator(`[data-status="${status}"]`)).first()
    await expect(item).toHaveAttribute('data-unread', 'true')
    await expect(item.locator('.notification-status')).toHaveText(status === 'completed' ? '已关闭' : '异常')
    const posted = page.waitForRequest('**/api/notifications/read')
    await item.click()
    expect((await posted).postDataJSON()).toEqual({ sessionId: status === 'completed' ? 's0' : 's1' })
    await expect(page.getByTestId('notifications-page')).toHaveCount(0)
  })
}
