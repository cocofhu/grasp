import { test, expect, type FrameLocator, type Page, type WebSocketRoute } from '@playwright/test'
import { fileURLToPath } from 'node:url'
import type { SoloMessage } from '../src/lib/api/apiTypes'
import type { PreviewChatQueueItem, PreviewChatRow } from '../src/lib/inbox/appPreviewShare'
import type { Locator } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'
import { dropTextFile, waveFixture } from './helpers/attachmentFiles'
import { createDialogueServer } from './helpers/dialogueServer'
import { withoutReference } from './helpers/plugins'

test('mobile workflow links reopen chat after refresh and preserve drafts when resizing', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const runId = 'mobile-conversation'
  const nodeId = 'clarify'
  const caps = { interaction: 'clarify', tools: ['ask_question'] }
  const item = {
    type: 'clarify', kind: 'clarify', runId, nodeId, iteration: 1, done: false,
    workflowName: '默认工作流', runTitle: '继续当前需求', label: '需求澄清',
    requestedAt: '2026-11-06T00:00:00Z', updatedAt: '2026-11-06T00:00:00Z',
  }
  const run = {
    id: runId, title: item.runTitle, workflowId: 'workflow-mobile', workflowName: item.workflowName,
    status: 'waiting_human', startedAt: item.requestedAt, artifacts: [], edges: [],
    nodes: [{ id: nodeId, type: 'agent', label: item.label, config: {}, caps }],
    nodeRuns: {}, nodeExecutions: {},
    clarifyByNode: { [nodeId]: { nodeId, iteration: 1, turns: [], done: false } },
  }
  const dialogue = createDialogueServer(runId, nodeId, {
    rows: [{ role: 'agent', text: '请补充验收标准', at: item.updatedAt }],
  })
  await routeApi(page, '**/api/pending-nodes**', route => route.fulfill({ json: { items: [item], total: 1, hasMore: false } }))
  await routeApi(page, '**/api/runs/**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/context')) return route.fulfill({ json: {
      ...run, type: 'clarify', clarify: run.clarifyByNode[nodeId],
    } })
    if (path.endsWith('/conversation-chain')) return route.fulfill({ status: 404, json: {} })
    if (path.endsWith('/artifacts')) return route.fulfill({ json: [] })
    if (path.endsWith('/events')) return route.fulfill({ json: { events: [], live: false } })
    return route.fulfill({ json: run })
  })
  await page.routeWebSocket('**/api/runs/*/events*', ws => ws.send(JSON.stringify(dialogue.frame())))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/workspace-config.html?view=${encodeURIComponent(`/runs/${runId}/nodes/${nodeId}`)}`)
  const input = page.getByTestId('clarify-input')
  await expect(page.getByTestId('conversation-title')).toHaveText(item.runTitle)
  await expect(input).toBeVisible()
  await expect(page.getByTestId('inbox-item-card')).toHaveCount(0)
  await expect(page.getByTestId('inbox-mobile-chat-back')).toHaveCount(0)
  await expect(page.getByTestId('gate-share-copy-btn-detail')).toHaveCount(0)
  await expect(page).toHaveTitle(/对话/)
  await input.fill('/com')
  const command = page.getByRole('listbox', { name: '斜杠命令' }).getByRole('option', { name: /压缩上下文/ })
  await command.click()
  await expect(input).toHaveValue('/compact')
  await input.fill('')

  await page.reload()
  await expect(page.getByTestId('conversation-title')).toHaveText(item.runTitle)
  await expect(input).toBeVisible()
  await expect(page.getByText('请补充验收标准', { exact: true })).toBeVisible()
  await input.fill('保留这份未发送的草稿')
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 844 })
    await expect(input).toBeVisible()
    await expect(input).toHaveValue('保留这份未发送的草稿')
  }
  await expect(page.getByTestId('inbox-item-card')).toHaveCount(0)
  await page.screenshot({ path: 'test-results/mobile-workflow-chat.png' })
})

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
  const picker = chat.getByTestId('solo-model-select')
  await picker.getByRole('button', { name: 'Model A' }).click()
  await chat.getByTestId(`solo-model-option-${id}`).click()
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

test('Solo opens a registered app and the pinned HTML from its thumbnail', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const session = { id: 'preview-check', title: 'Solo preview', agentName: 'Demo', status: 'running', artifactRunId: 'solo-preview-check', sandboxId: 42 }
  const runId = session.artifactRunId
  const content = '<!doctype html><html><body><h1>Solo preview smoke</h1></body></html>'
  const artifact = { id: 'art-demo', runId, nodeId: 'solo', name: 'demo.html', kind: 'html', sizeBytes: content.length, revision: 1, createdAt: '2026-11-03T00:00:00Z' }
  const registered = { runId, nodeId: 'solo', kind: 'port', port: 8899, label: 'Demo app', proxyUrl: '/preview/solo-preview-check/solo/8899/', healthy: true }
  await routeApi(page, '**/api/solo/sessions**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: [] })
    if (path.endsWith('/resources')) return route.fulfill({
      json: { runId, previewArtifact: artifact.name, artifacts: [artifact], preview: registered },
    })
    await route.fulfill({ json: session })
  })
  await routeApi(page, '**/api/artifacts/art-demo/content', (route) => route.fulfill({ json: { ...artifact, content } }))
  await routeApi(page, '**/api/artifacts/art-demo/versions', (route) => route.fulfill({ json: [] }))
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] })))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', (ws) => ws.send(JSON.stringify({ type: 'ready', url: 'http://127.0.0.1:8899/' })))

  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`/workspace-config.html?view=/solo/${session.id}`)
  await page.getByTestId('conversation-resource-toggle').click()
  await page.getByTestId('react-artifact-card-app').click()
  await expect(page.getByTestId('app-preview')).toBeVisible()

  await page.getByTestId('conversation-panel-toggle').click()
  const card = page.getByTestId('react-artifact-card-demo.html')
  await expect(card.locator('iframe')).toBeVisible()
  await card.locator('.artifact-card-cover').click()
  await expect(page.getByTestId('react-artifact-tab-demo.html')).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByTestId('react-artifact-preview-demo.html').frameLocator('iframe:visible').getByText('Solo preview smoke')).toBeVisible()
})

test('mobile Solo shows pending history and fetches thumbnails as the reader scrolls', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const session = { id: 'slow-history', title: 'Solo', agentName: 'Demo', status: 'running' }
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
  await routeApi(page, '**/api/solo/sessions**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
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
      return route.fulfill({ path: fileURLToPath(new URL('../../media/screenshots/artifacts.webp', import.meta.url)) })
    }
    if (path.includes('/film/')) return route.fulfill({ status: 404 })
    await route.fulfill({
      contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/7fkAAAAASUVORK5CYII=', 'base64'),
    })
  })
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] })))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/workspace-config.html?view=/solo/${session.id}`)
  const transcript = page.getByTestId('solo-transcript')
  await expect(page.getByTestId('solo-history-loading')).toBeVisible()
  await expect(page.getByTestId('solo-input')).toBeDisabled()
  await expect(transcript).toHaveAttribute('aria-busy', 'true')
  release()
  await expect(page.getByTestId('solo-history-loading')).toHaveCount(0)
  await expect(transcript.getByText('Latest message')).toBeInViewport()
  await expect(page.getByTestId('solo-input')).toBeEnabled()
  await expect(transcript.getByAltText('result')).toHaveAttribute('loading', 'lazy')
  await expect(transcript.getByText('End of reply')).toBeInViewport()
  releaseImage()
  await expect.poll(() => transcript.getByAltText('result').evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)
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

test('390px Solo keeps composer actions on one row and moves navigation into the header', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const session = { id: 'mobile-composer', title: 'Solo', agentName: 'Solo', status: 'running', sandboxId: 42 }
  await routeApi(page, '**/api/solo/sessions**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: [] })
    await route.fulfill({ json: session })
  })
  let chat: WebSocketRoute | undefined
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', (ws) => { chat = ws })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/workspace-config.html?view=/solo/${session.id}`)
  const plus = page.getByTestId('solo-plus')
  const send = page.getByTestId('solo-send')
  await expect(send).toBeVisible()
  await expect.poll(() => !!chat).toBe(true)
  chat!.send(JSON.stringify({ type: 'session', event: 'queue_state', seq: 1, busy: true, items: [] }))
  await expect(page.getByTestId('solo-stop')).toBeVisible()
  await expect(page.getByTestId('solo-stop-sandbox')).toBeHidden()
  const [plusBox, sendBox] = [await plus.boundingBox(), await send.boundingBox()]
  expect(Math.abs(plusBox!.y + plusBox!.height / 2 - (sendBox!.y + sendBox!.height / 2))).toBeLessThan(4)
  await expect(page.getByTestId('floating-nav-ball')).toBeHidden()
  await page.getByTestId('conversation-mobile-nav').click()
  await expect(page.getByTestId('mobile-nav-drawer')).toBeVisible()
})

test('Solo slash commands open in the composer and support keyboard and pointer selection', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const session = { id: 'slash-commands', title: 'Solo', agentName: 'Demo', status: 'running', skills: ['review'] }
  await routeApi(page, '**/api/solo/sessions**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: [] })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] })))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(`/workspace-config.html?view=/solo/${session.id}`)
  const input = page.getByTestId('solo-input')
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

test('a direct Solo preview streams the reply to a message with a picked element', async ({ page, context, baseURL }) => {
  test.setTimeout(60_000)
  await installWorkspaceApiDefaults(page)
  const grasp = new URL(baseURL!).origin
  const direct = grasp
  const session = { id: 'solo-chat-check', title: 'Solo preview', agentName: 'Demo', status: 'running', artifactRunId: 'solo-preview-chat-check', sandboxId: 42 }
  const runId = session.artifactRunId
  const ticket = { ticket: 'solo-preview-ticket', runId, nodeId: 'solo', expiresAt: '2099-01-01T00:00:00Z' }
  const token = 'solo-preview-token'
  const shareBodies: unknown[] = []
  const modelBodies: unknown[] = []
  let savedTurn: SoloMessage[] = []
  let publish: ((frame: object) => void) | undefined
  const previewUrl = direct + '/solo-preview-fixture'
  const registered = { runId, nodeId: 'solo', kind: 'port', port: 8899, label: 'Demo app', mode: 'direct', directUrl: previewUrl, healthy: true }
  await routeApi(page, '**/api/solo/sessions**', async (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: [] })
    if (path.endsWith('/embed-ticket')) return route.fulfill({ json: ticket })
    if (path.endsWith('/preview-share')) {
      const body = route.request().postDataJSON()
      shareBodies.push(body)
      return route.fulfill({ json: { url: `${grasp}/public/approvals/app#t=${body.chatMode}`, expiresAt: ticket.expiresAt } })
    }
    if (path.endsWith('/resources')) return route.fulfill({ json: { runId, artifacts: [], preview: registered } })
    await route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', (ws) => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] })))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', (ws) => ws.send(JSON.stringify({ type: 'ready', url: previewUrl })))
  await context.route(previewUrl, (route) => route.fulfill({
    contentType: 'text/html',
    body: `<h1 id="feature">Feature to edit</h1><script defer src="${grasp}/preview-pick.js"></script>`,
  }))
  await context.route(direct + '/__grasp/embed-origin?*', (route) => {
    expect(new URL(route.request().url()).searchParams.get('ticket')).toBe(ticket.ticket)
    return route.fulfill({ json: { origin: grasp, runId, nodeId: 'solo' } })
  })
  await context.route(`${grasp}/embed/runs/${runId}/nodes/solo/chat`, async (route) => {
    await route.fulfill({ response: await route.fetch({ url: grasp + '/live-entry-chat.html' }) })
  })
  await context.route(grasp + '/embed-api/session', (route) => {
    expect(route.request().postDataJSON()).toEqual({ ticket: ticket.ticket })
    return route.fulfill({ json: { kind: 'solo', token, runId, nodeId: 'solo', expiresAt: ticket.expiresAt } })
  })
  await context.route(grasp + '/embed-api/solo/' + runId + '**', (route) => {
    expect(route.request().headers().authorization).toBe(`Bearer ${token}`)
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/messages')) return route.fulfill({ json: [{
      id: 'existing', role: 'user', content: 'Previous Solo message',
      images: [{ mimeType: 'image/png', name: 'preview.png', ref: 'blob:fixture-image' }],
    }, { id: 'legacy', role: 'user', content: 'Legacy text\n\nSelected page elements:\n/ · #old' }, ...savedTurn] })
    if (path.endsWith('/messages/existing/blobs/fixture-image')) return route.fulfill({
      contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/7fkAAAAASUVORK5CYII=', 'base64'),
    })
    if (path.endsWith('/turns')) return route.fulfill({ json: { waiting: 1 } })
    if (path.endsWith('/model-catalog')) return route.fulfill({ json: previewModelCatalog })
    if (path.endsWith('/model')) {
      const body = route.request().postDataJSON()
      modelBodies.push(body)
      return route.fulfill({ json: { ...session, currentModelId: body.modelId, currentModelSet: true } })
    }
    return route.fulfill({ json: session })
  })
  await context.routeWebSocket(`**/embed-api/solo/${runId}/chat*`, (ws) => {
    publish = frame => ws.send(JSON.stringify(frame))
    publish({ type: 'session', event: 'queue_state', seq: 0, busy: false, items: [], status: 'running', sandboxId: session.sandboxId })
  })

  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`${grasp}/workspace-config.html?view=/solo/${session.id}`)
  await page.getByTestId('conversation-resource-toggle').click()
  await page.getByTestId('react-artifact-card-app').click()
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: grasp })
  await page.getByTestId('app-preview-share').click()
  const dialog = page.getByRole('dialog', { name: '分享应用预览' })
  await expect(dialog.getByRole('radio', { name: /独立会话/ })).toBeChecked()
  await dialog.getByRole('button', { name: '复制分享链接' }).click()
  await expect(dialog.getByRole('status')).toContainText('链接已复制')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(`${grasp}/public/approvals/app#t=isolated&lang=zh-CN`)
  await dialog.getByRole('radio', { name: /^主会话/ }).check()
  await dialog.getByRole('button', { name: '复制分享链接' }).click()
  await expect(dialog.getByRole('status')).toContainText('链接已复制')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(`${grasp}/public/approvals/app#t=main&lang=zh-CN`)
  expect(shareBodies).toEqual([{ port: 8899, chatMode: 'isolated' }, { port: 8899, chatMode: 'main' }])
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  const popup = page.waitForEvent('popup')
  await page.getByTestId('app-preview-direct-open').click()
  const preview = await popup
  const toolbar = preview.locator('grasp-preview-pick')
  const drawer = toolbar.frameLocator('[data-role="drawer"] iframe')
  await expect(drawer.getByText('Previous Solo message')).toBeVisible()
  await expectMessageRailGap(drawer.getByTestId('chat-message-rail-mark').first(), drawer.locator('[data-testid="solo-transcript"] > .chat-pane-column'))
  await expect(drawer.getByRole('img', { name: 'preview.png' })).toHaveAttribute('src', /^blob:/)
  await choosePreviewModel(drawer, 'model-b', 'Model B')
  expect(modelBodies).toEqual([{ modelId: 'model-b' }])
  await expect(drawer.getByTestId('solo-plus')).toBeVisible()
  await expectChatComposerInsets(drawer, 'solo-input')
  await drawer.getByTestId('solo-input').fill('Update this heading')
  await dropTextFile(drawer.getByTestId('solo-input'), 'solo-notes.txt', 'Solo notes')
  await expect(drawer.getByRole('button', { name: '预览附件：solo-notes.txt' })).toBeVisible()
  await drawer.getByRole('button', { name: '移除附件：solo-notes.txt' }).click()
  await expect(drawer.getByRole('button', { name: '预览附件：solo-notes.txt' })).toHaveCount(0)
  await drawer.getByTestId('solo-plus').click()
  await drawer.getByTestId('solo-plus-pick').click()
  await expect(toolbar.locator('[data-role="drawer"]')).toBeHidden()
  await preview.getByRole('heading', { name: 'Feature to edit' }).click()
  await expect(drawer.getByTestId('solo-preview-pick')).toContainText('#feature')
  await expect(drawer.getByTestId('solo-input')).toHaveValue('Update this heading')
  await expect(drawer.getByTestId('solo-plus-menu')).toHaveCount(0)
  const submitted = preview.waitForRequest(request => request.url().endsWith('/' + runId + '/turns'))
  await drawer.getByTestId('solo-send').click()
  const body = (await submitted).postDataJSON()
  expect(body.text).toBe('Update this heading')
  expect(body.annotations).toEqual([expect.objectContaining({ selector: '#feature' })])
  const transcript = drawer.getByTestId('solo-transcript')
  await expect(transcript.getByTestId('chat-message-annotations')).toHaveText(['#old', '#feature'])
  await expect(transcript.getByText('Selected page elements:')).toHaveCount(0)
  const activity = transcript.getByTestId('solo-agent-activity')
  await expect(activity).toContainText('等待沙箱就绪')
  const item = { id: 'submitted', text: body.text, images: [], annotations: body.annotations }
  publish?.({ type: 'session', event: 'turn_begin', seq: 1, item, userMsgId: item.id })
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
  await expect(transcript.getByTestId('solo-agent-message')).toHaveText(reply)
  const createdAt = new Date().toISOString()
  savedTurn = [
    { id: item.id, sessionId: session.id, role: 'user', content: item.text, annotations: item.annotations, createdAt },
    { id: 'reply', sessionId: session.id, role: 'assistant', content: reply, status: 'ok', createdAt },
  ]
  publish?.({ type: 'session', event: 'turn_done', seq: 4, userMsgId: item.id })
  await expect(activity).toHaveCount(0)
  await expect(transcript.getByTestId('solo-agent-message')).toHaveText(reply)
})

test('a signed-in workflow preview uses the regular chat model and reference pickers', async ({ page, baseURL }) => {
  test.skip(withoutReference, 'needs the reference plugin')
  test.setTimeout(45_000)
  const grasp = new URL(baseURL!).origin
  const key = 'entry-model-picker'
  const runId = 'live-e2e-' + key
  const modelPath = grasp + '/embed-api/runs/' + runId + '/nodes/preview'
  await page.addInitScript(() => localStorage.setItem('grasp-theme', 'dark'))
  await page.request.post(`${grasp}/__e2e/live/reset?key=${key}&caps=review`)
  await page.route(grasp + '/embed-api/session', async (route) => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...await response.json(), kind: 'session' } })
  })
  await page.route(modelPath + '/model-catalog', (route) => {
    expect(route.request().headers().authorization).toBe(`Bearer ${runId}`)
    return route.fulfill({ json: previewModelCatalog })
  })
  await page.route(modelPath + '/references/search?*', (route) => {
    expect(route.request().headers().authorization).toBe(`Bearer ${runId}`)
    const lane = new URL(route.request().url()).searchParams.get('lane')
    const items = lane === 'github' ? [previewIssue] : lane === 'discussion' ? [{
      ...previewIssue, kind: 'github_discussion', target: 'acme/web#23', number: 23, title: 'Design discussion',
      url: 'https://github.com/acme/web/discussions/23',
    }] : lane === 'artifact' ? [{ kind: 'artifact', target: 'art-design', title: 'design.md', fileKind: 'markdown' }] : []
    return route.fulfill({ json: { lane, items, total: items.length } })
  })
  let saved: unknown
  await page.route(new RegExp(modelPath + '/model(?:\\?.*)?$'), (route) => {
    if (route.request().method() === 'POST') {
      saved = route.request().postDataJSON()
      return route.fulfill({ json: { currentModelSet: true, currentConfigurationId: 'shared-config', currentModelId: 'model-b' } })
    }
    return route.fulfill({ json: { currentModelSet: false } })
  })
  await page.goto(`${grasp}/live-variants.html?key=${key}`)
  const chat = page.frameLocator('grasp-preview-pick [data-role="drawer"] iframe')
  await expect(chat.getByTestId('clarify-attach-btn')).toBeVisible({ timeout: 15_000 })
  const picker = chat.getByTestId('solo-model-select')
  await picker.getByRole('button', { name: 'Model A' }).click()
  const claudeTrigger = picker.locator('[data-vendor-mark="anthropic"] img')
  const claudeOption = chat.getByTestId('solo-model-option-model-a').locator('img')
  const geminiOption = chat.getByTestId('solo-model-option-model-b')
  const themeButton = page.locator('grasp-preview-pick [data-role="drawer-theme"]')
  await expect(chat.locator('html')).not.toHaveClass(/\blight\b/)
  await themeButton.click()
  await expect(chat.locator('html')).toHaveClass(/\blight\b/)
  await expect(claudeTrigger).toHaveCSS('filter', 'none')
  await expect(claudeOption).toHaveCSS('filter', 'none')
  await expect(geminiOption.locator('img')).toHaveCSS('filter', 'none')
  await themeButton.click()
  await expect(claudeTrigger).toHaveCSS('filter', 'invert(1)')
  await expect(claudeOption).toHaveCSS('filter', 'invert(1)')
  await expect(geminiOption.locator('img')).toHaveCSS('filter', 'none')
  await geminiOption.click()
  await expect(picker).toContainText('Model B')
  expect(saved).toEqual({ iteration: 1, configurationId: 'shared-config', modelId: 'model-b', reasoningEffort: '' })
  const input = chat.getByTestId('clarify-input')
  await input.fill('Please check @')
  await chat.getByTestId('solo-reference-option-acme/web#12').click()
  await input.fill((await input.inputValue()) + '@')
  await chat.getByTestId('solo-reference-tab-discussion').click()
  await chat.getByTestId('solo-reference-option-acme/web#23').click()
  await input.fill((await input.inputValue()) + '@')
  await chat.getByTestId('solo-reference-tab-artifact').click()
  await chat.getByTestId('solo-reference-option-art-design').click()
  const sent = page.waitForRequest(request => request.url().endsWith('/public/approvals/reply'))
  await input.press('Enter')
  expect((await sent).postDataJSON().references).toEqual([
    { kind: 'github_issue', target: 'acme/web#12' },
    { kind: 'github_discussion', target: 'acme/web#23' },
    { kind: 'artifact', target: 'art-design' },
  ])
})

test('anonymous shares open the direct app and use its floating chat in both modes', async ({ browser, baseURL }) => {
  test.setTimeout(60_000)
  const anonymous = await browser.newContext({ viewport: { width: 390, height: 820 }, locale: 'en-US' })
  try {
    await anonymous.addInitScript(() => { if (!localStorage.getItem('grasp-locale')) localStorage.setItem('grasp-locale', 'en') })
    const grasp = new URL(baseURL!).origin
    const direct = 'http://127.0.0.1:19084'
    const previewUrl = direct + '/shared-app-fixture'
    const url = grasp + '/public/approvals/app'
    const runId = 'run-shared-app'
    const mainToken = 'a'.repeat(64)
    const guestToken = 'b'.repeat(64)
    const mainSession = 'drawer-main'
    const guestSession = 'drawer-isolated'
    const expiresAt = '2099-01-01T00:00:00Z'
    await anonymous.route(url, async (route) => {
      await route.fulfill({ response: await route.fetch({ url: grasp + '/live-entry-chat.html' }) })
    })
    await anonymous.route(url + '/open', (route) => {
      const headers = route.request().headers()
      expect(headers.cookie).toBeUndefined()
      expect(headers['x-gate-share-requested']).toBe('1')
      expect([mainToken, guestToken]).toContain(headers['x-gate-share-token'])
      const ticket = headers['x-gate-share-token'] === mainToken ? 'one-use-main' : 'one-use-guest'
      return route.fulfill({ json: { directUrl: previewUrl, ticket, expiresAt, runId, nodeId: 'solo' } })
    })
    await anonymous.route(previewUrl, (route) => route.fulfill({
      contentType: 'text/html',
      body: '<h1 id="app-title">Shared app fixture</h1><script defer src="/__grasp/preview-pick.js"></script>',
    }))
    await anonymous.route(direct + '/__grasp/preview-pick.js', async (route) => {
      await route.fulfill({ response: await route.fetch({ url: grasp + '/preview-pick.js' }) })
    })
    await anonymous.route(direct + '/__grasp/embed-origin?*', (route) => {
      const params = new URL(route.request().url()).searchParams
      expect(['one-use-main', 'one-use-guest']).toContain(params.get('ticket'))
      expect(params.get('node')).toBe('solo')
      return route.fulfill({ json: { origin: grasp, runId, nodeId: 'solo', kind: 'app-preview' } })
    })
    await anonymous.route(grasp + '/embed/runs/' + runId + '/nodes/solo/shared-chat', async (route) => {
      await route.fulfill({ response: await route.fetch({ url: grasp + '/live-entry-chat.html' }) })
    })
    await anonymous.route(grasp + '/embed/runs/' + runId + '/nodes/solo/image', async route => {
      await route.fulfill({ response: await route.fetch({ url: grasp + '/live-entry-chat.html' }) })
    })
    await anonymous.route(url + '/images/main-image/0', route => route.fulfill({ contentType: 'image/png',
      body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64') }))
    await anonymous.route(grasp + '/embed-api/session', (route) => {
      const { ticket } = route.request().postDataJSON()
      return route.fulfill({ json: {
        kind: 'app-preview', token: ticket === 'one-use-main' ? mainSession : guestSession, runId, nodeId: 'solo', expiresAt,
      } })
    })
    await anonymous.route(url + '/session', (route) => {
      const token = route.request().headers()['x-gate-share-token']
      expect([mainSession, guestSession]).toContain(token)
      return route.fulfill({ json: { ticket: 'guest-chat-ticket', chatMode: token === mainSession ? 'main' : 'isolated', agentName: 'Demo' } })
    })
    await anonymous.route(url + '/references/search?*', route => {
      expect(new URL(route.request().url()).searchParams.get('lane')).toBe('github')
      return route.fulfill({ json: { lane: 'github', items: [previewIssue] } })
    })
    const mainRows: PreviewChatRow[] = [{ id: 'main-history', role: 'user', text: 'Original main conversation' },
      { id: 'main-image', role: 'user', text: 'Shared screenshot', images: [{ mimeType: 'image/png', name: 'Shared.png' }] },
      { id: 'main-audio', role: 'user', text: 'Shared recording', images: [{ mimeType: 'audio/wav', name: 'voice.wav', sizeBytes: waveFixture().length }] }]
    let mainQueue: PreviewChatQueueItem[] = [{ id: 'queued-first', text: 'First waiting message', images: [{ mimeType: 'image/png' }] },
      { id: 'queued-second', text: 'Second waiting message' }]
    const queueSent = new WeakMap<WebSocketRoute, string>()
    const mainSockets = new Map<WebSocketRoute, PreviewChatRow[] | undefined>()
    let mainBusy = false
    const activeMainTurn = () => mainRows.find(row => row.streaming)?.id || ''
    const publishMain = () => {
      for (const [ws, previous] of mainSockets) {
        if (!previous) ws.send(JSON.stringify({ type: 'snapshot', history: { rows: mainRows, queue: mainQueue, busy: mainBusy, activeTurnId: activeMainTurn() } }))
        else {
          let start = 0
          while (start < previous.length && start < mainRows.length && JSON.stringify(previous[start]) === JSON.stringify(mainRows[start])) start++
          ws.send(JSON.stringify({ type: 'tail', start, rows: mainRows.slice(start), busy: mainBusy, activeTurnId: activeMainTurn(),
            queue: queueSent.get(ws) !== JSON.stringify(mainQueue) ? mainQueue : undefined }))
        }
        mainSockets.set(ws, structuredClone(mainRows))
        queueSent.set(ws, JSON.stringify(mainQueue))
      }
    }
    let mainStops = 0
    let rejectStaleStop = false
    const mainCancelTargets: string[] = []
    await anonymous.route(url + '/main-chat/cancel', route => {
      expect(route.request().headers()['x-gate-share-token']).toBe(mainSession)
      expect(route.request().method()).toBe('POST')
      const { turnId } = route.request().postDataJSON()
      mainCancelTargets.push(turnId)
      expect(turnId).toBe(activeMainTurn())
      if (rejectStaleStop) {
        rejectStaleStop = false
        const old = mainRows.find(row => row.streaming)!
        old.streaming = false
        old.endedAt = new Date().toISOString()
        mainRows.push({ id: 'owner-next-user', role: 'user', text: 'Next owner request' },
          { id: 'owner-next', role: 'assistant', text: 'Next owner reply', streaming: true, startedAt: new Date().toISOString() })
        // The viewer has not received the new turn yet; the Stop response
        // must trigger a history refresh without cancelling its replacement.
        return route.fulfill({ status: 409, json: { error: 'turn_changed', code: 'turn_changed' } })
      }
      mainStops++
      for (const row of mainRows) {
        if (!row.streaming) continue
        row.streaming = false
        row.interrupted = true
        row.endedAt = new Date().toISOString()
      }
      mainBusy = false
      mainQueue = []
      publishMain()
      return route.fulfill({ json: { ok: true } })
    })
    await anonymous.route(url + '/images/main-audio/0', route => {
      expect(route.request().headers()['x-gate-share-token']).toBe(mainSession)
      return route.fulfill({ contentType: 'audio/wav', body: waveFixture() })
    })
    await anonymous.route(url + '/images/main-new/0', route => {
      expect(route.request().headers()['x-gate-share-token']).toBe(mainSession)
      return route.fulfill({ contentType: 'text/plain', body: 'Main notes' })
    })
    await anonymous.routeWebSocket('**/public/approvals/app/main-events', ws => {
      mainSockets.set(ws, undefined)
      ws.onClose(() => { mainSockets.delete(ws) })
      publishMain()
    })
    await anonymous.route(url + '/main-chat', (route) => {
      expect(route.request().headers()['x-gate-share-token']).toBe(mainSession)
      if (route.request().method() === 'POST') {
        const { text, annotations, images, references } = route.request().postDataJSON()
        expect(text).toContain('A message for the main conversation')
        expect(annotations).toEqual([expect.objectContaining({ selector: '#app-title' })])
        expect(references).toEqual([{ kind: 'github_issue', target: 'acme/web#12' }])
        expect(images).toEqual([expect.objectContaining({ name: 'main-notes.txt', data: Buffer.from('Main notes').toString('base64') })])
        mainRows.push({ id: 'main-new', role: 'user', text, annotations, images: [{ name: 'main-notes.txt', mimeType: 'text/plain' }], references: [previewIssue] })
        publishMain()
        return route.fulfill({ json: { ok: true } })
      }
      return route.fulfill({ json: { rows: mainRows, queue: mainQueue, busy: mainBusy, activeTurnId: activeMainTurn() } })
    })
    let mainChoice = { currentModelSet: false, currentConfigurationId: 'shared-config', currentModelId: '' }
    const modelWrites: string[] = []
    await anonymous.route(url + '/model-catalog', (route) => {
      const token = route.request().headers()['x-gate-share-token']
      if (token === mainSession) return route.fulfill({ json: previewModelCatalog })
      expect(token).toBe(guestSession)
      return route.fulfill({ json: { runtime: {
        default: 'model-a', models: [{ id: 'model-a', name: 'Model A' }, { id: 'model-b', name: 'Model B' }],
      } } })
    })
    await anonymous.route(url + '/model', (route) => {
      expect(route.request().headers()['x-gate-share-token']).toBe(mainSession)
      if (route.request().method() === 'POST') {
        const body = route.request().postDataJSON()
        expect(body.configurationId).toBe('shared-config')
        mainChoice = { ...mainChoice, currentModelSet: true, currentModelId: body.modelId }
        modelWrites.push('main:' + body.modelId)
      }
      return route.fulfill({ json: mainChoice })
    })
    let guestSocket: WebSocketRoute | undefined
    let guestConnections = 0, guestTurns = 0, guestStops = 0, guestTurnId = ''
    await anonymous.routeWebSocket('**/public/approvals/app/guest-chat', (ws) => {
      guestConnections++
      ws.onMessage((data) => {
        const body = JSON.parse(String(data))
        if (body.type === 'cancel') {
          expect(body.id).toBe(guestTurnId)
          guestStops++
          ws.send(JSON.stringify({ type: 'done', text: 'Reply before cancellation', interrupted: true, failed: true, endedAt: new Date().toISOString() }))
          return
        }
        if ('modelId' in body) {
          expect(body).toEqual({ modelId: 'model-b', reasoningEffort: '' })
          modelWrites.push('guest:' + body.modelId)
          ws.send(JSON.stringify({ type: 'model', ok: true }))
          return
        }
        guestTurns++
        guestTurnId = body.id
        expect(guestTurnId).toBeTruthy()
        expect(body.text).toContain('A separate idea')
        if (guestTurns > 1) {
          ws.send(JSON.stringify({ type: guestTurns === 2 ? 'reply' : 'done', text: guestTurns === 2 ? 'Reply before cancellation' : 'Reply after cancellation' }))
          return
        }
        expect(body.annotations).toEqual([expect.objectContaining({ selector: '#app-title' })])
        expect(body.references).toEqual([{ kind: 'github_issue', target: 'acme/web#12' }])
        expect(body.images).toEqual([expect.objectContaining({ name: 'guest-notes.txt', data: Buffer.from('Guest notes').toString('base64') })])
        guestSocket = ws
        ws.send(JSON.stringify({ type: 'reply', text: '', parts: [{ kind: 'thought', text: 'Check the selected heading' }], startedAt: '2026-11-04T02:00:00Z' }))
      })
    })

    const main = await anonymous.newPage()
    await main.goto(url + '#t=' + mainToken + '&lang=zh-CN')
    await expect(main).toHaveURL(previewUrl)
    await expect(main.getByRole('heading', { name: 'Shared app fixture' })).toBeVisible()
    const mainToolbar = main.locator('grasp-preview-pick')
    const bar = mainToolbar.locator('[data-role="bar"]')
    const grip = mainToolbar.locator('[data-role="bar-grip"]')
    const original = (await bar.boundingBox())!
    const handle = (await grip.boundingBox())!
    await main.mouse.move(handle.x + handle.width / 2, handle.y + handle.height / 2)
    await main.mouse.down()
    await main.mouse.move(handle.x - 70, handle.y - 130, { steps: 5 })
    await main.mouse.up()
    const moved = (await bar.boundingBox())!
    expect(moved.x).toBeLessThan(original.x - 50)
    expect(moved.y).toBeLessThan(original.y - 100)
    await main.reload()
    await expect.poll(() => bar.boundingBox()).toEqual(moved)
    await grip.press('ArrowDown')
    await expect.poll(async () => (await bar.boundingBox())?.y).toBe(moved.y + 16)
    const mainDrawer = mainToolbar.frameLocator('[data-role="drawer"] iframe')
    await expect(mainToolbar.locator('[data-role="chat"]')).toHaveText('对话')
    await expect(mainDrawer.locator('html')).toHaveAttribute('lang', 'zh-CN')
    expect(await mainDrawer.locator('html').evaluate(() => localStorage.getItem('grasp-locale'))).toBe('en')
    await expect(mainDrawer.getByTestId('shared-app-chat-input')).toHaveAttribute('placeholder', /给 Demo 发消息/)
    await expect(mainToolbar.locator('[data-role="artifact"]')).toBeHidden()
    await expect(mainDrawer.getByText('Original main conversation')).toBeVisible()
    const queuePanel = mainDrawer.getByTestId('shared-app-chat-queue')
    await expect(queuePanel.getByTestId('clarify-queue-item')).toHaveCount(2)
    await expect(queuePanel.getByTestId('clarify-queue-item').first()).toContainText('First waiting message')
    await expect(queuePanel.getByTestId('clarify-queue-edit')).toHaveCount(0)
    mainQueue = [...mainQueue].reverse()
    publishMain()
    await expect(queuePanel.getByTestId('clarify-queue-item').first()).toContainText('Second waiting message')
    await main.reload()
    await expect(queuePanel.getByTestId('clarify-queue-item').first()).toContainText('Second waiting message')
    mainQueue = []
    publishMain()
    await expect(queuePanel).toHaveCount(0)
    await mainDrawer.getByRole('button', { name: /Shared\.png/ }).click()
    const imageModal = mainToolbar.locator('[data-role="image-modal"]')
    await expect(imageModal).toBeVisible()
    const picture = imageModal.frameLocator('iframe')
    await expect(picture.getByTestId('embed-image-preview-img')).toBeVisible()
    await expect(picture.locator('html')).toHaveAttribute('lang', 'zh-CN')
    expect(await mainToolbar.locator('[data-role="artifact-mask"]').evaluate(el => Number(getComputedStyle(el).zIndex))).toBeGreaterThan(
      await mainToolbar.locator('[data-role="drawer"]').evaluate(el => Number(getComputedStyle(el).zIndex)))
    const phoneImage = (await imageModal.boundingBox())!
    expect(phoneImage.x).toBeCloseTo(16)
    expect(phoneImage.width).toBeCloseTo(358)
    await main.setViewportSize({ width: 1440, height: 1000 })
    await expect.poll(async () => (await imageModal.boundingBox())?.width).toBe(960)
    expect((await imageModal.boundingBox())!.x).toBeCloseTo(240)
    await picture.locator('body').press('Escape')
    await expect(imageModal).toBeHidden()
    await expect(mainToolbar.locator('[data-role="drawer"]')).toBeVisible()
    await mainDrawer.getByRole('button', { name: '预览附件：voice.wav' }).click()
    const audio = mainDrawer.locator('audio[data-testid="attachment-media-player"]')
    await expect.poll(() => audio.evaluate((el: HTMLMediaElement) => el.readyState)).toBeGreaterThanOrEqual(1)
    await expect(audio.locator('source')).toHaveAttribute('src', /^blob:/)
    await expect(mainDrawer.getByTestId('attachment-download')).toHaveAttribute('download', 'voice.wav')
    await mainDrawer.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).click()
    await expect(mainDrawer.getByRole('dialog', { includeHidden: true })).toHaveCount(0)
    await main.setViewportSize({ width: 390, height: 820 })
    await choosePreviewModel(mainDrawer, 'model-b', 'Model B')
    await expect.poll(() => modelWrites).toEqual(['main:model-b'])
    const mainInput = mainDrawer.getByTestId('shared-app-chat-input')
    await mainInput.fill('Draft before picking')
    await mainDrawer.getByTestId('shared-app-chat-plus').click()
    await expect(mainDrawer.getByTestId('shared-app-chat-plus-pick')).toHaveText('取点')
    await mainDrawer.getByTestId('shared-app-chat-plus-pick').click()
    await expect(mainToolbar.locator('[data-role="drawer"]')).toBeHidden()
    await main.keyboard.press('Escape')
    await expect(mainInput).toBeVisible()
    await expect(mainInput).toHaveValue('Draft before picking')
    await mainDrawer.getByTestId('shared-app-chat-plus').click()
    await mainDrawer.getByTestId('shared-app-chat-plus-pick').click()
    await main.getByRole('heading', { name: 'Shared app fixture' }).click()
    await expect(mainDrawer.getByTestId('shared-app-chat-pick')).toContainText('#app-title')
    await expectChatComposerInsets(mainDrawer, 'shared-app-chat-input')
    await expect(mainInput).toHaveValue('Draft before picking')
    await mainInput.fill('A message for the main conversation @')
    await mainDrawer.getByTestId('solo-reference-option-acme/web#12').click()
    await mainDrawer.getByTestId('shared-app-chat-plus').click()
    await expect(mainDrawer.getByTestId('shared-app-chat-plus-upload')).toBeVisible()
    await expect(mainDrawer.getByTestId('shared-app-chat-plus-session')).toHaveCount(0)
    await dropTextFile(mainInput, 'main-notes.txt', 'Main notes')
    await expect(mainDrawer.getByText('main-notes.txt')).toBeVisible()
    await mainDrawer.getByTestId('shared-app-chat-send').click()
    await expect(mainDrawer.getByText('A message for the main conversation')).toBeVisible()
    const sentBubble = mainDrawer.locator('.chat-user-message').filter({ hasText: 'A message for the main conversation' })
    await expect(sentBubble.getByTestId('chat-message-annotations')).toHaveText('#app-title')
    await expect(mainDrawer.getByText('Selected page elements:')).toHaveCount(0)
    const mainReply: PreviewChatRow = {
      id: 'main-streaming', role: 'assistant', text: '', streaming: true, startedAt: '2026-11-04T02:00:00Z',
      parts: [{ kind: 'thought', text: 'Inspecting the page' }],
    }
    mainRows.push(mainReply)
    mainBusy = true
    publishMain()
    await expect(mainDrawer.getByTestId('agent-timeline-thought')).toContainText('Inspecting the page')
    mainReply.parts!.push({ kind: 'tool', title: 'read_file', status: 'in_progress' })
    publishMain()
    await expect(mainDrawer.getByTestId('agent-tool-group')).toBeVisible()
    mainReply.text = 'The heading is being updated'
    mainReply.parts!.push({ kind: 'message', text: mainReply.text })
    publishMain()
    await expect(mainDrawer.getByText(mainReply.text, { exact: true })).toBeVisible()
    mainReply.text = 'The heading is now updated'
    mainReply.parts![1]!.status = 'completed'
    mainReply.parts![2]!.text = mainReply.text
    mainReply.streaming = false
    mainReply.at = mainReply.endedAt = '2026-11-04T02:00:46Z'
    mainReply.execution = { agentName: 'Recorded Agent', backend: 'opencode', modelId: 'recorded-model', startedAt: mainReply.startedAt }
    mainReply.usage = { inputTokens: 123, outputTokens: 45, cacheReadTokens: 0, cacheWriteTokens: 0 }
    mainReply.durationMs = 46000
    mainBusy = false
    publishMain()
    await expect(mainDrawer.getByText(mainReply.text, { exact: true })).toBeVisible()
    await expect(mainDrawer.getByTestId('agent-timeline-elapsed')).toContainText('46s')
    await mainDrawer.getByTestId('chat-message-info').click()
    const info = mainDrawer.getByTestId('chat-message-info-panel')
    await expect(info.locator('[data-info-row="agent"] dd')).toHaveText('Recorded Agent')
    await expect(info.locator('[data-info-row="model"] dd')).toHaveText('recorded-model')
    await expect(info.getByTestId('chat-message-token-total')).toHaveText('168')
    await mainDrawer.locator('body').press('Escape')
    await mainDrawer.getByTestId('agent-timeline-elapsed').click()
    await expect(mainDrawer.getByTestId('agent-tool-group')).toBeVisible()
    await main.reload()
    await expect(sentBubble.getByTestId('chat-message-annotations')).toHaveText('#app-title')
    await expect(mainDrawer.getByText('main-notes.txt')).toBeVisible()
    await expect(mainDrawer.locator('html')).toHaveAttribute('lang', 'zh-CN')
    expect(await mainDrawer.locator('html').evaluate(() => localStorage.getItem('grasp-locale'))).toBe('en')
    await expect(mainDrawer.getByTestId('agent-timeline-elapsed')).toContainText('46s')
    mainRows.push({ id: 'owner-current', role: 'user', text: 'Owner request to cancel' },
      { id: 'owner-partial', role: 'assistant', text: 'Owner partial reply', streaming: true, startedAt: new Date().toISOString() })
    mainBusy = true
    rejectStaleStop = true
    publishMain()
    await mainInput.fill('Keep this draft after stopping')
    await expect(mainDrawer.getByText(/停止 Solo 或评审回复会清空所有人的排队消息/)).toBeVisible()
    await expect(mainDrawer.getByTestId('shared-app-chat-stop')).toBeEnabled()
    await mainDrawer.getByTestId('shared-app-chat-stop').click()
    await expect(mainDrawer.getByText('Next owner reply', { exact: true })).toBeVisible()
    expect(mainStops).toBe(0)
    await expect(mainInput).toHaveValue('Keep this draft after stopping')
    await mainDrawer.getByTestId('shared-app-chat-stop').click()
    await expect.poll(() => mainStops).toBe(1)
    expect(mainCancelTargets).toEqual(['owner-partial', 'owner-next'])
    await expect(mainDrawer.getByTestId('shared-app-chat-stop')).toHaveCount(0)
    await expect(mainInput).toHaveValue('Keep this draft after stopping')
    await expect(mainDrawer.getByText('Owner partial reply', { exact: true })).toBeVisible()
    await mainToolbar.locator('[data-role="chat"]').click()
    await expect(mainToolbar.locator('[data-role="drawer"]')).toBeHidden()

    const guest = await anonymous.newPage()
    await guest.goto(url + '#t=' + guestToken + '&lang=en')
    await expect(guest).toHaveURL(previewUrl)
    const guestToolbar = guest.locator('grasp-preview-pick')
    const guestDrawer = guestToolbar.frameLocator('[data-role="drawer"] iframe')
    await expect(guestToolbar.locator('[data-role="chat"]')).toHaveText('Chat')
    await expect(guestDrawer.locator('html')).toHaveAttribute('lang', 'en')
    await guestDrawer.getByTestId('shared-app-chat-plus').click()
    await expect(guestDrawer.getByTestId('shared-app-chat-plus-pick')).toHaveText('Pick an element')
    await guestDrawer.getByTestId('shared-app-chat-plus-pick').click()
    await expect(guestToolbar.locator('[data-role="drawer"]')).toBeHidden()
    await guest.getByRole('heading', { name: 'Shared app fixture' }).click()
    await expect(guestDrawer.getByTestId('shared-app-chat-pick')).toContainText('#app-title')
    await choosePreviewModel(guestDrawer, 'model-b', 'Model B')
    await expect.poll(() => modelWrites).toEqual(['main:model-b', 'guest:model-b'])
    await expect(guestDrawer.getByText('Original main conversation')).toHaveCount(0)
    await guestDrawer.getByTestId('shared-app-chat-input').fill('A separate idea @')
    await guestDrawer.getByTestId('solo-reference-option-acme/web#12').click()
    await guestDrawer.locator('input[type="file"]').setInputFiles({ name: 'guest-notes.txt', mimeType: 'text/plain', buffer: Buffer.from('Guest notes') })
    await expect(guestDrawer.getByText('guest-notes.txt')).toBeVisible()
    await guestDrawer.getByTestId('shared-app-chat-send').click()
    await expect(guestDrawer.getByTestId('agent-timeline-thought')).toContainText('Check the selected heading')
    const guestParts = [{ kind: 'thought' as const, text: 'Check the selected heading' }, { kind: 'tool' as const, title: 'edit_file', status: 'in_progress' }]
    guestSocket!.send(JSON.stringify({ type: 'reply', text: '', parts: guestParts }))
    await expect(guestDrawer.getByTestId('agent-tool-group')).toBeVisible()
    guestSocket!.send(JSON.stringify({ type: 'reply', text: 'Visitor-only', parts: [...guestParts, { kind: 'message', text: 'Visitor-only' }] }))
    await expect(guestDrawer.getByText('Visitor-only', { exact: true })).toBeVisible()
    guestParts[1]!.status = 'completed'
    guestSocket!.send(JSON.stringify({ type: 'done', text: 'Visitor-only reply', parts: [...guestParts, { kind: 'message', text: 'Visitor-only reply' }], endedAt: '2026-11-04T02:00:46Z',
      execution: { agentName: 'Recorded Guest', backend: 'opencode', modelId: 'guest-recorded-model' }, durationMs: 46000,
      usage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0 } }))
    await expect(guestDrawer.getByText('Visitor-only reply')).toBeVisible()
    await expect(guestDrawer.getByTestId('agent-timeline-elapsed')).toContainText('46s')
    await guestDrawer.getByTestId('chat-message-info').click()
    const guestInfo = guestDrawer.getByTestId('chat-message-info-panel')
    await expect(guestInfo.locator('[data-info-row="agent"] dd')).toHaveText('Recorded Guest')
    await expect(guestInfo.locator('[data-info-row="model"] dd')).toHaveText('guest-recorded-model')
    await expect(guestInfo.getByTestId('chat-message-token-total')).toHaveText('0')
    await guestDrawer.locator('body').press('Escape')
    await guestDrawer.getByTestId('agent-timeline-elapsed').click()
    await expect(guestDrawer.getByTestId('agent-tool-group')).toBeVisible()
    await expect(guestDrawer.getByTestId('chat-message-annotations')).toHaveText('#app-title')
    await expect(guestDrawer.getByText('Selected page elements:')).toHaveCount(0)
    const guestInput = guestDrawer.getByTestId('shared-app-chat-input')
    await guestInput.fill('A separate idea to cancel')
    await guestDrawer.getByTestId('shared-app-chat-send').click()
    await expect(guestDrawer.getByText('Reply before cancellation', { exact: true })).toBeVisible()
    await guestInput.fill('Keep the guest draft')
    await guestDrawer.getByTestId('shared-app-chat-stop').click()
    await expect.poll(() => guestStops).toBe(1)
    await expect(guestDrawer.getByTestId('shared-app-chat-stop')).toHaveCount(0)
    await expect(guestInput).toHaveValue('Keep the guest draft')
    await expect(guestDrawer.getByText('Reply before cancellation', { exact: true })).toBeVisible()
    await expect(guestDrawer.getByRole('alert')).toHaveCount(0)
    await guestInput.fill('A separate idea after stopping')
    await guestDrawer.getByTestId('shared-app-chat-send').click()
    await expect(guestDrawer.getByText('Reply after cancellation', { exact: true })).toBeVisible()
    expect(guestConnections).toBe(1)
    await guest.reload()
    await expect(guestDrawer.getByTestId('shared-app-chat-input')).toBeVisible()
    await expect(guestDrawer.locator('html')).toHaveAttribute('lang', 'en')
    await expect(guestDrawer.getByText('Visitor-only reply')).toHaveCount(0)
    await expect(guestDrawer.getByText('Original main conversation')).toHaveCount(0)
  } finally {
    await anonymous.close()
  }
})
