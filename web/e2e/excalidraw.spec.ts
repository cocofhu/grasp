import { expect, test } from '@playwright/test'
import { browserEntries } from '../src/plugins/selection.generated'

test.skip(!browserEntries.has('excalidraw'), 'Requires the diagrams product')
test('a diagram saves the editing base and preserves the draft on conflict', async ({ page }) => {
  const saves: any[] = []
  await page.route('**/api/artifacts/art-plan/raw?revision=*', route =>
    route.fulfill({ json: { type: 'excalidraw', version: 2, elements: [], files: {} } }))
  await page.route('**/api/conversations/run-version-e2e/artifacts/excalidraw', route => {
    saves.push(route.request().postDataJSON())
    return saves.length < 2 ? route.fulfill({ json: { artifact_id: 'art-plan', revision: 2 } })
      : route.fulfill({ status: 409, json: { code: 'artifact_revision_conflict' } })
  })
  await page.goto('/artifacts-page-version.html?scenario=external')
  const diagram = page.getByTestId('diagram')
  const draw = async () => {
    await diagram.locator('label:has(input[data-testid="toolbar-rectangle"])').click({ timeout: 15000 })
    const bounds = await diagram.locator('canvas.interactive').boundingBox()
    if (!bounds) throw new Error('missing drawing surface')
    const x = bounds.x + 350 + saves.length * 170
    await page.mouse.move(x, bounds.y + 245)
    await page.mouse.down()
    await page.mouse.move(x + 100, bounds.y + 345, { steps: 10 })
    await page.mouse.up()
    await diagram.getByTestId('diagram-save').click()
  }
  await draw()
  await expect(diagram.locator('[role=status]').first()).toContainText('v2')
  expect(saves[0]).toMatchObject({ name: 'plan.excalidraw', artifact_id: 'art-plan', base_revision: 1, scene: { type: 'excalidraw' } })
  expect(saves[0].scene.elements).toHaveLength(1)
  await draw()
  await expect(diagram.getByRole('alert')).toContainText('草稿')
  expect(saves[1].base_revision).toEqual(2)
  expect(saves[1].scene.elements).toHaveLength(2)
  const download = page.waitForEvent('download')
  await diagram.getByRole('button', { name: '下载草稿' }).click()
  expect((await download).suggestedFilename()).toEqual('plan.excalidraw')
  await page.goto('/artifacts-page-version.html?scenario=external&pinned=1')
  await expect(diagram.locator('[role=status]').first()).toContainText('只读')
  await expect(diagram.getByTestId('diagram-save')).toHaveCount(0)
})
