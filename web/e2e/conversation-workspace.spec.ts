import { test, expect, type FrameLocator, type Page, type WebSocketRoute } from '@playwright/test'
import { fileURLToPath } from 'node:url'
import type { ConversationMessage } from '../src/plugins/api/transport/apiTypes'
import type { Locator } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { mockInstallationApi } from './helpers/installationApiDefaults'
import { dropTextFile, waveFixture } from './helpers/attachmentFiles'
import { withoutPageHarness } from './helpers/plugins'

const previewModelCatalog = {
  agent: { name: 'Demo', modelBinding: { kind: 'configuration', configurationId: 'shared-config' } },
  configurations: [{
    id: 'shared-config', name: 'Shared models', state: 'active', backend: 'claude_code',
    binding: { kind: 'platform', modelId: 'model-a', auxiliaryModelIds: ['model-b'] },
  }],
  cliModels: { claude_code: [{ id: 'model-a', name: 'Model A', vendor: 'anthropic' }, { id: 'model-b', name: 'Model B', vendor: 'google' }] },
}
const previewIssue = { kind: 'github_issue' as const, target: 'acme/web#12', title: 'Improve the heading', number: 12, repo: 'acme/web', url: 'https://github.com/acme/web/issues/12', state: 'open' }

async function choosePreviewModel(chat: FrameLocator, id: string, name: string) {
  const picker = chat.getByTestId('conversation-model-select')
  await picker.getByRole('button', { name: 'Model A' }).click()
  await chat.getByTestId(`conversation-model-option-${id}`).click()
  await expect(picker).toContainText(name)
}

async function expectChatComposerInsets(chat: FrameLocator, inputTestId: string) {
  const input = chat.getByTestId(inputTestId)
  await expect(input).toBeVisible()
  const insets = await input.evaluate(el => {
    const box = el.closest('.chat-composer')!.getBoundingClientRect()
    const rect = el.getBoundingClientRect()
    return [Math.round(rect.left - box.left), Math.round(rect.top - box.top)]
  })
  expect(insets).toEqual([17, 17])
}

async function expectMessageRailGap(rail: Locator, content: Locator) {
  await expect(rail).toBeVisible()
  const [railBox, contentBox] = await Promise.all([rail.boundingBox(), content.boundingBox()])
  expect(contentBox!.x - (railBox!.x + railBox!.width)).toBeGreaterThanOrEqual(14)
}

async function expectEqualTabWidths(tabs: Locator) {
  await expect(tabs.last()).toBeVisible()
  const widths = await tabs.evaluateAll(buttons => buttons.map(button => button.parentElement!.getBoundingClientRect().width))
  expect(widths.length).toBeGreaterThan(1)
  expect(Math.max(...widths) - Math.min(...widths)).toBeLessThan(1)
}

test('Conversation opens a registered app and a pinned revision beside a same-name artifact', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'preview-check', title: 'Conversation preview', agentName: 'Demo', status: 'running', sandboxId: 42 }
  const sessionId = session.id
  const content = '<!doctype html><html><body><h1>方案 A · 固定版本 v1</h1></body></html>'
  const other = '<!doctype html><html><body><h1>方案 B · 同名文件</h1></body></html>'
  const artifact = { id: 'art-demo', sessionId, name: 'demo.html', kind: 'html', sizeBytes: content.length, revision: 2, createdAt: '2026-11-03T00:00:00Z' }
  const twin = { ...artifact, id: 'art-twin', revision: 1, sizeBytes: other.length }
  const pinned = { artifactId: artifact.id, revision: 1 }
  const registered = { sessionId, kind: 'port', port: 8899, label: 'Demo app', proxyUrl: '/preview/preview-check/8899/', healthy: true }
  await routeApi(page, '**/api/conversations**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({
      json: { sessionId, previewArtifact: pinned, artifacts: [twin, artifact], preview: registered },
    })
    await route.fulfill({ json: session })
  })
  await routeApi(page, '**/api/artifacts/art-demo/content', route => route.fulfill({ json: { ...artifact, content: '<h1>方案 A · 最新版</h1>' } }))
  await routeApi(page, '**/api/artifacts/art-demo/versions', route => route.fulfill({
    json: Array.from({ length: artifact.revision - 1 }, (_, i) => ({ ...artifact, artifactId: artifact.id, revision: i + 1 })),
  }))
  await routeApi(page, '**/api/artifacts/art-demo/versions/1/content', route => route.fulfill({ json: { ...artifact, ...pinned, content } }))
  await routeApi(page, '**/api/artifacts/art-twin/content', route => route.fulfill({ json: { ...twin, content: other } }))
  await routeApi(page, '**/api/artifacts/art-twin/versions', route => route.fulfill({ json: [] }))
  await page.routeWebSocket('**/api/conversations/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', (ws) => ws.send(JSON.stringify({ type: 'ready', url: 'http://127.0.0.1:8899/' })))

  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await expect(page.getByTestId('react-artifact-stage')).toBeAttached({ timeout: 15000 })
  await page.getByTestId('conversation-panel-toggle').click()
  await page.getByTestId('react-artifact-tab-new').click()
  await page.getByTestId('react-artifact-card-app').click()
  await expect(page.getByTestId('app-preview')).toBeVisible()

  await page.getByTestId('react-artifact-tab-new').click()
  await page.getByTestId('sidebar-view-cards').click()
  const cards = page.getByTestId('react-artifact-card-demo.html')
  await expect(cards).toHaveCount(2)
  await expect(cards.first()).toHaveAttribute('data-artifact-id', artifact.id)
  await expect(cards.first().frameLocator('iframe').getByText('方案 A · 固定版本 v1')).toBeVisible()
  await cards.first().locator('.artifact-card-cover').click()
  const tabs = page.getByTestId('react-artifact-tab-demo.html')
  const current = page.locator('[data-testid="react-artifact-preview-demo.html"]:visible').frameLocator('iframe:visible')
  await expect(tabs.first()).toHaveAttribute('aria-selected', 'true')
  await expect(current.getByText('方案 A · 固定版本 v1')).toBeVisible()

  await page.getByTestId('react-artifact-tab-new').click()
  await cards.last().locator('.artifact-card-cover').click()
  await expect(tabs).toHaveCount(2)
  await expectEqualTabWidths(page.getByTestId('react-artifact-tabs').getByRole('tab'))
  await expect(current.getByText('方案 B · 同名文件')).toBeVisible()

  artifact.revision = 3
  await page.waitForResponse(response => response.url().endsWith('/resources') && response.ok())
  await tabs.first().click()
  await expect(current.getByText('方案 A · 固定版本 v1')).toBeVisible()
  await page.getByTestId('react-artifact-tab-novnc').click()
  await expect(page.getByTestId('app-preview')).toBeVisible()
  pinned.artifactId = twin.id
  await expect(tabs.last()).toHaveAccessibleName(/新$/, { timeout: 10000 })
  await tabs.last().click()
  await expect(tabs.last()).not.toHaveAccessibleName(/新$/)
})

test('Closing a pinned file survives reload and reopening the drawer keeps its width', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'pin-reload', title: 'Workspace', agentName: 'Demo', status: 'running', sandboxId: 42 }
  const sessionId = session.id
  const file = { id: 'report', sessionId, name: 'grasp-project.html', kind: 'html', sizeBytes: 32, revision: 1, createdAt: '2026-11-03T00:00:00Z' }
  const previewArtifact = { artifactId: file.id, revision: 1 }
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId, previewArtifact, artifacts: [file], preview: null } })
    await route.fulfill({ json: session })
  })
  await routeApi(page, '**/api/artifacts/report/content', route => route.fulfill({ json: { ...file, content: '<h1>Project</h1>' } }))
  await routeApi(page, '**/api/artifacts/report/versions', route => route.fulfill({ json: [] }))
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 's', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`/installation-config.html?view=/conversations/${sessionId}`)
  const toggle = page.getByTestId('conversation-panel-toggle')
  const card = page.getByTestId('react-artifact-card-grasp-project.html')
  const tab = page.getByTestId('react-artifact-tab-grasp-project.html')
  const sash = page.getByTestId('conversation-panel-sash')
  await expect(page.getByTestId('react-artifact-stage')).toBeAttached({ timeout: 15000 })
  await expect(page.getByTestId('conversation-resource-toggle')).toHaveCount(0)
  await toggle.click()
  await page.getByTestId('react-artifact-tab-new').click()
  await card.click()
  await sash.press('ArrowLeft')
  await expect(sash).toHaveAttribute('aria-valuenow', '464')
  await toggle.click()
  await expect(sash).toHaveCount(0)
  await toggle.click()
  await expect(sash).toHaveAttribute('aria-valuenow', '464')
  await expect(tab).toHaveAttribute('aria-selected', 'true')
  await page.getByTestId('react-artifact-tab-close-grasp-project.html').click()
  await expect(card).toBeVisible()
  await page.getByTestId('sidebar-view-cards').click()
  await page.reload()
  await expect(card).toBeVisible()
  await expect(page.getByTestId('sidebar-view-cards')).toHaveAttribute('aria-pressed', 'true')
  await expect(card.locator('.artifact-card-cover')).toBeVisible()
  await expect(tab).toHaveCount(0)
  await expect(sash).toHaveAttribute('aria-valuenow', '464')
  await card.click()
  await expect(tab).toHaveAttribute('aria-selected', 'true')
})

test('the source menu filters the sidebar and a download-only file keeps the shared revision', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'archive-viewer', title: 'Workspace', agentName: 'Demo', status: 'running', sandboxId: 42 }
  const zip = { id: 'bundle', sessionId: 'producer', shared: true, name: 'config.zip', kind: 'file', sizeBytes: 12, revision: 8, createdAt: '2026-11-03T00:00:00Z' }
  const local = { ...zip, id: 'notes', sessionId: session.id, shared: false, local: true, name: 'guide.md', kind: 'markdown' }
  const download = `/api/conversations/${session.id}/artifacts/bundle/versions/8/download`
  await routeApi(page, '**/api/conversations**', async route => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (pathname === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (pathname.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (pathname.endsWith('/resources')) return route.fulfill({ json: { sessionId: session.id, artifacts: [local, zip] } })
    if (pathname.endsWith('/artifacts')) return route.fulfill({ json: searchParams.get('source') === 'shared' ? [zip] : [local, zip] })
    if (pathname.endsWith('/versions')) return route.fulfill({ json: [] })
    if (pathname === download) return route.fulfill({
      headers: { 'Content-Disposition': 'attachment; filename="config.zip"' },
      contentType: 'application/zip', body: 'archive-data',
    })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({
    type: 'session', event: 'queue_state', streamId: 's', sessionGeneration: 1, revision: 1, busy: false, items: [],
  })))
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await expect(page.getByTestId('react-artifact-stage')).toBeAttached({ timeout: 15000 })
  await page.getByTestId('conversation-panel-toggle').click()
  const card = page.getByTestId('react-artifact-card-config.zip')
  await expect(card.getByTestId('file-type-icon')).toContainText('ZIP')
  const notes = page.getByTestId('react-artifact-card-guide.md')
  await expect(notes.getByTestId('file-type-icon')).toContainText('MD')
  const trigger = page.getByTestId('artifact-grid-source-trigger')
  await trigger.click()
  await expect(page.getByTestId('artifact-source-all')).toHaveAttribute('aria-selected', 'true')
  await page.getByTestId('artifact-source-shared').click()
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await expect(notes).toHaveCount(0)
  await card.click()
  const tabs = page.getByTestId('react-artifact-tabs').getByRole('tab')
  await expect(tabs).toHaveCount(2)
  await expect(tabs.first()).toHaveText('新标签页')
  await expect(tabs.last()).toHaveAttribute('aria-selected', 'true')
  await expectEqualTabWidths(tabs)
  const prompt = page.getByTestId('artifact-download-only')
  await expect(prompt).toContainText('config.zip')
  await expect(prompt).toContainText('v8')
  await expect(page.getByTestId('artifact-preview-toolbar')).toHaveCount(0)
  const started = page.waitForEvent('download')
  await prompt.getByRole('link', { name: '下载原文件' }).click()
  const result = await started
  expect(new URL(result.url()).pathname).toBe(download)
  expect(result.suggestedFilename()).toBe('config.zip')
  await tabs.first().click()
  await expect(card).toBeVisible()
  await expect(notes).toHaveCount(0)
  await page.getByTestId('sidebar-view-cards').click()
  await card.click()
  await expect(tabs).toHaveCount(2)
  await expect(prompt).toBeVisible()
  await page.getByTestId('react-artifact-tab-close-config.zip').click()
  await expect(card).toBeVisible()
  await expect(notes).toHaveCount(0)
})

test('the sidebar keeps a shared thumbnail loading across views and falls back on a failed image', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'image-viewer', title: 'Workspace', agentName: 'Demo', status: 'running', sandboxId: 42 }
  const photo = { id: 'photo', sessionId: 'producer', shared: true, name: 'photo.webp', kind: 'image', revision: 4, sizeBytes: 1024, createdAt: '2026-11-03T00:00:00Z' }
  const artifacts = [photo, { ...photo, id: 'broken', name: 'broken.png' }]
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  let reads = 0
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: session.id, artifacts } })
    if (path.endsWith('/artifacts')) return route.fulfill({ json: artifacts })
    if (path === '/api/conversations/image-viewer/artifacts/photo/versions/4/download') {
      reads++
      await pending
      return route.fulfill({
        path: fileURLToPath(new URL('../../docs/media/screenshots/artifacts.webp', import.meta.url)),
        headers: { 'Content-Disposition': 'attachment; filename="photo.webp"' },
      })
    }
    if (path.endsWith('/download')) return route.fulfill({ status: 404 })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({
    type: 'session', event: 'queue_state', streamId: 's', sessionGeneration: 1, revision: 1, busy: false, items: [],
  })))
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await expect(page.getByTestId('react-artifact-stage')).toBeAttached({ timeout: 15000 })
  await page.getByTestId('conversation-panel-toggle').click()
  const row = page.getByTestId('react-artifact-card-photo.webp')
  const loading = row.getByTestId('artifact-thumbnail-loading')
  try {
    await expect(loading).toBeVisible()
    await expect.poll(() => reads).toBe(1)
    await expect(page.getByTestId('react-artifact-card-broken.png').getByTestId('file-type-icon')).toHaveText('PNG')
    await page.getByTestId('sidebar-view-cards').click()
    await expect(loading).toBeVisible()
  } finally {
    release()
  }
  await expect(loading).toHaveCount(0)
  await expect(row.locator('img')).toHaveCSS('opacity', '1')
  await page.getByTestId('sidebar-view-list').click()
  await expect(row.locator('img')).toHaveCSS('opacity', '1')
  expect(reads).toBe(1)
})

test('mobile Conversation shows pending history and fetches thumbnails as the reader scrolls', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'slow-history', title: 'Conversation', agentName: 'Demo', status: 'running' }
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  let releaseImage!: () => void
  const slowImage = new Promise<void>(resolve => { releaseImage = resolve })
  const messages = [
    { id: 'old', role: 'user', content: 'Older message', images: [{ mimeType: 'image/png', name: 'old.png', ref: 'blob:old' }] },
    { id: 'files', role: 'assistant', content: 'Files', files: [
      { artifactId: 'photo', revision: 1, kind: 'image', name: 'photo.png', sizeBytes: 68 },
      { artifactId: 'film', revision: 2, kind: 'video', name: 'film.mp4', sizeBytes: 200 },
    ] },
    { id: 'long', role: 'assistant', content: 'One line of history.\n'.repeat(160) },
    { id: 'recent', role: 'user', content: 'Latest message', images: [{ mimeType: 'image/png', name: 'recent.png', ref: 'blob:recent' }] },
    { id: 'reply', role: 'assistant', content: '![result](/api/blobs/result)\n\nEnd of reply' },
  ]
  let reads = 0
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) {
      reads++
      await pending
      return route.fulfill({ json: { messages, hasMore: false } })
    }
    await route.fulfill({ json: session })
  })
  const media = new Set<string>()
  await routeApi(page, /\/api\/(blobs|artifacts)\//, async route => {
    const path = new URL(route.request().url()).pathname
    media.add(path)
    if (path.endsWith('/result')) {
      await slowImage
      return route.fulfill({ path: fileURLToPath(new URL('../../docs/media/screenshots/artifacts.webp', import.meta.url)) })
    }
    if (path.includes('/film/')) return route.fulfill({ status: 404 })
    await route.fulfill({
      contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/7fkAAAAASUVORK5CYII=', 'base64'),
    })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.setViewportSize({ width: 390, height: 844 })
  // The Vite entry loads the conversation asynchronously after navigation.
  const historyRequest = page.waitForRequest(request =>
    new URL(request.url()).pathname === `/api/conversations/${session.id}/messages`)
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await historyRequest
  const transcript = page.getByTestId('conversation-transcript')
  await expect(page.getByTestId('conversation-history-loading')).toBeVisible()
  await expect(page.getByTestId('conversation-input')).toBeDisabled()
  await expect(transcript).toHaveAttribute('aria-busy', 'true')
  release()
  await expect(page.getByTestId('conversation-history-loading')).toHaveCount(0)
  await expect(transcript.getByText('Latest message')).toBeInViewport()
  await expect(page.getByTestId('conversation-input')).toBeEnabled()
  await expect(transcript.getByAltText('result')).toHaveAttribute('loading', 'lazy')
  await expect(transcript.getByText('End of reply')).toBeInViewport()
  releaseImage()
  // Finish loading the bottom image before scrolling away from the live tail.
  const result = transcript.getByAltText('result')
  await result.evaluate((image: HTMLImageElement) => image.decode())
  await expect.poll(() => result.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0)
  await expect(transcript.getByText('End of reply')).toBeInViewport()
  await expect.poll(() => media.has('/api/blobs/recent')).toBe(true)
  expect(media.has('/api/blobs/old')).toBe(false)
  expect(media.has('/api/artifacts/photo/raw')).toBe(false)
  expect(media.has('/api/artifacts/film/raw')).toBe(false)
  expect(reads).toBe(1)
  await transcript.evaluate(el => { el.scrollTop = 0 })
  await expect(transcript.getByAltText('old.png')).toBeInViewport()
  await expect.poll(() => media.has('/api/blobs/old')).toBe(true)
  await expect.poll(() => media.has('/api/artifacts/photo/raw')).toBe(true)
  await expect.poll(() => media.has('/api/artifacts/film/raw')).toBe(true)
  await expect(transcript.getByText('Older message')).toBeInViewport()
})

test('390px Conversation stacks independent deliveries of the same revision and ignores replay', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'delivery', title: 'Reports', agentName: 'Demo', status: 'running' }
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    await route.fulfill({ json: session })
  })
  const item = { id: 'send', text: 'Send the report twice', images: [] }
  let chat: WebSocketRoute
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
    chat = ws
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: true, activeItem: item, items: [] }))
  })
  await page.setViewportSize({ width: 390, height: 844 })
  const history = page.waitForResponse(response => new URL(response.url()).pathname === `/api/conversations/${session.id}/messages` && response.ok())
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await history
  const transcript = page.getByTestId('conversation-transcript')
  await expect(transcript.getByText(item.text, { exact: true })).toBeVisible()
  const file = { artifactId: 'report', revision: 1, name: 'report.md', kind: 'markdown', sizeBytes: 16, caption: 'beta' }
  for (const [seq, deliveryId] of ['one', 'two', 'one', 'two'].entries()) {
    chat!.send(JSON.stringify({ type: 'session', event: 'artifact', userMsgId: item.id, seq, file: { ...file, deliveryId } }))
  }
  chat!.send(JSON.stringify({ type: 'session', event: 'phase', phase: 'running', seq: 4 }))
  await expect(transcript.getByTestId('conversation-agent-activity')).toContainText('Agent 正在处理')
  const chips = transcript.getByTestId('artifact-file-chip')
  await expect(chips).toHaveCount(2)
  for (const chip of await chips.all()) {
    await expect(chip).toHaveAttribute('title', 'report.md\nbeta')
    await expect(chip.getByRole('link')).toHaveAttribute('href', /\/report\/download\?revision=1$/)
  }
  const [first, second] = await Promise.all([chips.first().boundingBox(), chips.last().boundingBox()])
  expect(second!.y).toBeGreaterThanOrEqual(first!.y + first!.height)
  expect(await transcript.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
})

test('390px Conversation keeps composer actions on one row and moves navigation into the header', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'mobile-composer', title: 'Conversation', agentName: 'Conversation', status: 'running', sandboxId: 42 }
  await routeApi(page, '**/api/conversations**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    await route.fulfill({ json: session })
  })
  let chat: WebSocketRoute | undefined
  await page.routeWebSocket('**/api/conversations/*/chat*', (ws) => { chat = ws })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  const plus = page.getByTestId('conversation-plus')
  const send = page.getByTestId('conversation-send')
  await expect(send).toBeVisible()
  await expect.poll(() => !!chat).toBe(true)
  chat!.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, seq: 1, busy: true, items: [] }))
  await expect(page.getByTestId('conversation-stop')).toBeVisible()
  const [plusBox, sendBox] = [await plus.boundingBox(), await send.boundingBox()]
  expect(Math.abs(plusBox!.y + plusBox!.height / 2 - (sendBox!.y + sendBox!.height / 2))).toBeLessThan(4)
  await expect(page.getByTestId('floating-nav-ball')).toBeHidden()
  await page.getByTestId('conversation-mobile-nav').click()
  await expect(page.getByTestId('mobile-nav-drawer')).toBeVisible()
})

test('Conversation slash commands open in the composer and support keyboard and pointer selection', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'slash-commands', title: 'Conversation', agentName: 'Demo', status: 'running', skills: ['review'] }
  await routeApi(page, '**/api/conversations**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  const input = page.getByTestId('conversation-input')
  const menu = page.getByRole('listbox', { name: '斜杠命令' })
  await input.fill('/')
  await expect(menu.getByRole('option')).toHaveCount(3)
  await expect(menu.getByRole('option', { selected: true })).toContainText('新对话')
  await expect(menu.getByText(/^\/(new|compact|skill)$/)).toHaveCount(0)
  await input.press('ArrowDown')
  await expect(menu.getByRole('option', { selected: true })).toContainText('压缩上下文')
  await input.press('ArrowUp')
  await input.press('Enter')
  await expect(input).toHaveValue('/new')
  await expect(menu).toBeHidden()
  await input.fill('/')
  await menu.getByRole('option', { name: /使用技能/ }).click()
  await expect(input).toHaveValue('/skill ')
  await page.getByRole('listbox', { name: '选择技能' }).getByRole('option', { name: 'review' }).click()
  await expect(input).toHaveValue('/skill review ')
  await expect(input).toBeFocused()
})

async function openSandboxWorkspace(page: Page, initial: 'running' | 'unknown' | 'stopped') {
  await mockInstallationApi(page)
  const sandbox = {
    id: 42, name: 'shared', status: 'running', recoveryKind: 'snapshot',
    containerStatus: initial, paused: initial === 'stopped',
  }
  const session = {
    id: 'shared-chat', title: 'Shared workspace', agentName: 'Demo', status: 'running',
    sandboxId: sandbox.id, projectId: 'project', spaceId: 'space', sandbox,
  }
  const preview = {
    sessionId: session.id, kind: 'port', port: 8899, mode: 'direct', healthy: true,
    directUrl: 'http://127.0.0.1:8899/',
  }
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: session.id, artifacts: [], preview } })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({
    type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1,
    revision: 1, seq: 0, busy: false, items: [], status: 'running',
  })))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', ws => ws.send(JSON.stringify({ type: 'ready', url: preview.directUrl })))
  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  await page.getByTestId('conversation-panel-toggle').click()
  return sandbox
}

test('the selected new tab opens a separate sidebar search and keeps the previous one', async ({ page }) => {
  await openSandboxWorkspace(page, 'running')
  const tabs = page.getByTestId('react-artifact-tab-newtab')
  const search = page.getByTestId('artifact-grid-search')
  await expect(tabs).toBeVisible()
  const insets = await tabs.evaluate(button => {
    const tab = button.parentElement!.getBoundingClientRect()
    const icon = button.querySelector('svg')!.getBoundingClientRect()
    const label = button.querySelector('span')!.getBoundingClientRect()
    return [Math.round(icon.left - tab.left), Math.round(tab.right - label.right)]
  })
  expect(insets).toEqual([10, 10])

  await tabs.press('ArrowRight')
  await expect(tabs).toHaveCount(1)
  await search.fill('Terminal')
  await tabs.click()
  await expect(tabs).toHaveCount(2)
  await expect(tabs.last()).toHaveAttribute('aria-selected', 'true')
  await expect(search).toBeFocused()
  await expect(search).toHaveValue('')
  await tabs.first().click()
  await expect(search).toHaveValue('Terminal')
  await page.getByTestId('react-artifact-tab-new').click()
  await expect(tabs).toHaveCount(3)
  await page.getByTestId('react-artifact-tab-close-newtab').last().click()
  await expect(tabs).toHaveCount(2)
  await expect(tabs.last()).toHaveAttribute('aria-selected', 'true')
  await page.getByTestId('react-artifact-card-app').click()
  await expect(page.getByTestId('react-artifact-tab-novnc')).toHaveAttribute('aria-selected', 'true')
  await expect(tabs).toHaveCount(2)
  await expect(page.getByTestId('react-artifact-tabs').getByRole('tab').last()).toHaveAttribute('aria-selected', 'true')
  await page.getByTestId('react-artifact-tab-close-novnc').click()
  await expect(tabs.last()).toHaveAttribute('aria-selected', 'true')
  await tabs.first().click()
  await expect(search).toHaveValue('Terminal')
  await tabs.last().click()
  await search.fill('IDE')
  await page.getByTestId('react-artifact-tab-close-newtab').first().click()
  await expect(tabs).toHaveCount(1)
  await expect(tabs).toHaveAttribute('aria-selected', 'true')
  await expect(search).toHaveValue('IDE')
})

test('a paused port preview wakes its own sandbox and restores the direct link', async ({ page }) => {
  const sandbox = await openSandboxWorkspace(page, 'stopped')
  const wakes: string[] = []
  await routeApi(page, '**/api/sandboxes/42/wake', async route => {
    wakes.push(route.request().method())
    sandbox.containerStatus = 'running'
    sandbox.paused = false
    await route.fulfill({ json: sandbox })
  })
  await page.getByTestId('react-artifact-card-app').click()
  const app = page.getByTestId('app-preview')
  await app.getByTestId('react-artifact-sandbox-resume').click()
  await expect(app.getByTestId('app-preview-direct-open')).toBeVisible()
  expect(wakes).toEqual(['POST'])
})

test('an unknown sandbox probe does not report a recycled port preview', async ({ page }) => {
  const sandbox = await openSandboxWorkspace(page, 'unknown')
  await page.getByTestId('react-artifact-card-app').click()
  await expect(page.getByTestId('app-preview-unavailable')).toContainText('暂时无法确认沙箱状态')
  await expect(page.getByTestId('app-preview-no-sandbox')).toHaveCount(0)
  await expect(page.getByTestId('app-preview-direct-open')).toHaveCount(0)
  sandbox.containerStatus = 'running'
  await page.getByTestId('sandbox-info-toggle').click()
  await expect(page.getByTestId('app-preview-direct-open')).toBeVisible()
})

test('an open terminal survives a transient unknown sandbox probe on the same socket', async ({ page }) => {
  let connections = 0
  const input: string[] = []
  await page.routeWebSocket('**/sandboxes/42/terminal**', ws => {
    connections++
    ws.onMessage(raw => {
      const message = JSON.parse(raw.toString())
      if (message.type === 'input') input.push(message.data)
    })
  })
  const sandbox = await openSandboxWorkspace(page, 'running')
  const search = page.getByTestId('artifact-grid-search')
  await search.fill('Terminal')
  await page.getByTestId('react-artifact-card-terminal').click()
  const terminal = page.getByTestId('react-artifact-terminal-pane').locator('.xterm')
  await expect(terminal).toBeVisible()
  await expect.poll(() => connections).toBe(1)
  await page.getByTestId('react-artifact-tab-newtab').click()
  await expect(search).toHaveValue('Terminal')
  await search.press('Enter')
  await expect(terminal).toBeVisible()
  await expect(page.getByTestId('react-artifact-tab-terminal')).toHaveCount(1)
  for (const observed of ['unknown', 'running'] as const) {
    sandbox.containerStatus = observed
    const toggle = page.getByTestId('sandbox-info-toggle')
    await toggle.click()
    await expect(page.getByTestId('sandbox-info-state')).toHaveText(observed === 'unknown' ? '状态未知' : '运行中')
    await toggle.click()
    await expect(terminal).toBeVisible()
  }
  await terminal.click()
  await page.keyboard.type('ok')
  await expect.poll(() => input.join('')).toContain('ok')
  expect(connections).toBe(1)
})

const directPreviewCase = withoutPageHarness
  ? 'a direct Conversation preview opens without a toolbar or a drawer ticket'
  : 'a direct Conversation preview streams the reply to a message with a picked element'

test(directPreviewCase, async ({ page, context, baseURL }) => {
  test.setTimeout(60_000)
  await mockInstallationApi(page)
  const grasp = new URL(baseURL!).origin
  const direct = grasp
  const session = { id: 'conversation-chat-check', title: 'Conversation preview', agentName: 'Demo', status: 'running', sandboxId: 42 }
  const sessionId = session.id
  const ticket = { ticket: 'conversation-preview-ticket', sessionId, expiresAt: '2099-01-01T00:00:00Z' }
  let issuedTickets = 0
  const token = 'conversation-preview-token'
  const modelBodies: unknown[] = []
  let savedTurn: ConversationMessage[] = []
  let publish: ((frame: object) => void) | undefined
  const previewUrl = direct + '/conversation-preview-fixture'
  const registered = { sessionId, kind: 'port', port: 8899, label: 'Demo app', mode: 'direct', directUrl: previewUrl, healthy: true }
  await routeApi(page, '**/api/conversations**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/embed-ticket')) {
      issuedTickets++
      return route.fulfill({ json: ticket })
    }
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId, artifacts: [], preview: registered } })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', (ws) => ws.send(JSON.stringify({ type: 'ready', url: previewUrl })))
  const script = withoutPageHarness ? '' : `<script defer data-grasp-web src="${grasp}/preview-pick.js"></script>`
  await context.route(previewUrl, (route) => route.fulfill({
    contentType: 'text/html',
    body: `<h1 id="feature">Feature to edit</h1>${script}`,
  }))
  await context.route(direct + '/__grasp/embed-origin?*', (route) => {
    expect(new URL(route.request().url()).searchParams.get('ticket')).toBe(ticket.ticket)
    return route.fulfill({ json: { origin: grasp, sessionId, kind: 'conversation' } })
  })
  await context.route(`${grasp}/embed/sessions/${sessionId}/chat`, async (route) => {
    const entry = fileURLToPath(new URL('../src/main.ts', import.meta.url))
    await route.fulfill({
      contentType: 'text/html',
      body: `<div id="app"></div><script type="module" src="/@fs${entry}"></script>`,
    })
  })
  await context.route(grasp + '/embed-api/session', (route) => {
    expect(route.request().postDataJSON()).toEqual({ ticket: ticket.ticket })
    return route.fulfill({ json: { kind: 'conversation', token, sessionId, expiresAt: ticket.expiresAt } })
  })
  await context.route(grasp + '/embed-api/conversations/' + sessionId + '**', (route) => {
    expect(route.request().headers().authorization).toBe(`Bearer ${token}`)
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [{
      id: 'existing', role: 'user', content: 'Previous Conversation message',
      images: [{ mimeType: 'image/png', name: 'preview.png', ref: 'blob:fixture-image' }],
    }, { id: 'selector-example', role: 'user', content: 'Example\n\nSelected page elements:\n/ · #old' }, ...savedTurn], hasMore: false } })
    if (path.endsWith('/messages/existing/blobs/fixture-image')) return route.fulfill({
      contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/7fkAAAAASUVORK5CYII=', 'base64'),
    })
    if (path.endsWith('/turns')) return route.fulfill({ json: { waiting: 1, userMsgId: 'submitted' } })
    if (path.endsWith('/model-catalog')) return route.fulfill({ json: previewModelCatalog })
    if (path.endsWith('/model')) {
      const body = route.request().postDataJSON()
      modelBodies.push(body)
      return route.fulfill({ json: { ...session, currentModelId: body.modelId } })
    }
    return route.fulfill({ json: session })
  })
  await context.routeWebSocket(`**/embed-api/conversations/${sessionId}/chat*`, (ws) => {
    publish = frame => ws.send(JSON.stringify(frame))
    publish({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, seq: 0, busy: false, items: [], status: 'running', sandboxId: session.sandboxId })
  })

  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`${grasp}/installation-config.html?view=/conversations/${session.id}`)
  await page.getByTestId('conversation-panel-toggle').click()
  await page.getByTestId('react-artifact-card-app').click()
  await expect(page.getByTestId('app-preview-share')).toHaveCount(0)
  const popup = page.waitForEvent('popup')
  await page.getByTestId('app-preview-direct-open').click()
  const preview = await popup
  const toolbar = preview.locator('grasp-preview-pick')
  if (withoutPageHarness) {
    await expect(preview.getByRole('heading', { name: 'Feature to edit' })).toBeVisible()
    await expect(preview).toHaveURL(previewUrl)
    expect(issuedTickets).toBe(0)
    await expect(toolbar).toHaveCount(0)
    expect((await context.request.get('/preview-pick.js')).status()).toBe(404)
    return
  }
  const drawer = toolbar.frameLocator('[data-role="drawer"] iframe')
  // The iframe mounts the production router and loads the conversation bundle on a cold cache.
  await expect(drawer.getByText('Previous Conversation message')).toBeVisible({ timeout: 20_000 })
  expect(issuedTickets).toBe(1)
  await expectMessageRailGap(drawer.getByTestId('chat-message-rail-mark').first(), drawer.locator('[data-testid="conversation-transcript"] > .chat-pane-column'))
  await expect(drawer.getByRole('img', { name: 'preview.png' })).toHaveAttribute('src', /^blob:/)
  await choosePreviewModel(drawer, 'model-b', 'Model B')
  expect(modelBodies).toEqual([{ modelId: 'model-b' }])
  await expect(drawer.getByTestId('conversation-plus')).toBeVisible()
  await expectChatComposerInsets(drawer, 'conversation-input')
  await drawer.getByTestId('conversation-input').fill('Update this heading')
  await dropTextFile(drawer.getByTestId('conversation-input'), 'conversation-notes.txt', 'Conversation notes')
  await expect(drawer.getByRole('button', { name: '预览附件：conversation-notes.txt' })).toBeVisible()
  await drawer.getByRole('button', { name: '移除附件：conversation-notes.txt' }).click()
  await expect(drawer.getByRole('button', { name: '预览附件：conversation-notes.txt' })).toHaveCount(0)
  await drawer.getByTestId('conversation-plus').click()
  await drawer.getByTestId('conversation-plus-pick').click()
  await expect(toolbar.locator('[data-role="drawer"]')).toBeHidden()
  await preview.getByRole('heading', { name: 'Feature to edit' }).click()
  await expect(drawer.getByTestId('conversation-preview-pick')).toContainText('#feature')
  await expect(drawer.getByTestId('conversation-input')).toHaveValue('Update this heading')
  await expect(drawer.getByTestId('conversation-plus-menu')).toHaveCount(0)
  const submitted = preview.waitForRequest(request => request.url().endsWith('/' + sessionId + '/turns'))
  await drawer.getByTestId('conversation-send').click()
  const body = (await submitted).postDataJSON()
  expect(body.text).toBe('Update this heading')
  expect(body.annotations).toEqual([expect.objectContaining({ selector: '#feature' })])
  const transcript = drawer.getByTestId('conversation-transcript')
  await expect(transcript.getByTestId('chat-message-annotations')).toHaveText(['#feature'])
  await expect(transcript).toContainText('Selected page elements:')
  await expect(transcript).toContainText('/ · #old')
  const activity = transcript.getByTestId('conversation-agent-activity')
  await expect(activity).toContainText('正在准备回复')
  const item = { id: 'submitted', clientMessageId: body.clientMessageId, text: body.text, images: [], annotations: body.annotations }
  publish?.({ type: 'session', event: 'turn_begin', sessionGeneration: 1, revision: 2, seq: 1, item, userMsgId: item.id })
  publish?.({ type: 'session', event: 'phase', seq: 2, phase: 'running' })
  await expect(activity).toContainText('Agent 正在处理')
  const reply = 'The heading has been updated.'
  publish?.({
    type: 'acp',
    seq: 3,
    data: {
      op: 'event',
      data: {
        type: 'session_update',
        update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: reply } },
      },
    },
  })
  await expect(transcript.getByTestId('conversation-agent-message')).toHaveText(reply)
  const createdAt = new Date().toISOString()
  savedTurn = [
    { id: item.id, sessionId: session.id, role: 'user', content: item.text, annotations: item.annotations, createdAt },
    { id: 'reply', sessionId: session.id, role: 'assistant', content: reply, status: 'ok', createdAt },
  ]
  publish?.({ type: 'session', event: 'turn_done', sessionGeneration: 1, revision: 3, seq: 4, userMsgId: item.id })
  await expect(activity).toHaveCount(0)
  await expect(transcript.getByTestId('conversation-agent-message')).toHaveText(reply)
})

for (const choice of ['continue', 'cancel']) {
  test(`External action review survives reload and submits only ${choice}`, async ({ page }) => {
    await mockInstallationApi(page)
    const session = { id: 'review', title: 'Conversation', agentName: 'Demo', status: 'running' }
    const turnId = 'ea3e5a67-5c01-4b2f-9b65-755978221699'
    const decisions: unknown[] = []
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path.endsWith('/queue/review')) {
        expect(route.request().method()).toBe('POST')
        decisions.push(route.request().postDataJSON())
        return route.fulfill({ json: { applied: true } })
      }
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
      if (path.endsWith('/resources')) return route.fulfill({ json: { artifacts: [] } })
      return route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      const held = decisions.length === 0
      ws.send(JSON.stringify({
        type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: held ? 1 : 2, busy: false,
        items: held ? [{ id: 'b', text: 'Follow up B' }, { id: 'c', text: 'Follow up C' }] : [],
        actionReview: held ? { turnId, waiting: 2, actions: [{ callId: 'fixture-1', kind: 'send' }] } : undefined,
      }))
    })
    // The chat buffers the initial queue snapshot until history is ready.
    const history = () => page.waitForResponse(response =>
      new URL(response.url()).pathname === '/api/conversations/review/messages' && response.ok(),
    )
    await Promise.all([history(), page.goto('/installation-config.html?view=/conversations/review')])
    const panel = page.getByTestId('action-review')
    await expect(panel).toContainText('fixture-1')
    await Promise.all([history(), page.reload()])
    await expect(panel).toContainText('fixture-1')
    await expect(panel).toContainText('未查到成功或失败回执')
    await expect(panel).toContainText('保留 2 条消息')
    await expect(page.getByTestId('conversation-queue-panel')).toContainText('Follow up B')
    await panel.getByRole('button', { name: choice === 'continue' ? '继续对话' : '取消保留的消息' }).click()
    await expect(panel).toBeHidden()
    expect(decisions).toEqual([{ turnId, choice }])
  })
}

test('Conversation keeps one compaction marker through replay, completion and reload', async ({ page }) => {
  await mockInstallationApi(page)
  const session = { id: 'summary', title: 'Reports', agentName: 'Demo', status: 'running' }
  const item = { id: 'cmd', text: '/compact', images: [], sender: 'alice' }
  let completed = false
  let beforeOnly = false
  let chat: WebSocketRoute
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) {
      const marker = {
        id: item.id, turnId: item.id, role: 'system', sender: item.sender, content: item.text, status: 'context_compact',
        events: [{ type: 'context_compaction', opId: item.id, mode: 'native', state: completed ? 'completed' : 'running',
          trimmed: !beforeOnly, beforeTokens: 7200, afterTokens: beforeOnly ? undefined : 400, revision: completed ? 2 : 1 }],
        usage: completed ? { inputTokens: 14, outputTokens: 5, cacheReadTokens: 2, cacheWriteTokens: 0 } : undefined,
      }
      return route.fulfill({ json: { messages: [marker], hasMore: false } })
    }
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
    chat = ws
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1,
      revision: 1, busy: !completed, activeItem: completed ? undefined : item, items: [] }))
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
  const notice = page.getByTestId('chat-context-notice')
  await expect(notice).toContainText('正在压缩上下文', { timeout: 20000 })
  await expect(notice).toContainText('alice')
  await expect(page.getByTestId('conversation-transcript').getByText('/compact', { exact: true })).toHaveCount(0)
  await expect(page.getByTestId('conversation-agent-activity')).toHaveCount(0)
  completed = true
  chat!.send(JSON.stringify({ type: 'session', event: 'turn_done', userMsgId: item.id, sessionGeneration: 1,
    revision: 2, seq: 1, busy: false, items: [] }))
  await expect(notice).toContainText('上下文已压缩')
  await page.reload()
  await expect(notice).toHaveCount(1, { timeout: 20000 })
  const button = notice.getByRole('button')
  await button.click()
  await expect(notice).toContainText('裁剪历史')
  await expect(notice).toContainText('7,200 → 400')
  await expect(notice).toContainText('输入 14')
  await expect(notice).toContainText('输出 5')
  await button.press('Escape')
  await expect(button).toHaveAttribute('aria-expanded', 'false')
  expect(await notice.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  beforeOnly = true
  await page.reload()
  await button.click()
  await expect(notice).toContainText('压缩前上下文大小 7,200 tokens')
  await expect(notice).not.toContainText('→')
})
