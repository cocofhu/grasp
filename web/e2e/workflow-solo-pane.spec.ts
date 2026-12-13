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
  let runSocket: WebSocketRoute | undefined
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
    workflowSession: { id: sessionId, canWrite, confirmNodeId: canWrite && !confirmed ? 'clarify' : undefined },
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
    expect(route.request().postDataJSON()).toMatchObject({ force: true, text: '' })
    confirmed = true
    await route.fulfill({ json: { status: 'ok' } })
    runSocket?.send(JSON.stringify({ type: 'snapshot', run: run() }))
  })
  await page.routeWebSocket(`**${runPath}/events*`, socket => { runSocket = socket })
  await page.routeWebSocket(`**${sessionPath}/chat*`, () => undefined)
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
  return { session, catalog, confirmed: () => confirmed }
}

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
  await pane.getByTestId('workflow-session-confirm').click()
  await expect.poll(state.confirmed).toBe(true)
  await expect(pane.getByTestId('workflow-session-confirm')).toHaveCount(0)
  await expect(pane.getByTestId('solo-transcript')).toContainText('I have drafted the implementation plan.')
  await pane.getByRole('link', { name: 'Run details' }).click()
  await expect(page.getByTestId('run-detail-root').getByTestId('solo-transcript')).toContainText('Plan a workflow feature.')
  await expectOnlyPersonalSoloRow(page)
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
  await page.getByTestId('react-artifact-card-app').click()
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
