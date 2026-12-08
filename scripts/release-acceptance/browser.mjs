import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { join } from 'node:path'

const input = JSON.parse(await readFile(process.argv[2], 'utf8'))
const fromWeb = createRequire(join(input.web, 'package.json'))
const { chromium, webkit } = fromWeb('playwright')

function observed(page, path) {
  return page.waitForResponse(response => {
    return response.request().method() === 'GET' && new URL(response.url()).pathname === path
  })
}

async function checkBrowser(engine, name) {
  const browser = await engine.launch()
  try {
    const workspace = await browser.newContext()
    const login = await workspace.request.post(input.base + '/api/auth/login', {
      data: { username: input.username, password: input.password },
    })
    assert.equal(login.status(), 200, 'workspace login')
    const runPage = await workspace.newPage()
    const read = observed(runPage, '/api/runs/' + input.fixture.run)
    await runPage.goto(input.base + '/runs/' + input.fixture.run)
    const run = await read
    assert.equal(run.status(), 200, 'Run detail from the real server')
    const detail = await run.json()
    assert.equal((detail.run ?? detail).id, input.fixture.run)

    const visitor = await browser.newContext()
    const sharedPage = await visitor.newPage()
    const load = observed(sharedPage, '/public/approvals/preview')
    await sharedPage.goto(input.base + '/public/approvals#t=' + encodeURIComponent(input.fixture.share_token))
    const approval = await load
    assert.equal(approval.status(), 200, 'public share from an unauthenticated browser')
    assert.equal((await approval.json()).status, 'active')
    await sharedPage.getByTestId('public-gate-workbench').waitFor({ state: 'visible' })
    console.log(name + ': persisted Run detail and public share passed')
  } finally {
    await browser.close()
  }
}

for (const [engine, name] of [[chromium, 'Chromium'], [webkit, 'WebKit']]) {
  try {
    await checkBrowser(engine, name)
  } catch (error) {
    console.error(name + ': ' + error)
    process.exitCode = 1
  }
}
