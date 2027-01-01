import { mkdir, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { test, expect, type Page } from '@playwright/test'
import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'
import { dismissOnboardingIfOpen } from './helpers/onboarding'

const AGENTS = ['alpha', 'beta'].map((name) => ({
  name,
  acpBackend: 'opencode',
  modelBinding: { kind: 'configuration', configurationId: 'opencode-team-model' },
  files: [{ path: 'AGENTS.md', content: `# ${name}\n` }],
  mcp: [{ name: `${name}-fs`, type: 'http', url: 'https://example.com/mcp' }],
  env: {},
  layout: { configRoot: '/root/.config/opencode', workspaceDir: '/root/workspace' },
}))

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

async function waitForStudio(page: Page) {
  // The settings shell can finish navigation before Studio's async page has mounted.
  await expect(page.locator('[data-test="studio-name-bar"]')).toBeVisible({ timeout: 15_000 })
}

async function openStudio(page: Page, view: string, width = 1440, extraFile?: { path: string; content: string }, catalog?: () => unknown[]) {
  await page.setViewportSize({ width, height: 900 })
  await mockInstallationApi(page)
  await routeApi(page, '**/api/installation/credentials', async (route) => route.fulfill({ json: { items: [MODEL_KEY] } }))
  await routeApi(page, '**/api/installation/model-connections', async (route) => route.fulfill({ json: { items: [MODEL_CONNECTION] } }))
  await routeApi(page, '**/api/installation/model-configurations', async (route) => route.fulfill({ json: { items: [MODEL_CONFIGURATION] } }))
  await routeApi(page, '**/api/installation/tool-capabilities', route => route.fulfill({ json: { items: [
    { toolId: MODEL_CONFIGURATION.backend, modes: ['platform', 'connection'], protocols: [MODEL_CONNECTION.protocol], adapterState: 'existing' },
  ] } }))
  await routeApi(page, '**/api/agents', async (route) => {
    if (route.request().method() === 'GET') await route.fulfill({
      json: catalog ? catalog() : extraFile ? AGENTS.map(a => ({ ...a, files: [...a.files, extraFile] })) : AGENTS,
    })
    else await route.continue()
  })
  await page.goto(`/installation-config.html?view=${encodeURIComponent(view)}`)
  await dismissOnboardingIfOpen(page)
  await waitForStudio(page)
}

const agentRow = (page: Page, name: string) => page.getByTestId('agent-resource-sidebar').locator(`[data-resource-key="${name}"]`)
const openSwitcher = async (page: Page) => {
  await page.getByTestId('agent-switcher-trigger').click()
  await expect(page.getByTestId('agent-switcher-panel')).toBeVisible()
}
const studioTab = (page: Page, label: RegExp) => page.locator('[data-test="studio-tab-strip"]').getByRole('tab', { name: label })

async function addSkill(page: Page, name: string) {
  await page.getByTestId('skill-add').click()
  await page.getByTestId('skill-name').fill('../invalid')
  await expect(page.getByTestId('skill-create')).toBeDisabled()
  await page.getByTestId('skill-name').fill(name)
  await page.getByTestId('skill-create').click()
  await expect(page.getByTestId('agent-skills')).toContainText(`skills/${name}/SKILL.md`)
  await page.getByTestId('skills-back').click()
}

test('agent links open the selected tab and switching keeps it', async ({ page }) => {
  const requests: string[] = []
  page.on('request', req => { if (req.url().endsWith('/api/installation/shared-agent-config')) requests.push(req.url()) })
  await openStudio(page, '/agents?agent=alpha&studioTab=mcp')
  await expect(page.locator('[data-mcp-name="alpha-fs"]')).toBeVisible()
  await openSwitcher(page)
  await expect(page.getByTestId('agent-resource-sidebar').locator('[data-resource-key]')).toHaveText(['alpha', 'beta'])
  await agentRow(page, 'beta').click()
  await expect(page.locator('[data-mcp-name="beta-fs"]')).toBeVisible()
  await studioTab(page, /^Skills/).click()
  await addSkill(page, 'release-notes')
  await studioTab(page, /^主指令/).click()
  await expect(page.getByTestId('agent-instructions')).toBeVisible()
  expect(requests).toEqual([])
})

test('a new skill keeps its fields across tabs on a phone', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=skills', 390)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  await page.getByTestId('skill-add').click()
  await expect(page.getByTestId('skill-name')).toBeFocused()
  await page.getByTestId('skill-name').fill('test-plan')
  const description = '检查 "API" 变更'
  const instructions = '1. 阅读变更。\n2. 编写回归用例。\n'
  await expect(page.getByRole('dialog').locator('input, textarea')).toHaveCount(1)
  await page.getByTestId('skill-name').press('Enter')
  await expect(page.getByTestId('skill-description')).toBeFocused()
  await page.getByTestId('skill-description').fill(description)
  const code = page.getByTestId('skill-folder').locator('.monaco-editor .view-lines')
  await code.click()
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.insertText(instructions)
  await expect(code).toContainText('编写回归用例')
  await page.getByTestId('skill-source').click()
  await expect(code).toContainText('description:')
  await page.getByTestId('skill-source').click()
  await expect(page.getByTestId('skill-description')).toHaveValue(description)
  await page.getByTestId('skills-back').click()
  await expect(page.getByTestId('agent-skills')).toContainText(description)
  await studioTab(page, /^主指令/).click()
  await studioTab(page, /^Skills/).click()
  await expect(page.getByTestId('skill-edit-test-plan')).toBeVisible()
  await page.getByTestId('skill-add').click()
  await page.getByTestId('skill-name').fill('test-plan')
  await expect(page.getByTestId('skill-create')).toBeDisabled()
  await page.keyboard.press('Escape')
  const saving = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  const body = (await saving).postDataJSON()
  expect(body.files).toEqual([...AGENTS[0].files, {
    path: 'skills/test-plan/SKILL.md',
    content: `---\nname: "test-plan"\ndescription: ${JSON.stringify(description)}\n---\n${instructions}`,
  }])
})

test('instructions have one toolbar and a left-aligned preview', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha', 1920)
  const panel = page.getByTestId('agent-instructions')
  await expect(panel).toBeVisible({ timeout: 15_000 })
  await expect(panel.getByText('AGENTS.md', { exact: true })).toHaveCount(0)
  const tabs = page.locator('[data-test="studio-tabs"]')
  await expect(tabs.getByTestId('md-view-toggle')).toBeVisible()
  await expect(panel.getByRole('heading', { name: '主指令', exact: true })).toHaveCount(0)
  await tabs.getByTestId('md-view-preview').click()
  const preview = panel.getByTestId('md-preview-panel')
  const title = preview.getByRole('heading', { name: 'alpha' })
  await expect(title).toBeVisible()
  expect((await title.boundingBox())!.x - (await preview.boundingBox())!.x).toBeLessThanOrEqual(20)
  await tabs.getByTestId('md-view-split').click()
  await expect(title).toBeVisible()
  expect((await title.boundingBox())!.x - (await preview.boundingBox())!.x).toBeLessThanOrEqual(20)
})

test('wide Studio keeps the skill editor and toolbar aligned with the available settings width', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=skills', 2320, {
    path: 'skills/publish/SKILL.md', content: '---\nname: publish\ndescription: Release notes\n---\n\n# Publish',
  })
  await page.getByTestId('skill-edit-publish').click()
  const folder = page.getByTestId('skill-folder')
  await folder.getByTestId('md-view-split').click()
  await expect(folder.getByTestId('md-preview-panel')).toBeVisible()
  const available = await page.getByTestId('agent-studio-panel').evaluate(el => el.parentElement!.clientWidth)
  expect(available).toBeGreaterThan(1600)
  for (const area of [page.locator('[data-test="studio-name-bar"]'), page.locator('[data-test="studio-tabs"]'), folder]) {
    expect(await area.evaluate(el => el.offsetWidth)).toBe(available)
  }

  await studioTab(page, /^MCP/).click()
  const mcp = page.getByTestId('agent-mcp')
  await expect(mcp.getByRole('heading')).toHaveCount(0)
  await expect(mcp).not.toContainText('点击卡片编辑连接')
  await page.getByRole('button', { name: '添加 MCP 服务' }).click()
  await page.locator('[data-test="mcp-custom-name"]').fill('docs')
  await page.locator('[data-test="mcp-url"]').fill('https://docs.example.test/mcp?key=test')
  await page.locator('[data-test="mcp-apply"]').click()
  const cards = page.locator('[data-test="mcp-card"]')
  await expect(cards.last()).toContainText('docs.example.test')
  await expect(cards.last()).not.toContainText('key=test')
  await expect(cards).toHaveCount(2)
  const positions = () => cards.evaluateAll(items => items.map(el => el.getBoundingClientRect().top))
  const [first, second] = await positions()
  expect(second).toBe(first)
  await page.setViewportSize({ width: 920, height: 900 })
  await expect.poll(async () => {
    const [top, bottom] = await positions()
    return bottom! > top!
  }).toBe(true)
})

test('a custom HTTP MCP server survives reload after confirming the dialog', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=mcp')
  const server = { name: 'logs', url: 'https://logs.example.test/mcp', headers: { Authorization: 'Bearer demo' } }
  let saved = AGENTS[0]
  await routeApi(page, '**/api/agents/alpha', async route => {
    expect(route.request().method()).toBe('PUT')
    saved = route.request().postDataJSON()
    await route.fulfill({ json: { status: 'ok' } })
  })
  await routeApi(page, '**/api/agents', route => route.fulfill({ json: [saved, AGENTS[1]] }))
  await page.locator('[data-test="mcp-add"]').click()
  await page.locator('[data-test="mcp-custom-name"]').fill(server.name)
  await page.locator('[data-test="mcp-url"]').fill(server.url)
  await page.locator('[data-test="mcp-add-row"]').click()
  const pair = page.locator('[data-test="mcp-pair"] input')
  await pair.first().fill('Authorization')
  await pair.last().fill(server.headers.Authorization)
  await page.locator('[data-test="mcp-apply"]').click()
  const card = page.locator('[data-mcp-name="logs"]')
  await expect(card).toBeVisible()
  await expect(page.locator('[data-test="studio-save"]')).toHaveText('已保存')
  expect(saved.mcp).toContainEqual(server)
  await page.reload()
  await waitForStudio(page)
  await expect(card).toContainText('logs.example.test')
  await expect(card).not.toContainText('Bearer demo')
  await expect(page.locator('[data-mcp-name="alpha-fs"]')).toBeVisible()
})

test('a stale tab cannot remove a newly added MCP service by changing its icon', async ({ page, context }) => {
  test.setTimeout(60_000)
  const other = await context.newPage()
  let saved = { ...AGENTS[0]!, revision: 'v1' }
  const revisions: string[] = []
  for (const tab of [page, other]) {
    await openStudio(tab, '/agents?agent=alpha&studioTab=mcp', 1440, undefined, () => [saved])
    await expect(tab.locator('[data-mcp-name="alpha-fs"]')).toBeVisible()
    await routeApi(tab, '**/api/agents/alpha', route => {
      const body = route.request().postDataJSON()
      revisions.push(body.revision)
      if (body.revision !== saved.revision) return route.fulfill({ status: 409, json: { code: 'request_conflict' } })
      saved = { ...body, revision: 'v2' }
      return route.fulfill({ json: { status: 'saved', revision: saved.revision } })
    })
  }
  await page.locator('[data-test=mcp-add]').click()
  await page.locator('[data-test=mcp-custom-name]').fill('logs')
  await page.locator('[data-test=mcp-url]').fill('https://logs.example.test/mcp')
  await page.locator('[data-test=mcp-apply]').click()
  await expect(page.locator('[data-mcp-name="logs"]')).toBeVisible()
  await other.locator('[data-test=agent-identity-mark]').click()
  await other.locator('[data-test=agent-identity-icon-book]').click()
  await expect(other.locator('[data-test=studio-autosave-error]')).toContainText('其他页面')
  await expect(other.locator('[data-test=studio-save]')).toBeEnabled()
  expect(revisions).toEqual(['v1', 'v1'])
  await page.reload()
  await waitForStudio(page)
  await expect(page.locator('[data-mcp-name="logs"]')).toBeVisible()
})

test('mobile MCP cards isolate edits, preserve both transports and save the active one', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=mcp', 390)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const mcp = (name: string) => page.locator(`[data-test="mcp-${name}"]`)
  await mcp('card').click()
  await mcp('custom-name').fill('do-not-apply')
  await page.keyboard.press('Escape')
  await expect(mcp('card')).toContainText('alpha-fs')
  await mcp('add').click()
  await expect(mcp('custom-name')).toBeFocused()
  await mcp('custom-name').fill('project-files')
  await mcp('url').fill('https://files.example.com/mcp')
  await page.getByText('命令（stdio）', { exact: true }).click()
  await mcp('command').fill('npx')
  await mcp('args').fill('-y\nfiles')
  await mcp('add-row').click()
  const key = mcp('pair').locator('input').first()
  const value = mcp('pair').locator('input').last()
  await expect(key).toBeFocused()
  await key.fill('WORKSPACE')
  await value.fill('/demo/project')
  await expect(value).toHaveAttribute('type', 'password')
  await page.getByRole('radio', { name: 'HTTP', exact: true }).locator('..').click()
  await expect(mcp('url')).toHaveValue('https://files.example.com/mcp')
  await page.getByText('命令（stdio）', { exact: true }).click()
  await expect(value).toHaveValue('/demo/project')
  const dialog = page.getByRole('dialog')
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await mcp('apply').click()
  await expect(mcp('card').last()).toContainText('project-files')
  await expect(mcp('card').last()).not.toContainText('/demo/project')
  await expect(page.locator('[data-test="studio-save"]')).toHaveCount(0)
  expect((await saved).postDataJSON().mcp).toEqual([
    { name: 'alpha-fs', url: 'https://example.com/mcp', headers: {} },
    { name: 'project-files', command: 'npx', args: ['-y', 'files'], env: { WORKSPACE: '/demo/project' } },
  ])
})

test('MCP cards offer presets only in Add and support a custom draft on a phone', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha', 390)
  await routeApi(page, '**/api/mcp-presets', route => route.fulfill({ json: { presets: [
    { id: 'desktop', requiresDesktop: true, server: { name: 'desktop', command: 'desktop-demo', args: ['mcp'] } },
    { id: 'browser', requiresDesktop: false, server: { name: 'chrome-devtools', command: 'chrome-devtools-mcp' } },
  ] } }))
  await studioTab(page, /^MCP/).click()
  const add = page.getByRole('button', { name: '添加 MCP 服务', exact: true })
  const dialog = page.getByRole('dialog')
  const quick = dialog.getByRole('button', { name: '快捷添加' })
  const custom = dialog.getByRole('button', { name: '自定义' })
  const preset = page.locator('[data-test="mcp-add-desktop"]')
  await expect(page.locator('[data-mcp-name="alpha-fs"]')).toBeVisible()
  await expect(page.getByText('快捷添加')).toHaveCount(0)
  await add.click()
  await expect(quick).toHaveAttribute('aria-pressed', 'true')
  await expect(preset).toContainText('需要桌面镜像')
  await custom.click()
  const name = dialog.locator('[data-test="mcp-custom-name"]')
  await expect(name).toBeFocused()
  await name.fill('my-draft')
  await quick.click()
  await custom.click()
  await expect(name).toHaveValue('my-draft')
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-mcp-name="my-draft"]')).toHaveCount(0)
  await add.click()
  await preset.click()
  await expect(dialog).toHaveCount(0)
  await expect(preset).toHaveCount(0)
  const card = page.locator('[data-mcp-name="desktop"]')
  await expect(card).toBeFocused()
  await add.click()
  await expect(preset).toBeDisabled()
  await expect(preset).toContainText('已添加')
  await page.keyboard.press('Escape')
  await card.click()
  await expect(quick).toHaveCount(0)
  await page.locator('[data-test="mcp-remove"]').click()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-test="mcp-command"]')).toHaveValue('desktop-demo')
  await page.locator('[data-test="mcp-remove"]').click()
  await page.locator('[data-test="mcp-confirm-remove"]').click()
  await expect(card).toHaveCount(0)
  await expect(preset).toHaveCount(0)
  await add.click()
  await expect(preset).toBeEnabled()
  await page.keyboard.press('Escape')
  await expect(page.locator('[data-mcp-name="alpha-fs"]')).toBeVisible()
})

test('imports a complete skill, uploads files and nested folders, and drops onto an existing folder', async ({ page }, info) => {
  const root = info.outputPath('review')
  await mkdir(join(root, 'scripts'), { recursive: true })
  await writeFile(join(root, 'SKILL.md'), '# Review')
  await writeFile(join(root, 'scripts', 'check.py'), 'print(42)')
  const assets = info.outputPath('assets')
  await mkdir(join(assets, 'samples'), { recursive: true })
  await writeFile(join(assets, 'samples', 'request.json'), '{}')
  await openStudio(page, '/agents?agent=alpha&studioTab=skills')
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: route.request().postDataJSON() }))
  const get = (id: string) => page.getByTestId(id)
  async function choose(button: string, input: string | { name: string; mimeType: string; buffer: Buffer }[]) {
    const pending = page.waitForEvent('filechooser')
    await get(button).click()
    await (await pending).setFiles(input)
  }
  await choose('skill-import-folder', root)
  await expect(get('skill-path-scripts/check.py')).toBeVisible()
  await expect(get('skill-folder').getByTestId('skills-back')).toBeVisible()
  await expect(get('agent-skills')).not.toContainText('/skill review')
  const add = get('skill-file-add')
  await expect(get('skill-files').getByRole('button', { name: '上传', exact: true })).toHaveCount(0)
  await add.click()
  await expect(get('skill-pick-new')).toBeVisible()
  await add.press('Escape')
  await expect(get('skill-pick-new')).toHaveCount(0)
  await expect(add).toBeFocused()
  await add.click()
  await choose('skill-pick-folder', assets)
  await expect(get('skill-path-assets/samples/request.json')).toHaveAttribute('aria-current', 'true')
  await add.click()
  await choose('skill-pick-files', ['first.txt', 'second.txt'].map(name => ({ name, mimeType: 'text/plain', buffer: Buffer.from(name) })))
  await expect(get('skill-path-second.txt')).toBeVisible()
  const dataTransfer = await page.evaluateHandle(() => {
    const data = new DataTransfer()
    data.items.add(new File(['echo ok'], 'run.sh'))
    return data
  })
  const target = get('skill-path-scripts')
  await target.dispatchEvent('dragover', { dataTransfer })
  await expect(get('skill-drop-hint')).toContainText('review/scripts/')
  await target.dispatchEvent('drop', { dataTransfer })
  await expect(get('skill-drop-hint')).toHaveCount(0)
  await expect(get('skill-path-scripts/run.sh')).toHaveAttribute('aria-current', 'true')
  await get('skills-back').click()
  await expect(get('agent-skills').getByRole('heading')).toHaveCount(0)
  await expect(get('agent-skills')).not.toContainText('可直接拖入')
  await expect(get('skill-grid')).toContainText('6 个文件')
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  const files = (await saved).postDataJSON().files
  expect(files).toHaveLength(7)
  expect(files).toEqual(expect.arrayContaining([...AGENTS[0].files,
    { path: 'skills/review/SKILL.md', content: '# Review' },
    { path: 'skills/review/scripts/check.py', content: 'print(42)' },
    { path: 'skills/review/assets/samples/request.json', content: '{}' },
    { path: 'skills/review/first.txt', content: 'first.txt' },
    { path: 'skills/review/second.txt', content: 'second.txt' },
    { path: 'skills/review/scripts/run.sh', content: 'echo ok' },
  ]))
})

test('save one skill with a nested script after switching files and moving the script', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=skills')
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: route.request().postDataJSON() }))
  await addSkill(page, 'publish')
  await page.getByTestId('skill-edit-publish').click()
  const folder = page.getByTestId('skill-folder')
  await expect(folder.getByTestId('skill-file-delete')).toHaveCount(0)
  await folder.getByTestId('skill-quick-scripts').click()
  const path = page.getByTestId('skill-file-path')
  await expect(path).toBeFocused()
  await expect(path).toHaveValue('scripts/')
  await path.fill('../AGENTS.md')
  await expect(page.getByTestId('skill-file-submit')).toBeDisabled()
  await path.fill('scripts/release.py')
  await page.getByTestId('skill-file-submit').click()
  const code = folder.locator('.monaco-editor .view-lines')
  await code.click()
  await page.keyboard.insertText('print(42)')
  await expect(code).toContainText('print(42)')
  await studioTab(page, /^主指令/).click()
  await expect(page.getByTestId('agent-instructions')).toBeVisible()
  await studioTab(page, /^Skills/).click()
  await expect(folder.getByTestId('skill-path-scripts/release.py')).toHaveAttribute('aria-current', 'true')
  await expect(code).toContainText('print(42)')
  await folder.getByTestId('skill-path-SKILL.md').click()
  await folder.getByTestId('md-view-preview').click()
  await expect(folder.getByRole('heading')).toHaveText('publish')
  await folder.getByTestId('skill-path-scripts/release.py').click()
  await expect(code).toContainText('print(42)')
  await folder.getByTestId('skill-file-rename').click()
  await path.fill('scripts/build/release.py')
  await page.getByTestId('skill-file-submit').click()
  await expect(folder.getByTestId('skill-path-scripts/build/release.py')).toHaveAttribute('aria-current', 'true')
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  expect((await saved).postDataJSON().files).toEqual([...AGENTS[0].files,
    { path: 'skills/publish/SKILL.md', content: expect.stringContaining('publish') },
    { path: 'skills/publish/scripts/build/release.py', content: 'print(42)' },
  ])
  await expect(code).toContainText('print(42)')
  await folder.getByTestId('skill-file-delete').click()
  await page.getByTestId('skill-file-remove').click()
  await expect(folder.getByTestId('skill-path-SKILL.md')).toHaveAttribute('aria-current', 'true')
  await folder.getByTestId('skill-quick-references').click()
  await path.fill('references/release.md')
  await page.getByTestId('skill-file-submit').click()
  await expect(code).toBeVisible()
})

test('old file links open instructions, and editing on a small desktop keeps the header usable', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=files', 920)
  await expect(page.getByTestId('agent-instructions')).toBeVisible()
  await expect(studioTab(page, /^主指令/)).toHaveAttribute('aria-selected', 'true')
  await expect(page.locator('[data-studio-tab="files"]')).toHaveCount(0)
  await expect(page.getByTestId('agent-files-panel')).toHaveCount(0)
  await page.getByRole('button', { name: '向右滚动配置标签' }).click()
  await expect(studioTab(page, /^模型组/)).toBeInViewport({ ratio: 0.99 })
  await page.getByRole('button', { name: '向左滚动配置标签' }).click()
  await studioTab(page, /^主指令/).press('ArrowRight')
  await addSkill(page, 'discard-me')
  const bar = page.locator('[data-test="studio-name-bar"]')
  await expect(bar.locator('[data-test="studio-save"]')).toBeEnabled()
  await expect(bar.getByTestId('agent-switcher-trigger')).toBeVisible()
  await expect.poll(() => bar.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await bar.getByTestId('studio-discard').click()
  await page.getByRole('dialog').getByRole('button', { name: '放弃修改' }).click()
  await expect(page.getByTestId('skill-edit-discard-me')).toHaveCount(0)
  await bar.getByTestId('studio-history').click()
  await expect(page.getByTestId('history-file-filter')).toBeVisible()
})

test('new agents expose removable cache paths in the existing environment editor', async ({ page }) => {
  let persisted = AGENTS[0]
  await openStudio(page, '/agents', 1280, undefined, () => [persisted])
  await routeApi(page, '**/api/agents', async route => {
    if (route.request().method() !== 'POST') return route.fallback()
    persisted = route.request().postDataJSON()
    await route.fulfill({ json: persisted })
  })
  await routeApi(page, '**/api/agents/cache-agent', async route => {
    persisted = route.request().postDataJSON()
    await route.fulfill({ json: { status: 'saved' } })
  })
  await openSwitcher(page)
  await page.getByTestId('agent-tree-create-agent').click()
  await page.locator('#wiz-name-input').fill('cache-agent')
  const next = page.getByRole('button', { name: /^下一步/ })
  await next.click()
  await page.getByTestId('model-binding-configuration-select').locator('[data-test="app-select-trigger"]').click()
  await page.locator('[data-test="app-select-option-opencode-team-model"]').click()
  await next.click()
  await page.getByRole('button', { name: /创建并进入 Studio/ }).click()
  await expect(page.getByTestId('agent-switcher-trigger')).toHaveText('cache-agent')
  await studioTab(page, /^环境变量/).click()
  for (const key of ['GOCACHE', 'GOMODCACHE', 'PIP_CACHE_DIR', 'UV_CACHE_DIR', 'PNPM_CONFIG_STORE_DIR']) {
    await page.getByRole('button', { name: `移除变量 ${key}`, exact: true }).click()
  }
  const save = page.locator('[data-test="studio-save"]')
  await save.click()
  await expect(save).toHaveText('已保存')
  expect(persisted.env).toEqual({})
  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents?agent=cache-agent&studioTab=env')}`)
  await waitForStudio(page)
  await expect(page.getByTestId('agent-switcher-trigger')).toHaveText('cache-agent')
  await expect(page.getByRole('button', { name: '添加环境变量' })).toBeVisible()
  await expect(page.locator('[data-test="env-key"]')).toHaveCount(0)
})

test('environment and model changes preserve custom files across tabs', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const custom = { path: 'rules/custom.md', content: 'Custom rule' }
  await openStudio(page, '/agents?agent=alpha&studioTab=env', 1440, custom)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const add = page.getByRole('button', { name: '添加环境变量' })
  await expect(add).toBeVisible({ timeout: 15_000 })
  await expect(add).toHaveCSS('transition-duration', '0s')
  const toolbar = page.locator('[data-test="studio-name-bar"]')
  await expect(toolbar).toBeVisible()
  await expect(toolbar).toHaveCSS('padding-bottom', '10px')
  await expect(toolbar).not.toContainText(/opencode/i)
  await add.click()
  await expect(page.getByPlaceholder('KEY', { exact: true })).toBeFocused()
  await page.getByPlaceholder('KEY', { exact: true }).fill('FEATURE')
  await page.getByPlaceholder('value', { exact: true }).fill('on')
  await page.getByRole('button', { name: '原始 JSON' }).click()
  await page.getByRole('button', { name: '表单编辑' }).click()
  await expect(page.getByPlaceholder('KEY', { exact: true })).toHaveValue('FEATURE')

  const replacement = { ...MODEL_CONFIGURATION, id: 'review-model', name: 'Review model' }
  await routeApi(page, '**/api/installation/model-configurations', route => route.fulfill({ json: { items: [MODEL_CONFIGURATION, replacement] } }))
  await studioTab(page, /^模型组/).click()
  const model = page.getByTestId('model-binding-configuration-select')
  await expect(model).toContainText(MODEL_CONFIGURATION.name)
  await expect(model.getByTestId('model-binding-configuration-meta')).toHaveText('deepseek-chat')
  await expect(model.locator('[data-provider-logo="deepseek"]')).toBeVisible()
  await model.locator('[data-test="app-select-trigger"]').click()
  const modelSave = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="app-select-option-review-model"]').click()
  await expect(model).toContainText(replacement.name)
  const selected = (await modelSave).postDataJSON()
  expect(selected.env).not.toHaveProperty('FEATURE')
  expect(selected.modelBinding.configurationId).toBe(replacement.id)
  expect(selected.acpBackend).toBe('opencode')
  await expect(studioTab(page, /^环境变量/).locator('[data-test="tab-unsaved"]')).toBeVisible()
  await studioTab(page, /^主指令/).click()
  await expect(page.getByTestId('agent-instructions')).toBeVisible()
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-name-bar"] [data-test="studio-export"]').press('ControlOrMeta+s')
  const body = (await saved).postDataJSON()
  expect(body.env.FEATURE).toBe('on')
  expect(body.modelBinding).toMatchObject({ kind: 'configuration', configurationId: replacement.id })
  expect(body.files).toEqual([...AGENTS[0].files, custom])
  await expect(page.locator('[data-test="studio-save"]')).toHaveText('已保存')
})

test('an automatic icon save retries independently, then switching saves the remaining draft', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=env', 1100)
  const writes: (typeof AGENTS[number])[] = []
  let persisted = AGENTS[0]
  await routeApi(page, '**/api/agents/alpha', async route => {
    const body = route.request().postDataJSON()
    writes.push(body)
    if (writes.length === 1) return route.fulfill({ status: 503, json: { message: 'temporarily unavailable' } })
    persisted = body
    await route.fulfill({ json: { status: 'saved' } })
  })
  await routeApi(page, '**/api/agents', route => route.fulfill({ json: [persisted, AGENTS[1]] }))
  await page.getByRole('button', { name: '添加环境变量' }).click()
  await page.getByPlaceholder('KEY', { exact: true }).fill('EXAMPLE_FLAG')
  await page.getByPlaceholder('value', { exact: true }).fill('draft')
  await page.locator('[data-test="agent-identity-mark"]').click()
  await page.locator('[data-test="agent-identity-icon-plane"]').click()
  const failure = page.locator('[data-test="studio-autosave-error"]')
  await expect(failure).toContainText('自动保存失败')
  await failure.getByRole('button', { name: '重试' }).click()
  await expect(failure).toHaveCount(0)
  await expect(page.locator('[data-test="studio-save"]')).toBeEnabled()
  expect(writes).toHaveLength(2)
  expect(persisted).toMatchObject({ icon: { iconId: 'plane' } })
  expect(persisted.env).toEqual({})
  await openSwitcher(page)
  await agentRow(page, 'beta').click()
  await page.getByRole('button', { name: '保存并切换' }).click()
  await expect(page.getByTestId('agent-switcher-trigger')).toHaveText('beta')
  expect(writes).toHaveLength(3)
  expect(persisted).toMatchObject({ name: 'alpha', icon: { iconId: 'plane' }, env: { EXAMPLE_FLAG: 'draft' } })
  await openSwitcher(page)
  await agentRow(page, 'alpha').click()
  await expect(page.getByTestId('agent-switcher-trigger')).toHaveText('alpha')
  await page.reload()
  await waitForStudio(page)
  await expect(page.getByPlaceholder('value', { exact: true })).toHaveValue('draft')
})

test('mobile Studio returns to instructions and keeps the unsaved choices across tabs', async ({ page }) => {
  await openStudio(page, '/agents?agent=alpha&studioTab=env', 390)
  await routeApi(page, '**/api/agents/alpha', route => route.fulfill({ json: { status: 'ok' } }))
  const back = page.getByTestId('studio-mobile-back-instructions')
  await expect(back).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('button', { name: '添加环境变量' })).toHaveCount(0)
  await back.click()
  const code = page.getByTestId('agent-instructions').locator('.monaco-editor .view-lines')
  await code.click()
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.insertText('My instructions')
  await expect(code).toContainText('My instructions')
  await studioTab(page, /^模型组/).click()
  await expect(back).toBeVisible()
  await expect(page.getByTestId('agent-runtime-bindings')).toHaveCount(0)
  await back.click()
  await expect(code).toContainText('My instructions')
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha'))
  await page.locator('[data-test="studio-save"]').click()
  const body = (await saved).postDataJSON()
  expect(body.files).toEqual([{ path: 'AGENTS.md', content: 'My instructions' }])
  expect(body.modelBinding).toMatchObject(AGENTS[0].modelBinding)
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
  const saved = page.waitForRequest(r => r.method() === 'PUT' && r.url().endsWith('/api/agents/alpha')
    && r.postDataJSON().capabilities?.tools?.join() === 'create_session')
  await send.click()
  await expect(panel.getByRole('switch')).toHaveCount(1)
  await expect(panel.getByTestId('caps-tool-create_session')).toBeChecked()
  expect((await saved).postDataJSON().capabilities).toEqual({ tools: ['create_session'] })
  await expect(page.locator('[data-test="studio-save"]')).toHaveCount(0)
})

test('empty catalogs only offer create and import', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockInstallationApi(page)
  await page.goto(`/installation-config.html?view=${encodeURIComponent('/agents')}`)
  await dismissOnboardingIfOpen(page)
  await expect(page.getByTestId('agent-studio-empty')).toBeVisible()
  const empty = page.getByTestId('agent-studio-empty')
  await expect(empty.getByRole('button')).toHaveCount(2)
  await expect(page.getByTestId('agent-studio-empty-create')).toBeVisible()
  await expect(page.getByTestId('agent-studio-empty-import')).toBeVisible()
})
