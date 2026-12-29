import { test, expect } from '@playwright/test'

for (const theme of ['light', 'dark']) for (const width of [1440, 1024, 768, 390]) {
  test(`artifact browser adapts to its canvas (${theme}, ${width})`, async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', error => errors.push(error.message))
    await page.setViewportSize({ width, height: 900 })
    await page.goto(`/installation.html?view=/artifacts&theme=${theme}`)
    const rows = page.getByTestId('artifact-list-row')
    await expect(rows).toHaveCount(24)
    await expect(page.getByTestId('artifacts-tree-pane')).toHaveCount(0)
    if (width === 1440) {
      await expect(rows.getByTitle('feedback_index.json')).toHaveText('feedback_index.json')
      await expect(page.getByTestId('artifact-preview-identity-bar')).toBeVisible()
      expect((await page.getByTestId('artifacts-preview-pane').boundingBox())!.width).toBeGreaterThan(600)
    } else {
      await expect(page.getByTestId('artifacts-preview-pane')).toHaveCount(0)
      await rows.first().click()
      await expect(page.getByTestId('artifact-preview-identity-bar')).toContainText('release-notes.md')
      await expect(page.getByTestId('artifacts-list-pane')).toHaveCount(0)
      const button = page.getByTestId('artifact-preview-download-raw')
      await expect(button).toBeVisible()
      expect(await button.evaluate(el => { const b = el.getBoundingClientRect(); return el.contains(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)) })).toBe(true)
      await page.getByTestId('artifacts-mobile-back').click()
      await expect(rows).toHaveCount(24)
    }
    await page.getByTestId('artifacts-tree-toggle').click()
    const dialog = page.getByRole('dialog', { name: '筛选来源' })
    await expect(dialog.getByRole('searchbox')).toBeFocused()
    await dialog.getByRole('searchbox').fill('修复回归')
    await expect(dialog.locator('[data-resource-key]')).toHaveCount(1)
    await dialog.locator('[data-resource-key="session:run-2"]').click()
    await expect(page.getByTestId('artifacts-breadcrumb')).toContainText('修复回归测试')
    await expect(rows).toHaveCount(10)
    await expect(page.getByTestId('artifacts-tree-toggle')).toBeFocused()
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false)
    expect(errors).toEqual([])
  })
}

test('source chooser supports Escape, empty search and session sources', async ({ page }) => {
  await page.goto('/installation.html?view=/artifacts')
  const trigger = page.getByTestId('artifacts-tree-toggle')
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: '筛选来源' })
  await dialog.getByRole('searchbox').fill('missing-source')
  await expect(dialog).toContainText('没有匹配的来源')
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await trigger.click()
  await dialog.locator('[data-resource-key="session:session-run"]').click()
  await expect(page.getByTestId('artifact-list-row')).toHaveCount(2)
  await expect(page.getByTestId('artifacts-breadcrumb')).toContainText('检查发布前配置')
  await page.getByTestId('artifacts-crumb-root').click()
  await expect(page.getByTestId('artifact-list-row')).toHaveCount(24)
})

test('search restores files and deletion refreshes counts and preview', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/installation.html?view=/artifacts')
  const search = page.getByRole('searchbox', { name: /搜索文件或会话/ })
  await search.fill('does-not-exist')
  await expect(page.getByTestId('artifact-list-row')).toHaveCount(0)
  await expect(page.getByTestId('artifacts-list-pane')).toContainText('无匹配产物')
  await search.fill('')
  await expect(page.getByTestId('artifact-list-row')).toHaveCount(24)
  await page.getByTestId('artifact-preview-delete').click()
  await page.getByRole('dialog').getByRole('button', { name: '确认删除', exact: true }).click()
  await expect(page.getByTestId('artifacts-total')).toHaveText('23 个文件')
  await expect(page.getByTestId('artifact-list-row')).toHaveCount(23)
  await expect(page.getByTestId('artifact-preview-identity-bar')).toContainText('review.json')
  await expect(page.getByTestId('artifact-preview-mode-toggle')).toHaveCount(0)
  await expect(page.getByTestId('artifact-preview-raw-json')).toHaveText('{"budget":100,"currency":"CNY"}')
})

for (const state of ['empty', 'fail']) test(`artifact ${state} state is distinct`, async ({ page }) => {
  await page.goto(`/installation.html?view=/artifacts&artifacts=${state}`)
  if (state === 'empty') {
    await expect(page.getByTestId('artifacts-empty')).toBeVisible()
    await expect(page.getByTestId('artifact-preview')).toHaveCount(0)
  } else {
    await expect(page.getByTestId('artifacts-load-failed')).toBeVisible()
    await page.getByTestId('artifacts-retry').click()
    await expect(page.getByTestId('artifact-list-row')).toHaveCount(24)
  }
})

test('share and revoke the selected historical revision without following the latest', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  const shares = '/api/conversations/run-1/artifacts/artifact-1/versions/2/shares'
  const writes: string[] = []
  let granted = false
  await page.route('**/api/conversations/*/artifacts/**', async route => {
    const path = new URL(route.request().url()).pathname
    if (route.request().method() === 'GET' && path === shares) {
      await route.fulfill({ json: granted ? ['run-2'] : [] })
      return
    }
    writes.push(`${route.request().method()} ${path}`)
    granted = route.request().method() === 'PUT'
    await route.fulfill({ status: 204 })
  })
  await page.goto('/installation.html?view=/artifacts&artifacts=share')
  const chip = page.getByTestId('artifact-preview-version-chip-btn')
  await expect(chip).toContainText('v3')
  await chip.click()
  await page.getByTestId('artifact-preview-version-option-v2').click()
  await expect(page.getByTestId('artifact-preview')).toContainText('历史稿 v2')
  const launch = page.getByTestId('artifact-share')
  await launch.click()
  const dialog = page.getByRole('dialog', { name: '分享指定版本' })
  await expect(dialog).toContainText('v2')
  await expect(dialog.locator('[data-target="run-1"]')).toHaveCount(0)
  await expect(dialog).toContainText('所选主会话和它的所有侧聊')
  await expect(dialog.locator('[data-target]')).toHaveCount(1)
  await expect(dialog.locator('[data-target="session-run"]')).toHaveCount(0)
  const other = dialog.locator('[data-target="run-2"]')
  await other.getByRole('button', { name: '分享', exact: true }).click()
  await expect(other).toContainText('已分享')
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await launch.click()
  await other.getByRole('button', { name: '撤回分享' }).click()
  await expect(other.getByRole('button', { name: '分享', exact: true })).toBeEnabled()
  expect(writes).toEqual([`PUT ${shares}/run-2`, `DELETE ${shares}/run-2`])
})
