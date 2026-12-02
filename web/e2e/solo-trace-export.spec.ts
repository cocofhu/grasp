import { expect, test, type Page } from '@playwright/test'

const previewURL = '**/api/solo/sessions/s1/diagnostics/preview'
const downloadURL = /\/api\/solo\/sessions\/s1\/diagnostics\?content=/
const zip = Buffer.from('504b0506000000000000000000000000000000000000', 'hex')

async function openTrace(page: Page, query: string) {
  await page.goto(`/sandbox-info.html?${query}`)
  const toggle = page.getByTestId('sandbox-info-toggle')
  await toggle.click()
  const entry = page.getByTestId('sandbox-info-trace-export')
  await expect(entry).toBeHidden()
  await page.getByTestId('sandbox-info-details-toggle').click()
  await entry.click()
  await expect(page.getByTestId('sandbox-info-panel')).toBeHidden()
  const dialog = page.getByRole('dialog', { name: /导出 Trace 日志/ })
  await expect(dialog).toBeVisible()
  return dialog
}

test('Solo trace downloads a typed snapshot by default', async ({ page }) => {
  await page.route(previewURL, route => route.fulfill({ json: { mode: 'live', busy: true, instances: 1, sources: [], gaps: true } }))
  await page.route(downloadURL, async route => {
    expect(new URL(route.request().url()).searchParams.get('content')).toBe('0')
    await route.fulfill({ body: zip, contentType: 'application/zip', headers: { 'Content-Disposition': 'attachment; filename="solo-trace.zip"' } })
  })
  const dialog = await openTrace(page, 'state=busy&theme=light')
  const titleColor = await dialog.getByText('当前会话的全部可用日志').evaluate(el => getComputedStyle(el).color)
  await expect(dialog.getByRole('heading', { name: '导出 Trace 日志' })).toHaveCSS('color', titleColor)
  await expect(dialog).toContainText('Agent 会继续运行')
  await expect(dialog.getByTestId('solo-trace-export-gaps')).toContainText('manifest.json')
  await expect(dialog.getByRole('checkbox')).not.toBeChecked()
  const completed = page.waitForEvent('download')
  await dialog.getByRole('button', { name: '下载 ZIP' }).click()
  expect((await completed).suggestedFilename()).toBe('solo-trace.zip')
  await expect(dialog).toBeHidden()
  await expect(page.getByTestId('sandbox-info-toggle')).toBeFocused()
})

test('Solo trace handles archived preview, cancel and an export conflict', async ({ page }) => {
  await page.route(previewURL, route => route.fulfill({ status: 503, json: { error: 'preview failed' } }))
  await page.route(downloadURL, route => {
    expect(new URL(route.request().url()).searchParams.get('content')).toBe('1')
    return route.fulfill({ status: 429, json: { code: 'diagnostics_busy' } })
  })
  const dialog = await openTrace(page, 'state=paused')
  await expect(dialog).toContainText('已归档的日志')
  await expect(dialog.getByTestId('solo-trace-export-gaps')).toContainText('暂时无法预检')
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: '下载 ZIP' }).click()
  await expect(dialog.getByRole('alert')).toContainText('请稍后重试')
  await expect(dialog.getByRole('button', { name: '重试' })).toBeEnabled()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()

  await page.goto('/sandbox-info.html?readonly=true')
  await page.getByTestId('sandbox-info-toggle').click()
  await page.getByTestId('sandbox-info-details-toggle').click()
  await expect(page.getByTestId('sandbox-info-trace-export')).toHaveCount(0)
})
