import { expect, test, type Locator, type Page, type TestInfo, type WebSocketRoute } from '@playwright/test'
import { mkdir } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import codingTools from '../src/data/codingtools.generated.json' with { type: 'json' }
import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'

const key = { id: 'key-model', name: 'Shared model key', purpose: 'model_api', issuer: 'custom', secretKind: 'api_key', type: 'ai', configured: true, enabled: true, masked: '••••1234' }
const caps = [
  { toolId: 'cursor', modes: ['platform'], protocols: [] },
  { toolId: 'claude_code', modes: ['platform', 'connection'], protocols: ['anthropic-messages'] },
  { toolId: 'codex', modes: ['platform', 'connection'], protocols: ['openai-responses'] },
  { toolId: 'codebuddy', modes: ['platform', 'connection'], protocols: ['openai-chat-completions'] },
  { toolId: 'opencode', modes: ['platform', 'connection'], protocols: ['openai-chat-completions', 'openai-responses', 'anthropic-messages'] },
  { toolId: 'deepseek_harness', modes: ['platform', 'connection'], protocols: ['openai-chat-completions', 'anthropic-messages'] },
].map((cap) => ({ ...cap, adapterState: 'existing', verification: 'not-run', evidence: [] }))
type ConfigurationRow = { id: string; name: string; backend: string; binding: { kind: string; connectionId?: string; credentialId?: string; modelId?: string; auxiliaryModelIds?: string[] }; state: string; revision: number }
const connection = (id: string, protocol: string, modelId: string) => ({ id, name: id, providerId: 'same-vendor', protocol, baseUrl: `https://${id}.example/v1`, credentialId: key.id, auth: { scheme: 'bearer' }, models: [{ id: modelId, name: modelId, source: 'manual' }], state: 'active', revision: 1 })

async function setup(page: Page, initial = [] as ReturnType<typeof connection>[]) {
  await mockInstallationApi(page)
  const credentials: Record<string, unknown>[] = [key]
  const rows = [...initial]
  const keyWrites: Record<string, unknown>[] = []
  const connectionWrites: Record<string, unknown>[] = []
  const agentWrites: Record<string, unknown>[] = []
  const configurations: ConfigurationRow[] = []
  const configurationWrites: Record<string, unknown>[] = []
  const modelCatalogs: Record<string, { models: Record<string, unknown>[] }> = {}
  const modelCatalogReads: string[] = []
  const agents: Record<string, unknown>[] = []
  const shared: Record<string, unknown> = { files: [], mcp: [], env: {}, layout: {} }
  const sharedWrites: Record<string, unknown>[] = []
  await routeApi(page, '**/api/installation/shared-agent-config', async (route) => {
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON()
      sharedWrites.push(body)
      for (const key of Object.keys(shared)) delete shared[key]
      Object.assign(shared, body)
    }
    await route.fulfill({ json: shared })
  })
  await routeApi(page, '**/api/installation/credentials', async (route) => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON()
      keyWrites.push(body)
      const created = { ...body, id: 'new-key', value: undefined, configured: true, enabled: true, masked: '••••5678' }
      credentials.push(created)
      return route.fulfill({ status: 201, json: created })
    }
    await route.fulfill({ json: { items: credentials } })
  })
  await routeApi(page, '**/api/installation/tool-capabilities', async (route) => route.fulfill({ json: { items: caps } }))
  await routeApi(page, '**/api/installation/model-connections', async (route) => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON()
      connectionWrites.push(body)
      const created = { ...body, id: 'new-service', revision: 1 }
      rows.push(created)
      return route.fulfill({ status: 201, json: created })
    }
    await route.fulfill({ json: { items: rows } })
  })
  await routeApi(page, '**/api/installation/model-connections/*', async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-1)
    const index = rows.findIndex((row) => row.id === id)
    if (index < 0) return route.fulfill({ status: 404, json: { code: 'model_connection_not_found', message: 'missing service' } })
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON()
      connectionWrites.push(body)
      rows[index] = { ...rows[index]!, ...body, revision: rows[index]!.revision + 1 }
    }
    await route.fulfill({ json: rows[index] })
  })
  await routeApi(page, '**/api/installation/model-connections/*/models', async (route) => {
    const id = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-2) || '')
    modelCatalogReads.push(id)
    await route.fulfill({ json: modelCatalogs[id] || { models: [] } })
  })
  await routeApi(page, '**/api/installation/model-configurations', async (route) => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON()
      configurationWrites.push(body)
      const created = { ...body, id: 'configured-model', revision: 1, state: body.state || 'active' }
      configurations.push(created)
      return route.fulfill({ status: 201, json: created })
    }
    await route.fulfill({ json: { items: configurations } })
  })
  await routeApi(page, '**/api/installation/model-configurations/*', async (route) => {
    const id = new URL(route.request().url()).pathname.split('/').at(-1)
    const index = configurations.findIndex((row) => row.id === id)
    if (index < 0) return route.fulfill({ status: 404, json: { code: 'model_configuration_not_found', message: 'missing configuration' } })
    if (route.request().method() === 'DELETE') { configurations.splice(index, 1); return route.fulfill({ json: { status: 'ok' } }) }
    if (route.request().method() === 'PUT') { const body = route.request().postDataJSON(); configurationWrites.push(body); configurations[index] = { ...configurations[index], ...body, revision: configurations[index]!.revision + 1 } }
    await route.fulfill({ json: configurations[index] })
  })
  await routeApi(page, '**/api/agents', async (route) => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON()
      agentWrites.push(body)
      agents.push(body)
      return route.fulfill({ json: body })
    }
    await route.fulfill({ json: agents })
  })
  await routeApi(page, '**/api/agents/*', async (route) => {
    const name = decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-1) || '')
    const index = agents.findIndex((agent) => agent.name === name)
    if (index < 0) return route.fallback()
    if (route.request().method() === 'PUT') {
      const body = route.request().postDataJSON()
      agents[index] = body
      agentWrites.push(body)
    }
    await route.fulfill({ json: agents[index] })
  })
  return { rows, keyWrites, connectionWrites, agentWrites, configurations, configurationWrites, agents, credentials, shared, sharedWrites, modelCatalogs, modelCatalogReads }
}

async function openCredentials(page: Page) {
  await page.goto('/installation-config.html?view=/settings/credentials')
  await expect(page.getByTestId('installation-credentials-panel')).toBeVisible()
}

async function chooseCredential(page: Page, value: string) {
  await page.getByTestId('model-configuration-credential-choice').locator('[data-test="app-select-trigger"]').click()
  await page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])').locator(`[data-test="app-select-option-${value}"]`).click()
}

async function enterModel(page: Page, value: string) {
  await page.getByTestId('model-configuration-model-id').locator('[data-test="app-select-trigger"]').click()
  const panel = page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])')
  await panel.locator('[data-test="app-select-search"]').fill(value)
  await panel.locator('[data-test="app-select-custom"]').click()
}

async function settleVisualTransitions(page: Page) {
  await page.evaluate(async () => {
    await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    await Promise.allSettled(document.getAnimations().filter((animation) => animation.effect?.getComputedTiming().iterations !== Infinity).map((animation) => animation.finished))
  })
}

async function chooseBoundConfiguration(page: Page, value: string) {
  const inherit = page.getByTestId('agent-inherit-model')
  if (await inherit.count() && await inherit.getAttribute('aria-checked') === 'true') await inherit.click()
  await page.getByTestId('model-binding-configuration-select').locator('[data-test="app-select-trigger"]').click()
  const panel = page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])')
  await panel.locator('[data-test="app-select-search"]').fill('Team')
  await panel.locator(`[data-test="app-select-option-${value}"]`).click()
}

async function addModelConfiguration(page: Page) {
  await page.getByTestId('installation-credential-create').click()
  await page.getByTestId('installation-add-model').click()
  await expect(page.getByTestId('model-configuration-form')).toBeVisible()
}

async function captureRuntimeBindings(page: Page, name: string, testInfo: TestInfo) {
  await mkdir(testInfo.outputDir, { recursive: true })
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 960 })
    if (width === 390 && name === 'agent-inherit-model') {
      await expect(page.getByTestId('studio-mobile-back-files')).toBeVisible()
    } else if (name === 'agent-inherit-model') {
      await expect(page.getByTestId('model-binding-inherited-summary')).toBeVisible()
    } else {
      await expect(page.getByTestId('model-binding-configuration-select')).toBeVisible()
    }
    await page.screenshot({ path: testInfo.outputPath(`${name}-${width}.png`), fullPage: true, animations: 'disabled' })
  }
  await page.setViewportSize({ width: 1440, height: 960 })
}

test('API accounts edit Base on one page without a separate connections list or another credential selection', async ({ page }, testInfo) => {
  const initial = connection('account-api', 'openai-chat-completions', 'vendor/original/model')
  const state = await setup(page, [initial])
  state.credentials[0] = { ...key, issuer: 'deepseek', provider: 'deepseek' }
  state.credentials.push({ id: 'cli-key', name: 'CursorDefault', purpose: 'tool_auth', toolId: 'cursor', secretKind: 'api_key', type: 'ai', configured: true, enabled: true })
  await openCredentials(page)
  await expect(page.getByTestId('installation-credential-section-coding').getByRole('heading', { name: 'Agent CLI', level: 3 })).toBeVisible()
  await expect(page.getByTestId('installation-credential-section-api').getByRole('heading', { name: 'API 账号', level: 3 })).toBeVisible()
  await expect(page.getByTestId('model-connections-manager')).toHaveCount(0)
  await expect(page.getByTestId('model-connection-add')).toHaveCount(0)
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: 960 })
    await page.screenshot({ path: testInfo.outputPath(`credential-categories-${width}.png`), fullPage: true, animations: 'disabled' })
  }
  await page.getByTestId('installation-credential-edit-key-model').click()
  await page.getByTestId('model-credential-edit-service-account-api').click()
  await expect(page.getByTestId('api-account-identity')).toContainText(key.name)
  await expect(page.getByTestId('api-account-identity').locator('[data-provider-logo="deepseek"]')).toBeVisible()
  for (const field of ['model-connection-credential', 'model-connection-provider', 'model-connection-name', 'model-connection-next']) await expect(page.getByTestId(field)).toHaveCount(0)
  await expect(page.getByTestId('model-connection-base-url')).toHaveValue(initial.baseUrl)
  await page.getByTestId('model-connection-base-url').fill('https://updated.example.test/v1')
  await page.screenshot({ path: testInfo.outputPath('api-account-address-390.png'), fullPage: true, animations: 'disabled' })
  await page.getByTestId('model-connection-save').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(state.keyWrites).toHaveLength(0)
  expect(state.rows).toHaveLength(1)
  expect(state.connectionWrites).toHaveLength(1)
  expect(state.connectionWrites[0]).toMatchObject({ credentialId: key.id, name: initial.name, providerId: initial.providerId, models: initial.models, state: initial.state, baseUrl: 'https://updated.example.test/v1' })
  expect(state.connectionWrites[0]).not.toHaveProperty('value')
  await page.reload()
  await page.getByTestId('installation-credential-edit-key-model').click()
  await page.getByTestId('model-credential-edit-service-account-api').click()
  await expect(page.getByTestId('model-connection-base-url')).toHaveValue('https://updated.example.test/v1')
})

test('CodeBuddy offers Chat connections and filters unsupported Responses and Messages services', async ({ page }) => {
  const state = await setup(page, [connection('chat-service', 'openai-chat-completions', 'vendor/chat'), connection('responses-service', 'openai-responses', 'vendor/responses'), { ...connection('messages-service', 'anthropic-messages', 'vendor/messages'), auth: { scheme: 'x-api-key' } }])
  await openCredentials(page)
  await addModelConfiguration(page)
  await page.getByTestId('model-configuration-name').fill('CodeBuddy Chat')
  await page.getByTestId('model-configuration-backend-codebuddy').click()
  await page.getByTestId('model-configuration-next').click()
  const credential = page.getByTestId('model-configuration-credential-choice')
  await credential.locator('[data-test="app-select-trigger"]').click()
  await expect(page.getByRole('option')).toHaveCount(1)
  await expect(page.locator('[data-test="app-select-option-connection:chat-service"]')).toBeVisible()
  await expect(page.locator('[data-test="app-select-option-connection:responses-service"]')).toHaveCount(0)
  await expect(page.locator('[data-test="app-select-option-connection:messages-service"]')).toHaveCount(0)
  expect(state.configurationWrites).toEqual([])
})

test('create credentials, then save a reusable tool-credential-model configuration', async ({ page }) => {
  const state = await setup(page)
  await openCredentials(page)
  await expect(page.getByRole('tab').locator('.credentials-tab-label')).toHaveText(['凭据', '模型组'])
  await expect(page.getByTestId('installation-credential-stats').getByTestId('settings-stat-total')).toBeVisible()
  await page.getByTestId('installation-credential-create').click()
  await page.getByTestId('installation-add-credential').click()
  await page.getByTestId('credential-kind-model_api').click()
  await page.getByTestId('installation-credential-create-next').click()
  await page.getByTestId('installation-credential-create-alias').fill('Team gateway key')
  await page.getByTestId('model-credential-issuer').locator('[data-test="app-select-trigger"]').click()
  await page.getByRole('option', { name: 'OpenAI', exact: true }).click()
  await expect(page.getByTestId('model-credential-create-connection')).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByTestId('model-credential-connection-base-url')).toHaveValue('https://api.openai.com/v1')
  await page.getByTestId('model-credential-issuer').locator('[data-test="app-select-trigger"]').click()
  await page.getByRole('option', { name: '自定义服务商', exact: true }).click()
  await page.getByTestId('model-credential-provider-label').fill('Team gateway')
  await page.getByTestId('model-credential-connection-advanced').locator('summary').click()
  await page.getByTestId('model-credential-connection-name').fill('Independent gateway')
  await page.getByTestId('model-credential-connection-base-url').fill('https://gateway.example/v1')
  await page.getByTestId('model-credential-connection-protocol').locator('[data-test="app-select-trigger"]').click()
  await page.getByRole('option', { name: 'openai-responses', exact: true }).click()
  await page.getByTestId('installation-credential-create-value').fill('test-key-no-provider-access')
  await expect(page.getByTestId('model-credential-connection-models')).toHaveCount(0)
  await page.getByTestId('installation-credential-review-next').click()
  await expect(page.getByRole('dialog')).toContainText('https://gateway.example/v1')
  await expect(page.getByRole('dialog')).not.toContainText('test-key-no-provider-access')
  await page.getByTestId('installation-credential-create-submit').click()
  await expect.poll(() => state.rows.length).toBe(1)
  expect(state.keyWrites).toHaveLength(1)
  expect(state.keyWrites[0]).toMatchObject({ purpose: 'model_api', issuer: 'Team gateway', provider: 'custom', value: 'test-key-no-provider-access' })
  expect(state.connectionWrites[0]).toMatchObject({ baseUrl: 'https://gateway.example/v1', credentialId: 'new-key', models: [] })
  expect(state.connectionWrites[0]).not.toHaveProperty('value')
  await page.getByRole('tab', { name: '模型组', exact: true }).click()
  await expect(page.getByTestId('model-configurations-manager')).toBeVisible()
  await expect(page.getByText('模型目录', { exact: true })).toHaveCount(0)
  await expect(page.getByTestId('model-catalog-panel')).toHaveCount(0)
  await addModelConfiguration(page)
  await page.getByTestId('model-configuration-name').fill('Team Codex model')
  await page.getByTestId('model-configuration-backend-codex').click()
  await page.getByTestId('model-configuration-next').click()
  await chooseCredential(page, 'connection:new-service')
  await page.getByTestId('model-configuration-next').click()
  await enterModel(page, 'vendor/raw/model')
  await page.getByTestId('model-configuration-save').click()
  await expect(page.getByTestId('model-configuration-configured-model')).toContainText('Team Codex model')
  expect(state.configurationWrites[0]).toMatchObject({ name: 'Team Codex model', backend: 'codex', binding: { kind: 'connection', connectionId: 'new-service', modelId: 'vendor/raw/model' } })
  expect(state.rows[0]).toMatchObject({ credentialId: 'new-key', baseUrl: 'https://gateway.example/v1', models: [expect.objectContaining({ id: 'vendor/raw/model' })] })
  expect(state.keyWrites).toHaveLength(1)
})

test('Codex GPT-6.3 Astra can be selected and persists when the configuration is reopened', async ({ page }) => {
  const state = await setup(page)
  state.credentials.push({ id: 'codex-login', name: 'Codex login', purpose: 'tool_auth', toolId: 'codex', provider: 'codex', type: 'ai', secretKind: 'login_file', configured: true, enabled: true })
  await routeApi(page, '**/api/acp-backends/codex/models', route => route.fulfill({ json: { models: codingTools.modelDefaults.codex.models } }))
  await openCredentials(page)
  await page.getByTestId('credentials-tab-models').click()
  await addModelConfiguration(page)
  await page.getByTestId('model-configuration-name').fill('Team Astra')
  await page.getByTestId('model-configuration-backend-codex').click()
  await page.getByTestId('model-configuration-next').click()
  await chooseCredential(page, 'platform:codex-login')
  await page.getByTestId('model-configuration-next').click()
  await page.getByTestId('cli-model-trigger').click()
  await expect(page.getByTestId('cli-model-option-gpt-6.3-astra')).toContainText('GPT-6.3 Astra')
  await expect(page.getByTestId('cli-model-option-gpt-6.2-sol')).toContainText('GPT-6.2 Sol')
  await expect(page.getByTestId('cli-model-option-gpt-6.2-astra')).toContainText('GPT-6.2 Astra')
  await page.getByTestId('cli-model-option-gpt-6.3-astra').click()
  await page.getByTestId('model-configuration-add-model').click()
  const auxiliary = page.getByTestId('model-configuration-aux-select-0')
  await auxiliary.locator('[data-test="app-select-trigger"]').click()
  await page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])').locator('[data-test="app-select-option-gpt-6.2-astra"]').click()
  await expect(auxiliary).toContainText('GPT-6.2 Astra')
  await page.getByTestId('model-configuration-save').click()
  await expect(page.getByTestId('model-configuration-configured-model')).toContainText('Team Astra')
  const binding = { kind: 'platform', credentialId: 'codex-login', modelId: 'gpt-6.3-astra', auxiliaryModelIds: ['gpt-6.2-astra'] }
  expect(state.configurationWrites).toEqual([expect.objectContaining({ backend: 'codex', binding })])
  await page.reload()
  await page.getByTestId('credentials-tab-models').click()
  await page.getByTestId('model-configuration-configured-model').getByRole('button', { name: '编辑', exact: true }).click()
  await page.getByTestId('model-configuration-next').click()
  await page.getByTestId('model-configuration-next').click()
  await expect(page.getByTestId('cli-model-trigger')).toContainText('GPT-6.3 Astra')
  await expect(auxiliary).toContainText('GPT-6.2 Astra')
  expect(state.configurations[0]!.binding).toEqual(binding)
})

test('named model configurations preserve tool and credential identity when edited or disabled', async ({ page }) => {
  const state = await setup(page, [connection('responses-account', 'openai-responses', 'vendor/raw/model')])
  state.configurations.push({ id: 'configured-model', name: 'Team Codex model', backend: 'codex', binding: { kind: 'connection', connectionId: 'responses-account', modelId: 'vendor/raw/model' }, state: 'active', revision: 1 })
  await openCredentials(page)
  await page.getByRole('tab', { name: '模型组', exact: true }).click()
  const row = page.getByTestId('model-configuration-configured-model')
  await expect(row).toContainText('Team Codex model')
  await row.getByRole('button', { name: '编辑', exact: true }).click()
  await page.getByTestId('model-configuration-name').fill('Updated Codex model')
  await expect(page.getByTestId('model-configuration-backend-codex')).toBeDisabled()
  await page.getByTestId('model-configuration-next').click()
  await page.getByTestId('model-configuration-next').click()
  await page.getByTestId('model-configuration-save').click()
  await expect(row).toContainText('Updated Codex model')
  expect(state.configurations[0]).toMatchObject({ backend: 'codex', binding: { kind: 'connection', connectionId: 'responses-account', modelId: 'vendor/raw/model' } })
  const enabled = row.getByTestId('model-configuration-toggle-configured-model')
  await expect(enabled).toHaveRole('switch')
  await expect(enabled).toHaveAttribute('aria-checked', 'true')
  await enabled.click()
  await expect(enabled).toHaveAttribute('aria-checked', 'false')
  expect(state.configurations[0]!.state).toBe('disabled')
  expect(state.keyWrites).toHaveLength(0)
})

test('Agent binds a saved tool-credential-model configuration by ID', async ({ page }) => {
  const state = await setup(page, [connection('chat-account', 'openai-chat-completions', 'vendor/raw/chat'), connection('responses-account', 'openai-responses', 'vendor/raw/responses')])
  state.configurations.push({ id: 'configured-model', name: 'Team Codex model', backend: 'codex', binding: { kind: 'connection', connectionId: 'responses-account', modelId: 'vendor/raw/responses' }, state: 'active', revision: 1 })
  await page.goto('/agent-create-wizard.html')
  await page.locator('#wiz-name-input').fill('bound-agent')
  await page.getByRole('button', { name: /^下一步/ }).click()
  await expect(page.getByTestId('coding-tool-picker')).toHaveCount(0)
  await chooseBoundConfiguration(page, 'configured-model')
  await page.getByRole('button', { name: /^下一步/ }).click()
  await page.getByRole('button', { name: /创建并进入 Studio/ }).click()
  await expect.poll(() => state.agentWrites.length).toBe(1)
  expect(state.agentWrites[0]).toMatchObject({ acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'configured-model' } })
  expect(state.agentWrites[0]).not.toHaveProperty('value')
  expect((state.agentWrites[0]?.env || {}) as object).not.toHaveProperty('ACP_BRIDGE_MODEL')
})

test('Agent defaults save a model, and a new Agent inherits it after reload', async ({ page }, testInfo) => {
  const state = await setup(page, [connection('responses-service', 'openai-responses', 'vendor/raw/responses')])
  state.configurations.push({ id: 'team-codex', name: 'Team Codex default', backend: 'codex', binding: { kind: 'connection', connectionId: 'responses-service', modelId: 'vendor/raw/responses' }, state: 'active', revision: 1 })
  state.credentials.push(
    { id: 'gitlab-team', name: 'GitLab team', purpose: 'git', type: 'git', provider: 'gitlab', host: 'https://git.example.test', configured: true, enabled: true },
    { id: 'github-team', name: 'GitHub team', purpose: 'git', type: 'git', provider: 'github', host: 'https://github.com', configured: true, enabled: true },
  )
  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?view=defaults')}`)
  await page.getByTestId('shared-agent-subtab-meta').click()
  await expect(page.getByTestId('coding-tool-picker')).toHaveCount(0)
  await chooseBoundConfiguration(page, 'team-codex')
  await expect(page.getByTestId('meta-config-root')).toHaveCount(0)
  await expect(page.getByTestId('meta-workspace-dir')).toHaveCount(0)
  await expect(page.getByTestId('agent-runtime-bindings').locator('a[href="/settings/credentials"]')).toHaveCount(0)
  await expect(page.getByTestId('git-credential-add')).toHaveCount(0)
  await page.getByTestId('shared-agent-save').click()
  await expect.poll(() => state.sharedWrites.length).toBe(1)
  expect(state.sharedWrites[0]).toMatchObject({
    acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'team-codex' },
    layout: expect.objectContaining({ configRoot: '/root/.codex' }),
  })
  expect(state.sharedWrites[0]).not.toHaveProperty('gitBindings')
  await page.reload()
  await page.getByTestId('shared-agent-subtab-meta').click()
  await expect(page.getByTestId('model-binding-configuration-select')).toContainText('Team Codex default')
  await captureRuntimeBindings(page, 'agent-default-model', testInfo)

  await page.goto('/agent-create-wizard.html')
  await page.locator('#wiz-name-input').fill('inherits-team-defaults')
  await page.getByRole('button', { name: /^下一步/ }).click()
  await expect(page.getByTestId('agent-inherit-model')).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByTestId('model-binding-inherited-summary')).toContainText('Team Codex default')
  await expect(page.getByTestId('model-binding-configuration-select')).toHaveCount(0)
  await page.getByRole('button', { name: /^下一步/ }).click()
  await expect(page.locator('.step-pane')).toContainText('Team Codex default')
  await expect(page.locator('.step-pane')).not.toContainText('GitHub team')
  await page.getByRole('button', { name: /创建并进入 Studio/ }).click()
  await expect(page.getByTestId('created-name')).toHaveText('inherits-team-defaults')
  expect(state.agentWrites).toHaveLength(1)
  expect(state.agentWrites[0]).toMatchObject({ inheritModel: true })
  for (const key of ['inheritGit', 'gitBindings']) expect(state.agentWrites[0]).not.toHaveProperty(key)
  expect(state.agentWrites[0]).not.toHaveProperty('modelBinding')
  expect(JSON.stringify(state.agentWrites[0])).not.toContain('vendor/raw/responses')
  expect(JSON.stringify(state.agentWrites[0])).not.toContain('gitlab-team')

  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?agent=inherits-team-defaults&studioTab=meta')}`)
  await expect(page.getByTestId('agent-inherit-default-switch')).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByTestId('agent-inherit-default')).toHaveCount(1)
  const inheritedCard = page.getByTestId('agent-inherit-default').getByTestId('model-binding-inherited-summary')
  await expect(inheritedCard).toContainText('Codex')
  await expect(inheritedCard).toContainText('工作区默认')
  await expect(inheritedCard).not.toContainText('Team Codex default')
  await expect(inheritedCard.locator('[title="Team Codex default"]')).toHaveCount(1)
  for (const id of ['agent-inherit-model', 'model-binding-configuration-select', 'meta-config-root', 'meta-workspace-dir', 'agent-git-credential-picker']) await expect(page.getByTestId(id)).toHaveCount(0)
  await page.setViewportSize({ width: 1440, height: 960 })
  const card = page.getByTestId('agent-inherit-default')
  const cardSize = () => card.evaluate(element => {
    const { width, height } = element.getBoundingClientRect()
    return { width, height }
  })
  const inheritedSize = await cardSize()
  expect(inheritedSize.height).toBe(120)
  await expect(inheritedCard.locator('[data-provider-logo="codex"]')).toBeVisible()
  await mkdir(testInfo.outputDir, { recursive: true })
  await page.screenshot({ path: testInfo.outputPath('agent-inherit-card-on-desktop.png'), fullPage: true, animations: 'disabled' })
  await page.getByTestId('agent-inherit-default-switch').click()
  await expect(page.getByTestId('agent-inherit-default-switch')).toHaveAttribute('aria-checked', 'false')
  await expect(card.getByTestId('agent-inherit-custom-summary')).toContainText('自定义配置')
  await expect(card.getByTestId('agent-inherit-custom-summary')).toContainText('仅用于当前 Agent')
  await expect(inheritedCard).toHaveCount(0)
  await expect(page.getByTestId('model-binding-configuration-select')).toBeVisible()
  for (const id of ['meta-config-root', 'meta-workspace-dir', 'agent-credential-bindings']) await expect(page.getByTestId(id)).toHaveCount(0)
  await expect(page.getByTestId('agent-runtime-bindings').locator('a[href="/settings/credentials"]')).toHaveCount(0)
  await expect.poll(cardSize).toEqual(inheritedSize)
  await page.screenshot({ path: testInfo.outputPath('agent-inherit-card-off-desktop.png'), fullPage: true, animations: 'disabled' })
  await page.getByTestId('agent-inherit-default-switch').click()
  await expect(page.getByTestId('agent-inherit-default-switch')).toHaveAttribute('aria-checked', 'true')
  await expect(card.getByTestId('agent-inherit-custom-summary')).toHaveCount(0)
  await expect(inheritedCard.locator('[data-provider-logo="codex"]')).toBeVisible()
  await expect(inheritedCard).toContainText('工作区默认')
  await expect.poll(cardSize).toEqual(inheritedSize)
  await captureRuntimeBindings(page, 'agent-inherit-model', testInfo)
})

test('Agent defaults distinguish the default configuration from the configurations allowed for switching', async ({ page }, testInfo) => {
  test.setTimeout(60_000)
  const primary = connection('responses-service', 'openai-responses', 'vendor/responses')
  const additional = connection('chat-service', 'openai-chat-completions', 'vendor/chat')
  const later = connection('later-service', 'openai-chat-completions', 'vendor/later')
  const state = await setup(page, [primary, additional, later])
  state.configurations.push(
    { id: 'team-codex', name: 'Team Codex default', backend: 'codex', binding: { kind: 'connection', connectionId: primary.id, modelId: primary.models[0]!.id }, state: 'active', revision: 1 },
    { id: 'team-opencode', name: 'Team OpenCode', backend: 'opencode', binding: { kind: 'connection', connectionId: additional.id, modelId: additional.models[0]!.id }, state: 'active', revision: 1 },
    { id: 'disabled-group', name: 'Disabled team model', backend: 'codex', binding: { kind: 'connection', connectionId: primary.id, modelId: primary.models[0]!.id }, state: 'disabled', revision: 1 },
  )
  state.agents.push({ name: 'Conversation', acpBackend: 'codex', inheritModel: true, files: [], mcp: [], env: {}, layout: {} })
  const openDefaults = async (theme = 'light', lang = 'zh-CN') => {
    await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?view=defaults')}&theme=${theme}&lang=${lang}`)
    await page.getByTestId('shared-agent-subtab-meta').click()
  }
  await page.setViewportSize({ width: 1440, height: 960 })
  await openDefaults()
  const scope = page.getByTestId('model-binding-scope')
  await expect(scope).toHaveAccessibleName('允许切换的配置范围')
  const useAll = page.getByTestId('model-binding-all-configurations')
  const useSelected = page.getByTestId('model-binding-scope-selected')
  await expect(useAll).toHaveRole('radio')
  await expect(useAll).toBeDisabled()
  await expect(useAll).toHaveAttribute('title', '先选择默认使用的模型配置')
  await expect(page.getByTestId('model-binding-no-default')).toHaveText('选择默认使用的模型配置后，可以添加其他配置，或使用系统中全部已启用配置。')
  await chooseBoundConfiguration(page, 'team-codex')
  await expect(page.getByTestId('default-model-reset')).toBeVisible()
  await expect(scope.getByRole('radio')).toHaveText(['全部已启用配置', '仅选定配置'])
  await expect(useAll).toHaveAccessibleName('全部已启用配置')
  await expect(useAll).toBeEnabled()
  await expect(useAll).toHaveAttribute('aria-checked', 'false')
  await expect(useSelected).toHaveAttribute('aria-checked', 'true')
  const startupDefault = page.getByTestId('model-binding-startup-default')
  const defaultSelect = startupDefault.locator('[data-test="app-select-trigger"]')
  await expect(defaultSelect).toHaveAccessibleName('默认使用的模型配置')
  await expect(startupDefault).toContainText('新会话默认使用此配置中的工具和模型。')
  await expect(page.getByTestId('model-binding-available')).toContainText('选择会话中可切换到的模型配置，可包含不同工具。')
  await expect(page.getByTestId('model-binding-default-row')).toContainText('Team Codex default')
  await expect(page.getByTestId('model-binding-default-row').getByTestId('model-binding-startup-tag')).toHaveText('默认使用')
  await expect(page.getByTestId('model-binding-remove-team-codex')).toHaveCount(0)
  const top = async () => ({ scope: (await scope.boundingBox())!.y, select: (await defaultSelect.boundingBox())!.y })
  const before = await top()
  await useAll.click()
  await expect(useAll).toHaveAttribute('aria-checked', 'true')
  await expect(useSelected).toHaveAttribute('aria-checked', 'false')
  expect(await top()).toEqual(before)
  const allGroups = page.getByTestId('model-binding-all-groups')
  await expect(allGroups).toContainText('使用全部已启用配置')
  await expect(allGroups).toContainText('包含系统中所有已启用的模型配置，可跨工具切换；之后新增的配置也会自动加入。')
  await expect(allGroups.locator('[data-icon="layers"]')).toBeVisible()
  await expect(allGroups.locator('[data-provider-logo]')).toHaveCount(0)
  await expect(allGroups.getByTestId('model-binding-inherited-groups')).toHaveCount(0)
  await expect(allGroups).not.toContainText('Team Codex default')
  await expect(allGroups).not.toContainText('Team OpenCode')
  await expect(allGroups).not.toContainText('Disabled team model')
  await expect(defaultSelect).toBeVisible()
  await expect(startupDefault.locator('[data-provider-logo="codex"]')).toBeVisible()
  await expect(page.getByTestId('model-binding-configuration-select')).toContainText('Team Codex default')
  await expect(page.getByTestId('model-binding-groups')).toHaveCount(0)
  await expect(page.getByTestId('model-binding-add-select')).toHaveCount(0)
  await page.getByTestId('shared-agent-save').click()
  await expect.poll(() => state.sharedWrites.length).toBe(1)
  expect(state.sharedWrites[0]).toMatchObject({
    acpBackend: 'codex',
    modelBinding: { kind: 'configuration', configurationId: 'team-codex', allConfigurations: true },
  })
  expect(state.sharedWrites[0]!.modelBinding).not.toHaveProperty('configurationIds')

  await page.reload()
  await page.getByTestId('shared-agent-subtab-meta').click()
  await expect(useAll).toHaveAttribute('aria-checked', 'true')
  await expect(allGroups.locator('[data-icon="layers"]')).toBeVisible()
  await expect(allGroups.locator('[data-provider-logo]')).toHaveCount(0)
  await expect(allGroups.getByTestId('model-binding-inherited-groups')).toHaveCount(0)
  await expect(allGroups).not.toContainText('Team Codex default')
  await expect(allGroups).not.toContainText('Team OpenCode')
  await expect(defaultSelect).toBeVisible()
  await expect(page.getByTestId('model-binding-configuration-select')).toContainText('Team Codex default')
  const editor = page.getByTestId('model-binding-editor')
  for (const lang of ['zh-CN', 'en']) {
    for (const theme of ['light', 'dark']) {
      await openDefaults(theme, lang)
      await expect(scope.getByRole('radio')).toHaveText(lang === 'en' ? ['All active configurations', 'Selected configurations'] : ['全部已启用配置', '仅选定配置'])
      for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 960 })
        await scope.scrollIntoViewIfNeeded()
        for (const target of [scope, useAll, useSelected, defaultSelect, allGroups, editor]) {
          await expect(target).toBeVisible()
          const box = (await target.boundingBox())!
          expect(box.x).toBeGreaterThanOrEqual(0)
          expect(box.x + box.width).toBeLessThanOrEqual(width)
        }
        for (const option of [useAll, useSelected]) expect(await option.evaluate(element => element.scrollWidth <= element.clientWidth && element.scrollHeight <= element.clientHeight)).toBe(true)
        expect((await scope.boundingBox())!.height).toBeLessThanOrEqual(width === 390 ? 44 : 30)
        if (width === 390) {
          const segment = (await scope.boundingBox())!
          const select = (await defaultSelect.boundingBox())!
          expect(Math.abs(segment.width - select.width)).toBeLessThanOrEqual(1)
        }
        await page.screenshot({ path: testInfo.outputPath(`agent-all-model-configurations-${lang}-${theme}-${width}.png`), fullPage: true, animations: 'disabled' })
      }
    }
  }
  await page.setViewportSize({ width: 1440, height: 960 })

  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?agent=Conversation&studioTab=meta')}`)
  const inherited = page.getByTestId('agent-inherit-default').getByTestId('model-binding-inherited-summary')
  await expect(inherited.getByTestId('model-binding-all-summary')).toHaveText('使用全部已启用配置')
  await expect(inherited.locator('[data-icon="layers"]')).toBeVisible()
  await expect(inherited.locator('[data-provider-logo]')).toHaveCount(0)
  await expect(inherited).toContainText('工作区默认 · 默认使用的模型配置：Team Codex default')

  // A group created after the defaults were saved must be inherited too.
  state.configurations.push({ id: 'team-later', name: 'Team later model', backend: 'deepseek_harness', binding: { kind: 'connection', connectionId: later.id, modelId: later.models[0]!.id }, state: 'active', revision: 1 })
  await page.goto('/installation-config.html?view=/dashboard')
  const trigger = page.getByTestId('conversation-model-select-trigger')
  await trigger.click()
  const option = (id: string, modelId: string) => page.getByTestId(`conversation-model-option-@group:${JSON.stringify([id, modelId])}`)
  await expect(option('team-codex', primary.models[0]!.id)).toBeEnabled()
  await expect(option('team-opencode', additional.models[0]!.id)).toBeEnabled()
  await expect(option('team-later', later.models[0]!.id)).toBeEnabled()
  await expect(option('disabled-group', primary.models[0]!.id)).toHaveCount(0)
  await option('team-later', later.models[0]!.id).click()
  await expect(trigger).toContainText(later.models[0]!.name)
  await expect(trigger).not.toContainText('Team later model')

  await openDefaults()
  const beforeSelected = await top()
  await useSelected.click()
  await expect(useAll).toHaveAttribute('aria-checked', 'false')
  await expect(useSelected).toHaveAttribute('aria-checked', 'true')
  expect(await top()).toEqual(beforeSelected)
  await expect(allGroups).toHaveCount(0)
  await expect(defaultSelect).toBeVisible()
  await expect(page.getByTestId('model-binding-groups')).toContainText('Team Codex default')
  await expect(page.getByTestId('model-binding-add-select')).toBeVisible()
  await expect(page.getByTestId('model-binding-add-select')).toContainText('添加模型配置')
  await page.screenshot({ path: testInfo.outputPath('agent-selected-model-groups-1440.png'), fullPage: true, animations: 'disabled' })
  await page.getByTestId('shared-agent-save').click()
  await expect.poll(() => state.sharedWrites.length).toBe(2)
  expect(state.sharedWrites[1]!.modelBinding).toEqual({ kind: 'configuration', configurationId: 'team-codex' })
  await page.goto('/installation-config.html?view=/dashboard')
  await trigger.click()
  await expect(page.getByTestId(`conversation-model-option-${primary.models[0]!.id}`)).toBeEnabled()
  await expect(page.getByTestId('conversation-model-select-panel').getByRole('option')).toHaveCount(1)
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText('Team OpenCode')
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText('Team later model')
})

test('API accounts offer the provider model catalog and persist only the chosen primary and auxiliary models', async ({ page }, testInfo) => {
  const saved = connection('tokenhub-account', 'openai-chat-completions', 'saved/manual-model')
  const primary = { id: 'gpt-5.5', name: 'TokenHub GPT 5.5', source: 'discovered', capabilities: { vision: true, reasoning: true }, input: ['text', 'image'], contextWindow: 256000, reasoningEfforts: ['low', 'high'] }
  const auxiliary = { id: 'kimi-k3.1-pro', name: 'TokenHub Kimi', source: 'discovered' }
  const unused = { id: 'glm-5.1', name: 'TokenHub GLM', source: 'discovered' }
  const unusedHunyuan = { id: 'hy3-pro', name: 'TokenHub HY', source: 'discovered' }
  const state = await setup(page, [saved])
  state.modelCatalogs[saved.id] = { models: [primary, auxiliary, unused, unusedHunyuan] }
  await page.route(`**/api/installation/model-connections/${saved.id}/models`, route => route.fulfill({
    status: 502,
    json: { code: 'model_discovery_failed', message: 'The models for this connection could not be loaded.' },
  }), { times: 1 })
  await openCredentials(page)
  await page.getByTestId('credentials-tab-models').click()
  await addModelConfiguration(page)
  await page.getByTestId('model-configuration-name').fill('Team provider model')
  await page.getByTestId('model-configuration-backend-opencode').click()
  await page.getByTestId('model-configuration-next').click()
  await chooseCredential(page, `connection:${saved.id}`)
  expect(state.modelCatalogReads).toHaveLength(0)
  await page.getByTestId('model-configuration-next').click()
  await expect(page.getByTestId('model-configuration-model-catalog')).toContainText('暂时无法读取模型')
  await page.getByTestId('model-configuration-refresh-models').click()
  await expect.poll(() => state.modelCatalogReads).toEqual([saved.id])
  const field = page.getByTestId('model-configuration-model-id')
  await expect(field.locator('[data-test="app-select-trigger"]')).not.toContainText(primary.name)
  await field.locator('[data-test="app-select-trigger"]').click()
  let panel = page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])')
  await panel.locator('[data-test="app-select-search"]').fill('TokenHub')
  await expect(panel.locator(`[data-test="app-select-option-${primary.id}"]`)).toContainText(primary.id)
  for (const [id, vendor] of [[primary.id, 'openai'], [auxiliary.id, 'kimi'], [unused.id, 'zhipu'], [unusedHunyuan.id, 'hunyuan']]) {
    const image = panel.locator(`[data-test="app-select-option-${id}"] [data-vendor-mark="${vendor}"] img`)
    await expect(image).toBeVisible()
    await expect.poll(() => image.evaluate((node) => (node as HTMLImageElement).naturalWidth)).toBeGreaterThan(0)
  }
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('api-account-discovered-models.png'), fullPage: true, animations: 'disabled' })
  await panel.locator('[data-test="app-select-search"]').press('Enter')
  await expect(field.locator('[data-test="app-select-trigger"]')).toContainText(primary.name)
  await expect(field.locator('[data-test="app-select-trigger"] [data-vendor-mark="openai"] img')).toBeVisible()
  await page.getByTestId('model-configuration-add-model').click()
  await page.getByTestId('model-configuration-aux-select-0').locator('[data-test="app-select-trigger"]').click()
  panel = page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])')
  await panel.locator('[data-test="app-select-search"]').fill(auxiliary.name)
  await panel.locator('[data-test="app-select-search"]').press('Enter')
  await expect(page.getByTestId('model-configuration-aux-select-0')).toContainText(auxiliary.name)
  await expect(page.getByTestId('model-configuration-aux-select-0').locator('[data-test="app-select-trigger"] [data-vendor-mark="kimi"] img')).toBeVisible()
  expect(state.connectionWrites).toHaveLength(0)
  await page.getByTestId('model-configuration-save').click()
  await expect(page.getByTestId('model-configuration-configured-model')).toContainText('Team provider model')
  expect(state.configurationWrites).toEqual([expect.objectContaining({ backend: 'opencode', binding: { kind: 'connection', connectionId: saved.id, modelId: primary.id, auxiliaryModelIds: [auxiliary.id] } })])
  expect(state.connectionWrites).toEqual([expect.objectContaining({ models: [...saved.models, primary, auxiliary] })])
  expect(state.rows[0]!.models.some((model) => model.id === unused.id)).toBe(false)
  expect(state.rows[0]!.models.some((model) => model.id === unusedHunyuan.id)).toBe(false)
  expect(state.keyWrites).toHaveLength(0)
})

for (const backend of ['codebuddy', 'opencode', 'deepseek_harness']) {
  test(`${backend} saves image input for an existing API model and preserves explicit text-only input`, async ({ page }, testInfo) => {
    const protocol = 'openai-chat-completions'
    const saved = {
      ...connection('shared-vision-account', protocol, 'kimi-k3.1-pro'),
      auth: { scheme: 'bearer' },
      models: [{ id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro', source: 'discovered', capabilities: {} }],
    }
    const state = await setup(page, [saved])
    state.configurations.push({ id: 'vision-group', name: 'Image model', backend, binding: { kind: 'connection', connectionId: saved.id, modelId: saved.models[0]!.id }, state: 'active', revision: 1 })
    if (backend === 'deepseek_harness') await page.setViewportSize({ width: 390, height: 844 })
    await openCredentials(page)
    await page.getByTestId('credentials-tab-models').click()
    const edit = async () => {
      await page.getByTestId('model-configuration-vision-group').getByRole('button', { name: /编辑/ }).click()
      await page.getByTestId('model-configuration-next').click()
      await page.getByTestId('model-configuration-next').click()
    }
    const selectInput = async (mode: string) => {
      await page.getByTestId('model-configuration-image-input').locator('[data-test="app-select-trigger"]').click()
      await page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])').locator(`[data-test="app-select-option-${mode}"]`).click()
    }
    await edit()
    const input = page.getByTestId('model-configuration-image-input')
    await expect(input).toContainText('未声明')
    await selectInput('image')
    await expect(input).toContainText('文字和图片')
    await expect(page.getByRole('dialog')).toContainText('同一 API 账号')
    expect(state.connectionWrites).toHaveLength(0)
    if (backend === 'deepseek_harness') {
      await settleVisualTransitions(page)
      await page.screenshot({ path: testInfo.outputPath('image-input-mobile-light.png'), fullPage: true, animations: 'disabled' })
    }
    await page.getByTestId('model-configuration-save').click()
    await expect(input).toHaveCount(0)
    expect(state.connectionWrites).toHaveLength(1)
    expect(state.rows[0]!.models).toEqual([expect.objectContaining({ id: saved.models[0]!.id, input: ['text', 'image'], capabilities: { vision: true } })])

    await edit()
    await expect(input).toContainText('文字和图片')
    await selectInput('text')
    await page.getByTestId('model-configuration-save').click()
    await expect(input).toHaveCount(0)
    expect(state.connectionWrites).toHaveLength(2)
    expect(state.rows[0]!.models).toEqual([expect.objectContaining({ input: ['text'], capabilities: { vision: false } })])

    state.modelCatalogs[saved.id] = { models: [{ ...saved.models[0], input: ['text', 'image'], capabilities: { vision: true } }] }
    await edit()
    await expect(input).toContainText('仅文字')
    await page.getByTestId('model-configuration-refresh-models').click()
    await expect(input).toContainText('仅文字')
    await page.getByTestId('model-configuration-save').click()
    await expect(input).toHaveCount(0)
    expect(state.connectionWrites).toHaveLength(2)
    expect(state.rows[0]!.models).toEqual([expect.objectContaining({ input: ['text'], capabilities: { vision: false } })])
  })
}

for (const backend of ['claude_code', 'codex']) {
  test(`${backend} keeps native image handling for API models`, async ({ page }) => {
    const saved = { ...connection('native-image-account', backend === 'claude_code' ? 'anthropic-messages' : 'openai-responses', 'kimi-k3.1-pro'), auth: { scheme: backend === 'claude_code' ? 'x-api-key' : 'bearer' } }
    const state = await setup(page, [saved])
    await openCredentials(page)
    await page.getByTestId('credentials-tab-models').click()
    await addModelConfiguration(page)
    await page.getByTestId('model-configuration-name').fill('Native image model')
    await page.getByTestId(`model-configuration-backend-${backend}`).click()
    await page.getByTestId('model-configuration-next').click()
    await chooseCredential(page, `connection:${saved.id}`)
    await page.getByTestId('model-configuration-next').click()
    await page.getByTestId('model-configuration-model-id').locator('[data-test="app-select-trigger"]').click()
    await page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])').locator('[data-test="app-select-option-kimi-k3.1-pro"]').click()
    await expect(page.getByTestId('model-configuration-image-input')).toHaveCount(0)
    await page.getByTestId('model-configuration-save').click()
    await expect(page.getByTestId('model-configuration-configured-model')).toContainText('Native image model')
    expect(state.connectionWrites).toHaveLength(0)
    expect(state.configurationWrites).toEqual([expect.objectContaining({ backend, binding: { kind: 'connection', connectionId: saved.id, modelId: 'kimi-k3.1-pro' } })])
  })
}

for (const backend of ['opencode', 'deepseek_harness']) {
  test(`${backend} saves its official authorization and binds an Agent without an API connection`, async ({ page }) => {
    const state = await setup(page)
    await openCredentials(page)
    await page.getByTestId('installation-credential-create').click()
    await page.getByTestId('installation-add-credential').click()
    await page.getByTestId(`credential-kind-${backend}`).click()
    await page.getByTestId('installation-credential-create-next').click()
    await expect(page.getByTestId('model-credential-issuer')).toHaveCount(0)
    await expect(page.getByTestId('model-credential-create-connection')).toHaveCount(0)
    await expect(page.getByTestId('model-credential-connection-base-url')).toHaveCount(0)
    await expect(page.getByTestId('installation-credential-create-value')).toHaveAttribute('type', 'password')
    await page.getByTestId('installation-credential-create-alias').fill(`Team ${backend} official account`)
    await page.getByTestId('installation-credential-create-value').fill('test-official-tool-key')
    await page.getByTestId('installation-credential-review-next').click()
    await expect(page.getByRole('dialog')).not.toContainText('test-official-tool-key')
    await page.getByTestId('installation-credential-create-submit').click()
    await expect(page.getByTestId('credentials-tab-credentials')).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByTestId('model-configuration-form')).toHaveCount(0)
    const saved = page.getByTestId('installation-credential-section-coding').getByTestId('installation-credential-row').filter({ hasText: `Team ${backend} official account` })
    await expect(saved).toBeVisible()
    await expect(page.getByTestId('installation-credential-section-api')).not.toContainText(`Team ${backend} official account`)
    expect(state.keyWrites).toEqual([{ type: 'ai', purpose: 'tool_auth', toolId: backend, provider: backend, secretKind: 'api_key', envKey: backend === 'opencode' ? 'GRASP_OPENCODE_API_KEY' : 'GRASP_DEEPSEEK_API_KEY', name: `Team ${backend} official account`, value: 'test-official-tool-key' }])
    expect(state.connectionWrites).toHaveLength(0)

    await page.getByTestId('credentials-tab-models').click()
    await addModelConfiguration(page)
    await page.getByTestId('model-configuration-name').fill(`Team ${backend} model`)
    await page.getByTestId(`model-configuration-backend-${backend}`).click()
    await page.getByTestId('model-configuration-next').click()
    await chooseCredential(page, 'platform:new-key')
    await page.getByTestId('model-configuration-next').click()
    await page.getByTestId('model-configuration-save').click()
    await expect(page.getByTestId('model-configuration-configured-model')).toContainText(`Team ${backend} model`)
    expect(state.configurationWrites).toEqual([expect.objectContaining({ backend, binding: { kind: 'platform', credentialId: 'new-key' } })])

    await page.goto('/agent-create-wizard.html')
    await page.locator('#wiz-name-input').fill(`${backend}-bound-agent`)
    await page.getByRole('button', { name: /^下一步/ }).click()
    await expect(page.getByTestId('coding-tool-picker')).toHaveCount(0)
    await chooseBoundConfiguration(page, 'configured-model')
    await page.getByRole('button', { name: /^下一步/ }).click()
    await page.getByRole('button', { name: /创建并进入 Studio/ }).click()
    await expect.poll(() => state.agentWrites.length).toBe(1)
    expect(state.agentWrites[0]).toMatchObject({ acpBackend: backend, modelBinding: { kind: 'configuration', configurationId: 'configured-model' } })
    expect(state.keyWrites).toHaveLength(1)
    expect(state.connectionWrites).toHaveLength(0)
    expect(state.configurationWrites).toHaveLength(1)
  })
}

test('model wizard preserves selections on Back and handles an incompatible tool in a narrow viewport', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 844 })
  const state = await setup(page, [connection('chat-service', 'openai-chat-completions', 'vendor/raw/chat')])
  await openCredentials(page)
  await page.getByTestId('credentials-tab-models').click()
  await addModelConfiguration(page)
  await page.getByTestId('model-configuration-name').fill('Narrow OpenCode model')
  const tool = page.getByTestId('model-configuration-backend-opencode')
  await expect(tool).toHaveRole('radio')
  await tool.click()
  await expect(tool).toHaveAttribute('aria-checked', 'true')
  await page.getByTestId('model-configuration-next').click()
  await chooseCredential(page, 'connection:chat-service')
  await page.getByTestId('model-configuration-next').click()
  const model = page.getByTestId('model-configuration-model-id').locator('[data-test="app-select-trigger"]')
  await model.click()
  const popup = page.locator('[data-test="app-select-panel"]:not([aria-hidden="true"])')
  const search = popup.locator('[data-test="app-select-search"]')
  await search.fill('vendor/raw/chat')
  const popupBox = await popup.boundingBox()
  expect(popupBox).not.toBeNull()
  expect(popupBox!.x).toBeGreaterThanOrEqual(0)
  expect(popupBox!.x + popupBox!.width).toBeLessThanOrEqual(320)
  await search.press('Enter')
  await expect(model).toContainText('vendor/raw/chat')
  await page.getByTestId('model-configuration-back').click()
  await chooseCredential(page, 'connection:chat-service')
  await page.getByTestId('model-configuration-next').click()
  await expect(model).toContainText('vendor/raw/chat')
  await page.getByTestId('model-configuration-back').click()
  await page.getByTestId('model-configuration-back').click()
  await page.getByTestId('model-configuration-backend-codex').click()
  await page.getByTestId('model-configuration-next').click()
  await expect(page.getByTestId('model-configuration-credentials-empty')).toBeVisible()
  await expect(page.getByTestId('model-configuration-next')).toBeDisabled()
  await page.getByTestId('model-configuration-add-credential').click()
  await expect(page.getByTestId('credentials-tab-models')).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByTestId('installation-credential-create-form')).toHaveAttribute('data-credential-step', '1')
  await expect(page.getByTestId('model-configuration-form')).toHaveCount(0)
  await page.getByRole('dialog').locator('button[aria-label="关闭"]').click()
  await expect(page.getByTestId('model-configuration-form')).toHaveAttribute('data-step', '2')
  await page.getByTestId('model-configuration-back').click()
  await expect(page.getByTestId('model-configuration-name')).toHaveValue('Narrow OpenCode model')
  await expect(page.getByTestId('model-configuration-backend-codex')).toHaveAttribute('aria-checked', 'true')
  expect(state.configurationWrites).toHaveLength(0)
  expect(state.connectionWrites).toHaveLength(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
})

for (const backend of ['cursor', 'opencode', 'deepseek_harness']) {
  test(`model wizard can cancel and create a missing ${backend} credential without losing its draft`, async ({ page }) => {
    const state = await setup(page)
    await openCredentials(page)
    await page.getByTestId('credentials-tab-models').click()
    await addModelConfiguration(page)
    await page.getByTestId('model-configuration-name').fill(`Keep ${backend} draft`)
    await page.getByTestId(`model-configuration-backend-${backend}`).click()
    await page.getByTestId('model-configuration-next').click()
    await expect(page.getByTestId('model-configuration-credentials-empty')).toBeVisible()
    await page.getByTestId('model-configuration-add-credential').click()
    await expect(page.getByTestId('credentials-tab-models')).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByTestId('installation-credential-create-form')).toHaveAttribute('data-credential-step', '2')
    await page.getByRole('dialog').locator('button[aria-label="关闭"]').click()
    await expect(page.getByTestId('model-configuration-form')).toHaveAttribute('data-step', '2')
    await page.getByTestId('model-configuration-add-credential').click()
    await page.getByTestId('installation-credential-create-alias').fill(`New ${backend} credential`)
    await expect(page.getByTestId('model-credential-issuer')).toHaveCount(0)
    await expect(page.getByTestId('model-credential-connection-base-url')).toHaveCount(0)
    await page.getByTestId('installation-credential-create-value').fill('test-new-compatible-key')
    await page.getByTestId('installation-credential-review-next').click()
    await page.getByTestId('installation-credential-create-submit').click()
    await expect(page.getByTestId('model-configuration-form')).toHaveAttribute('data-step', '2')
    await expect(page.getByTestId('model-configuration-credential-choice').locator('[data-test="app-select-trigger"]')).toContainText(`New ${backend} credential`)
    await page.getByTestId('model-configuration-back').click()
    await expect(page.getByTestId('model-configuration-name')).toHaveValue(`Keep ${backend} draft`)
    await expect(page.getByTestId(`model-configuration-backend-${backend}`)).toHaveAttribute('aria-checked', 'true')
    await page.getByTestId('model-configuration-next').click()
    await page.getByTestId('model-configuration-next').click()
    await page.getByTestId('model-configuration-save').click()
    await expect(page.getByTestId('model-configuration-configured-model')).toContainText(`Keep ${backend} draft`)
    expect(state.keyWrites).toHaveLength(1)
    expect(state.keyWrites[0]).toMatchObject({ purpose: 'tool_auth', toolId: backend, provider: backend, secretKind: 'api_key' })
    expect(state.connectionWrites).toHaveLength(0)
    expect(state.configurationWrites[0]).toMatchObject({ backend, binding: { kind: 'platform', credentialId: 'new-key' } })
  })
}


test('Conversation Fast mode keeps the icons steady and persists independently of reasoning effort', async ({ page }, testInfo) => {
  const state = await setup(page)
  const modelId = 'gpt-6.2-sol'
  const efforts = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra']
  state.credentials.push({ id: 'codex-login', name: 'Codex login', purpose: 'tool_auth', toolId: 'codex', provider: 'codex', secretKind: 'login_file', configured: true, enabled: true })
  state.configurations.push({ id: 'codex-fast', name: 'Codex', backend: 'codex', binding: { kind: 'platform', credentialId: 'codex-login', modelId, auxiliaryModelIds: ['gpt-6.2-astra'] }, state: 'active', revision: 1 })
  state.agents.push({ name: 'Conversation', acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'codex-fast' }, files: [], mcp: [], env: {}, layout: {} })
  await routeApi(page, '**/api/acp-backends/codex/models', route => route.fulfill({ json: { models: [
    { id: modelId, name: 'GPT-6.2 Sol', vendor: 'openai', efforts, serviceTiers: ['fast'] },
    { id: 'gpt-6.2-astra', name: 'GPT-6.2 Astra', vendor: 'openai', efforts, serviceTiers: ['fast'] },
  ] } }))
  const session = { id: 'conversation-fast', title: 'Fast task', agentName: 'Conversation', userId: 'preview', status: 'running', createdAt: '', updatedAt: '', restarts: 0, busy: false, waiting: 0, repos: [], backend: 'codex', currentModelId: modelId, currentConfigurationId: 'codex-fast', reasoningEffort: '', reasoningEfforts: efforts, serviceTier: '', serviceTiers: ['fast'] }
  const writes: Record<string, unknown>[] = []
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/env')) return route.fulfill({ json: [] })
    if (path.endsWith('/model')) {
      const body = route.request().postDataJSON()
      writes.push(body)
      if (Object.hasOwn(body, 'serviceTier')) session.serviceTier = typeof body.serviceTier === 'string' ? body.serviceTier : ''
      if (Object.hasOwn(body, 'reasoningEffort')) session.reasoningEffort = String(body.reasoningEffort)
    }
    return route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/installation-config.html?view=/conversations/conversation-fast')
  const trigger = page.getByTestId('conversation-model-select-trigger')
  await trigger.click()
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-fast-menu-desktop.png'), animations: 'disabled' })
  const entryIcon = page.getByTestId('conversation-effort-open').locator('[data-icon="priority-bolt"]')
  expect((await entryIcon.boundingBox())!.width).toBeGreaterThanOrEqual(24)
  await page.getByTestId('conversation-effort-open').click()
  await settleVisualTransitions(page)
  const slider = page.getByTestId('conversation-effort-slider')
  const reset = page.getByTestId('conversation-effort-reset')
  await expect(slider).toHaveValue('4')
  await expect(reset).toBeDisabled()
  const fast = page.getByTestId('conversation-fast-toggle')
  async function expectClearFastButton() {
    await expect(fast).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
    await expect(fast).toHaveCSS('border-width', '0px')
  }
  expect((await fast.boundingBox())!.width).toBeGreaterThanOrEqual(36)
  const icon = fast.locator('svg')
  const outline = icon.locator('path').first()
  const fill = icon.locator('.conversation-effort-bolt-fill')
  const charge = icon.locator('.conversation-effort-bolt-charge')
  async function expectMonochromeSweep() {
    const ink = await outline.evaluate(path => getComputedStyle(path).stroke)
    await expect(charge).toHaveCSS('fill', ink)
    await expect(charge).toHaveCSS('stroke', ink)
  }
  const hiddenFill = 'inset(0px 0px 156%) fill-box'
  const boltAtRest = await icon.boundingBox()
  expect(boltAtRest).toMatchObject({ width: 15, height: 15 })
  await expect(outline).toHaveCSS('fill', 'none')
  await expect(fill).toHaveCSS('clip-path', hiddenFill)
  await expect(icon).toHaveCSS('color', 'rgb(141, 142, 143)')
  await expectMonochromeSweep()
  function watchTransitions(glyph: Locator) {
    return glyph.evaluateHandle(element => {
      const properties = new Set<string>()
      element.addEventListener('transitionrun', event => properties.add((event as TransitionEvent).propertyName))
      return properties
    })
  }
  function sampleTransition(glyph: Locator, property: string) {
    return glyph.evaluateHandle((element, property) => {
      const samples: string[] = []
      element.addEventListener('transitionrun', () => {
        const motion = element.getAnimations().find(a => a instanceof CSSTransition && a.transitionProperty === property)
        if (!motion?.effect) return
        const elapsed = motion.currentTime
        const duration = Number(motion.effect.getComputedTiming().duration)
        for (const fraction of [0, .25, .5, .75, 1]) {
          motion.currentTime = duration * fraction
          samples.push(getComputedStyle(element).getPropertyValue(property))
        }
        motion.currentTime = elapsed
      }, { once: true })
      return samples
    }, property)
  }
  async function pressStationaryGlyph(glyph: Locator, restingBox: Awaited<ReturnType<Locator['boundingBox']>>) {
    await settleVisualTransitions(page)
    expect(await glyph.boundingBox()).toEqual(restingBox)
    const hoverOpacity = await glyph.evaluate(el => Number(getComputedStyle(el).opacity))
    await page.mouse.down()
    await settleVisualTransitions(page)
    expect(await glyph.boundingBox()).toEqual(restingBox)
    expect(await glyph.evaluate(el => Number(getComputedStyle(el).opacity))).toBeLessThan(hoverOpacity)
    await page.mouse.up()
  }
  const boltTransitions = await watchTransitions(icon)
  await expectClearFastButton()
  await fast.hover()
  await expect.poll(() => boltTransitions.evaluate(properties => properties.has('color'))).toBe(true)
  await expectClearFastButton()
  await expect(page.getByRole('tooltip')).toContainText('响应更快，用量更多')
  const chargeFrames = await sampleTransition(charge, 'clip-path')
  await pressStationaryGlyph(icon, boltAtRest)
  await expect.poll(() => writes.at(-1)).toEqual({ serviceTier: 'fast' })
  await expect(fast).toHaveAttribute('aria-pressed', 'true')
  await expect(fill).toHaveCSS('clip-path', 'inset(0px) fill-box')
  expect(await boltTransitions.evaluate(properties => properties.has('clip-path'))).toBe(true)
  const chargeVisible = await chargeFrames.evaluate(frames => frames.map(clip => {
    const [top = 0, , bottom = top] = clip.match(/[-.\d]+(?=%)/g)!.map(Number)
    return top < 100 && bottom < 100 && top + bottom < 100
  }))
  expect(chargeVisible[0]).toBe(false)
  expect(chargeVisible[2]).toBe(true)
  expect(chargeVisible[4]).toBe(false)
  expect(await icon.boundingBox()).toEqual(boltAtRest)
  await expectClearFastButton()
  await page.mouse.move(0, 0)
  await expect(fill).toHaveCSS('fill', 'rgb(0, 0, 0)')
  await expectClearFastButton()
  await expect(slider).toHaveValue('4')
  await slider.press('Home')
  await expect.poll(() => writes.at(-1)).toEqual({ reasoningEffort: 'low' })
  const restoreIcon = reset.locator('.conversation-effort-reset-icon')
  const arrow = restoreIcon.locator('.motion-target')
  const restoreAtRest = await restoreIcon.boundingBox()
  expect(restoreAtRest).toMatchObject({ width: 14, height: 14 })
  await expect(arrow).toHaveCSS('transform-origin', '12px 12px')
  const rotationFrames = await sampleTransition(arrow, 'transform')
  await reset.hover()
  await pressStationaryGlyph(restoreIcon, restoreAtRest)
  await expect.poll(() => rotationFrames.evaluate(frames => frames.length)).toBe(5)
  const rotations = await rotationFrames.evaluate(frames => frames.map(frame => {
    const matrix = new DOMMatrix(frame === 'none' ? undefined : frame)
    return { cosine: matrix.a, sine: matrix.b, x: matrix.e, y: matrix.f }
  }))
  expect(rotations[0]!.cosine).toBeCloseTo(1)
  expect(rotations[1]!.sine).toBeGreaterThan(0)
  expect(rotations[2]!.cosine).toBeLessThan(0)
  expect(rotations[3]!.sine).toBeLessThan(0)
  expect(rotations[4]!.cosine).toBeCloseTo(1)
  expect(rotations.every(frame => frame.x === 0 && frame.y === 0)).toBe(true)
  expect(await restoreIcon.boundingBox()).toEqual(restoreAtRest)
  await expect.poll(() => writes.at(-1)).toEqual({ reasoningEffort: 'max' })
  await expect(slider).toHaveValue('4')
  await expect(fast).toHaveAttribute('aria-pressed', 'true')
  await slider.press('End')
  await expect.poll(() => writes.at(-1)).toEqual({ reasoningEffort: 'ultra' })
  await expect(fast).toHaveAttribute('aria-pressed', 'true')
  await fast.hover()
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-fast-effort-desktop.png'), animations: 'disabled' })
  await page.keyboard.press('Escape')
  await page.getByTestId('shell-theme-toggle').click()
  await trigger.click()
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-fast-menu-desktop-dark.png'), animations: 'disabled' })
  await page.getByTestId('conversation-effort-open').click()
  await fast.hover()
  await settleVisualTransitions(page)
  await expectMonochromeSweep()
  await page.screenshot({ path: testInfo.outputPath('conversation-fast-effort-desktop-dark.png'), animations: 'disabled' })
  await page.reload()
  await expect(page.getByTestId('conversation-model-fast-label')).toHaveText('Fast')
  await trigger.click()
  await page.getByTestId('conversation-effort-open').click()
  await expect(fast).toHaveAttribute('aria-pressed', 'true')
  await expect(slider).toHaveValue('5')
  await page.setViewportSize({ width: 390, height: 844 })
  await settleVisualTransitions(page)
  const panel = await page.getByTestId('conversation-model-select-panel').boundingBox()
  expect(panel!.x).toBeGreaterThanOrEqual(0)
  expect(panel!.x + panel!.width).toBeLessThanOrEqual(390)
  await page.screenshot({ path: testInfo.outputPath('conversation-fast-effort-mobile.png'), animations: 'disabled' })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await fast.hover()
  await expect(icon).toHaveCSS('transition-duration', '0s')
  await expect(icon).toHaveCSS('transform', 'none')
  await fast.click()
  await expect.poll(() => writes.at(-1)).toEqual({ serviceTier: '' })
  await expect(fill).toHaveCSS('clip-path', hiddenFill)
  await expect(fill).toHaveCSS('transition-duration', '0s')
  await expect(charge).toBeHidden()
  await expect(slider).toHaveValue('5')
  await reset.hover()
  await expect(arrow).toHaveCSS('transition-duration', '0s')
  await expect(restoreIcon).toHaveCSS('transition-duration', '0s')
  await expect(restoreIcon).toHaveCSS('transform', 'none')
  await reset.press('Enter')
  await expect.poll(() => writes.at(-1)).toEqual({ reasoningEffort: 'max' })
  await expect(slider).toHaveValue('4')
  await expect(arrow).toHaveCSS('transform', 'none')
  await expect(reset).toBeDisabled()
  await expect(fast).toHaveAttribute('aria-pressed', 'false')
  expect(writes.every(body => !Object.hasOwn(body, 'modelId'))).toBe(true)
})

test('Conversation uses real model names and sends exact model IDs and advertised effort values', async ({ page }, testInfo) => {
  const primary = 'kimi-k3.1-pro'
  const auxiliary = 'kimi-k2.5'
  const service = {
    ...connection('kimi-service', 'openai-chat-completions', primary),
    models: [{ id: primary, name: 'Kimi upstream model', source: 'manual', reasoningEfforts: ['low', 'high'] }, { id: auxiliary, name: 'Kimi 2.5', source: 'manual' }],
  }
  const state = await setup(page, [service])
  state.configurations.push({ id: 'kimi-config', name: 'TokenHub', backend: 'deepseek_harness', binding: { kind: 'connection', connectionId: service.id, modelId: primary, auxiliaryModelIds: [auxiliary] }, state: 'active', revision: 1 })
  state.agents.push({ name: 'Conversation', acpBackend: 'deepseek_harness', modelBinding: { kind: 'configuration', configurationId: 'kimi-config' }, files: [], mcp: [], env: {}, layout: {} })
  const session = { id: 'conversation-named-model', title: 'A Conversation task', agentName: 'Conversation', userId: 'preview', status: 'running', createdAt: '2026-10-26T00:00:00Z', updatedAt: '2026-10-26T00:00:00Z', restarts: 0, busy: false, waiting: 0, repos: [], initialModelId: '', currentModelId: '', reasoningEffort: '', reasoningEfforts: ['low', 'high'] }
  let createBody: Record<string, unknown> | undefined
  const modelWrites: Record<string, unknown>[] = []
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/conversations**', async route => {
    const pathname = new URL(route.request().url()).pathname
    if (pathname === '/api/conversations') {
      if (route.request().method() === 'POST') {
        createBody = route.request().postDataJSON()
        session.initialModelId = String(createBody?.initialModelId || '')
        session.currentModelId = session.initialModelId
        session.reasoningEffort = String(createBody?.reasoningEffort || '')
        return route.fulfill({ json: session })
      }
      return route.fulfill({ json: { sessions: createBody ? [session] : [], maxSandboxes: 8 } })
    }
    if (pathname.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (pathname.endsWith('/env')) return route.fulfill({ json: [] })
    if (pathname.endsWith('/model')) {
      const body = route.request().postDataJSON() as Record<string, unknown>
      modelWrites.push(body)
      if (Object.hasOwn(body, 'modelId')) {
        session.currentModelId = String(body.modelId || '')
        session.reasoningEfforts = session.currentModelId === auxiliary ? [] : ['low', 'high']
        if (!session.reasoningEfforts.includes(session.reasoningEffort)) session.reasoningEffort = ''
      }
      if (Object.hasOwn(body, 'reasoningEffort')) session.reasoningEffort = String(body.reasoningEffort || '')
      return route.fulfill({ json: session })
    }
    return route.fulfill({ json: session })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/installation-config.html?view=/dashboard')
  const trigger = page.getByTestId('conversation-model-select-trigger')
  const expectModelPill = async (framed = true) => {
    await expect(trigger.locator('[data-vendor-mark="kimi"] img')).toBeVisible()
    await expect(trigger.locator('[data-vendor-mark="deepseek_harness"]')).toHaveCount(0)
    const border = await trigger.evaluate((node) => {
      const style = getComputedStyle(node)
      const opacity = style.borderTopColor.match(/^rgba\([^,]+,[^,]+,[^,]+,\s*([\d.]+)\)$/)
      return { style: style.borderTopStyle, width: parseFloat(style.borderTopWidth), alpha: style.borderTopColor === 'transparent' ? 0 : opacity ? Number(opacity[1]) : 1 }
    })
    expect(border.style).not.toBe('none')
    expect(border.width).toBeGreaterThan(0)
    if (framed) expect(border.alpha).toBeGreaterThan(0)
    else expect(border.alpha).toBe(0)
  }
  await expect(trigger).toContainText('Kimi upstream model')
  await expect(trigger).not.toContainText('TokenHub')
  await expect(trigger).not.toContainText(primary)
  await expectModelPill()
  await trigger.click()
  await expect(page.getByTestId(`conversation-model-option-${primary}`)).toContainText('Kimi upstream model')
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText(primary)
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText(auxiliary)
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-model-menu-home-light.png'), animations: 'disabled' })
  await page.getByTestId('conversation-effort-open').click()
  const slider = page.getByTestId('conversation-effort-slider')
  await expect(slider).toHaveAttribute('max', '1')
  await expect(slider).toHaveValue('1')
  await expect(page.getByTestId('conversation-effort-option-ultra')).toHaveCount(0)
  await expect(page.locator('button[data-testid^="conversation-effort-option-"]')).toHaveCount(0)
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-model-effort-home.png'), animations: 'disabled' })
  await page.keyboard.press('Escape')
  await page.getByTestId('shell-theme-toggle').click()
  await settleVisualTransitions(page)
  await expectModelPill()
  await trigger.click()
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText(primary)
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-model-menu-home-dark.png'), animations: 'disabled' })
  await page.getByTestId('conversation-effort-open').click()
  await expect(slider).toHaveValue('1')
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-model-effort-home-dark.png'), animations: 'disabled' })
  await page.keyboard.press('Escape')
  await page.getByTestId('shell-theme-toggle').click()
  await settleVisualTransitions(page)
  await page.getByTestId('home-input').fill('Use the named model')
  await page.getByTestId('home-send').click()
  await expect(page.getByTestId('conversation-session-pane')).toBeVisible()
  expect(createBody).toMatchObject({ agentName: 'Conversation', reasoningEffort: 'high' })
  expect(createBody).not.toHaveProperty('initialModelId')
  await expect(trigger).toContainText('Kimi upstream model')
  await expect(trigger).not.toContainText('TokenHub')
  await expect(trigger).not.toContainText(primary)
  await expectModelPill(false)
  await trigger.click()
  await expectModelPill(false)
  await expect(page.getByTestId('conversation-model-select-panel')).not.toContainText(primary)
  await page.getByTestId('conversation-effort-open').click()
  await expect(page.getByTestId('conversation-effort-slider')).toHaveValue('1')
  await page.getByTestId('conversation-effort-slider').press('Home')
  await expect.poll(() => modelWrites.at(-1)).toEqual({ reasoningEffort: 'low' })
  await page.getByTestId('conversation-effort-slider').press('End')
  await expect.poll(() => modelWrites.at(-1)).toEqual({ reasoningEffort: 'high' })
  await page.getByTestId('conversation-effort-slider').press('Home')
  await page.getByTestId('conversation-effort-reset').click()
  await expect.poll(() => modelWrites.at(-1)).toEqual({ reasoningEffort: 'high' })
  await page.setViewportSize({ width: 390, height: 900 })
  await expect.poll(async () => {
    const box = await page.getByTestId('conversation-model-select-panel').boundingBox()
    return box ? box.x + box.width : Number.POSITIVE_INFINITY
  }).toBeLessThanOrEqual(391)
  const panel = await page.getByTestId('conversation-model-select-panel').boundingBox()
  expect(panel!.x).toBeGreaterThanOrEqual(0)
  await settleVisualTransitions(page)
  await page.screenshot({ path: testInfo.outputPath('conversation-model-effort-session-mobile.png'), animations: 'disabled' })
  await page.getByTestId('conversation-effort-back').click()
  await page.getByTestId(`conversation-model-option-${auxiliary}`).click()
  await expect.poll(() => modelWrites.at(-1)?.modelId).toBe(auxiliary)
  await expect(trigger).toContainText('Kimi 2.5')
  await expect(page.getByTestId('conversation-model-effort-label')).toHaveCount(0)
})

for (const scenario of [
  { backend: 'opencode', theme: 'light', width: 1280, ending: 'done' },
  { backend: 'claude_code', theme: 'dark', width: 1280, ending: 'error' },
  { backend: 'deepseek_harness', theme: 'light', width: 390, ending: 'cancel' },
] as const) {
  test(`Conversation activity remains visible between CLI events (${scenario.backend})`, async ({ page }, testInfo) => {
    const state = await setup(page)
    state.agents.push({ name: 'Conversation', acpBackend: scenario.backend, files: [], mcp: [], env: {}, layout: {} })
    const session = { id: 'conversation-activity', title: '分析项目', agentName: 'Conversation', userId: 'preview', status: 'running', createdAt: '2026-10-27T00:00:00Z', updatedAt: '2026-10-27T00:00:00Z', restarts: 0, busy: false, waiting: 0, repos: [] }
    let history: Record<string, unknown>[] = []
    let socket: WebSocketRoute | undefined
    let connections = 0
    let cancelled = false
    const emit = (frame: Record<string, unknown>) => {
      if (!socket) throw new Error('Conversation socket has not opened')
      socket.send(JSON.stringify(frame))
    }
    const update = (body: Record<string, unknown>) => emit({ type: 'acp', data: { op: 'event', data: { type: 'session_update', update: body } } })
    const finish = (ending: 'done' | 'error' | 'cancel') => {
      session.busy = false
      history = [
        { id: 'question', sessionId: session.id, role: 'user', content: '分析这个项目', status: 'ok', createdAt: session.createdAt },
        { id: 'answer', sessionId: session.id, role: 'assistant', content: '正在整理分析结果。', status: ending === 'error' ? 'failed' : ending === 'cancel' ? 'stopped' : 'ok', error: ending === 'error' ? 'Model connection failed' : undefined, createdAt: session.updatedAt },
      ]
      emit(ending === 'error'
        ? { type: 'session', event: 'error', sessionGeneration: 1, revision: 3, message: 'Model connection failed' }
        : { type: 'session', event: 'turn_done', sessionGeneration: 1, revision: 3, interrupted: ending === 'cancel' })
    }
    await routeApi(page, '**/api/conversations**', async route => {
      const pathname = new URL(route.request().url()).pathname
      if (pathname === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (pathname.endsWith('/messages')) return route.fulfill({ json: { messages: history, hasMore: false } })
      if (pathname.endsWith('/env')) return route.fulfill({ json: [] })
      return route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
      socket = ws
      connections++
      ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: session.busy, phase: session.busy ? 'running' : '', items: [] }))
      ws.onMessage(message => {
        if (JSON.parse(String(message)).type === 'cancel') {
          cancelled = true
          finish('cancel')
        }
      })
    })
    await page.setViewportSize({ width: scenario.width, height: 820 })
    await page.goto(`/installation-config.html?view=/conversations/${session.id}&theme=${scenario.theme}`)
    await expect(page.getByTestId('conversation-session-pane')).toBeVisible()
    await expect.poll(() => connections).toBe(1)
    const activity = page.getByTestId('conversation-agent-activity')
    await expect(activity).toHaveCount(0)

    session.busy = true
    emit({ type: 'session', event: 'turn_begin', sessionGeneration: 1, revision: 2, item: { id: 'question', text: '分析这个项目', images: [] } })
    await expect(activity).toHaveAttribute('role', 'status')
    await expect(activity).toHaveText('等待沙箱就绪…')
    emit({ type: 'session', event: 'phase', phase: 'running' })
    await expect(activity).toHaveText('Agent 正在处理')

    update({ sessionUpdate: 'tool_call', toolCallId: 'read-1', title: 'Read', status: 'in_progress', rawInput: { file_path: 'README.md' } })
    await expect(page.getByTestId('agent-tool-group')).toHaveAttribute('data-state', 'running')
    await expect(activity).toBeVisible()
    update({ sessionUpdate: 'tool_call_update', toolCallId: 'read-1', status: 'completed' })
    await expect(page.getByTestId('agent-tool-group')).toHaveAttribute('data-state', 'done')
    await expect(activity).toBeVisible()
    await expect(page.getByTestId('conversation-stop')).toBeVisible()

    // No new model events arrive here. The live cue must keep moving even
    // though the last tool truthfully has a completed checkmark.
    const lamp = activity.getByTestId('thinking-lamp-core')
    const initialTime = await lamp.evaluate(el => Number(el.getAnimations()[0]?.currentTime ?? -1))
    expect(initialTime).toBeGreaterThanOrEqual(0)
    await expect.poll(() => lamp.evaluate(el => Number(el.getAnimations()[0]?.currentTime ?? -1))).toBeGreaterThan(initialTime)
    await page.screenshot({ path: testInfo.outputPath(`conversation-activity-${scenario.backend}-${scenario.theme}.png`) })

    if (scenario.backend === 'opencode') {
      await socket!.close({ code: 1012, reason: 'reconnect activity regression' })
      await expect(activity).toBeVisible()
      await expect.poll(() => connections).toBe(2)
      await expect(activity).toHaveText('Agent 正在处理')
    }
    update({ sessionUpdate: 'agent_thought_chunk', content: { type: 'text', text: '继续检查项目结构。' } })
    await expect(page.getByTestId('agent-timeline-thought')).toContainText('继续检查项目结构。')
    await expect(activity).toBeVisible()
    update({ sessionUpdate: 'agent_message_chunk', content: { type: 'text', text: '正在整理分析结果。' } })
    await expect(page.getByTestId('conversation-agent-message')).toHaveText('正在整理分析结果。')
    await expect(activity).toBeVisible()
    update({ sessionUpdate: 'tool_call', toolCallId: 'read-2', title: 'Read', status: 'pending', rawInput: { file_path: 'package.json' } })
    await expect(page.getByTestId('agent-tool-group').last()).toHaveAttribute('data-state', 'running')
    await expect(activity).toBeVisible()
    update({ sessionUpdate: 'tool_call_update', toolCallId: 'read-2', status: 'completed' })
    await expect(page.getByTestId('agent-tool-group').last()).toHaveAttribute('data-state', 'done')
    await expect(activity).toBeVisible()

    if (scenario.ending === 'cancel') {
      await page.getByTestId('conversation-stop').click()
      await expect.poll(() => cancelled).toBe(true)
    } else finish(scenario.ending)
    await expect(activity).toHaveCount(0)
    await expect(page.getByTestId('conversation-stop')).toHaveCount(0)
    await expect(page.getByTestId('conversation-agent-message')).toHaveText('正在整理分析结果。')
    if (scenario.ending === 'error') await expect(page.getByTestId('conversation-transcript')).toContainText('Model connection failed')
    if (scenario.ending === 'cancel') await expect(page.getByTestId('conversation-transcript')).toContainText('已停止')
  })
}

test('Conversation distinguishes equal model IDs across tools and synchronizes saved groups across tabs', async ({ page, context }) => {
  const modelId = 'vendor/shared-model'
  const first = { ...connection('account-a', 'openai-responses', modelId), models: [{ id: modelId, name: 'Shared real model', source: 'manual' }] }
  const second = { ...connection('account-b', 'openai-responses', modelId), models: [{ id: modelId, name: 'Shared real model', source: 'manual' }] }
  const state = await setup(page, [first, second])
  state.configurations.push(
    { id: 'group-a', name: 'Direct team', backend: 'codex', state: 'active', revision: 1, binding: { kind: 'connection', connectionId: first.id, modelId } },
    { id: 'group-b', name: 'Gateway team', backend: 'opencode', state: 'active', revision: 1, binding: { kind: 'connection', connectionId: second.id, modelId } },
  )
  state.agents.push({ name: 'Conversation', acpBackend: 'codex', modelBinding: { kind: 'configuration', configurationId: 'group-a', configurationIds: ['group-a', 'group-b'] }, files: [], mcp: [], env: {}, layout: {} })
  const session = { id: 'multi-group', title: 'One continuous task', agentName: 'Conversation', userId: 'preview', status: 'running', createdAt: '', updatedAt: '', restarts: 0, busy: false, waiting: 0, repos: [], currentModelId: modelId, currentConfigurationId: 'group-a', backend: 'codex', reasoningEffort: '', reasoningEfforts: [] }
  const writes: Record<string, unknown>[] = []
  async function mockSession(target: Page) {
    await routeApi(target, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
      if (path.endsWith('/env')) return route.fulfill({ json: [] })
      if (path.endsWith('/model')) {
        const body = route.request().postDataJSON()
        writes.push(body)
        session.currentModelId = String(body.modelId || '')
        session.currentConfigurationId = String(body.configurationId || session.currentConfigurationId)
        session.backend = session.currentConfigurationId === 'group-b' ? 'opencode' : 'codex'
      }
      return route.fulfill({ json: session })
    })
    await target.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] })))
  }
  await mockSession(page)
  await page.goto('/installation-config.html?view=/conversations/multi-group')
  const trigger = page.getByTestId('conversation-model-select-trigger')
  await trigger.click()
  await expect(page.getByRole('option').filter({ hasText: 'Shared real model' })).toHaveCount(2)
  const optionId = `conversation-model-option-@group:${JSON.stringify(['group-b', modelId])}`
  const selectedOption = page.getByTestId(optionId)
  await selectedOption.click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toMatchObject({ configurationId: 'group-b', modelId })
  await expect(trigger).toContainText('Shared real model')
  await expect(trigger).not.toContainText('Gateway team')

  const sibling = await context.newPage()
  await setup(sibling, [first, second])
  await routeApi(sibling, '**/api/agents', route => route.fulfill({ json: state.agents }))
  await routeApi(sibling, '**/api/installation/model-configurations', route => route.fulfill({ json: { items: state.configurations } }))
  await routeApi(sibling, '**/api/installation/model-configurations/group-b', async route => {
    const body = route.request().postDataJSON()
    state.configurations[1] = { ...state.configurations[1]!, ...body }
    await route.fulfill({ json: state.configurations[1] })
  })
  await mockSession(sibling)
  await sibling.goto('/installation-config.html?view=/conversations/multi-group')
  const siblingTrigger = sibling.getByTestId('conversation-model-select-trigger')
  await siblingTrigger.click()
  const siblingOption = sibling.getByTestId(optionId)
  await expect(siblingOption).toHaveAttribute('aria-selected', 'true')
  await trigger.click()
  await expect(selectedOption).toHaveAttribute('aria-selected', 'true')
  const apiSource = '/@fs' + fileURLToPath(new URL('../src/lib/api/api.ts', import.meta.url))
  await sibling.evaluate(async (source) => {
    const { api } = await import(/* @vite-ignore */ source)
    await api.updateModelConfiguration('group-b', { name: 'Updated gateway team' })
  }, apiSource)
  await expect(page.getByTestId('conversation-model-select-panel')).toContainText('Updated gateway team')
  await expect(sibling.getByTestId('conversation-model-select-panel')).toContainText('Updated gateway team')
  await expect(selectedOption).toHaveAttribute('aria-selected', 'true')
  await expect(siblingOption).toHaveAttribute('aria-selected', 'true')
  await sibling.evaluate(async (source) => {
    const { api } = await import(/* @vite-ignore */ source)
    await api.updateModelConfiguration('group-b', { state: 'disabled' })
  }, apiSource)
  await expect(page.getByTestId('conversation-model-invalid-notice')).toBeVisible()
  await page.getByTestId('conversation-input').fill('Continue with existing context')
  await expect(page.getByTestId('conversation-send')).toBeDisabled()
  expect(writes).toHaveLength(1)
  await sibling.close()
})
