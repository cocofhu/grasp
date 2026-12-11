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
  await page.route(url => url.pathname === '/api/agents', route => route.fulfill({ json: [
    { name: 'Clarify', acpBackend: 'deepseek_harness', modelBinding: { kind: 'configuration', configurationId: 'workflow-models' } },
  ] }))
  await page.route(url => url.pathname === '/api/workspace/model-configurations', route => route.fulfill({ json: { items: [
    { id: 'workflow-models', name: 'Workflow models', backend: 'deepseek_harness', state: 'active',
      binding: { kind: 'connection', connectionId: 'workflow-service', modelId: 'workflow-primary', auxiliaryModelIds: ['workflow-secondary'] } },
  ] } }))
  await page.route(url => url.pathname === '/api/workspace/model-connections', route => route.fulfill({ json: { items: [
    { id: 'workflow-service', name: 'Workflow models', protocol: 'openai-chat-completions', state: 'active',
      credentialId: 'workflow-credential', baseUrl: 'https://workflow.example/v1', models },
  ] } }))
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
  return { confirmed: () => confirmed }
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
  await page.screenshot({ path: testInfo.outputPath('workflow-solo-live.png') })
  await pane.getByTestId('workflow-session-confirm').click()
  await expect.poll(state.confirmed).toBe(true)
  await expect(pane.getByTestId('workflow-session-confirm')).toHaveCount(0)
  await expect(pane.getByTestId('solo-transcript')).toContainText('I have drafted the implementation plan.')
  await pane.getByRole('link', { name: 'Run details' }).click()
  await expect(page.getByTestId('run-detail-root').getByTestId('solo-transcript')).toContainText('Plan a workflow feature.')
})

test('a read-only member sees the same transcript and question without submitting', async ({ page }, testInfo) => {
  await fixture(page, false)
  await page.goto(`/workspace-config.html?lang=en&view=/runs/${runId}/live`)
  const pane = page.getByTestId('workflow-conversation')
  await expect(pane.getByTestId('solo-transcript')).toContainText('Which scope should I use?')
  await expect(pane.getByText('Existing workspace')).toBeVisible()
  await expect(pane.getByTestId('solo-send')).toBeHidden()
  await expect(pane.getByTestId('workflow-session-confirm')).toHaveCount(0)
  await expect(pane.getByTestId('clarify-submit-choices')).toHaveCount(0)
  await page.screenshot({ path: testInfo.outputPath('workflow-solo-reader.png') })
})
