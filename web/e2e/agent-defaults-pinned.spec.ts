import { test, expect, type Page } from '@playwright/test'
import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'
import { dismissOnboardingIfOpen } from './helpers/onboarding'

/**
 * Agent 默认配置 lives in the Agent switcher list (pinned first item):
 * switching to it stays on the same page, switching back keeps the Agent's tab,
 */
const AGENTS = ['alpha', 'beta'].map((name) => ({
  name,
  acpBackend: 'opencode',
  modelBinding: { kind: 'configuration', configurationId: 'opencode-team-model' },
  files: [{ path: 'AGENTS.md', content: `# ${name}\n` }],
  mcp: [{ name: `${name}-fs`, type: 'http', url: 'https://example.com/mcp' }],
  env: {},
  layout: { configRoot: '/root/.config/opencode', workspaceDir: '/root/workspace' },
}))

const SHARED = {
  files: [{ path: 'AGENTS.md', content: '# 团队默认\n' }],
  mcp: [{ name: 'github', type: 'http', url: 'https://example.com/github' }],
  env: { TZ: 'Asia/Shanghai' },
  layout: { configRoot: '/root/.config/opencode', workspaceDir: '/root/workspace' },
}

const MODEL_KEY = { id: 'team-model-key', name: 'Team model key', purpose: 'model_api', issuer: 'deepseek', secretKind: 'api_key', type: 'ai', provider: 'deepseek', configured: true, enabled: true }
const MODEL_CONNECTION = {
  id: 'team-model-service', name: 'DeepSeek service', providerId: 'deepseek', protocol: 'openai-chat-completions',
  baseUrl: 'https://api.deepseek.com/v1', credentialId: MODEL_KEY.id, auth: { scheme: 'bearer' },
  models: [{ id: 'deepseek-chat', source: 'manual' }], state: 'active', revision: 1,
}
const MODEL_CONFIGURATION = {
  id: 'opencode-team-model', name: 'OpenCode team model', backend: 'opencode',
  binding: { kind: 'connection', connectionId: MODEL_CONNECTION.id, modelId: 'deepseek-chat' }, state: 'active', revision: 1,
}

async function openStudio(page: Page, view: string, width = 1440) {
  await page.setViewportSize({ width, height: 900 })
  await mockInstallationApi(page)
  await routeApi(page, '**/api/installation/credentials', async (route) => route.fulfill({ json: { items: [MODEL_KEY] } }))
  await routeApi(page, '**/api/installation/model-connections', async (route) => route.fulfill({ json: { items: [MODEL_CONNECTION] } }))
  await routeApi(page, '**/api/installation/model-configurations', async (route) => route.fulfill({ json: { items: [MODEL_CONFIGURATION] } }))
  await routeApi(page, '**/api/agents', async (route) => {
    if (route.request().method() === 'GET') await route.fulfill({ json: AGENTS })
    else await route.continue()
  })
  await routeApi(page, '**/api/installation/shared-agent-config', async (route) => { await route.fulfill({ json: SHARED }) })
  await page.goto(`/installation-config.html?view=${encodeURIComponent(view)}`)
  await dismissOnboardingIfOpen(page)
}

const pinned = (page: Page) => page.getByTestId('resource-list-pinned').getByRole('button', { name: '默认配置', exact: true })
const agentRow = (page: Page, name: string) => page.getByTestId('agent-resource-sidebar').locator(`[data-resource-key="${name}"]`)
const openSwitcher = async (page: Page) => {
  await page.getByTestId('agent-switcher-trigger').click()
  await expect(page.getByTestId('agent-switcher-panel')).toBeVisible()
}
const studioTab = (page: Page, label: RegExp) => page.locator('[data-test="studio-tab-strip"] button').filter({ hasText: label })

test('Agent 默认配置 is the first item of the Agent list and opens in the same page', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha')
  await openSwitcher(page)
  await expect(agentRow(page, 'alpha')).toHaveAttribute('aria-current', 'true')
  await pinned(page).click()
  await expect(page.getByTestId('studio-defaults-pane')).toBeVisible()
  await expect(page.getByTestId('agent-switcher-panel')).toBeHidden()
  await expect(page.getByTestId('installation-shared-agent-panel')).toBeVisible()
  await expect(page.getByTestId('shared-agent-subtab-mcp')).toContainText('MCP')
  await expect(page.locator('[data-testid^="shared-agent-subtab-"]')).toHaveCount(3)
  await expect(page.getByTestId('shared-agent-subtab-git')).toHaveCount(0)
  await expect(page.getByTestId('shared-agent-subtab-model')).toHaveCount(0)
  // Still Agent Studio: the same switcher lists the Agents.
  await openSwitcher(page)
  await expect(pinned(page)).toHaveAttribute('aria-current', 'true')
  await expect(agentRow(page, 'beta')).toBeVisible()
})

test('switching back from Agent 默认配置 keeps the Agent tab', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha')
  await studioTab(page, /^MCP/).click()
  await expect(studioTab(page, /^MCP/)).toHaveAttribute('aria-selected', 'true')
  await openSwitcher(page)
  await pinned(page).click()
  await expect(page.getByTestId('studio-defaults-pane')).toBeVisible()
  await openSwitcher(page)
  await agentRow(page, 'alpha').click()
  await expect(page.getByTestId('studio-defaults-pane')).toHaveCount(0)
  await expect(studioTab(page, /^MCP/)).toHaveAttribute('aria-selected', 'true')
  await expect(page.locator('[data-test="mcp-custom-name"]').first()).toHaveValue('alpha-fs')
})

async function createSettingsFile(page: Page) {
  const files = page.getByTestId('agent-files-panel')
  await expect(files.getByText('opencode.json', { exact: true })).toHaveCount(0)
  await files.getByTitle('新建文件', { exact: true }).click()
  const create = files.locator('input[data-create]')
  await expect(create).toBeFocused()
  await create.fill('opencode.json')
  await create.press('Enter')
  await expect(files.getByText('opencode.json', { exact: true }).first()).toBeVisible()
}

test('the environment editor preserves a draft across tabs and saves only manually created files', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await openStudio(page, '/agents?agent=alpha&studioTab=env')
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const add = page.getByRole('button', { name: '添加环境变量' })
  await expect(add).toBeVisible({ timeout: 15_000 })
  await expect(add).toHaveCSS('transition-duration', '0s')
  const toolbar = page.locator('[data-test="studio-name-bar"]')
  await expect(toolbar).toBeVisible()
  await expect(toolbar).toHaveCSS('padding-bottom', '10px')
  await add.click()
  await page.getByPlaceholder('KEY', { exact: true }).fill('FEATURE')
  await page.getByPlaceholder('value', { exact: true }).fill('on')
  await page.getByRole('button', { name: '原始 JSON' }).click()
  await page.getByRole('button', { name: '表单编辑' }).click()
  await expect(page.getByPlaceholder('KEY', { exact: true })).toHaveValue('FEATURE')

  const replacement = { ...MODEL_CONFIGURATION, id: 'review-model', name: 'Review model' }
  await routeApi(page, '**/api/installation/model-configurations', route => route.fulfill({ json: { items: [MODEL_CONFIGURATION, replacement] } }))
  await studioTab(page, /^元信息/).click()
  const model = page.getByTestId('model-binding-configuration-select')
  await expect(model).toContainText('OpenCode team model')
  await model.locator('[data-test="app-select-trigger"]').click()
  await page.locator('[data-test="app-select-option-review-model"]').click()
  await expect(model).toContainText(replacement.name)
  await studioTab(page, /^工作目录/).click()
  await createSettingsFile(page)
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  const body = (await saved).postDataJSON()
  expect(body.env.FEATURE).toBe('on')
  expect(body.modelBinding).toMatchObject({ kind: 'configuration', configurationId: replacement.id })
  expect(body.files).toEqual([...AGENTS[0].files, { path: 'opencode.json', content: '' }])
  await expect(page.locator('[data-test="studio-save"]')).toHaveText('已保存')
})

test('mobile Studio protects a new file when switching to desktop-only editors', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=env', 390)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const back = page.getByTestId('studio-mobile-back-files')
  await expect(back).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('button', { name: '添加环境变量' })).toHaveCount(0)
  await back.click()
  await createSettingsFile(page)
  await studioTab(page, /^元信息/).click()
  await expect(page.getByText('有未保存的修改')).toBeVisible()
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.getByRole('button', { name: '保存并继续' }).click()
  const body = (await saved).postDataJSON()
  expect(body.files).toEqual([...AGENTS[0].files, { path: 'opencode.json', content: '' }])
  expect(body.modelBinding).toMatchObject(AGENTS[0].modelBinding)
  await expect(back).toBeVisible()
  await expect(page.getByTestId('agent-runtime-bindings')).toHaveCount(0)
})

test('tool permissions stay visible on narrow screens and save only the selected grants', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=capabilities', 320)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const panel = page.getByTestId('agent-capabilities-panel')
  await expect(panel).toBeVisible()
  await expect(page.locator('[data-studio-tab="capabilities"]')).toBeInViewport({ ratio: 0.99 })
  await panel.getByTestId('caps-declare').click()
  const switches = panel.getByRole('switch')
  await expect(switches).toHaveCount(14)
  for (const retired of ['share_artifact', 'workspace_create', 'agent_handoff', 'list_handoff_targets']) {
    await expect(panel.getByTestId('caps-tool-' + retired)).toHaveCount(0)
  }
  await expect(switches.and(panel.getByTestId('caps-tool-register_artifact'))).toHaveCount(1)
  const get = switches.and(panel.getByTestId('caps-tool-get_artifact'))
  await expect(get).toHaveAccessibleName('获取产物')
  await expect(switches.and(panel.getByTestId('caps-tool-send_artifact'))).toHaveCount(1)
  await expect(panel.getByTestId('caps-tool-send_file')).toHaveCount(0)
  await expect(panel.getByTestId('caps-tool-read_artifact')).toHaveCount(0)
  await expect(panel.getByRole('switch', { checked: true })).toHaveCount(0)
  expect(await panel.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await panel.getByText('创建侧边会话', { exact: true }).click()
  const send = panel.getByTestId('caps-tool-send_message')
  await expect(panel.getByText(/主会话可向侧聊发送消息/)).toBeVisible()
  await send.press('Space')
  const targets = panel.getByTestId('caps-tool-list_sessions')
  await expect(targets).toHaveAccessibleName('查看会话列表')
  await targets.press('Space')
  await expect(targets).toBeChecked()
  await expect(send).toBeChecked()
  const read = panel.getByTestId('caps-tool-get_messages')
  await expect(read).toHaveAccessibleName('读取会话消息')
  await expect(read).not.toBeChecked()
  await read.press('Space')
  await expect(read).toBeChecked()
  await expect(get).not.toBeChecked()
  await get.press('Space')
  await expect(get).toBeChecked()
  await expect(read).toBeChecked()
  await expect(targets).toBeChecked()
  await targets.click()
  await expect(targets).not.toBeChecked()
  await expect(read).toBeChecked()
  await read.click()
  await expect(read).not.toBeChecked()
  await expect(get).toBeChecked()
  await get.click()
  await expect(get).not.toBeChecked()
  await panel.getByTestId('caps-enabled').click()
  await expect(panel.getByRole('switch')).toHaveCount(2)
  await send.click()
  await expect(panel.getByRole('switch')).toHaveCount(1)
  await expect(panel.getByTestId('caps-tool-create_session')).toBeChecked()
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  expect((await saved).postDataJSON().capabilities).toEqual({ tools: ['create_session'] })
  await expect(page.locator('[data-test="studio-save"]')).toHaveCount(0)
})

test('with no Agents the empty state still opens Agent 默认配置, and the old link lands there', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockInstallationApi(page)
  await routeApi(page, '**/api/installation/shared-agent-config', async (route) => { await route.fulfill({ json: SHARED }) })
  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents')}`)
  await dismissOnboardingIfOpen(page)
  await expect(page.getByTestId('agent-studio-empty')).toBeVisible()
  await page.getByTestId('agent-studio-empty-defaults').click()
  await expect(page.getByTestId('studio-defaults-pane')).toBeVisible()
  // Only the pinned item in the list; no "暂无工作区" copy under it.
  await openSwitcher(page)
  await expect(page.getByTestId('resource-list-pinned')).toBeVisible()
  await expect(page.getByTestId('agent-resource-sidebar').getByTestId('resource-list-empty')).toHaveCount(0)
  await expect(page.getByTestId('installation-shared-agent-panel')).toBeVisible()

  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?view=defaults')}`)
  await dismissOnboardingIfOpen(page)
  await expect(page.getByTestId('studio-defaults-pane')).toBeVisible()
  await expect(page.getByTestId('agent-studio-empty')).toHaveCount(0)
})
