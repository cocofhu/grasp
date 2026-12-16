import { expect, test, type Page, type WebSocketRoute } from '@playwright/test'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'

const runId = 'run-session-pane'
const sessionId = 'workflow-session-pane'
const now = '2026-12-11T02:00:00Z'
const runPath = `/api/runs/${runId}`
const sessionPath = `/api/solo/sessions/${sessionId}`

async function fixture(page: Page, canWrite: boolean) {
  await installWorkspaceApiDefaults(page)
  let confirmed = false
  let visitId = 11
  let agentReady = true
  let runSocket: WebSocketRoute | undefined
  let chat: WebSocketRoute | undefined
  const session = {
    id: sessionId, artifactRunId: runId, status: 'running', agentName: 'Clarify',
    title: 'Workflow session', userId: 'owner', createdAt: now, updatedAt: now, restarts: 0, busy: false, waiting: 0,
    currentModelSet: true, currentModelId: 'workflow-primary', currentConfigurationId: 'workflow-models',
  }
  const models = [{ id: 'workflow-primary', name: 'Primary model' }, { id: 'workflow-secondary', name: 'Secondary model' }]
  const catalog = {
    agent: { name: 'Clarify', acpBackend: 'deepseek_harness', modelBinding: { kind: 'configuration', configurationId: 'workflow-models' } },
    configurations: [
      { id: 'workflow-models', name: 'Workflow models', backend: 'deepseek_harness', state: 'active',
        binding: { kind: 'connection', connectionId: 'workflow-service', modelId: 'workflow-primary', auxiliaryModelIds: ['workflow-secondary'] } },
    ],
    connections: [
      { id: 'workflow-service', name: 'Workflow models', protocol: 'openai-chat-completions', state: 'active',
        credentialId: 'workflow-credential', baseUrl: 'https://workflow.example/v1', models },
    ],
  }
  await page.route(url => url.pathname === '/api/agents', route => route.fulfill({ json: [catalog.agent] }))
  await page.route(url => url.pathname === '/api/workspace/model-configurations', route => route.fulfill({ json: { items: catalog.configurations } }))
  await page.route(url => url.pathname === '/api/workspace/model-connections', route => route.fulfill({ json: { items: catalog.connections } }))
  await page.route(url => url.pathname === '/api/workspace/credentials', route => route.fulfill({ json: { items: [
    { id: 'workflow-credential', name: 'Workflow credential', purpose: 'model_api', configured: true, enabled: true },
  ] } }))
  const run = () => ({
    id: runId, workflowId: 'wf-session-pane', workflowName: 'Default Workflow',
    title: 'Workflow session', status: confirmed ? 'running' : 'waiting_human',
    trigger: 'manual', startedAt: now, durationSec: 3, progress: 20,
    workflowSession: {
      id: sessionId, canWrite, confirmNodeId: canWrite && !confirmed ? 'clarify' : undefined,
      transcript: { nodeId: confirmed ? 'implement' : 'clarify', visitId, agentReady, turns: {} },
    },
    currentNode: { id: confirmed ? 'implement' : 'clarify', iteration: 1, kind: 'clarify', mode: 'manual', state: 'waiting_human' },
    nodes: [
      { id: 'clarify', type: 'agent', label: 'Clarify', position: { x: 0, y: 0 }, config: {} },
      { id: 'implement', type: 'agent', label: 'Implement', position: { x: 200, y: 0 }, config: {} },
    ],
    edges: [{ id: 'next', source: 'clarify', target: 'implement' }],
    nodeRuns: {}, nodeExecutions: {}, artifacts: [], trace: [], vars: [],
  })
  await page.route(url => url.pathname === '/api/solo/sessions', route => route.fulfill({ json: {
    sessions: [{ ...session, id: 'personal', artifactRunId: 'solo-personal', title: 'Personal session' }], maxSandboxes: 8,
  } }))
  await page.route(url => url.pathname === '/api/runs', route => {
    const items = new URL(route.request().url()).searchParams.get('status')?.includes('waiting_human') ? [run()] : []
    return route.fulfill({ json: { items, total: items.length, page: 1, pageSize: 50, hasMore: false } })
  })
  await page.route(url => url.pathname === runPath, route => route.fulfill({ json: run() }))
  await page.route(url => url.pathname === `${runPath}/nodes/clarify/reply`, async route => {
    expect(route.request().headers()['x-workflow-visit']).toBe(String(visitId))
    expect(route.request().postDataJSON()).toMatchObject({
      force: true, text: '', clientMessageId: expect.stringMatching(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/),
    })
    confirmed = true
    await route.fulfill({ json: { status: 'ok' } })
    runSocket?.send(JSON.stringify({ type: 'snapshot', run: run() }))
  })
  await page.routeWebSocket(`**${runPath}/events*`, socket => { runSocket = socket })
  await page.routeWebSocket(`**${sessionPath}/chat*`, socket => { chat = socket })
  await page.route(url => url.pathname === sessionPath, route => route.fulfill({ json: session }))
  await page.route(url => url.pathname === `${sessionPath}/model`, route => {
    session.currentModelId = route.request().postDataJSON().modelId
    return route.fulfill({ json: session })
  })
  await page.route(url => url.pathname === `${sessionPath}/messages`, route => route.fulfill({ json: [
    { id: 'request', sessionId, role: 'user', content: 'Plan a workflow feature.', createdAt: now },
    { id: 'reply', sessionId, role: 'assistant', content: 'I have drafted the implementation plan.', createdAt: now, status: 'ok',
      questions: [{ id: 'scope', prompt: 'Which scope should I use?', options: [{ id: 'existing', label: 'Existing workspace' }] }] },
  ] }))
  await page.route(url => url.pathname === `${sessionPath}/resources`, route => route.fulfill({ json: { runId, artifacts: [] } }))
  return { session, catalog, run, confirmed: () => confirmed, chat: () => chat,
    setVisit: (id: number, ready = true) => {
      visitId = id
      agentReady = ready
    },
    refresh: () => runSocket?.send(JSON.stringify({ type: 'snapshot', run: run() })),
  }
}

test('handoff folds the correct visit, hides generated bubbles and keeps rollback visits distinct', async ({ page }, testInfo) => {
  const state = await fixture(page, true)
  const ask = { nodeId: 'clarify', visitId: 11 }
  const step = { nodeId: 'implement', visitId: 12, control: true }
  const review = { nodeId: 'review', visitId: 13, control: true }
  const retry = { ...step, visitId: 14 }
  let current = ask
  let chinese = false
  const turns: Record<string, { nodeId: string; visitId: number; control?: boolean }> = { 'workflow-opening': ask }
  const pair = (id: string, request: string, answer: string) => [
    { id, role: 'user', content: request, sessionId, createdAt: now },
    { id: 'reply:' + id, role: 'assistant', turnId: id, content: answer, sessionId, createdAt: now, status: 'ok' },
  ]
  const generated = 'Run the current workflow step.'
  const messages = pair('workflow-opening', generated, 'I have prepared the plan.')
  await page.route(url => url.pathname === sessionPath + '/messages', route => route.fulfill({ json: messages }))
  await page.route(url => url.pathname === runPath, route => {
    const run = state.run()
    return route.fulfill({ json: {
      ...run, currentNode: { ...run.currentNode, id: current.nodeId },
      title: chinese ? '工作流对话' : run.title,
      nodes: [...run.nodes, { id: 'review', type: 'agent', label: 'Review', position: { x: 400, y: 0 }, config: {} }]
        .map((node, i) => chinese ? { ...node, label: ['需求澄清', '实现', '测试与评审'][i] } : node),
      nodeExecutions: {
        clarify: [{ ...ask, iteration: 1, durationSec: 47, status: current === ask ? 'running' : 'completed' }],
        implement: [{ nodeId: 'implement', visitId: step.visitId, iteration: 1, durationSec: 139, status: current === retry ? 'completed' : 'running' },
          { nodeId: 'implement', visitId: retry.visitId, iteration: 2, status: 'running' }],
        review: [{ nodeId: 'review', visitId: review.visitId, iteration: 1, status: 'failed' }],
      },
      workflowSession: { ...run.workflowSession, transcript: { ...current, agentReady: true, turns } },
    } })
  })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const pane = page.getByTestId('workflow-conversation')
  const history = pane.getByTestId('solo-transcript')
  const visits = history.getByTestId('workflow-visit')
  await expect(history.getByText(generated, { exact: true })).toHaveCount(1)
  await pane.getByTestId('workflow-session-confirm').click()
  await page.getByTestId('confirm-flow-dialog-accept').click()
  await expect.poll(state.confirmed).toBe(true)
  const begin = (id: string, text: string) => state.chat()!.send(JSON.stringify({
    type: 'session', event: 'turn_begin', item: { id, text, images: [] }, userMsgId: id,
  }))
  begin('workflow-confirm', 'Confirm & continue')
  turns['workflow-confirm'] = { ...ask, control: true }
  state.refresh()
  const names = visits.locator('.thought-summary-title')
  const status = visits.locator('.thought-summary-badge')
  await expect(names).toHaveText(['Clarify'])
  await expect(status).toHaveText(['Confirming and handing off'])
  await expect(history.getByText('Confirm & continue', { exact: true })).toHaveCount(0)
  await expect(history).toContainText('I have prepared the plan.')
  messages.push(...pair('workflow-confirm', 'Confirm & continue', 'The plan is approved.'))
  state.chat()!.send(JSON.stringify({ type: 'session', event: 'turn_done' }))
  current = step
  turns['workflow-auto'] = step
  state.refresh()
  begin('workflow-auto', generated)
  state.chat()!.send(JSON.stringify({ type: 'acp', data: {
    op: 'event', data: { type: 'session_update', update: { sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: 'Implementing the feature.' } } },
  } }))
  await expect(names).toHaveText(['Clarify', 'Implement'])
  await expect(status).toHaveText(['Took 47s', 'Running'])
  await expect(history).not.toContainText(generated)
  await expect(history).not.toContainText('I have prepared the plan.')
  await expect(history).not.toContainText('Implementing the feature.')
  await expect(pane.getByTestId('solo-input')).toHaveAttribute('placeholder', /Message Implement/)
  await visits.nth(1).click()
  await expect(history).toContainText('Implementing the feature.')
  await expect(history).not.toContainText(generated)
  await visits.first().click()
  await expect(history.getByText(generated, { exact: true })).toHaveCount(1)
  await expect(history).not.toContainText('Confirm & continue')
  messages.push(...pair('workflow-auto', generated, 'First implementation.'),
    ...pair('workflow-review', generated, 'A test failed.'), ...pair('workflow-retry', generated, 'Fixed the failed test.'))
  turns['workflow-review'] = review
  turns['workflow-retry'] = retry
  current = retry
  await page.reload()
  await expect(names).toHaveText(['Clarify', 'Implement', 'Review', 'Implement · Visit 2'])
  await expect(status).toHaveText(['Took 47s', 'Took 2m 19s', 'Failed', 'Running'])
  await expect(history).not.toContainText(generated)
  await page.screenshot({ path: testInfo.outputPath('workflow-folded.png') })
  await visits.last().click()
  await expect(history).toContainText('Fixed the failed test.')
  await expect(history).not.toContainText('First implementation.')
  await visits.nth(1).click()
  await expect(history).toContainText('First implementation.')
  await expect(history).not.toContainText(generated)
  await page.screenshot({ path: testInfo.outputPath('workflow-expanded.png') })
  chinese = true
  await page.goto(`/workspace-config.html?lang=zh-CN&view=/runs/${runId}/live`)
  await expect(names).toHaveText(['需求澄清', '实现', '测试与评审', '实现 · 第 2 次'])
  await expect(status).toHaveText(['用时 47s', '用时 2m 19s', '失败', '执行中'])
  await page.mouse.move(0, 0)
  await page.screenshot({ path: testInfo.outputPath('workflow-folded-zh.png'), animations: 'disabled' })
  const bounds = await visits.evaluateAll(rows => rows.map(row => row.getBoundingClientRect().toJSON()))
  const left = Math.min(...bounds.map(rect => rect.left))
  const right = Math.max(...bounds.map(rect => rect.right))
  await page.screenshot({ path: testInfo.outputPath('workflow-visits-zh.png'), animations: 'disabled',
    clip: { x: left - 12, y: bounds[0].top - 12, width: right - left + 24, height: bounds[3].bottom - bounds[0].top + 24 },
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(visits.last()).toBeInViewport()
  expect(await history.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: testInfo.outputPath('workflow-folded-mobile.png'), animations: 'disabled' })
})

test('a retry without an earlier receipt and collapsed questions stay navigable after reload', async ({ page }, testInfo) => {
  const state = await fixture(page, true)
  const ask = { nodeId: 'clarify', visitId: 21 }
  const retry = { nodeId: 'implement', visitId: 24 }
  const again = { nodeId: 'clarify', visitId: 29 }
  const run = state.run()
  const turns = {
    'workflow-question': ask,
    'workflow-confirm': { ...ask, control: true },
    'workflow-retry': { ...retry, control: true },
    'workflow-typed': again,
    'workflow-note': again,
  }
  const pair = (id: string, content: string, answer: string) => [
    { id, role: 'user', content, sessionId, createdAt: now },
    { id: 'reply:' + id, role: 'assistant', turnId: id, content: answer, sessionId, createdAt: now, status: 'ok' },
  ]
  const files = Array.from({ length: 40 }, (_, i) => `- import-${i + 1}.csv`).join('\n')
  const confirm = 'Confirm & continue'
  const messages = [
    ...pair('workflow-question', 'What is changing?', 'The import screen. You can review the changes before saving.\n\n' + files),
    ...pair('workflow-confirm', confirm, 'Starting implementation.'),
    ...pair('workflow-retry', 'Run the current workflow step.', 'The second attempt succeeded.'),
    ...pair('workflow-typed', confirm, 'These files are ready for import.\n\n' + files),
    ...pair('workflow-note', 'Keep existing records', 'Existing rows are preserved.'),
  ]
  await page.route(url => url.pathname === sessionPath + '/messages', route => route.fulfill({ json: messages }))
  await page.route(url => url.pathname === runPath, route => route.fulfill({ json: {
    ...run, status: 'completed', currentNode: undefined,
    nodeExecutions: {
      clarify: [{ ...ask, iteration: 1, status: 'completed' }, { ...again, iteration: 2, status: 'completed' }],
      implement: [
        { ...retry, visitId: 23, iteration: 1, status: 'failed', durationSec: 5 },
        { ...retry, iteration: 2, status: 'completed', durationSec: 47 },
      ],
    },
    workflowSession: { id: sessionId, canWrite: true, transcript: { visitId: 30, nodeId: 'output', turns } },
  } }))
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const history = page.getByTestId('solo-transcript')
  const visits = history.getByTestId('workflow-visit')
  const ticks = page.getByTestId('chat-message-rail-mark')
  const verifySummary = async () => {
    await expect(visits.locator('.thought-summary-title')).toHaveText(['Clarify', 'Implement · Visit 2', 'Clarify · Visit 2'])
    await expect(visits.nth(1).locator('.thought-summary-badge')).toHaveText('Took 47s')
    await expect(history.locator('[data-chat-message-id]')).toHaveCount(0)
    await expect(ticks).toHaveCount(3)
  }
  await verifySummary()
  await visits.nth(1).click()
  await expect(history).toContainText('The second attempt succeeded.')
  await expect(history).not.toContainText('Run the current workflow step.')
  await page.reload()
  await verifySummary()
  await ticks.first().hover()
  await expect(page.getByTestId('chat-message-rail-detail')).toContainText('The import screen.')
  const rows = page.getByTestId('chat-message-rail-row')
  await expect(rows).toHaveText(['What is changing?', confirm, 'Keep existing records'])
  const card = page.getByTestId('chat-message-rail-card')
  await expect(card).toHaveCSS('opacity', '1')
  await page.screenshot({ path: testInfo.outputPath('workflow-rail-preview.png') })
  await rows.last().click()
  await expect(visits.last()).toHaveAttribute('aria-expanded', 'true')
  await expect(visits.first()).toHaveAttribute('aria-expanded', 'false')
  const located = history.locator('.chat-message-located')
  await expect(located).toContainText('Keep existing records')
  await expect(located).toBeInViewport()
  await expect(history.getByText(confirm, { exact: true })).toHaveCount(1)
  await expect(card).toBeHidden()
  await page.screenshot({ path: testInfo.outputPath('workflow-rail-located.png') })
  await ticks.first().click()
  await expect(located).toContainText('What is changing?')
  await expect(located).toBeInViewport()
  await expect(history.getByText(confirm, { exact: true })).toHaveCount(1)
  await visits.last().click()
  await expect(history.locator('[data-chat-message-id]')).toHaveCount(1)
  const scrollTop = await history.evaluate(async el => {
    el.scrollTop = el.scrollHeight
    // Wait for the rail's scroll handler and its animation frame before checking the mark.
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    return el.scrollTop
  })
  expect(scrollTop).toBeGreaterThan(0)
  await expect(ticks.first()).toHaveAttribute('aria-current', 'step')
  await expect(ticks.first()).toHaveClass(/is-visible/)
  await expect(ticks.last()).not.toHaveClass(/is-visible/)
  await ticks.last().click()
  await expect(located).toContainText('Keep existing records')
  await expect(located).toBeInViewport()
  await visits.first().click()
  await visits.last().click()
  await verifySummary()
  await expect(ticks.and(page.locator('[aria-current="step"], .is-visible'))).toHaveCount(0)
})

async function expectOnlyPersonalSoloRow(page: Page) {
  const soloRows = page.locator('[data-testid="nav-pending-row"][data-kind="solo"]')
  await expect(page.locator(`[data-testid="nav-pending-row"][data-key="${runId}"]`)).toBeVisible()
  await expect(soloRows.filter({ hasText: 'Personal session' })).toBeVisible()
  expect(await soloRows.count()).toBe(1)
}

test('a workflow uses the Solo pane in both run pages and confirms through its composer', async ({ page }, testInfo) => {
  const state = await fixture(page, true)
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const pane = page.getByTestId('workflow-conversation')
  await expect(pane.getByTestId('solo-transcript')).toContainText('Plan a workflow feature.')
  await expect(pane.getByTestId('clarify-option-btn')).toBeVisible()
  const model = pane.getByTestId('solo-model-select-trigger')
  await expect(model).toContainText('Primary model')
  await model.click()
  await page.getByTestId('solo-model-option-workflow-secondary').click()
  await expect(model).toContainText('Secondary model')
  await expectOnlyPersonalSoloRow(page)
  await page.screenshot({ path: testInfo.outputPath('workflow-solo-live.png') })
  const confirm = pane.getByTestId('workflow-session-confirm')
  await expect(pane.getByRole('link', { name: 'Run details' })).toHaveCount(0)
  await expect(pane.getByTestId('solo-send')).toHaveCount(0)
  await pane.getByTestId('solo-input').fill('One more detail')
  await expect(confirm).toHaveCount(0)
  await expect(pane.getByTestId('solo-send')).toBeEnabled()
  await pane.getByTestId('solo-input').fill('')
  await confirm.click()
  await expect(page.getByTestId('confirm-flow-dialog-body')).toBeVisible()
  await expect(page.getByRole('dialog').filter({ has: page.getByTestId('confirm-flow-dialog-body') }).locator('..')).toHaveCSS('opacity', '1')
  await page.screenshot({ path: testInfo.outputPath('workflow-confirm.png') })
  await page.getByTestId('confirm-flow-dialog-cancel').click()
  expect(state.confirmed()).toBe(false)
  await confirm.click()
  await page.getByTestId('confirm-flow-dialog-accept').click()
  await expect.poll(state.confirmed).toBe(true)
  await expect(pane.getByTestId('workflow-session-confirm')).toHaveCount(0)
  await expect(pane.getByTestId('solo-transcript')).toContainText('I have drafted the implementation plan.')
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}`)
  await expect(page.getByTestId('run-detail-root').getByTestId('solo-transcript')).toContainText('Plan a workflow feature.')
  await expectOnlyPersonalSoloRow(page)
})

test('a draft waits for the next ready workflow visit through a handoff', async ({ page }) => {
  const { setVisit, refresh } = await fixture(page, true)
  const visits: string[] = []
  await page.route(url => url.pathname === sessionPath + '/turns', route => {
    visits.push(route.request().headers()['x-workflow-visit'] ?? '')
    return route.fulfill({ json: { waiting: 1, userMsgId: 'next' } })
  })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const composer = page.getByTestId('solo-input')
  const send = page.getByTestId('solo-send')
  await composer.fill('Keep this draft')
  await expect(send).toBeEnabled()
  setVisit(11, false)
  refresh()
  await expect(send).toBeDisabled()
  await expect(composer).toHaveValue('Keep this draft')
  expect(visits).toEqual([])
  setVisit(12)
  refresh()
  await expect(send).toBeEnabled()
  await send.click()
  await expect.poll(() => visits).toEqual(['12'])
})

test('confirmation stays bound to the opened visit and retries reuse the same key', async ({ page }) => {
  const { setVisit, refresh, confirmed } = await fixture(page, true)
  const keys: string[] = []
  await page.addInitScript(() => Object.defineProperty(crypto, 'randomUUID', { value: undefined }))
  await page.route(url => url.pathname === `${runPath}/nodes/clarify/reply`, async route => {
    expect(route.request().headers()['x-workflow-visit']).toBe('13')
    keys.push(route.request().postDataJSON().clientMessageId)
    if (keys.length === 1) return route.abort()
    await route.fallback()
  })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const confirm = page.getByTestId('workflow-session-confirm')
  const accept = page.getByTestId('confirm-flow-dialog-accept')
  await confirm.click()
  await expect(accept).toBeEnabled()
  setVisit(13)
  refresh()
  await expect(accept).toBeHidden()
  expect(keys).toHaveLength(0)
  await confirm.click()
  await accept.click()
  await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible()
  await accept.click()
  await expect.poll(confirmed).toBe(true)
  expect(keys).toHaveLength(2)
  expect(keys[0]).toBe(keys[1])
})

for (const suffix of ['/live', '']) {
  test(`a delayed confirmation can be retried after the same node returns to waiting (${suffix || 'detail'})`, async ({ page }) => {
    const { chat, refresh } = await fixture(page, true)
    const keys: string[] = []
    let acknowledge!: () => void
    const pending = new Promise<void>((resolve) => { acknowledge = resolve })
    await page.route(url => url.pathname === `${runPath}/nodes/clarify/reply`, async route => {
      keys.push(route.request().postDataJSON().clientMessageId)
      if (keys.length !== 1) return route.fallback()
      await pending
      await route.fulfill({ json: { status: 'ok' } })
    })
    await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}${suffix}`)
    const confirm = page.getByTestId('workflow-session-confirm')
    const accept = page.getByTestId('confirm-flow-dialog-accept')
    await confirm.click()
    await accept.click()
    await expect.poll(() => keys.length).toBe(1)
    await expect(accept).toBeDisabled()
    chat()!.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: true, items: [] }))
    await expect(page.getByTestId('solo-stop')).toBeVisible()
    chat()!.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] }))
    await expect(page.getByTestId('solo-stop')).toBeHidden()
    await expect(accept).toBeDisabled()
    acknowledge()
    await expect(page.getByTestId('confirm-flow-dialog-done')).toBeVisible()
    await expect(accept).toBeHidden()
    const refreshed = page.waitForResponse(r => new URL(r.url()).pathname === runPath)
    refresh()
    await refreshed
    await expect(confirm).toBeEnabled({ timeout: 6500 })
    await confirm.click()
    await accept.click()
    await expect.poll(() => keys.length).toBe(2)
    expect(keys[0]).not.toBe(keys[1])
    await expect(confirm).toHaveCount(0)
  })
}

test('a workflow reply stays visible while Solo is idle before dispatch', async ({ page }) => {
  const { session, run, chat, refresh } = await fixture(page, true)
  const item = { id: 'workflow-pending', text: 'Keep the original files', clientMessageId: '' }
  const queuedRun = run()
  queuedRun.status = 'queued'
  queuedRun.workflowSession.confirmNodeId = undefined
  queuedRun.workflowSession.transcript.turns = { [item.id]: { nodeId: 'clarify', visitId: 11 } }
  const idle = { type: 'session', event: 'queue_state', echoesClientMessageId: true, busy: false, items: [] }
  let posts = 0
  let workflowPendingIds: string[] = []
  await page.route(url => url.pathname === sessionPath, route => route.fulfill({ json: { ...session, workflowPendingIds } }))
  await page.route(url => url.pathname === sessionPath + '/messages', route => route.fulfill({ json: [] }))
  await page.route(url => url.pathname === runPath, route => route.fulfill({ json: posts ? queuedRun : run() }))
  await page.route(url => url.pathname === sessionPath + '/turns', route => {
    posts++
    expect(route.request().headers()['x-workflow-visit']).toBe('11')
    item.clientMessageId = route.request().postDataJSON().clientMessageId
    expect(item.clientMessageId).toBeTruthy()
    workflowPendingIds = [item.id]
    return route.fulfill({ json: { waiting: 0, userMsgId: item.id } })
  })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  await expect(page.getByTestId('workflow-session-confirm')).toBeVisible()
  await expect.poll(() => !!chat()).toBe(true)
  chat()!.send(JSON.stringify(idle))
  const queue = page.getByTestId('solo-queue')
  const message = page.getByTestId('solo-transcript').getByText(item.text, { exact: true })
  await page.getByTestId('solo-input').fill(item.text)
  const accepted = page.waitForResponse('**' + sessionPath + '/turns')
  await page.getByTestId('solo-send').click()
  await accepted
  const checked = page.waitForResponse(response => new URL(response.url()).pathname === sessionPath && posts === 1)
  const history = page.waitForEvent('requestfinished', request => new URL(request.url()).pathname === sessionPath + '/messages')
  const snapshot = page.waitForResponse('**' + runPath)
  refresh()
  await snapshot
  await expect(queue).toContainText(item.text)
  await expect(message).toBeVisible()

  // The post-receipt session check and a fresh idle frame both precede dispatch.
  await (await checked).finished()
  chat()!.send(JSON.stringify(idle))
  await history
  await expect(queue).toContainText('Awaiting dispatch')
  await expect(queue).toContainText(item.text)
  await expect(message).toBeVisible()

  workflowPendingIds = []
  chat()!.send(JSON.stringify({ ...idle, busy: true, activeItem: item }))
  chat()!.send(JSON.stringify({ type: 'session', event: 'turn_begin', userMsgId: item.id, item }))
  await expect(page.getByTestId('solo-stop')).toBeEnabled()
  await expect(queue).toHaveCount(0)
  await expect(message).toHaveCount(1)
  expect(posts).toBe(1)
})

test('a busy conversation keeps the native stop action until the queue is idle', async ({ page }) => {
  const { session, chat } = await fixture(page, true)
  await page.route('**' + sessionPath, route => route.fulfill({ json: { ...session, sandboxId: 42 } }))
  await page.routeWebSocket('**/sandbox-vnc/42/ws', () => undefined)
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  await expect(page.getByTestId('workflow-session-confirm')).toBeVisible()
  await expect.poll(() => !!chat()).toBe(true)
  chat()!.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: true, items: [] }))
  const stop = page.getByTestId('solo-stop')
  await expect(stop).toBeVisible()
  await expect(stop).toBeDisabled()
  await expect(page.getByTestId('workflow-session-confirm')).toHaveCount(0)
  const activeItem = { id: 'workflow-actual', text: 'Implement', images: [] }
  chat()!.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: true, activeItem, items: [] }))
  await expect(stop).toBeEnabled()
  await page.route(url => url.pathname === `${sessionPath}/turns/cancel`, async route => {
    expect(route.request().headers()).toMatchObject({ 'x-workflow-visit': '11', 'x-workflow-turn': activeItem.id })
    await route.fulfill({ json: { ok: true } })
  })
  const stopped = page.waitForResponse(response => new URL(response.url()).pathname === `${sessionPath}/turns/cancel`)
  await stop.click()
  await stopped
  await expect(stop).toBeVisible()
  chat()!.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] }))
  await expect(page.getByTestId('workflow-session-confirm')).toBeVisible()
  await page.getByTestId('conversation-resource-toggle').click()
  await expect(page.getByTestId('react-artifact-tab-browser')).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByTestId('react-artifact-tab-novnc')).toHaveCount(0)
})

test('a read-only member sees the same transcript and question without submitting', async ({ page }, testInfo) => {
  await fixture(page, false)
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const pane = page.getByTestId('workflow-conversation')
  await expect(pane.getByTestId('solo-transcript')).toContainText('Which scope should I use?')
  await expect(pane.getByText('Existing workspace')).toBeVisible()
  await expect(pane.getByTestId('solo-send')).toBeHidden()
  await expectOnlyPersonalSoloRow(page)
  await expect(pane.getByTestId('workflow-session-confirm')).toHaveCount(0)
  await expect(pane.getByTestId('clarify-submit-choices')).toHaveCount(0)
  await page.screenshot({ path: testInfo.outputPath('workflow-solo-reader.png') })
})

test('the signed-in workflow drawer submits a picked element without public approval routes', async ({ page, context, baseURL }, testInfo) => {
  const { session, catalog } = await fixture(page, true)
  const origin = new URL(baseURL!).origin
  const direct = new URL(origin)
  direct.port = direct.port === '8899' ? '8900' : '8899'
  const preview = { runId, nodeId: 'solo', kind: 'port', port: Number(direct.port), mode: 'direct', directUrl: direct.origin + '/app', healthy: true }
  const binding = { runId, nodeId: 'solo', kind: 'solo', expiresAt: '2099-01-01T00:00:00Z' }
  const ticket = 'workflow-drawer-ticket'
  const token = 'workflow-drawer-token'
  const api = origin + '/embed-api/solo/' + runId
  const publicRequests: string[] = []
  await context.route(url => url.pathname.startsWith('/public/approvals'), route => {
    publicRequests.push(new URL(route.request().url()).pathname)
    return route.abort()
  })
  await page.route('**' + sessionPath, route => route.fulfill({ json: { ...session, sandboxId: 42 } }))
  await page.route('**' + sessionPath + '/resources', route => route.fulfill({ json: { runId, artifacts: [], preview } }))
  await page.route('**' + sessionPath + '/embed-ticket', route => {
    expect(route.request().method()).toBe('POST')
    return route.fulfill({ json: { ...binding, ticket } })
  })
  await page.routeWebSocket('**/sandbox-vnc/42/ws', ws => ws.send(JSON.stringify({ type: 'ready', url: preview.directUrl })))
  await context.route(preview.directUrl, route => route.fulfill({
    contentType: 'text/html',
    body: `<h1 id="headline">Product update</h1><script defer src="/__grasp/preview-pick.js"></script>`,
  }))
  await context.route(direct.origin + '/__grasp/preview-pick.js', async route => {
    await route.fulfill({ response: await route.fetch({ url: origin + '/preview-pick.js' }) })
  })
  await context.route(direct.origin + '/__grasp/embed-origin?*', route => {
    expect(new URL(route.request().url()).searchParams.get('ticket')).toBe(ticket)
    return route.fulfill({ json: { ...binding, origin } })
  })
  await context.route(`${origin}/embed/runs/${runId}/nodes/solo/chat`, async route => {
    await route.fulfill({ response: await route.fetch({ url: origin + '/live-entry-chat.html' }) })
  })
  await context.route(origin + '/embed-api/session', route => {
    expect(route.request().postDataJSON()).toEqual({ ticket })
    return route.fulfill({ json: { ...binding, token } })
  })
  await context.route(api + '**', route => {
    expect(route.request().headers().authorization).toBe(`Bearer ${token}`)
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/messages')) return route.fulfill({ json: [
      { id: 'request', sessionId, role: 'user', content: 'Plan a workflow feature.', createdAt: now },
    ] })
    if (path.endsWith('/model-catalog')) return route.fulfill({ json: catalog })
    if (path.endsWith('/turns')) return route.fulfill({ json: { waiting: 1 } })
    return route.fulfill({ json: session })
  })
  await context.routeWebSocket(`**/embed-api/solo/${runId}/chat*`, ws => {
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', busy: false, items: [] }))
  })

  await page.setViewportSize({ width: 1440, height: 950 })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  await page.getByTestId('conversation-resource-toggle').click()
  await expect(page.getByTestId('react-artifact-tab-browser')).toBeVisible()
  await expect(page.getByTestId('react-artifact-tab-novnc')).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByTestId('react-artifact-preview-browser')).toHaveCount(0)
  await expect(page.getByTestId('novnc-closed-msg')).toHaveCount(0)
  await page.getByTestId('react-artifact-tab-browser').click()
  await expect(page.getByTestId('react-artifact-preview-browser')).toBeVisible()
  await expect(page.getByTestId('react-artifact-preview-novnc')).toHaveCount(0)
  await page.getByTestId('react-artifact-tab-novnc').click()
  await expect(page.getByTestId('react-artifact-preview-novnc')).toBeVisible()
  await page.screenshot({ animations: 'disabled', path: testInfo.outputPath('workflow-desktop-tabs.png') })
  await expect(page.getByTestId('app-preview-share')).toHaveCount(0)
  const opened = page.waitForEvent('popup')
  await page.getByTestId('app-preview-direct-open').click()
  const app = await opened
  const toolbar = app.locator('grasp-preview-pick')
  const drawer = toolbar.frameLocator('[data-role="drawer"] iframe')
  await expect(drawer.getByTestId('solo-transcript')).toContainText('Plan a workflow feature.')
  await drawer.getByTestId('solo-input').fill('Shorten the heading')
  await drawer.getByTestId('solo-plus').click()
  await drawer.getByTestId('solo-plus-pick').click()
  await expect(toolbar.locator('[data-role="drawer"]')).toBeHidden()
  await app.getByRole('heading', { name: 'Product update' }).click()
  await expect(drawer.getByTestId('solo-preview-pick')).toContainText('#headline')
  await app.screenshot({ path: testInfo.outputPath('workflow-drawer-pick.png') })
  await expect(drawer.getByTestId('solo-send')).toBeEnabled()
  const submitted = app.waitForResponse(api + '/turns')
  await drawer.getByTestId('solo-send').click()
  const response = await submitted
  expect(response.ok()).toBe(true)
  expect(response.request().method()).toBe('POST')
  expect(response.request().postDataJSON()).toMatchObject({
    text: 'Shorten the heading', annotations: [expect.objectContaining({ selector: '#headline' })],
  })
  expect(publicRequests).toEqual([])
})

test('a failed workflow choice remains visible and accepts a follow-up', async ({ page }, testInfo) => {
  await fixture(page, true)
  const failure = 'tool input is invalid JSON'
  await page.route(url => url.pathname === `${sessionPath}/messages`, route => route.fulfill({ json: [
    { id: 'choice', sessionId, role: 'user', content: 'Existing workspace', createdAt: now },
    { id: 'failed-reply', sessionId, role: 'assistant', content: '', createdAt: now, status: 'failed', error: failure },
  ] }))
  const submitted: string[] = []
  await page.route(url => url.pathname === `${sessionPath}/turns`, route => {
    submitted.push(route.request().postDataJSON().text)
    return route.fulfill({ json: { waiting: 0 } })
  })
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const pane = page.getByTestId('workflow-conversation')
  await expect(pane.getByTestId('solo-transcript').getByText(failure)).toBeVisible()
  const followUp = 'Continue with the saved choice.'
  await pane.getByTestId('solo-input').fill(followUp)
  await page.screenshot({ path: testInfo.outputPath('workflow-choice-error.png') })
  await pane.getByTestId('solo-send').click()
  await expect.poll(() => submitted).toEqual([followUp])
})
