import { test, expect } from '@playwright/test'

test.describe('Drag a session or an artifact into a composer', () => {
  test('dropped references land in the text and send with the artifact revision', async ({ page }) => {
    await page.goto('/reference-drag.html')
    const sources = page.getByTestId('drag-sources')
    const artifact = sources.getByTestId('artifact-file-chip')
    const session = sources.getByTestId('solo-reference-chip')
    const input = page.getByTestId('clarify-input')
    await expect(input).toBeVisible()

    await input.fill('对比一下 ')
    await artifact.dragTo(input)
    await expect(input).toHaveValue('对比一下 @design.md ')
    await session.dragTo(input)
    await expect(input).toHaveValue('对比一下 @design.md @登录重构 ')
    await expect(page.locator('[data-testid="clarify-hot-actions"] [data-testid="solo-reference-chip"]')).toHaveCount(2)
    await expect(page.getByTestId('attachment-drop-hint')).toHaveCount(0)

    await session.dragTo(input)
    await expect(page.getByTestId('attachment-drop-notice')).toHaveText('已经引用过了')
    await expect(input).toHaveValue('对比一下 @design.md @登录重构 ')

    await page.getByTestId('clarify-send-icon').click()
    const sent = page.getByTestId('reference-drag-last-sent')
    await expect(sent).toContainText('"text":"对比一下 @design.md @登录重构"')
    expect(JSON.parse(await sent.innerText()).references).toEqual([
      { kind: 'artifact', target: 'art-1', revision: 2 },
      { kind: 'solo', target: 'sess-other' },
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
