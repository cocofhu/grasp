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

async function draftElements(page: Page) {
  const download = page.waitForEvent('download')
  await page.getByTestId('diagram').getByRole('button', { name: '下载草稿' }).click()
  const draft = JSON.parse(await readFile(await (await download).path(), 'utf8'))
  return draft.elements as { id: string; type: string }[]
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
  expect(await draftElements(page)).toMatchObject([{ type: 'rectangle' }])
})

test('a chat keeps the draft across server pins and saves to the owning chat', async ({ page }) => {
  const file = {
    id: 'plan', name: 'plan.excalidraw', sessionId: 'side', local: true,
    revision: 2, kind: 'text', sizeBytes: 64, createdAt: '2026-12-01T12:00:00Z',
  }
  let pin: number | null = null
  const saves: { path: string; body: unknown }[] = []
  await page.route('**/api/conversations/current/resources', route => route.fulfill({ json: {
    sessionId: 'current', artifacts: [file], preview: null,
    previewArtifact: pin ? { artifactId: file.id, revision: pin } : null,
  } }))
  await page.route('**/api/conversations/current/artifacts/plan/versions', route =>
    route.fulfill({ json: [{ artifactId: file.id, revision: 1, sizeBytes: 64, createdAt: file.createdAt }] }))
  await page.route('**/api/conversations/current/artifacts/plan/versions/*/download', route =>
    route.fulfill({ json: scene }))
  await page.route('**/api/conversations/*/artifacts/excalidraw', route => {
    const request = route.request()
    expect(request.method()).toBe('PUT')
    saves.push({ path: new URL(request.url()).pathname, body: request.postDataJSON() })
    return route.fulfill({ json: { artifact_id: file.id, revision: 3 } })
  })
  await page.goto('/preview-artifact-modal-harness.html?mode=catalog')
  await page.getByTestId('react-artifact-card-plan.excalidraw').click()
  const diagram = page.getByTestId('diagram')
  const save = diagram.getByTestId('diagram-save')
  await drawRectangle(page)
  const original = await draftElements(page)
  expect(original).toMatchObject([{ id: expect.any(String), type: 'rectangle' }])

  // An Agent may pin an older revision or explicitly pin the current head.
  for (const revision of [1, 2]) {
    pin = revision
    await page.getByTestId('refresh-resources').click()
    await expect(diagram.locator('[role=status]').first()).toHaveText(`v${pin} · 只读`)
    await expect(save).toHaveCount(0)
    if (revision === 1) {
      await page.getByTestId('react-artifact-tab-grid').click()
      await page.getByTestId('react-artifact-version-chip-btn-plan.excalidraw').click()
      await page.getByTestId('react-artifact-version-option-v2').click()
    } else {
      pin = null
      await page.getByTestId('refresh-resources').click()
    }
    await expect(save).toBeEnabled()
    expect(await draftElements(page)).toEqual(original)
  }
  expect(saves).toHaveLength(0)
  await diagram.getByTestId('button-undo').click()
  await expect(diagram.getByTestId('button-redo')).toBeEnabled()
  expect(await draftElements(page)).toEqual([])
  await diagram.getByTestId('button-redo').click()
  await expect(diagram.getByTestId('button-undo')).toBeEnabled()
  await save.click()
  await expect(diagram.locator('[role=status]').first()).toHaveText('v3 · 已保存')
  expect(saves).toMatchObject([{
    path: '/api/conversations/side/artifacts/excalidraw',
    body: { artifact_id: file.id, base_revision: 2, scene: { elements: [{ id: original[0]!.id }] } },
  }])
})

test('a file attachment opens a visible read-only canvas at the delivered revision', async ({ page }) => {
  const reads: string[] = []
  await page.route('**/api/artifacts/plan/raw*', route => {
    reads.push(new URL(route.request().url()).search)
    return route.fulfill({ json: scene })
  })
  await page.goto('/artifact-files.html?diagram=1')
  const preview = page.getByRole('button', { name: '预览 plan.excalidraw', exact: true })
  await expect(preview).toBeEnabled()
  expect(reads).toHaveLength(0)
  await preview.click()
  const diagram = page.getByRole('dialog').getByTestId('diagram')
  await expect(diagram.locator('canvas.interactive')).toBeVisible({ timeout: 15000 })
  await expect(diagram.getByRole('status').first()).toHaveText('v3 · 只读')
  await expect(diagram.getByTestId('diagram-save')).toHaveCount(0)
  expect(reads).toEqual(['?revision=3'])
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
