import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { expect, test, type Page } from '@playwright/test'
import { browserEntries } from '../src/plugins/selection.generated'

test.skip(!browserEntries.has('excalidraw'), 'Requires the diagrams product')
const scene = { type: 'excalidraw', version: 2, elements: [], files: {} }

async function drawRectangle(page: Page, offset = 0) {
  const diagram = page.getByTestId('diagram')
  await diagram.locator('label:has(input[data-testid="toolbar-rectangle"])').click({ timeout: 15000 })
  const bounds = await diagram.locator('canvas.interactive').boundingBox()
  if (!bounds) throw new Error('missing drawing surface')
  const x = bounds.x + 350 + offset * 170
  await page.mouse.move(x, bounds.y + 245)
  await page.mouse.down()
  await page.mouse.move(x + 100, bounds.y + 345, { steps: 10 })
  await page.mouse.up()
}

test('a diagram saves the editing base and preserves the draft on conflict', async ({ page }) => {
  const saves: any[] = []
  await page.route('**/api/artifacts/art-plan/raw?revision=*', route =>
    route.fulfill({ json: scene }))
  await page.route('**/api/conversations/run-version-e2e/artifacts/excalidraw', route => {
    saves.push(route.request().postDataJSON())
    return saves.length < 2 ? route.fulfill({ json: { artifact_id: 'art-plan', revision: 2 } })
      : route.fulfill({ status: 409, json: { code: 'artifact_revision_conflict' } })
  })
  await page.goto('/artifacts-page-version.html?scenario=external')
  const diagram = page.getByTestId('diagram')
  const draw = async () => {
    await drawRectangle(page, saves.length)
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

test('browsing an older version keeps the actual unsaved drawing', async ({ page }) => {
  await page.route('**/api/artifacts/art-plan/raw?revision=*', route => route.fulfill({ json: scene }))
  await page.goto('/artifacts-page-version.html?scenario=external&history=1')
  const diagram = page.getByTestId('diagram')
  await drawRectangle(page)
  const select = async (revision: number) => {
    await page.getByTestId('artifact-preview-version-chip-btn').click()
    await page.getByTestId('artifact-preview-version-option-v' + revision).click()
  }
  await expect(diagram.getByTestId('diagram-save')).toBeEnabled()
  await select(1)
  await expect(diagram.locator('[role=status]').first()).toContainText('只读')
  await expect(diagram.getByTestId('diagram-save')).toHaveCount(0)
  await select(2)
  await expect(diagram.getByTestId('diagram-save')).toBeEnabled()
  const download = page.waitForEvent('download')
  await diagram.getByRole('button', { name: '下载草稿' }).click()
  const draft = JSON.parse(await readFile(await (await download).path(), 'utf8'))
  expect(draft.elements).toMatchObject([{ type: 'rectangle' }])
})

test('the embedded drawer opens the diagram using its own grant without a main session', async ({ page }) => {
  const entry = fileURLToPath(new URL('../src/main.ts', import.meta.url))
  await page.route('**/embed/sessions/e2e-local/artifacts', route => route.fulfill({
    contentType: 'text/html', body: `<div id="app"></div><script type="module" src="/@fs${entry}"></script>`,
  }))
  await page.route('**/embed-api/session', route => route.fulfill({
    json: { kind: 'conversation', token: 'fixture', sessionId: 'e2e-local', expiresAt: '2099-01-01T00:00:00Z' },
  }))
  let reads = 0
  let mainReads = 0
  await page.route(url => url.pathname.startsWith('/api/artifacts/') || url.pathname.includes('/api/conversations/e2e-local/artifacts'), route => {
    mainReads++
    return route.fulfill({ status: 401, json: {} })
  })
  await page.route('**/embed-api/conversations/e2e-local/artifacts*', route => {
    expect(route.request().headers().authorization).toBe('Bearer fixture')
    const query = new URL(route.request().url()).searchParams
    if (!query.has('artifactId')) return route.fulfill({ json: { artifacts: [{
      id: 'art-test', name: 'plan.excalidraw', kind: 'text', revision: 1, sessionId: 'e2e-local',
      sizeBytes: 64, createdAt: '2026-08-21T12:00:00Z',
    }] } })
    expect(query.get('artifactId')).toBe('art-test')
    expect(query.get('revision')).toBe('1')
    reads++
    return route.fulfill({ json: scene })
  })
  await page.goto('/embed/sessions/e2e-local/artifacts#ticket=fixture')
  const diagram = page.getByTestId('diagram')
  await expect(diagram.locator('canvas.interactive')).toBeVisible({ timeout: 15000 })
  await expect(diagram.locator('[role=status]').first()).toContainText('只读')
  await expect(diagram.getByTestId('diagram-save')).toHaveCount(0)
  expect(reads).toBe(1)
  expect(mainReads).toBe(0)
})
