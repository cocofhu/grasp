import { test, expect } from '@playwright/test'
import { fileURLToPath } from 'node:url'

test('an inline artifact opens its pinned image in a dialog without leaving the conversation', async ({ page }) => {
  await page.route('**/api/artifacts/art-image/raw?revision=3', route => route.fulfill({
    path: fileURLToPath(new URL('../../docs/media/yume-mark.png', import.meta.url)), contentType: 'image/png',
  }))
  await page.goto('/reference-drag.html')
  const link = page.getByRole('link', { name: '原始三视图.png' })
  await link.click()
  const dialog = page.getByRole('dialog', { name: '原始三视图.png' })
  await expect(dialog).toBeVisible()
  const image = dialog.getByRole('img', { name: '原始三视图.png' })
  await expect(image).toBeVisible()
  await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)
  await expect(dialog.getByTestId('artifact-file-download')).toHaveAttribute('href', /art-image\/download\?revision=3$/)
  expect(page.context().pages()).toHaveLength(1)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(link).toBeFocused()
})

test.describe('Artifact preview on a narrow touchscreen', () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true })

  test('a long filename leaves the close button visible and tappable', async ({ page }) => {
    const name = 'screenshot_2026-12-12_224815_release_preview_final_v1.png'
    await page.route('**/api/artifacts/art-long/raw?revision=1', route => route.fulfill({
      path: fileURLToPath(new URL('../../docs/media/yume-mark.png', import.meta.url)), contentType: 'image/png',
    }))
    await page.goto('/reference-drag.html')
    await page.getByRole('link', { name }).tap()
    const dialog = page.getByRole('dialog', { name })
    await expect(dialog).toBeVisible()
    const close = dialog.getByRole('button', { name: 'Close' })
    await expect(close).toBeInViewport({ ratio: 1 })
    await close.tap()
    await expect(dialog).toHaveCount(0)
  })
})

test.describe('Drag a session or an artifact into a composer', () => {
  test('dropped references land in the text and send with the artifact revision', async ({ page }) => {
    await page.goto('/reference-drag.html')
    const sources = page.getByTestId('drag-sources')
    const artifact = sources.getByTestId('artifact-file-chip')
    const session = sources.getByTestId('conversation-reference-chip')
    const input = page.getByTestId('clarify-input')
    await expect(input).toBeVisible()

    await input.fill('对比一下 ')
    await artifact.dragTo(input)
    await expect(input).toHaveValue('对比一下 @design.md ')
    await session.dragTo(input)
    await expect(input).toHaveValue('对比一下 @design.md @登录重构 ')
    await expect(page.locator('[data-testid="clarify-hot-actions"] [data-testid="conversation-reference-chip"]')).toHaveCount(2)
    await expect(page.getByTestId('attachment-drop-hint')).toHaveCount(0)

    await session.dragTo(input)
    await expect(page.getByTestId('attachment-drop-notice')).toHaveText('已经引用过了')
    await expect(input).toHaveValue('对比一下 @design.md @登录重构 ')

    await page.getByTestId('clarify-send-icon').click()
    const sent = page.getByTestId('reference-drag-last-sent')
    await expect(sent).toContainText('"text":"对比一下 @design.md @登录重构"')
    expect(JSON.parse(await sent.innerText()).references).toEqual([
      { kind: 'artifact', target: 'art-1', revision: 2 },
      { kind: 'conversation', target: 'sess-other' },
    ])
  })

  test('the drop hint appears while a reference is over the composer', async ({ page }) => {
    await page.goto('/reference-drag.html')
    const zone = page.getByTestId('clarify-hot-actions')
    await page.getByTestId('artifact-file-chip').hover()
    await page.mouse.down()
    const box = (await zone.boundingBox())!
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 8 })
    await expect(zone.getByTestId('attachment-drop-hint')).toHaveAttribute('data-kind', 'reference')
    await expect(zone.getByTestId('attachment-drop-hint')).toContainText('松开以引用')
    await page.mouse.up()
    await expect(zone.getByTestId('attachment-drop-hint')).toHaveCount(0)
  })
})
