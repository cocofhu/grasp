// Browser half of real-backend-smoke.py. Settings: base URL, setup code,
// credentials, the web directory that provides Playwright, and an output dir.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { join } from 'node:path'

const input = JSON.parse(await readFile(process.argv[2], 'utf8'))
const { chromium } = createRequire(join(input.web, 'package.json'))('playwright')

const projectName = 'Backend smoke project'
const pages = [
  '/dashboard', '/artifacts', '/agents',
  '/sandboxes', '/notifications', '/stats', '/settings', '/settings/repositories',
  '/settings/credentials', '/settings/audit', '/settings/account', '/settings/ssh-keys',
]

// Observe the browser's own requests. A ready server alone does not mean the
// anonymous session, first-run status and lazy login view have all loaded.
async function openSetup(page) {
  const status = new Map()
  function record(request, outcome) {
    const path = new URL(request.url()).pathname
    if (['/login', '/api/auth/me', '/api/auth/setup'].includes(path) ||
        (path.startsWith('/assets/') && outcome !== 200 && outcome !== 304)) {
      status.set(path, outcome)
    }
  }
  const onResponse = response => record(response.request(), response.status())
  const onFailed = request => record(request, 'failed')
  page.on('response', onResponse)
  page.on('requestfailed', onFailed)
  try {
    const [setup] = await Promise.all([
      page.waitForResponse(input.base + '/api/auth/setup'),
      page.goto(input.base + '/login'),
    ])
    assert.equal(setup.status(), 200, 'read first-run status')
    assert.equal((await setup.json()).required, true, 'fresh database requires setup')
    await page.locator('#setup-code').waitFor({ state: 'visible' })
  } catch (error) {
    // No query strings, form values, cookies or response bodies in CI logs.
    console.error('First-run page failed to load', Object.fromEntries(status))
    throw error
  } finally {
    page.off('response', onResponse)
    page.off('requestfailed', onFailed)
  }
}

const failures = []
const browser = await chromium.launch()
try {
  const context = await browser.newContext()
  const page = await context.newPage()
  let current = 'login'
  const artifacts = input.plugins.includes('artifact')
  page.on('request', request => {
    const path = new URL(request.url()).pathname
    if (!artifacts && path.startsWith('/api/artifacts')) failures.push(`${current}: unexpected request ${path}`)
  })
  page.on('pageerror', error => failures.push(`${current}: page error: ${error.message}`))
  page.on('response', response => {
    const path = new URL(response.url()).pathname
    if (response.status() >= 500 && /^\/(api|v1|public|embed-api)\//.test(path)) {
      failures.push(`${current}: ${response.request().method()} ${path} -> ${response.status()}`)
    }
  })

  await openSetup(page)
  await page.locator('#setup-code').fill(input.setupCode)
  await page.locator('#username').fill(input.username)
  await page.locator('#password').fill(input.password)
  await page.locator('form button[type="submit"]').click()
  await page.waitForURL(url => !url.pathname.startsWith('/login'), { timeout: 20_000 })
  const me = await context.request.get(input.base + '/api/auth/me')
  assert.equal(me.status(), 200, 'session after first-run setup')

  const projects = input.base + '/api/projects'
  const list = async () => {
    const response = await context.request.get(projects)
    assert.ok(response.ok(), 'list projects')
    return (await response.json()).projects
  }
  assert.deepEqual(await list(), [], 'listing projects leaves a new account empty')
  const requestId = randomUUID()
  const create = async () => {
    const saved = await context.request.post(projects, {
      data: { requestId, name: projectName, repos: [], icon: { type: 'preset', name: 'leaf', color: 4 } },
    })
    assert.ok(saved.ok(), `save project: ${saved.status()} ${await saved.text()}`)
    return (await saved.json()).id
  }
  const id = await create()
  assert.ok(id, 'saved project has an ID')
  assert.equal(await create(), id, 'retry returns the original project')
  assert.deepEqual((await list()).map(project => project.id), [id], 'only the requested project exists')

  assert.equal((await list())[0].icon.name, 'leaf')
  const icon = { type: 'icon', name: 'task', color: 6 }
  const edited = await context.request.patch(projects + '/' + id + '/icon', { data: icon })
  assert.ok(edited.ok(), 'update project icon')
  assert.equal(await create(), id, 'project retry after editing still returns the same ID')
  assert.deepEqual((await list())[0].icon, icon, 'project retry preserves the edited icon')

  for (const path of pages) {
    current = path
    const before = failures.length
    await page.goto(input.base + path)
    await page.waitForLoadState('load')
    await page.waitForTimeout(1_500)
    const location = new URL(page.url()).pathname
    const expected = path === '/artifacts' && !artifacts ? '/dashboard' : path
    if (location !== expected) failures.push(`${path}: expected ${expected}, got ${location}`)
    if (path === '/artifacts') {
      assert.equal(await page.getByTestId('artifacts-breadcrumb').isVisible(), artifacts, 'artifact page')
      if (!artifacts) {
        for (const endpoint of ['/api/artifacts?page=1&pageSize=1', '/embed/sessions/smoke/artifacts']) {
          assert.equal((await context.request.get(input.base + endpoint)).status(), 404, endpoint)
        }
      }
    }
    const text = (await page.locator('#app').innerText()).trim()
    if (text.length < 20) failures.push(`${path}: page did not render`)
    if (path === '/dashboard' && !text.includes(projectName)) failures.push(`${path}: saved project is not listed`)
    if (failures.length > before) {
      await page.screenshot({ path: join(input.output, path.replaceAll('/', '_') + '.png'), fullPage: true })
    }
    console.log(`${failures.length > before ? 'FAIL' : 'ok  '} ${path}`)
  }
} catch (error) {
  failures.push(String(error))
} finally {
  await browser.close()
}

for (const failure of failures) console.error(failure)
process.exitCode = failures.length ? 1 : 0
