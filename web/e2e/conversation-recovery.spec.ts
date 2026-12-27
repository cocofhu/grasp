import { expect, test, type Page } from '@playwright/test'
import { once } from 'node:events'
import { fileURLToPath } from 'node:url'
import { WebSocketServer, type WebSocket } from 'ws'
import { mockInstallationApi } from './helpers/installationApiDefaults'

const id = 'chat-recovery'
const streamId = id + '-1'
const session = { id, title: 'Recovery', agentName: 'Demo', status: 'running', busy: false, waiting: 0 }
const agent = { name: session.agentName, modelBinding: { kind: 'configuration', configurationId: 'demo' } }
const models = [{ id: 'model', name: 'Model' }]
const configurations = [{
  id: 'demo', name: 'Demo', state: 'active', backend: 'claude_code',
  binding: { kind: 'platform', credentialId: 'test', modelId: 'model' },
}]
const control = (event: string, seq: number, fields: object) =>
  ({ type: 'session', sessionGeneration: 1, revision: seq + 2, event, seq, ...fields })
const delta = (seq: number, userMsgId: string, turnSeq: number, text: string) => ({
  type: 'acp', seq, userMsgId, turnSeq,
  data: { op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } } } },
})
const send = (ws: WebSocket, frame: object) => ws.send(JSON.stringify(frame))
const transcript = (page: Page) => page.getByTestId('conversation-transcript')
const input = (page: Page) => page.getByTestId('conversation-input')
const historyReady = (page: Page) => page.waitForResponse(r =>
  new URL(r.url()).pathname.endsWith(`/conversations/${id}/messages`) && r.ok())

async function enter(page: Page, embedded: boolean, port: number) {
  // Keep Chromium's native handshake, close events and subprotocols. Only the
  // destination of the conversation socket changes to the test listener.
  await page.addInitScript(port => {
    window.WebSocket = class extends WebSocket {
      constructor(raw: string | URL, protocols?: string | string[]) {
        const url = new URL(raw, location.href)
        if (/\/conversations\/[^/]+\/chat$/.test(url.pathname)) url.port = String(port)
        super(url, protocols)
      }
    }
  }, port)
  if (embedded) {
    const entry = fileURLToPath(new URL('../src/main.ts', import.meta.url))
    await page.route(`**/embed/sessions/${id}/chat`, route => route.fulfill({
      contentType: 'text/html', body: `<div id="app"></div><script type="module" src="/@fs${entry}"></script>`,
    }))
    await page.route('**/embed-api/session', route => route.fulfill({
      json: { kind: 'conversation', token: 'fixture', sessionId: id, expiresAt: '2099-01-01T00:00:00Z' },
    }))
    await page.route(`**/embed-api/conversations/${id}/model-catalog`, route =>
      route.fulfill({ json: { agent, configurations, cliModels: { claude_code: models } } }))
  } else {
    await page.route('**/api/agents', route => route.fulfill({ json: [agent] }))
    await page.route('**/api/installation/model-configurations', route => route.fulfill({ json: { items: configurations } }))
    await page.route('**/api/installation/credentials', route => route.fulfill({ json: { items: [{ id: 'test', configured: true }] } }))
    await page.route('**/api/acp-backends/*/models', route => route.fulfill({ json: { models } }))
  }
  const url = embedded ? `/embed/sessions/${id}/chat#ticket=fixture` : `/installation-config.html?view=/conversations/${id}`
  await Promise.all([historyReady(page), page.goto(url)])
  await expect(input(page)).toBeEnabled()
}

test('normal and embedded chats recover the same turn across takeover, reconnect and refresh', async ({ context, page, baseURL }) => {
  // Chromium treats the fulfilled embed document as a public origin.
  await context.grantPermissions(['local-network-access'], { origin: baseURL })
  const embedded = await context.newPage()
  const server = new WebSocketServer({ host: '127.0.0.1', port: 0 })
  await once(server, 'listening')
  const address = server.address()
  if (!address || typeof address === 'string') throw new Error('expected a local TCP listener')
  const sockets = new Map<string, WebSocket>()
  const connections: string[] = []
  const posts: string[] = []
  const history: object[] = []
  const events: string[] = []
  context.on('request', req => {
    if (req.resourceType() === 'eventsource' || req.headers().accept?.includes('text/event-stream')) events.push(req.url())
  })
  const paths = [`/api/conversations/${id}`, `/embed-api/conversations/${id}`]
  const first = { id: 'first', text: 'continue', clientMessageId: '' }
  let resumed = false
  server.on('connection', (socket, req) => {
    const url = new URL(req.url!, 'http://localhost')
    connections.push(url.pathname + url.search)
    sockets.set(url.pathname, socket)
    send(socket, control('queue_state', resumed ? 3 : -1, {
      streamId, items: [], busy: resumed, ...(resumed ? { activeItem: first, executionEpoch: 2, turnSeq: 2 } : {}),
    }))
    if (resumed) {
      if (!url.searchParams.has('after')) send(socket, delta(1, first.id, 1, 'Hello'))
      send(socket, delta(3, first.id, 2, ', world'))
    }
  })
  function broadcast(frame: object) {
    for (const socket of sockets.values()) send(socket, frame)
  }
  let release!: () => void
  const delayed = new Promise<void>(resolve => { release = resolve })
  try {
    for (const [tab, base] of [[page, paths[0]!], [embedded, paths[1]!]] as const) {
      await mockInstallationApi(tab)
      await tab.route(`**${base}**`, async route => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path.endsWith('/messages')) return route.fulfill({ json: { messages: history, hasMore: false } })
        if (path.endsWith('/turns')) {
          const { clientMessageId } = req.postDataJSON()
          posts.push(clientMessageId)
          const userMsgId = posts.length === 1 ? first.id : 'second'
          if (posts.length === 2) await delayed
          return route.fulfill({ status: 202, json: { waiting: 1, userMsgId } })
        }
        if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: id, artifacts: [] } })
        return route.fulfill({ json: session })
      })
    }
    await Promise.all([enter(page, false, address.port), enter(embedded, true, address.port)])
    await expect.poll(() => sockets.size).toBe(2)
    await input(page).fill(first.text)
    const receipt = page.waitForResponse(r => r.url().endsWith('/turns') && r.status() === 202)
    await page.getByTestId('conversation-send').click()
    await receipt
    first.clientMessageId = posts[0]!
    broadcast(control('turn_begin', 0, { item: first, executionEpoch: 1 }))
    broadcast(delta(1, first.id, 1, 'Hello'))
    for (const tab of [page, embedded]) await expect(transcript(tab)).toContainText('Hello')
    await input(embedded).fill('unsent draft')
    resumed = true
    sockets.get(paths[1] + '/chat')!.close()
    const live = sockets.get(paths[0] + '/chat')!
    send(live, control('turn_begin', 2, { item: first, executionEpoch: 2 }))
    send(live, delta(3, first.id, 2, ', world'))
    for (const tab of [page, embedded]) await expect(transcript(tab)).toContainText('Hello, world')
    expect(connections.at(-1)).toBe(`${paths[1]}/chat?after=1&streamId=${streamId}`)
    await expect(input(embedded)).toHaveValue('unsent draft')
    await Promise.all([historyReady(page), page.reload()])
    await expect(transcript(page)).toContainText('Hello, world')
    history.push({ id: first.id, role: 'user', content: first.text },
      { id: 'reply:first', turnId: first.id, role: 'assistant', content: 'Hello, world!', status: 'ok' })
    broadcast(control('turn_done', 4, { userMsgId: first.id, items: [] }))
    for (const tab of [page, embedded]) await expect(tab.getByTestId('conversation-agent-message')).toHaveText('Hello, world!')

    await input(embedded).fill(first.text)
    await embedded.getByTestId('conversation-send').click()
    await expect.poll(() => posts.length).toBe(2)
    broadcast(control('turn_begin', 5, { item: { ...first, id: 'second', clientMessageId: posts[1] }, executionEpoch: 3 }))
    broadcast(delta(6, 'second', 1, 'again'))
    for (const tab of [page, embedded]) await expect(transcript(tab)).toContainText('again')
    release()
    history.push({ id: 'second', role: 'user', content: first.text },
      { id: 'reply:second', turnId: 'second', role: 'assistant', content: 'again!', status: 'ok' })
    broadcast(control('turn_done', 7, { userMsgId: 'second', items: [] }))
    for (const tab of [page, embedded]) {
      await expect(tab.getByTestId('conversation-agent-message')).toHaveText(['Hello, world!', 'again!'])
      await expect(transcript(tab).locator('[data-chat-message-id^="u:"]')).toHaveText(['continue', 'continue'])
    }
    expect(new Set(posts).size).toBe(2)
    expect(posts).toHaveLength(2)
    expect(events).toEqual([])
  } finally {
    release()
    for (const ws of server.clients) ws.terminate()
    server.close()
  }
})
