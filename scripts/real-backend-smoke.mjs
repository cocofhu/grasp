// Browser half of real-backend-smoke.py. Settings: base URL, setup code,
// credentials, the web directory that provides Playwright, and an output dir.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { join } from 'node:path'

const input = JSON.parse(await readFile(process.argv[2], 'utf8'))
const { chromium } = createRequire(join(input.web, 'package.json'))('playwright')

const folderName = 'Backend smoke folder'
const pages = [
  '/dashboard', '/artifacts', '/solo', '/agents',
  '/sandboxes', '/notifications', '/stats', '/settings', '/settings/projects',
  '/settings/credentials', '/settings/audit', '/settings/account', '/settings/ssh-keys',
]

const failures = []
const browser = await chromium.launch()
try {
  const context = await browser.newContext()
  const page = await context.newPage()
  let current = 'login'
  page.on('pageerror', error => failures.push(`${current}: page error: ${error.message}`))
  page.on('response', response => {
    const path = new URL(response.url()).pathname
    if (response.status() >= 500 && /^\/(api|v1|public|embed-api)\//.test(path)) {
      failures.push(`${current}: ${response.request().method()} ${path} -> ${response.status()}`)
    }
  })

  await page.goto(input.base + '/login')
  await page.locator('#setup-code').fill(input.setupCode)
  await page.locator('#username').fill(input.username)
  await page.locator('#password').fill(input.password)
  await page.locator('form button[type="submit"]').click()
  await page.waitForURL(url => !url.pathname.startsWith('/login'), { timeout: 20_000 })
  const me = await context.request.get(input.base + '/api/auth/me')
  assert.equal(me.status(), 200, 'session after first-run setup')

  const folders = input.base + '/api/folders'
  const list = async () => {
    const response = await context.request.get(folders)
    assert.ok(response.ok(), 'list folders')
    return (await response.json()).folders
  }
  assert.equal((await list()).length, 1, 'one personal folder after setup')
  const requestId = randomUUID()
  const create = async () => {
    const saved = await context.request.post(folders, {
      data: { requestId, name: folderName, repos: [] },
    })
    assert.ok(saved.ok(), `save folder: ${saved.status()} ${await saved.text()}`)
    return (await saved.json()).id
  }
  const id = await create()
  assert.ok(id, 'saved folder has an ID')
  assert.equal(await create(), id, 'retry returns the original folder')
  assert.equal((await list()).filter(folder => folder.id === id).length, 1, 'no duplicate folders')

  for (const path of pages) {
    current = path
    const before = failures.length
    await page.goto(input.base + path)
    await page.waitForLoadState('load')
    await page.waitForTimeout(1_500)
    const location = new URL(page.url()).pathname
    if (location.startsWith('/login')) failures.push(`${path}: redirected to the login page`)
    const text = (await page.locator('#app').innerText()).trim()
    if (text.length < 20) failures.push(`${path}: page did not render`)
    if (path === '/dashboard' && !text.includes(folderName)) failures.push(`${path}: saved folder is not listed`)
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
