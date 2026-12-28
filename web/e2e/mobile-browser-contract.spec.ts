import { expect, test, type Page } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { mockInstallationApi } from './helpers/installationApiDefaults'

const MOBILE_VIEWS = [
  '/login',
  '/dashboard',
  '/stats',
  '/conversations',
  '/settings/repositories',
  '/settings/account',
  '/artifacts',
  '/notifications',
  '/agents',
  '/sandboxes',
  '/settings',
  '/settings/credentials',
  '/settings/audit',
  '/sandboxes/1/console',
] as const

const TEXT_CONTROL = [
  'input:not([type="checkbox"]):not([type="radio"]):not([type="range"]):not([type="file"]):not([type="hidden"])',
  'textarea',
  'select',
].join(',')

async function waitForWorkspace(page: Page, view: string) {
  await page.goto(`/installation.html?view=${encodeURIComponent(view)}`, { waitUntil: 'domcontentloaded' })
  await expect(page.locator('#app')).toBeVisible()
  if (view === '/login') {
    await expect(page.locator('#username')).toBeVisible()
    await expect(page.locator('#password')).toBeVisible()
  }
}

async function assertViewportContract(page: Page) {
  const metrics = await page.evaluate(() => ({
    innerWidth: window.innerWidth,
    documentClientWidth: document.documentElement.clientWidth,
    bodyClientWidth: document.body.clientWidth,
    documentScrollWidth: document.documentElement.scrollWidth,
    bodyScrollWidth: document.body.scrollWidth,
    scale: window.visualViewport?.scale || 1,
  }))
  const contentWidth = Math.max(metrics.documentScrollWidth, metrics.bodyScrollWidth)
  const viewportWidth = Math.max(metrics.innerWidth, metrics.documentClientWidth, metrics.bodyClientWidth)
  expect(contentWidth, `document overflow: ${JSON.stringify(metrics)}`).toBeLessThanOrEqual(viewportWidth + 1)
  expect(viewportWidth).toBeGreaterThan(0)
  expect(metrics.scale, `page zoom on load: ${JSON.stringify(metrics)}`).toBeLessThanOrEqual(1.05)
}

async function assertFormZoomContract(page: Page) {
  const controls = page.locator(TEXT_CONTROL)
  const count = await controls.count()
  const visible = [] as number[]
  for (let index = 0; index < count; index++) {
    if (await controls.nth(index).isVisible().catch(() => false)) visible.push(index)
  }

  for (const index of visible) {
    const control = controls.nth(index)
    const fontSize = await control.evaluate((el) => Number.parseFloat(getComputedStyle(el).fontSize))
    expect(fontSize, `control ${index} should avoid mobile focus zoom`).toBeGreaterThanOrEqual(16)
    await control.focus()
    await page.waitForTimeout(40)
    const scale = await page.evaluate(() => window.visualViewport?.scale || 1)
    expect(scale, `focus zoom on control ${index}`).toBeLessThanOrEqual(1.05)
    await control.evaluate((el) => (el as HTMLElement).blur())
  }
}

test.describe('mobile browser contract', () => {
  for (const view of MOBILE_VIEWS) {
    test(`${view} has no viewport overflow or focus zoom`, async ({ page }) => {
      const pageErrors: string[] = []
      page.on('pageerror', (error) => pageErrors.push(error.message))
      await waitForWorkspace(page, view)
      await expect(page.locator('#app')).toBeVisible()
      await page.waitForTimeout(450)
      await assertViewportContract(page)
      await assertFormZoomContract(page)
      expect(pageErrors).toEqual([])
    })
  }

  async function installConversationComposer(page: Page) {
    await mockInstallationApi(page)
    const modelBinding = { kind: 'configuration', configurationId: 'demo' }
    await routeApi(page, '**/api/agents', route => route.fulfill({ json: [{ name: 'Demo', modelBinding }] }))
    await routeApi(page, '**/api/installation/credentials', route => route.fulfill({ json: { items: [{ id: 'demo-key', configured: true }] } }))
    await routeApi(page, '**/api/installation/model-configurations', route => route.fulfill({ json: { items: [{
      id: 'demo', name: 'Demo', state: 'active', backend: 'claude_code',
      binding: { kind: 'platform', credentialId: 'demo-key', modelId: 'model-a' },
    }] } }))
    await routeApi(page, '**/api/acp-backends/*/models*', route => route.fulfill({ json: { models: [{ id: 'model-a', name: 'Model A' }] } }))
  }

  // Delay the browser's open event, independently of message delivery and GETs.
  async function holdConversationHandshake(page: Page) {
    await page.addInitScript(() => {
      window.WebSocket = new Proxy(window.WebSocket, {
        construct(target, args) {
          const socket = Reflect.construct(target, args) as WebSocket
          if (String(args[0]).includes('/conversations/') && String(args[0]).includes('/chat')) {
            socket.addEventListener('open', event => {
              event.stopImmediatePropagation()
              window.addEventListener('release-conversation-open', () => socket.dispatchEvent(new Event('open')), { once: true })
              document.documentElement.dataset.conversationHandshake = 'held'
            }, { once: true })
          }
          return socket
        },
      })
    })
    return async () => {
      await expect(page.locator('html')).toHaveAttribute('data-conversation-handshake', 'held')
      await page.evaluate(() => window.dispatchEvent(new Event('release-conversation-open')))
    }
  }

  for (const mode of ['automatic', 'manual']) {
    test(`Conversation sync verifies a delayed ${mode} history retry after subscription`, async ({ page }) => {
      await installConversationComposer(page)
      const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'retry', title: 'Conversation', agentName: 'Demo', status: 'running', busy: true }
      const question = { id: 'first', role: 'user', content: 'question' }
      let reads = 0
      let release!: () => void
      const retry = new Promise<void>(resolve => { release = resolve })
      await routeApi(page, '**/api/conversations**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (!path.endsWith('/messages')) return route.fulfill({ json: session })
        if (++reads === 1) return route.fulfill({ status: 502, json: { message: 'offline' } })
        if (reads === 2) {
          await retry
          return route.fulfill({ json: { messages: [question], hasMore: false } })
        }
        return route.fulfill({ json: { messages: [question, { id: 'reply:first', role: 'assistant', content: 'final answer' }], hasMore: false } })
      })
      let idle!: () => void
      await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
        idle = () => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
      })
      const open = await holdConversationHandshake(page)
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/installation-config.html?view=/conversations/retry&lang=zh-CN')
      if (mode === 'manual') await page.getByTestId('conversation-history-error').getByRole('button').tap()
      await expect.poll(() => reads, { timeout: 15_000 }).toBe(2)
      session.busy = false
      const metadata = page.waitForResponse(r => new URL(r.url()).pathname === `/api/conversations/${session.id}`)
      await open()
      idle()
      await metadata
      release()
      await expect(page.getByTestId('conversation-transcript').getByText('final answer')).toBeVisible()
      expect(reads).toBe(3)
    })
  }

  for (const later of [9, 10]) {
    test(`Conversation sync restores the interrupted reply after a failed offline read and ${later} later turns`, async ({ page }) => {
      await installConversationComposer(page)
      const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'paged', title: '会议记录', agentName: 'Demo', status: 'running', busy: false, waiting: 0 }
      const first = { id: 'A', text: '汇总会议纪要', clientMessageId: '' }
      const tail = Array.from({ length: later }, (_, i) => ({ id: 'B' + i, text: '进度查询 ' + (i + 1) }))
      const history = [first, ...tail].flatMap((item, i) => [
        { id: item.id, role: 'user', content: item.text },
        { id: 'reply:' + item.id, role: 'assistant', turnId: item.id, content: i ? '第 ' + i + ' 次查询完成。' : '会议纪要已整理完毕。', status: 'ok' },
      ])
      let offline = false
      let reads = 0
      let connections = 0
      await routeApi(page, '**/api/conversations**', async route => {
        const url = new URL(route.request().url())
        if (url.pathname === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (url.pathname.endsWith('/messages')) {
          if (!offline) return route.fulfill({ json: { messages: [], hasMore: false } })
          if (++reads === 1) return route.fulfill({ status: 502, json: { code: 'history_unavailable', message: 'offline' } })
          const limit = Number(url.searchParams.get('limit'))
          const cursor = url.searchParams.get('cursor')
          const end = cursor ? history.findIndex(row => row.id === cursor) : history.length
          return route.fulfill({ json: { messages: history.slice(Math.max(0, end - limit), end), hasMore: end > limit } })
        }
        if (url.pathname.endsWith('/turns')) {
          first.clientMessageId = route.request().postDataJSON().clientMessageId
          return route.fulfill({ json: { waiting: 1, userMsgId: first.id } })
        }
        const ids = url.searchParams.getAll('turnId')
        const turnStates = Object.fromEntries(ids.map(id => [id, offline ? 'succeeded' : 'queued']))
        return route.fulfill({ json: { ...session, turnStates } })
      })
      let begin!: () => void
      let disconnect!: () => Promise<void>
      await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
        connections++
        const frame = (obj: object) => ws.send(JSON.stringify(obj))
        frame({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, waiting: 0, items: [] })
        if (offline) return
        begin = () => {
          session.busy = true
          session.waiting = tail.length
          frame({ type: 'session', event: 'turn_begin', sessionGeneration: 1, revision: 2, item: first, userMsgId: first.id })
          frame({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: {
            sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: '会议纪要已' },
          } } } })
          frame({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 3, activeItem: first, busy: true, waiting: tail.length, items: tail })
        }
        disconnect = async () => {
          session.busy = false
          session.waiting = 0
          offline = true
          await ws.close()
        }
      })
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/installation-config.html?view=/conversations/paged&lang=zh-CN')
      const transcript = page.getByTestId('conversation-transcript')
      await expect(page.getByTestId('conversation-input')).toBeEnabled({ timeout: 15000 })
      await expect.poll(() => connections).toBe(1)
      await page.getByTestId('conversation-input').fill(first.text)
      const posted = page.waitForResponse('**/api/conversations/*/turns')
      await page.getByTestId('conversation-send').tap()
      await (await posted).finished()
      begin()
      await expect(transcript.getByText('会议纪要已', { exact: true })).toBeVisible()
      await expect(page.getByTestId('conversation-queue')).toHaveCount(1)
      await disconnect()
      await expect.poll(() => connections).toBe(2)
      await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
      await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
      await expect(transcript.getByText(history.at(-1)!.content, { exact: true })).toBeVisible()
      await expect(transcript.getByText(history[1]!.content, { exact: true })).toHaveCount(1)
      await expect(transcript.getByText('会议纪要已', { exact: true })).toHaveCount(0)
      const questions = transcript.locator('[data-chat-message-id]')
      await expect(questions).toHaveCount(later + 1)
      await expect(questions.first()).toContainText(first.text)
      await expect(questions.last()).toContainText(tail.at(-1)!.text)
    })
  }

  for (const first of ['queue', 'http']) {
    test(`Conversation sync keeps one user row when history precedes ${first} confirmation`, async ({ page }) => {
      await installConversationComposer(page)
      const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'sync', title: 'Conversation', agentName: 'Demo', status: 'running', busy: false }
      const file = { artifactId: 'report', revision: 1, kind: 'file', name: 'one.pdf', sizeBytes: 100 }
      let posts = 0
      let release!: () => void
      const receipt = new Promise<void>(resolve => { release = resolve })
      await routeApi(page, '**/api/conversations**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (path.endsWith('/messages')) {
          return route.fulfill({ json: { messages: session.busy ? [
            { id: 'new', role: 'user', content: 'second task' },
            { id: 'reply:new', role: 'assistant', turnId: 'new', content: '', files: [file] },
          ] : [], hasMore: false } })
        }
        if (path.endsWith('/turns')) {
          posts++
          await receipt
          return route.fulfill({ json: { waiting: 1, userMsgId: 'new' } })
        }
        return route.fulfill({ json: session })
      })
      let stream!: (id: string) => void
      let chunk!: (text: string) => void
      await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
        chunk = text => ws.send(JSON.stringify({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: {
          sessionUpdate: 'agent_message_chunk', content: { type: 'text', text },
        } } } }))
        stream = clientMessageId => {
          const item = { id: 'new', text: 'second task', clientMessageId }
          ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: true, activeItem: item, items: [] }))
          ws.send(JSON.stringify({ type: 'session', event: 'turn_begin', sessionGeneration: 1, revision: 2, item }))
          ws.send(JSON.stringify({ type: 'session', event: 'artifact', userMsgId: item.id, file }))
          chunk('streamed reply')
        }
      })
      const open = await holdConversationHandshake(page)
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/installation-config.html?view=/conversations/sync&lang=zh-CN')
      await page.getByTestId('conversation-input').fill('second task')
      const post = page.waitForRequest('**/api/conversations/*/turns')
      await page.getByTestId('conversation-send').tap()
      const { clientMessageId } = (await post).postDataJSON()
      session.busy = true
      await open()
      const transcript = page.getByTestId('conversation-transcript')
      const user = transcript.locator('[data-chat-message-id="u:new"]')
      await expect(user).toHaveCount(1)
      const card = transcript.getByTestId('artifact-file-chip').filter({ hasText: file.name })
      await expect(card).toHaveCount(1)
      const confirm = async () => {
        const response = page.waitForResponse('**/api/conversations/*/turns')
        release()
        await response
        await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
      }
      if (first === 'http') await confirm()
      stream(clientMessageId)
      await expect(transcript.getByText('streamed reply')).toBeVisible()
      await expect(card).toHaveCount(1)
      if (first === 'queue') await confirm()
      chunk(' continues')
      await expect(transcript.getByText('streamed reply continues')).toBeVisible()
      await expect(card).toHaveCount(1)
      await expect(user).toHaveCount(1)
      await expect(transcript.locator('[data-chat-message-id]')).toHaveCount(1)
      expect(posts).toBe(1)
    })
  }

  for (const outcome of ['empty', 'completed', 'withdrawn', 'withdrawn after HTTP receipt', 'completed after turn_done', 'withdrawn after turn_done']) {
    test(`Conversation sync finishes a partial stream from history while the next socket is held (queue: ${outcome})`, async ({ page }) => {
      await installConversationComposer(page)
      const question = { id: 'q1', role: 'user', content: 'ask' }
      const reply = { id: 'reply:q1', role: 'assistant', turnId: 'q1', content: 'first part and final part', status: 'ok' }
      const next = { id: 'q2', role: 'user', content: 'queued question' }
      const answer = { id: 'reply:q2', role: 'assistant', turnId: 'q2', content: 'second answer', status: 'ok' }
      const sendHere = outcome === 'withdrawn after HTTP receipt'
      const items = outcome === 'empty' || sendHere ? [] : [{ id: next.id, text: next.content }]
      const completed = outcome.startsWith('completed')
      const history = completed ? [question, reply, next, answer] : [question, reply]
      const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'partial', title: 'Conversation', agentName: 'Demo', status: 'running', busy: true, waiting: items.length }
      let idleChecks = 0
      await routeApi(page, '**/api/conversations**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (path.endsWith('/messages')) return route.fulfill({ json: { messages: session.busy ? [question] : history, hasMore: false } })
        if (path.endsWith('/turns')) {
          session.waiting = 1
          return route.fulfill({ json: { waiting: 1, userMsgId: next.id } })
        }
        if (!session.busy && path === `/api/conversations/${session.id}`) idleChecks++
        const state = session.busy ? 'queued' : completed ? 'succeeded' : 'absent'
        return route.fulfill({ json: { ...session, turnStates: { [next.id]: state } } })
      })
      let disconnect!: () => Promise<void>
      await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
        if (!session.busy) return
        ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: true, activeItem: { id: question.id, text: question.content }, items }))
        ws.send(JSON.stringify({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: {
          sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'first part' },
        } } } }))
        disconnect = async () => {
          if (outcome.endsWith('after turn_done')) {
            ws.send(JSON.stringify({ type: 'session', event: 'turn_done', sessionGeneration: 1, revision: 3, busy: true, items, waiting: 1 }))
          }
          session.busy = false
          session.waiting = 0
          await ws.close()
        }
      })
      const open = await holdConversationHandshake(page)
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/installation-config.html?view=/conversations/partial&lang=zh-CN')
      const transcript = page.getByTestId('conversation-transcript')
      const queue = page.getByTestId('conversation-queue')
      await expect(transcript.getByText(question.content, { exact: true })).toBeVisible({ timeout: 15_000 })
      await open()
      await expect(transcript.getByText('first part', { exact: true })).toBeVisible()
      if (sendHere) {
        // Another viewer withdraws this send before its first queue frame reaches us.
        await page.getByTestId('conversation-input').fill(next.content)
        const receipt = page.waitForResponse('**/api/conversations/*/turns')
        await page.getByTestId('conversation-send').tap()
        await (await receipt).finished()
      }
      if (outcome !== 'empty') await expect(queue.getByText(next.content, { exact: true })).toBeVisible()
      await expect(page.getByTestId('conversation-stop')).toBeVisible()
      await disconnect()
      await expect(transcript.getByText(reply.content)).toBeVisible()
      await expect(queue).toHaveCount(0)
      await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
      await expect(transcript.getByText(next.content, { exact: true })).toHaveCount(completed ? 1 : 0)
      await expect(transcript.getByText(answer.content)).toHaveCount(completed ? 1 : 0)
      await expect(page.getByRole('status').filter({ hasText: '正在重连' })).toBeVisible()
      expect(idleChecks).toBe(1)
    })
  }

  test('Conversation sync preserves the next draft when the previous send is confirmed after a network error', async ({ page }) => {
    await installConversationComposer(page)
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'draft', title: 'Draft', agentName: 'Demo', status: 'running', busy: true, waiting: 1 }
    const next = { ...session, id: 'next', title: 'Next session', busy: false, waiting: 0 }
    let release!: () => void
    const response = new Promise<void>(resolve => { release = resolve })
    let posts = 0
    const message = { id: 'accepted', role: 'user', content: 'A' }
    let reconnected = false
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session, next], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) {
        if (path.includes('/next/')) return route.fulfill({ json: { messages: [{ id: 'other', role: 'user', content: 'next question' }], hasMore: false } })
        return route.fulfill({ json: { messages: reconnected ? [message, { id: 'reply:accepted', role: 'assistant', content: 'saved on reconnect' }] : [], hasMore: false } })
      }
      if (path.endsWith('/turns')) {
        posts++
        await response
        return route.abort('failed')
      }
      if (path.endsWith('/next')) return route.fulfill({ json: next })
      return route.fulfill({ json: { ...session, turnStates: { [message.id]: reconnected ? 'succeeded' : 'queued' } } })
    })
    let confirm!: (clientMessageId: string) => void
    let disconnect!: () => Promise<void>
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      const snapshot = { type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1 }
      if (ws.url().includes('/next/') || reconnected) {
        ws.send(JSON.stringify({ ...snapshot, busy: false, items: [] }))
        return
      }
      confirm = clientMessageId => ws.send(JSON.stringify({
        ...snapshot, busy: true, items: [{ id: message.id, text: message.content, clientMessageId }],
      }))
      disconnect = async () => {
        reconnected = true
        session.busy = false
        session.waiting = 0
        await ws.close()
      }
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/installation-config.html?view=/conversations/draft&lang=zh-CN')
    const input = page.getByTestId('conversation-input')
    const error = page.locator('.conversation-error-text[role="alert"]')
    await input.fill('A')
    const post = page.waitForRequest('**/api/conversations/*/turns')
    await page.getByTestId('conversation-send').tap()
    const { clientMessageId } = (await post).postDataJSON()
    await input.fill('new draft B')
    release()
    await expect(error).toBeVisible()
    await expect(input).toHaveValue('new draft B')
    confirm(clientMessageId)
    await expect(page.getByTestId('clarify-queue-edit')).toBeVisible()
    await expect(error).toHaveCount(0)
    await expect(input).toHaveValue('new draft B')
    await disconnect()
    const transcript = page.getByTestId('conversation-transcript')
    await expect(transcript.getByText('saved on reconnect')).toBeVisible()
    await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
    await expect(input).toHaveValue('new draft B')
    await page.getByTestId('side-chat-trigger').tap()
    await page.getByTestId('side-chat-row-next').tap()
    const other = page.getByTestId('side-chat-drawer')
    await expect(other.getByText('next question')).toBeVisible()
    await expect(other.getByText('saved on reconnect')).toHaveCount(0)
    await expect(other.getByTestId('conversation-input')).toHaveValue('')
    await page.getByTestId('side-chat-back').tap()
    await expect(input).toHaveValue('new draft B')
    expect(posts).toBe(1)
  })

  for (const next of ['', 'draft C']) {
    test(`Conversation sync lets the user retrieve a rejected A after B succeeds (${next || 'empty input'})`, async ({ page }) => {
      await installConversationComposer(page)
      const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'overlap', title: 'Chat', agentName: 'Demo', status: 'running', busy: true }
      const posts: string[] = []
      let release!: () => void
      const rejected = new Promise<void>(resolve => { release = resolve })
      let publish!: (clientMessageId: string) => void
      await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
        const snapshot = { type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: true }
        ws.send(JSON.stringify({ ...snapshot, items: [] }))
        publish = clientMessageId => ws.send(JSON.stringify({
          ...snapshot, revision: 2, items: [{ id: 'second', text: 'B', clientMessageId }],
        }))
      })
      await routeApi(page, '**/api/conversations**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
        if (!path.endsWith('/turns')) return route.fulfill({ json: session })
        const { text, clientMessageId } = route.request().postDataJSON()
        posts.push(text)
        if (text === 'A') {
          await rejected
          return route.fulfill({ status: 409, json: { code: 'conversation_queue_full', message: 'Queue full' } })
        }
        await route.fulfill({ json: { waiting: 1, userMsgId: 'second' } })
        publish(clientMessageId)
      })
      await page.setViewportSize({ width: 390, height: 844 })
      await page.goto('/installation-config.html?view=/conversations/overlap&lang=zh-CN')
      const input = page.getByTestId('conversation-input')
      for (const text of ['A', 'B']) {
        await input.fill(text)
        await page.getByTestId('conversation-send').tap()
        await expect(input).toHaveValue('')
      }
      const queue = page.getByTestId('conversation-queue')
      await expect(queue.getByTestId('clarify-queue-edit')).toHaveCount(1)
      if (next) await input.fill(next)
      release()
      const failure = page.getByTestId('conversation-send-failure')
      await expect(failure.getByText('会话排队已满，请稍候')).toBeVisible()
      await expect(failure.getByText('A', { exact: true })).toBeVisible()
      await expect(input).toHaveValue(next)
      await expect(queue.getByTestId('clarify-queue-item')).toHaveCount(1)
      await expect(queue.getByText('B', { exact: true })).toBeVisible()
      const recover = page.getByTestId('conversation-recover-draft')
      if (next) {
        await expect(recover).toBeDisabled()
        await input.fill('')
      }
      await recover.tap()
      await expect(input).toHaveValue('A')
      await expect(recover).toHaveCount(0)
      await expect(queue.getByTestId('clarify-queue-item')).toHaveCount(1)
      expect(posts).toEqual(['A', 'B'])
    })
  }

  test('Conversation sync ignores a late withdrawal conflict after the queued turn has finished', async ({ page }) => {
    await installConversationComposer(page)
    await page.setViewportSize({ width: 390, height: 844 })
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'late-delete', title: 'Queue', agentName: 'Demo', status: 'running', busy: true, waiting: 1 }
    const item = { id: 'queued', text: 'second task', images: [] }
    const history = [
      { id: item.id, role: 'user', content: item.text },
      { id: 'reply:queued', role: 'assistant', content: 'second task complete' },
    ]
    let release!: () => void
    const delay = new Promise<void>(resolve => { release = resolve })
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages: session.busy ? [] : history, hasMore: false } })
      if (path.endsWith('/queue/queued') && route.request().method() === 'DELETE') {
        await delay
        return route.fulfill({ status: 409, json: { code: 'turn_started', message: 'already started' } })
      }
      return route.fulfill({ json: session })
    })
    let finish!: () => void
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      let revision = 0
      const send = (event: string, fields = {}) => ws.send(JSON.stringify({ type: 'session', event, streamId: 'stream', sessionGeneration: 1, revision: ++revision, ...fields }))
      send('queue_state', { busy: true, activeItem: { id: 'first', text: 'first task' }, items: [item] })
      finish = () => {
        session.busy = false
        session.waiting = 0
        send('turn_done')
        send('turn_begin', { item })
        send('turn_done')
        send('queue_state', { busy: false, items: [] })
      }
    })
    await page.goto('/installation-config.html?view=/conversations/late-delete&lang=zh-CN')
    const request = page.waitForRequest('**/queue/queued')
    await page.getByTestId('clarify-queue-cancel').tap()
    expect((await request).method()).toBe('DELETE')
    finish()
    await expect(page.getByTestId('conversation-transcript')).toContainText('second task complete')
    await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
    const response = page.waitForResponse('**/queue/queued')
    release()
    await (await response).finished()
    await page.getByTestId('conversation-input').fill('next task')
    await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
    await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
  })

  async function checkWithdrawnReceipt(page: Page, other: Page, receiptLast: boolean) {
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'withdraw', title: 'Queue', agentName: 'Demo', status: 'running', busy: true, waiting: 0 }
    const item = { id: 'queued', text: 'cancel this', clientMessageId: '' }
    let release!: () => void
    const receipt = new Promise<void>(resolve => { release = resolve })
    let emptyReads = 0
    let removed = false
    let snapshot!: () => void
    for (const tab of [page, other]) {
      await installConversationComposer(tab)
      await tab.setViewportSize({ width: 390, height: 844 })
      await routeApi(tab, '**/api/conversations**', async route => {
        const path = new URL(route.request().url()).pathname
        if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
        if (path.endsWith('/messages')) {
          if (tab === page && removed) emptyReads++
          return route.fulfill({ json: { messages: [], hasMore: false } })
        }
        if (path.endsWith('/turns')) {
          item.clientMessageId = route.request().postDataJSON().clientMessageId
          session.waiting = 1
          if (receiptLast) await receipt
          return route.fulfill({ json: { waiting: 1, userMsgId: item.id } })
        }
        if (path.endsWith('/queue/queued') && route.request().method() === 'DELETE') {
          removed = true
          session.busy = false
          session.waiting = 0
          return route.fulfill({ json: { ok: true } })
        }
        return route.fulfill({ json: { ...session, turnStates: { [item.id]: removed ? 'absent' : 'queued' } } })
      })
      await tab.routeWebSocket('**/api/conversations/*/chat*', ws => {
        const publish = () => ws.send(JSON.stringify({
          type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: session.busy, items: removed ? [] : [item],
        }))
        if (tab === page) snapshot = publish
        else publish()
      })
    }
    const open = await holdConversationHandshake(page)
    const url = '/installation-config.html?view=/conversations/withdraw&lang=zh-CN'
    await page.goto(url)
    await page.getByTestId('conversation-input').fill(item.text)
    const accepted = page.waitForResponse('**/api/conversations/*/turns')
    await page.getByTestId('conversation-send').tap()
    if (!receiptLast) await accepted
    await expect.poll(() => item.clientMessageId).not.toBe('')
    await expect(page.getByTestId('conversation-queue')).toContainText(item.text)
    await other.goto(url)
    await other.getByTestId('clarify-queue-cancel').tap()
    await expect.poll(() => removed).toBe(true)
    await open()
    snapshot()
    if (receiptLast) {
      await expect.poll(() => emptyReads).toBeGreaterThan(0)
      await expect(page.getByTestId('conversation-queue')).toContainText(item.text)
      release()
      await accepted
    }
    await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
    await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
    await expect(page.getByTestId('conversation-transcript').getByText(item.text)).toHaveCount(0)
    await other.close()
  }

  for (const last of [false, true]) {
    test(`Conversation sync rechecks a queued receipt withdrawn in a second tab before subscription (HTTP last: ${last})`, async ({ page, context }) => {
      await checkWithdrawnReceipt(page, await context.newPage(), last)
    })
  }

  async function checkEarlySend(page: Page, result: 409 | 503 | 'offline' | 'queued' | 'history' | 'fresh') {
    const waiting = result === 409 ? 16 : 1
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'early-send', title: 'Conversation', agentName: 'Demo', status: 'running', busy: true, waiting }
    const items = Array.from({ length: waiting }, (_, i) => ({ id: `old-${i}`, text: i ? `queued ${i}` : 'continue', images: [] }))
    const activeItem = { id: 'active', text: 'earlier turn', images: [] }
    const history = [
      { id: 'active', role: 'user', content: activeItem.text },
      { id: 'reply:active', role: 'assistant', content: 'first reply' },
      { id: 'old', role: 'user', content: 'continue' },
      { id: 'reply:old', role: 'assistant', content: 'saved reply' },
    ]
    let subscribed = false
    let posts = 0
    let release!: () => void
    const response = new Promise<void>(resolve => { release = resolve })
    await installConversationComposer(page)
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages: result === 'history' ? history.slice(0, subscribed ? 4 : 1) : [], hasMore: false } })
      if (path.endsWith('/turns')) {
        posts++
        await response
        if (result === 'offline' || result === 'history' || result === 'fresh') return route.abort('failed')
        if (result === 'queued') return route.fulfill({ json: { waiting: 2, userMsgId: 'new' } })
        if (result === 503) return route.fulfill({ status: 503, json: { code: 'server_halting', message: 'Server is stopping' } })
        return route.fulfill({ status: 409, json: { code: 'conversation_queue_full', message: 'Queue full' } })
      }
      return route.fulfill({ json: session })
    })
    let snapshot!: () => void
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      snapshot = () => {
        subscribed = true
        const state = result === 'history' ? { busy: false, items: [] } : { busy: true, activeItem, items }
        ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, ...state }))
      }
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(`/installation-config.html?view=/conversations/${session.id}&lang=zh-CN`)
    const input = page.getByTestId('conversation-input')
    await input.fill(result === 'queued' ? 'next task' : 'continue')
    await expect(page.getByTestId('conversation-send')).toBeEnabled()
    const post = page.waitForRequest('**/api/conversations/*/turns')
    await page.getByTestId('conversation-send').tap()
    const { clientMessageId } = (await post).postDataJSON()
    expect(clientMessageId).toMatch(/^[0-9a-f-]{36}$/)
    await expect(input).toHaveValue('')
    await expect.poll(() => typeof snapshot).toBe('function')
    snapshot()
    const queue = page.getByTestId('conversation-queue')
    const transcript = page.getByTestId('conversation-transcript')
    await expect(transcript.locator('[data-chat-message-id="u:active"]')).toBeVisible()
    if (result === 'history') {
      await expect(transcript.getByText('saved reply')).toBeVisible()
      release()
      await expect(input).toHaveValue('continue')
      await expect(transcript.locator('[data-chat-message-id]')).toHaveCount(2)
      await expect(queue).toHaveCount(0)
      expect(posts).toBe(1)
      return
    }
    if (result === 'queued' || result === 'fresh') {
      const sent = { id: 'new', clientMessageId, text: result === 'fresh' ? 'continue' : 'next task', images: [] }
      items.push(sent)
      snapshot()
      await expect(queue.locator('[data-testid="clarify-queue-item"][draggable="true"]')).toHaveCount(2)
    }
    const failed = result === 'fresh' ? page.waitForEvent('requestfailed', req => req.url().endsWith('/turns')) : null
    release()
    if (failed) {
      await failed
      await page.evaluate(() => new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))))
      await expect(input).toHaveValue('')
      await expect(page.locator('.conversation-error-text[role="alert"]')).toHaveCount(0)
    } else if (result === 'queued') {
      await expect(input).toHaveValue('')
      await expect(queue.locator('[title="next task"]')).toHaveCount(1)
    } else {
      await expect(input).toHaveValue('continue')
      if (result === 409) await expect(page.getByText('会话排队已满，请稍候')).toBeVisible()
      if (result === 503) await expect(page.getByText('服务正在关闭，请在服务重启后重试。')).toBeVisible()
    }
    await expect(transcript.locator('[data-chat-message-id]')).toHaveCount(1)
    await expect(queue.getByTestId('clarify-queue-item')).toHaveCount(items.length)
    await expect(queue.getByText('continue', { exact: true })).toHaveCount(result === 'fresh' ? 2 : 1)
    expect(posts).toBe(1)
  }

  for (const result of [409, 503, 'offline'] as const) {
    test(`Conversation restores a rejected draft matching an older item in the first queue snapshot (${result})`, async ({ page }) => {
      await checkEarlySend(page, result)
    })
  }

  test('Conversation keeps an accepted early send in the queue until execution', async ({ page }) => {
    await checkEarlySend(page, 'queued')
  })

  test('Conversation restores a lost draft after history loads an older identical turn', async ({ page }) => {
    await checkEarlySend(page, 'history')
  })

  test('Conversation keeps a new matching queue item when the HTTP response is lost', async ({ page }) => {
    await checkEarlySend(page, 'fresh')
  })

  async function checkReadingPosition(page: Page, position: 'previous message' | 'above text' | 'below text') {
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'slow-image', title: 'Conversation', agentName: 'Demo', status: 'running' }
    const image = '![report](/api/blobs/tall)'
    const marker = '**Reading here**'
    const reply = position === 'previous message' ? `${image}\n\nEnd of report`
      : position === 'above text' ? `${image}\n${'History.\n'.repeat(10)}${marker}\n${'More.\n'.repeat(60)}`
        : `${'History.\n'.repeat(10)}${marker}\nMore.\n${image}`
    const messages = [
      { id: 'intro', role: 'assistant', content: 'Earlier history.\n'.repeat(80) },
      { id: 'image', role: 'assistant', content: reply },
      { id: 'anchor', role: 'user', content: 'Next question' },
      { id: 'more', role: 'assistant', content: 'Long reply.\n'.repeat(90) },
    ]
    let release!: () => void
    const pending = new Promise<void>(resolve => { release = resolve })
    await mockInstallationApi(page)
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages, hasMore: false } })
      return route.fulfill({ json: session })
    })
    await routeApi(page, '**/api/blobs/tall', async route => {
      await pending
      return route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" width="310" height="800"><rect width="310" height="800"/></svg>' })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
    const transcript = page.getByTestId('conversation-transcript')
    await expect(transcript).toHaveAttribute('aria-busy', 'false')
    await expect(transcript.locator('[data-chat-message-id="u:anchor"]')).toBeAttached()
    const anchor = position === 'previous message' ? transcript.locator('[data-chat-message-id="u:anchor"]') : transcript.getByText('Reading here', { exact: true })
    const top = () => anchor.evaluate(el => el.getBoundingClientRect().top)
    // Start measuring scroll behavior only once the history containing the anchor has rendered.
    await expect(anchor).toBeAttached({ timeout: 15_000 })
    await expect.poll(() => transcript.evaluate(el => el.scrollTop)).toBeGreaterThan(1000)
    await anchor.evaluate(async el => {
      const view = el.closest('[data-testid="conversation-transcript"]')!
      view.scrollTop += el.getBoundingClientRect().top - view.getBoundingClientRect().top - 90
      await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    })
    await expect(anchor).toBeInViewport()
    if (position === 'below text') await expect(transcript.locator('[data-chat-message-id="u:anchor"]')).toBeInViewport()
    const before = await top()
    release()
    await expect.poll(() => transcript.locator('img[alt="report"]').evaluate(el => el.clientHeight)).toBeGreaterThan(600)
    await expect.poll(async () => Math.abs(await top() - before)).toBeLessThan(2)
  }

  for (const position of ['previous message', 'above text', 'below text'] as const) {
    test(`Conversation keeps the reading position when a Markdown image finishes loading (${position})`, async ({ page }) => {
      await checkReadingPosition(page, position)
    })
  }

  test('Conversation scrolls wide content locally without shifting the entire transcript', async ({ page }) => {
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'mobile-transcript', title: 'Conversation', agentName: 'Demo', status: 'running' }
    const title = 'Checking the results of the most recent changes to the workspace configuration'
    const command = '/bin/bash -lc "echo ' + 'example'.repeat(30) + '"'
    const error = 'Check https://example.com/settings/organization/status-and-access?request=' + 'a'.repeat(120) + ' before retrying.'
    const table = ['Field', '---', 'Value'].map(value => ('| ' + value + ' ').repeat(8) + '|')
    const messages = [
      { id: 'notice', role: 'system', content: 'Task ' + 'a'.repeat(80) },
      { id: 'example', role: 'assistant', content: ['```sh', command, '```', '', ...table].join('\n') },
      { id: 'failed', role: 'assistant', status: 'failed', content: 'Request failed.', error },
    ]
    await mockInstallationApi(page)
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages, hasMore: false } })
      return route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      const update = (body: Record<string, unknown>) => ws.send(JSON.stringify({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: body } } }))
      ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
      ws.send(JSON.stringify({ type: 'session', event: 'turn_begin', sessionGeneration: 1, revision: 2, item: { id: 'q', text: '检查任务', images: [] } }))
      update({ sessionUpdate: 'agent_thought_chunk', content: { type: 'text', text: `**${title}** Details` } })
      update({ sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: '正在检查任务的处理情况。'.repeat(8) } })
      update({ sessionUpdate: 'tool_call', toolCallId: 'cmd', title: command, status: 'completed', rawInput: { command } })
    })
    await page.goto(`/installation-config.html?view=/conversations/${session.id}`)
    const transcript = page.getByTestId('conversation-transcript')
    await expect(transcript).toHaveAttribute('aria-busy', 'false')
    await expect(transcript.getByTestId('agent-thought-label')).toHaveText(title)
    await transcript.getByTestId('agent-tool-row-toggle').tap()
    await expect(transcript.getByTestId('agent-tool-input')).toBeVisible()
    const errorCard = transcript.getByText(error, { exact: true })
    await expect(errorCard).toBeVisible()
    for (const width of [393, 320, 760]) {
      await page.setViewportSize({ width, height: 695 })
      // Check the text itself, including landscape outside the narrow pane rules.
      expect(await errorCard.evaluate(el => {
        const text = document.createRange()
        text.selectNodeContents(el)
        const box = el.getBoundingClientRect()
        const style = getComputedStyle(el)
        const lines = Array.from(text.getClientRects())
        return lines.length > 1 && lines.every(line =>
          line.left >= box.left + parseFloat(style.paddingLeft) - 1 && line.right <= box.right - parseFloat(style.paddingRight) + 1,
        )
      })).toBe(true)
      await expect.poll(() => transcript.evaluate(el => el.scrollWidth - el.clientWidth)).toBe(0)
      const summary = transcript.getByTestId('thought-summary-state')
      expect(await summary.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
      for (const block of ['pre > code', 'table']) {
        expect(await transcript.locator(block).evaluate(el => {
          el.scrollLeft = 50
          return el.scrollLeft
        })).toBeGreaterThan(0)
      }
      await assertViewportContract(page)
    }
  })

  test('Conversation reference types stay visible and can be selected in one tap on a phone', async ({ page }) => {
    const session = { projectId: 'notes', taskId: 'baseline', spaceId: 'root', workspaceKind: 'default', id: 'mobile-references', title: 'Conversation references', agentName: 'Conversation', status: 'running' }
    const candidates = {
      discussion: [{ kind: 'github_discussion', target: 'demo/web#23', title: 'Preview review', state: 'open', comments: 2, repo: 'demo/web', number: 23 }],
      artifact: [{ kind: 'artifact', target: 'art-checklist', title: 'Checklist.md', fileKind: 'markdown' }],
    }
    await mockInstallationApi(page)
    await routeApi(page, '**/api/conversations**', async (route) => {
      const url = new URL(route.request().url())
      if (url.pathname === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (url.pathname.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
      if (!url.pathname.endsWith('/references/search')) return route.fulfill({ json: session })
      const lane = url.searchParams.get('lane')
      const items = lane === 'discussion' || lane === 'artifact' ? [...candidates[lane]] : []
      if (lane === 'discussion' && url.searchParams.get('state') === 'all') {
        items.push({ ...candidates.discussion[0]!, target: 'demo/web#22', number: 22, title: 'Archived preview', state: 'closed' })
      }
      return route.fulfill({ json: { lane, items, total: lane === 'discussion' ? 128 : items.length } })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))

    for (const [locale, label] of [['zh-CN', '讨论'], ['en', 'Discussion']] as const) {
      await page.goto(`/installation-config.html?view=/conversations/${session.id}&lang=${locale}`)
      const input = page.getByTestId('conversation-input')
      const picker = page.getByTestId('conversation-reference-picker')
      const types = picker.getByRole('group')
      const discussion = picker.getByTestId('conversation-reference-tab-discussion')
      const artifact = picker.getByTestId('conversation-reference-tab-artifact')
      for (const width of [320, 390]) {
        await page.setViewportSize({ width, height: 720 })
        await input.fill('@')
        await expect(picker.getByRole('option', { name: /Preview review/ })).toBeVisible()
        await expect(picker.getByRole('option', { name: /Checklist\.md/ })).toBeVisible()
        await expect(types.getByRole('button')).toHaveCount(6)
        await expect(discussion).toHaveText(label)
        await discussion.tap()
        await expect(discussion).toHaveAttribute('aria-pressed', 'true')
        await expect(input).toBeFocused()
        await expect(picker).toContainText('99+')
        const fits = await types.evaluate(el => {
          const bar = el.getBoundingClientRect()
          return Array.from(el.querySelectorAll('button')).every(button => {
            const rect = button.getBoundingClientRect()
            return Math.abs(rect.top - bar.top) < 1 && rect.left >= bar.left - 1 && rect.right <= bar.right + 1 &&
              button.scrollWidth <= button.clientWidth + 1 && rect.height >= 44
          })
        })
        expect(fits).toBe(true)
        const closed = picker.getByRole('checkbox')
        await expect(closed).not.toBeChecked()
        await closed.tap()
        await expect(picker.getByRole('option', { name: /Archived preview/ })).toBeVisible()
        await artifact.tap()
        await expect(artifact).toHaveAttribute('aria-pressed', 'true')
        await expect(closed).toBeHidden()
        await expect(input).toBeFocused()
        await page.keyboard.insertText('check')
        await expect(input).toHaveValue('@check')
        await expect(picker.getByRole('option', { name: /Checklist\.md/ })).toBeVisible()
        await expect(picker.getByTestId('file-type-icon')).toContainText('MD')
        await page.setViewportSize({ width, height: 400 })
        await expect.poll(() => picker.evaluate(el => {
          const panel = el.getBoundingClientRect()
          const field = document.querySelector('[data-testid="conversation-input"]')!.getBoundingClientRect()
          return panel.top >= 0 && panel.bottom <= field.top && panel.left >= 0 && panel.right <= window.innerWidth
        })).toBe(true)
        await assertViewportContract(page)
        await input.press('ArrowDown')
        await input.press('Enter')
        await expect(input).toHaveValue('@Checklist.md ')
        await expect(picker).toBeHidden()
        await page.keyboard.insertText('@')
        await expect(picker).toBeVisible()
        const picked = page.getByTestId('conversation-composer-references')
        await expect.poll(async () => {
          const panel = await picker.boundingBox()
          const chips = await picked.boundingBox()
          return !!panel && !!chips && panel.y + panel.height <= chips.y
        }).toBe(true)
        await input.press('Escape')
        await input.fill('')
      }
    }
  })

  test('home references follow the caret when only the visual viewport gets shorter', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await mockInstallationApi(page)
    await routeApi(page, '**/api/repositories', route => route.fulfill({ json: [] }))
    const pageErrors: string[] = []
    page.on('pageerror', error => pageErrors.push(error.message))
      await routeApi(page, '**/api/conversations/references/search?*', route => {
      const lane = new URL(route.request().url()).searchParams.get('lane')
      const items = lane === 'artifact' ? [{ kind: 'artifact', target: 'doc', title: 'Review.md', fileKind: 'markdown' }] : []
      return route.fulfill({ json: { lane, items, total: items.length } })
    })
    await page.goto('/installation-config.html?view=/dashboard&lang=en')
    const input = page.getByTestId('home-input')
    const picker = page.getByTestId('conversation-reference-picker')
    await input.fill('@')
    await expect(picker).toHaveClass(/ref-picker--down/)
    const shortHeight = await picker.evaluate(el => {
      const height = Math.ceil(el.getBoundingClientRect().top) + 35
      Object.defineProperty(window.visualViewport!, 'height', { configurable: true, value: height })
      window.visualViewport!.dispatchEvent(new Event('resize'))
      return height
    })
    await expect(picker).not.toHaveClass(/ref-picker--down/)
    await picker.getByTestId('conversation-reference-tab-artifact').tap()
    const bounds = (await picker.boundingBox())!
    expect(bounds.y).toBeGreaterThanOrEqual(0)
    expect(bounds.y + bounds.height).toBeLessThanOrEqual(shortHeight)
    await picker.getByRole('option', { name: /Review\.md/ }).tap()
    await expect(input).toBeFocused()
    await expect(input).toHaveValue('@Review.md ')
    expect(pageErrors).toEqual([])
  })
})
