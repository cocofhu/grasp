import { test, expect, type FrameLocator, type Page, type WebSocketRoute } from '@playwright/test'
import { fileURLToPath } from 'node:url'
import type { SoloMessage } from '../src/lib/api/apiTypes'
import type { Locator } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'
import { dropTextFile, waveFixture } from './helpers/attachmentFiles'
import { withoutReference } from './helpers/plugins'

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

for (const [width, lang] of [[390, 'zh-CN'], [320, 'en']] as const) {
  test(`Solo keeps the context notice on one line and shows details only after success (${width}px, ${lang})`, async ({ page }) => {
    await installWorkspaceApiDefaults(page)
    const session = { id: 'compact', title: 'Solo', agentName: 'Demo', status: 'running' }
    const base = { sessionId: session.id, createdAt: '2026-12-17T10:00:00Z' }
    const messages: SoloMessage[] = [
      { ...base, id: 'c1', role: 'system', status: 'context_compact', content: '/compact' },
      { ...base, id: 'u1', role: 'user', content: '继续整理需求' },
      { ...base, id: 'a1', role: 'assistant', status: 'ok', content: '已整理。' },
      { ...base, id: 'c2', role: 'system', status: 'context_compact', content: '/compact' },
    ]
    await routeApi(page, '**/api/solo/sessions**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/solo/sessions') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: messages })
      await route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/solo/sessions/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] })))
    await page.setViewportSize({ width, height: 844 })
    await page.goto(`/workspace-config.html?lang=${lang}&view=/solo/${session.id}`)
    const en = lang === 'en'
    const notices = page.getByTestId('chat-context-notice')
    await expect(notices).toHaveCount(2)
    await expect(notices.last()).toHaveText(en ? 'Context compacts next turn' : '下一轮将使用精简上下文')
    const applied = notices.first()
    const status = applied.getByRole('status')
    const toggle = applied.getByRole('button')
    const detail = applied.getByText(en ? 'Key requirements and recent messages were kept.' : '已保留关键要求和近期对话。')
    await expect(status).toHaveText(en ? 'Context compacted' : '上下文已压缩')
    await expect(toggle).toHaveAccessibleName(en ? 'Show details' : '查看详情')
    await expect(detail).toBeHidden()
    await page.evaluate(() => document.fonts.ready)
    const [label, button] = await Promise.all([status.boundingBox(), toggle.boundingBox()])
    expect(Math.abs(label!.y + label!.height / 2 - button!.y - button!.height / 2)).toBeLessThan(2)
    expect(label!.height).toBeLessThan(button!.height)
    await toggle.click()
    await expect(detail).toBeVisible()
    await expect(toggle).toHaveAccessibleName(en ? 'Hide details' : '收起详情')
    await toggle.press('Escape')
    await expect(detail).toBeHidden()
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  })
}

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
    return route.fulfill({ json: { origin: grasp, runId, nodeId: 'solo', kind: 'solo' } })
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
  await expect(page.getByTestId('app-preview-share')).toHaveCount(0)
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
