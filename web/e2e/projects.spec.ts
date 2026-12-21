import { expect, test, type Page } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { mockInstallationApi } from './helpers/installationApiDefaults'

const root = { id: 'root', name: 'root', projectId: 'shop', ready: true, repos: [] }
const mobile = { ...root, id: 'mobile', name: 'Mobile', parentId: root.id }
const shop = { id: 'shop', name: 'Shop', defaultSpaceId: root.id, spaces: [root, mobile] }

async function openSidebar(page: Page) {
  if (page.viewportSize()!.width > 940) return page.getByTestId('app-shell-sidebar-slot')
  await page.getByTestId('floating-nav-ball').click()
  return page.getByTestId('mobile-nav-drawer')
}

test('the home project stays beside Send and keeps drafts separate even with a long name', async ({ page }) => {
  await mockInstallationApi(page)
  const notes = { ...root, id: 'home', name: 'Notes', projectId: 'notes' }
  const name = 'Shop · checkout and payment integration for the mobile storefront'
  const projects = [
    { id: 'notes', name: 'Notes', defaultSpaceId: notes.id, spaces: [notes] },
    { ...shop, name },
  ]
  await routeApi(page, '**/api/projects', (route) => route.fulfill({ json: { projects } }))
  await page.goto('/installation-config.html?view=/dashboard')
  const input = page.getByTestId('home-input')
  const toolbar = page.getByTestId('composer-shell-toolbar')
  const picker = toolbar.getByTestId('home-project-trigger')
  await expect(picker).toContainText('Notes')
  await input.fill('Notes draft')
  await picker.click()
  const panel = page.getByTestId('home-project-panel')
  await expect(panel).toBeInViewport({ ratio: 1 })
  await expect(panel.locator('[data-icon=project]')).toHaveCount(2)
  await panel.getByRole('option').filter({ hasText: name }).click()
  await expect(picker).toContainText(name)
  await expect(input).toHaveValue('')
  const project = (await picker.boundingBox())!
  const send = (await toolbar.getByTestId('home-send').boundingBox())!
  expect(project.x + project.width).toBeLessThanOrEqual(send.x)
  expect(Math.abs(project.y + project.height / 2 - send.y - send.height / 2)).toBeLessThan(2)
  expect(await toolbar.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await picker.click()
  await panel.getByRole('option').first().click()
  await expect(input).toHaveValue('Notes draft')
})

test('the home composer keeps room for a multiline request and grows with longer drafts', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await page.goto('/installation-config.html?view=/dashboard')
  const input = page.getByTestId('home-input')
  await expect(input).toBeEditable()
  await page.evaluate(() => document.fonts.ready)
  const toolbar = page.getByTestId('composer-shell-toolbar')
  const initial = await input.evaluate(el => el.clientHeight)
  const toolbarTop = (await toolbar.boundingBox())!.y
  await input.fill('One\nTwo\nThree\nFour')
  await expect.poll(() => input.evaluate(el => el.scrollHeight)).toBeLessThanOrEqual(initial + 1)
  expect((await toolbar.boundingBox())!.y).toBeCloseTo(toolbarTop, 0)
  await input.fill('One\nTwo\nThree\nFour\nFive')
  await expect.poll(() => input.evaluate(el => el.clientHeight)).toBeGreaterThan(initial)
  await input.clear()
  await expect.poll(() => input.evaluate(el => el.clientHeight)).toBe(initial)
})

test('a short phone leaves room for the navigation button below the last project', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 568 })
  await mockInstallationApi(page)
  const notes = { id: 'notes', name: 'Notes', defaultSpaceId: 'home', spaces: [{ ...root, id: 'home', projectId: 'notes' }] }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop, notes] } }))
  await page.goto('/installation-config.html?view=/dashboard')
  const create = page.getByTestId('dashboard').locator('.project-cards .create')
  const ball = page.getByTestId('floating-nav-ball')
  await expect(create).toBeVisible()
  await expect(ball).toBeVisible()
  await page.evaluate(() => document.fonts.ready)
  const box = (await create.boundingBox())!
  expect(box.y + box.height).toBeLessThan((await ball.boundingBox())!.y)
  await create.click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
})

test('New request focuses the composer and keeps its draft and project across navigation', async ({ page }) => {
  await mockInstallationApi(page)
  const notes = { id: 'notes', name: 'Notes', defaultSpaceId: 'home', spaces: [{ ...root, id: 'home', projectId: 'notes' }] }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop, notes] } }))
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const input = page.getByTestId('home-input')
  await page.getByTestId('project-card').filter({ hasText: 'Notes' }).click()
  await input.fill('Save for later')
  const sidebar = await openSidebar(page)
  const action = sidebar.getByRole('button', { name: 'New request', exact: true })
  await action.click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('Save for later')
  await openSidebar(page)
  await sidebar.locator('a[href="/stats"]').click()
  await expect(page.getByTestId('token-analytics-page')).toBeVisible()
  await expect(page.getByTestId('home-input')).toHaveCount(0)
  await openSidebar(page)
  await action.click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('Save for later')
  await expect(page.getByTestId('home-project-trigger')).toContainText('Notes')
})

test('the first project is opt-in and opens an empty, usable composer', async ({ page }) => {
  await mockInstallationApi(page)
  const requests: unknown[] = []
  await routeApi(page, '**/api/projects', async route => {
    if (route.request().method() === 'POST') {
      requests.push(route.request().postDataJSON())
      return route.fulfill({ json: shop })
    }
    return route.fulfill({ json: { projects: requests.length ? [shop] : [] } })
  })
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: [] }))
  await page.goto('/installation-config.html?view=/dashboard')
  const create = page.getByTestId('home-new-project')
  await expect(create).toBeVisible()
  await expect(page.getByTestId('home-input')).toHaveCount(0)
  expect(requests).toEqual([])
  const emptySidebar = await openSidebar(page)
  await emptySidebar.getByTestId('nav-new-request').click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('workspace-name')).toHaveCount(0)
  expect(requests).toEqual([])
  await create.click()
  await page.getByTestId('workspace-name').fill('Shop')
  await page.getByTestId('workspace-create').click()
  await expect(page.getByTestId('home-input')).toBeEnabled()
  await expect(page.getByTestId('home-project-trigger')).toContainText('Shop')
  expect(requests).toEqual([{ name: 'Shop', repos: [], requestId: expect.any(String) }])
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('project-group')).toHaveCount(0)
  await expect(sidebar.getByTestId('space-toggle-root')).toHaveText('Shop')
  await expect(sidebar.getByTestId('space-toggle-root').locator('[data-icon=project]')).toBeVisible()
  const heading = sidebar.locator('.project-heading')
  await expect(heading.getByRole('link')).toHaveCount(0)
  await expect(heading.getByTestId('search-chats')).toBeVisible()
  await heading.getByTestId('new-project-action').click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
})

test('clearing a failed default checkout retries the remote branch before enabling chat', async ({ page }) => {
  await mockInstallationApi(page)
  const repo = { repositoryId: 'api', repoDirName: 'api', name: 'API', branch: 'typo', ready: false, error: 'cloneFailed' }
  let created = false
  let ready = false
  const checkout = () => ({ ...root, ready, repos: [ready ? { ...repo, ready, branch: 'main', error: '' } : repo] })
  const project = () => ({ ...shop, spaces: [checkout()] })
  const retries: unknown[] = []
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: [{ id: 'api', name: 'API' }] }))
  await routeApi(page, '**/api/projects', route => {
    if (route.request().method() === 'POST') {
      created = true
      return route.fulfill({ json: project() })
    }
    return route.fulfill({ json: { projects: created ? [project()] : [] } })
  })
  await routeApi(page, '**/api/projects/shop/spaces/root/retry', route => {
    retries.push(route.request().postDataJSON())
    ready = true
    return route.fulfill({ json: checkout() })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  await page.getByTestId('home-new-project').click()
  await page.getByTestId('workspace-name').fill('Shop')
  await page.getByRole('checkbox', { name: 'API' }).check()
  await page.getByLabel('Branch', { exact: true }).fill('typo')
  await page.getByTestId('workspace-create').click()
  const panel = page.getByTestId('space-retry')
  await expect(panel.locator('input')).toHaveCount(1)
  const branch = panel.getByLabel('Branch', { exact: true })
  await expect(branch).toHaveValue('typo')
  await branch.fill('')
  await panel.getByTestId('retry-checkouts').click()
  await expect(panel).toHaveCount(0)
  expect(retries).toEqual([{ repos: [{ repositoryId: 'api', branch: '' }] }])
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('home-input')).toBeEnabled()
})

test('New chat offers project creation when the account has no projects', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [] } }))
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: [] }))
  await page.goto('/installation-config.html?view=' + encodeURIComponent('/dashboard?new=1'))
  await expect(page.getByTestId('conversation-create-modal')).toHaveCount(0)
  await page.getByTestId('chat-new-project').click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
  await expect(page.getByTestId('chat-new-project')).toHaveCount(0)
})

test('chat search stays in the sidebar, and the retired list opens home', async ({ page }) => {
  await mockInstallationApi(page)
  const chat = { id: 'abc', projectId: shop.id, spaceId: root.id, title: 'Current chat', agentName: 'Builder', status: 'running', busy: true }
  const history = { ...chat, id: 'old', title: 'Old notes', status: 'closed', busy: false, workspaceDeleted: true }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/conversations', route => route.fulfill({ json: { sessions: [chat, history] } }))
  await page.goto('/installation-config.html?view=/conversations')
  const home = page.getByTestId('dashboard')
  await expect(home).toBeVisible()
  await page.getByTestId('home-input').fill('Unsent draft')
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('project-chat-abc')).toBeVisible()
  await expect(home).not.toContainText(chat.title)
  await expect(page.getByTestId('conversation-list')).toHaveCount(0)
  await expect(page.locator('a[href="/conversations"]')).toHaveCount(0)
  await sidebar.getByTestId('search-chats').click()
  const search = sidebar.getByRole('searchbox')
  await expect(search).toBeFocused()
  await expect(sidebar.getByTestId('chat-result-old')).toHaveAttribute('href', '/conversations/old')
  await search.fill('current')
  await expect(sidebar.getByTestId('chat-result-abc')).toHaveAttribute('href', '/conversations/abc')
  await expect(sidebar.getByTestId('project-chat-abc')).toHaveCount(0)
  await search.press('Escape')
  await expect(sidebar.getByTestId('search-chats')).toBeFocused()
  await expect(sidebar.getByTestId('project-chat-abc')).toBeVisible()
  await sidebar.getByTestId('status-metrics-compact-run').click()
  await expect(sidebar.getByTestId('chat-result-abc')).toBeVisible()
  await expect(sidebar.getByTestId('chat-result-old')).toHaveCount(0)
  await sidebar.getByRole('searchbox').press('Escape')
  const child = sidebar.locator('.space-heading').filter({ has: page.getByTestId('space-toggle-mobile') })
  if (await page.evaluate(() => matchMedia('(hover: hover)').matches)) await child.hover()
  await child.locator('a.compose').click()
  const modal = page.getByTestId('conversation-create-modal')
  await expect(modal.locator('select').first()).toHaveValue('mobile')
  await page.keyboard.press('Escape')
  await expect(modal).toHaveCount(0)
  await expect(page.getByTestId('home-input')).toHaveValue('Unsent draft')
})

test('the sidebar shows branches only on child workspaces and omits chat models and times', async ({ page }) => {
  await mockInstallationApi(page)
  const repos = ['web', 'api'].map(name => ({ repositoryId: name, repoDirName: name, name, branch: 'main', ready: true }))
  const child = { ...mobile, name: '菜单改版', repos: repos.map(repo => ({ ...repo, branch: 'menu-v2' })) }
  const project = { ...shop, name: '周末咖啡馆', spaces: [{ ...root, repos }, child] }
  const chat = {
    id: 'intro', projectId: shop.id, spaceId: root.id, title: '从这里开始 · 网页和菜单', agentName: 'Builder',
    status: 'running', backend: 'opencode', initialModelId: 'deepseek/deepseek-flash', createdAt: new Date().toISOString(),
  }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/conversations', route => route.fulfill({ json: { sessions: [chat] } }))
  await page.goto('/installation-config.html?view=/dashboard')
  const sidebar = await openSidebar(page)
  const toggle = sidebar.getByTestId('space-toggle-root')
  await expect(toggle.getByTestId('space-branches-root')).toHaveCount(0)
  await expect(toggle).toHaveText(project.name)
  await expect(toggle).toHaveAccessibleName(project.name)
  const childToggle = sidebar.getByTestId('space-toggle-mobile')
  const branch = childToggle.getByTestId('space-branches-mobile')
  await expect(branch).toHaveText('menu-v2')
  await expect(branch).toHaveAttribute('title', 'web · menu-v2\napi · menu-v2')
  await page.evaluate(() => document.fonts.ready)
  const bounds = await childToggle.evaluate(el => {
    const title = el.querySelector<HTMLElement>('.space-title')!
    const badge = el.querySelector('.space-branch')!.getBoundingClientRect()
    const rect = title.getBoundingClientRect()
    return { fullName: title.scrollWidth <= title.clientWidth, inline: rect.right < badge.left && badge.top < rect.bottom && badge.bottom > rect.top }
  })
  expect(bounds).toEqual({ fullName: true, inline: true })
  const link = sidebar.getByTestId('project-chat-intro')
  await expect(link).toHaveAttribute('title', chat.title + ' · OpenCode')
  await expect(link.locator('.vendor-mark')).toHaveCount(0)
  await expect(link).not.toContainText(/deepseek|flash/i)
  await expect(link.locator('time')).toHaveCount(0)
  await expect(link).toHaveText(chat.title)
  const actions = sidebar.getByTestId('chat-actions-intro-trigger')
  if (await page.evaluate(() => matchMedia('(hover: hover) and (pointer: fine)').matches)) {
    const initialWidth = await link.locator('.chat-title').evaluate(el => el.clientWidth)
    await link.hover()
    await expect(actions).toHaveCSS('opacity', '1')
    await expect.poll(() => link.locator('.chat-title').evaluate(el => el.clientWidth)).toBeLessThan(initialWidth)
  }
  const titleBox = await link.locator('.chat-title').boundingBox()
  const menuBox = await actions.boundingBox()
  expect(titleBox!.x + titleBox!.width).toBeLessThanOrEqual(menuBox!.x)
  await toggle.click()
  await expect(link).toHaveCount(0)
  await expect(toggle).toHaveText(project.name)
  await expect(childToggle).toHaveCount(0)
  await toggle.click()
  await expect(branch).toBeVisible()
})

test('project expansion preserves the draft and an agent-created conversation opens without resending its task', async ({ page }) => {
  await mockInstallationApi(page)
  const source = {
    id: 'source',
    title: 'Checkout',
    userId: 'installation-config-test',
    agentName: 'Assistant',
    projectId: shop.id,
    spaceId: root.id,
    status: 'running',
    busy: false,
    waiting: 0,
  }
  const target = {
    ...source,
    id: 'target',
    spaceId: mobile.id,
    sourceSessionId: source.id,
    agentName: 'Reviewer',
    title: 'Review',
  }
  const requests: Array<{ path: string; data: Record<string, unknown> }> = []
  let started = false
  await routeApi(page, '**/api/projects', (route) => route.fulfill({ json: { projects: [shop] } }))
  const modelBinding = { kind: 'configuration', configurationId: 'shared' }
  await routeApi(page, '**/api/installation/credentials', (route) =>
    route.fulfill({ json: { items: [{ id: 'key', configured: true }] } }),
  )
  await routeApi(page, '**/api/installation/model-configurations', (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: 'shared',
            name: 'Shared',
            state: 'active',
            backend: 'claude_code',
            binding: { kind: 'platform', credentialId: 'key', modelId: 'model-a' },
          },
        ],
      },
    }),
  )
  await routeApi(page, '**/api/acp-backends/*/models*', (route) =>
    route.fulfill({ json: { models: [{ id: 'model-a', name: 'Model A' }] } }),
  )
  await routeApi(page, '**/api/agents', (route) =>
    route.fulfill({
      json: [
        { name: 'Assistant', modelBinding, capabilities: { tools: ['agent_handoff'] } },
        { name: 'Reviewer', modelBinding },
      ],
    }),
  )
  await routeApi(page, '**/api/conversations**', async (route) => {
    const path = new URL(route.request().url()).pathname
    const post = route.request().method() === 'POST'
    if (post) requests.push({ path, data: route.request().postDataJSON() })
    if (path === '/api/conversations') {
      if (post) return route.fulfill({ json: source })
      return route.fulfill({
        json: { sessions: started ? [target, source] : [source], maxSandboxes: 5, usedSandboxes: 1 },
      })
    }
    if (path.endsWith('/target/messages')) {
      return route.fulfill({ json: { messages: [{ id: 'task', role: 'user', content: 'Review totals' }], hasMore: false } })
    }
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/turns')) return route.fulfill({ json: { userMsgId: 'sent', waiting: 0 } })
    return route.fulfill({ json: path.endsWith('/source') ? source : target })
  })

  let announce: (() => void) | undefined
  await page.routeWebSocket('**/api/conversations/*/chat*', (socket) => {
    if (socket.url().includes('/source/')) {
      announce = () => {
        started = true
        socket.send(JSON.stringify({ type: 'session', event: 'workspace_changed' }))
      }
    }
    socket.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await page.goto('/installation-config.html?view=/dashboard')
  const home = page.getByTestId('home-input')
  await expect(home).toBeEnabled()
  await home.fill('    Inspect totals  \n')
  if (page.viewportSize()!.width > 940) {
    const toggle = page.getByTestId('space-toggle-root')
    await expect(toggle).toHaveText('Shop')
    await expect(toggle.locator('[data-icon="project"]')).toBeVisible()
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await expect(toggle.locator('[data-icon="chevron-down"]')).toBeVisible()
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await expect(toggle.locator('[data-icon="chevron-right"]')).toBeVisible()
    await expect(page.getByTestId('project-chat-source')).toHaveCount(0)
    await expect(home).toHaveValue('    Inspect totals  \n')
    await toggle.click()
    await expect(page.getByTestId('project-chat-source').locator('.conversation-dot')).toBeVisible()
  }
  await page.getByTestId('home-send').click()
  const composer = page.getByTestId('conversation-input')
  await expect(composer).toBeEnabled()
  await expect.poll(() => requests.length).toBe(2)
  await expect.poll(() => !!announce).toBe(true)
  await composer.fill('Keep this source note')
  announce!()
  await expect(page.getByTestId('conversation-options-trigger')).toHaveCount(0)
  const info = page.getByTestId('sandbox-info-panel')
  const toggle = page.getByTestId('sandbox-info-toggle')
  await toggle.click()
  await expect(info.getByTestId('conversation-inspect')).toBeVisible()
  await expect(info.getByTestId('conversation-child')).toBeVisible()
  await info.getByTestId('conversation-close').click()
  await expect(info).toHaveCount(0)
  await expect(page.getByTestId('conversation-close-modal')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('conversation-close-modal')).toHaveCount(0)
  await toggle.click()
  const link = info.getByTestId('handoff-conversation')
  await expect(link).toContainText('Review')
  await expect(page.getByTestId('handoff-target')).toHaveCount(0)
  await expect(composer).toHaveValue('Keep this source note')
  await expect(page.getByTestId('manual-handoff')).toHaveCount(0)
  await link.click()
  await expect(info).toHaveCount(0)
  await expect(page.getByTestId('conversation-transcript').getByText('Review totals')).toBeVisible()
  await expect(composer).toHaveValue('')
  await expect(link).toHaveCount(0)
  expect(requests.map((item) => item.path)).toEqual(['/api/conversations', '/api/conversations/source/turns'])
  expect(requests[0]?.data).toMatchObject({ projectId: 'shop', spaceId: 'root' })
  expect(requests[0]?.data).not.toHaveProperty('text')
  expect(requests[1]?.data.text).toBe('    Inspect totals  \n')
  await composer.fill('    Review tax rounding  \n')
  await page.getByTestId('conversation-send').click()
  await expect.poll(() => requests.length).toBe(3)
  expect(requests[2]?.path).toBe('/api/conversations/target/turns')
  expect(requests[2]?.data).toEqual({ text: '    Review tax rounding  \n', images: [], clientMessageId: expect.any(String) })
})

test('a hidden child stays out of the project until restored after a refresh', async ({ page }) => {
  await mockInstallationApi(page)
  let child = { ...mobile, hidden: false }
  const changes: unknown[] = []
  await routeApi(page, '**/api/projects', (route) =>
    route.fulfill({ json: { projects: [{ ...shop, spaces: [root, child] }] } }),
  )
  await routeApi(page, '**/api/projects/shop/spaces/mobile/visibility', async (route) => {
    const input = route.request().postDataJSON()
    changes.push({ method: route.request().method(), input })
    child = { ...child, hidden: input.hidden }
    await route.fulfill({ json: child })
  })
  await page.goto('/installation-config.html?view=/dashboard')
  const sidebar = await openSidebar(page)
  const toggle = sidebar.getByTestId('space-toggle-mobile')
  await expect(toggle).toHaveText('Mobile')
  if (page.viewportSize()!.width > 940) await toggle.hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await page.getByTestId('hide-space-mobile').click()
  await expect(toggle).toHaveCount(0)
  await expect(sidebar.getByTestId('space-toggle-root')).toBeVisible()

  await page.reload()
  const refreshed = await openSidebar(page)
  await refreshed.getByTestId('hidden-spaces').click()
  await expect(refreshed.getByTestId('space-toggle-mobile')).toHaveCount(0)
  await page.getByTestId('restore-space-mobile').filter({ visible: true }).click()
  await expect(refreshed.getByTestId('space-toggle-mobile')).toBeVisible()
  expect(changes).toEqual([
    { method: 'PATCH', input: { hidden: true } },
    { method: 'PATCH', input: { hidden: false } },
  ])
})

test('workspace review checks each repository and merges only an explicitly reviewed clean diff', async ({ page }) => {
  await mockInstallationApi(page)
  const repos = ['web', 'api'].map((repositoryId) => ({
    repositoryId, repoDirName: repositoryId, name: repositoryId, branch: 'main', ready: true,
  }))
  const child = { ...mobile, repos: repos.map((repo) => ({ ...repo, branch: 'cart' })) }
  const project = { ...shop, spaces: [{ ...root, repos }, child] }
  const checks: string[] = []
  const merges: unknown[] = []
  await routeApi(page, '**/api/projects', (route) => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/projects/shop/spaces/mobile/review', async (route) => {
    const { repositoryId, targetId, summaryOnly } = route.request().postDataJSON()
    const conflict = repositoryId === 'api'
    checks.push(repositoryId + (summaryOnly ? '-check' : '-diff'))
    await route.fulfill({ json: {
      repositoryId, targetId, summaryOnly, branch: 'cart', targetBranch: 'main',
      headSha: '1234567890', targetSha: 'abcdef1234',
      mergeable: !conflict, conflict, dirty: false, targetDirty: false, truncated: false,
      diff: summaryOnly ? '' : '+price = 120',
    } })
  })
  await routeApi(page, '**/api/projects/shop/spaces/mobile/merge', async (route) => {
    merges.push(route.request().postDataJSON())
    await route.fulfill({ json: { merged: true, conflict: false, sha: '1234567890' } })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  if (page.viewportSize()!.width > 940) await sidebar.getByTestId('space-toggle-mobile').hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await page.getByRole('button', { name: 'View workspace', exact: true }).click()
  const status = page.getByTestId('merge-status')
  await expect(status).toHaveText(['Ready to merge', 'Conflicts detected'])
  expect([...checks].sort()).toEqual(['api-check', 'web-check'])
  await expect(page.getByTestId('merge-confirm')).toHaveCount(0)
  await page.getByTestId('merge-review').first().click()
  await expect(page.getByText('+price = 120', { exact: true })).toBeVisible()
  expect(merges).toEqual([])
  await page.getByTestId('merge-confirm').click()
  await expect(status).toHaveText(['Merged', 'Conflicts detected'])
  expect(checks.at(-1)).toBe('web-diff')
  expect(merges).toEqual([{
    repositoryId: 'web', targetId: 'root', headSha: '1234567890', targetSha: 'abcdef1234',
    branch: 'cart', targetBranch: 'main',
  }])
})

test('removal previews chats outside the sidebar and keeps children and history by default', async ({ page }) => {
  await mockInstallationApi(page)
  const nested = { ...mobile, id: 'nested', name: 'Release', parentId: mobile.id }
  let project = { ...shop, spaces: [root, mobile, nested] }
  const requests: unknown[] = []
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/projects/shop/spaces/mobile/removal-preview', route =>
    route.fulfill({ json: { sessions: [
      { id: 'old', spaceId: 'mobile', title: 'Old notes' },
      { id: 'keep', spaceId: 'nested', title: 'Child notes' },
    ] } }),
  )
  await routeApi(page, '**/api/projects/shop/spaces/mobile/delete', async route => {
    requests.push(route.request().postDataJSON())
    project = { ...shop, spaces: [root, { ...nested, parentId: root.id }] }
    await route.fulfill({ json: project })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  if (page.viewportSize()!.width > 940) await sidebar.getByTestId('space-toggle-mobile').hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await page.getByTestId('delete-space-mobile').click()
  await expect(page.getByTestId('delete-list')).toHaveText('Shop / Mobile')
  await expect(page.getByText('Old notes', { exact: true })).toBeVisible()
  await expect(page.getByText('Child notes', { exact: true })).toHaveCount(0)
  await expect(page.getByTestId('delete-children')).not.toBeChecked()
  await expect(page.getByTestId('delete-sessions')).not.toBeChecked()
  await page.getByTestId('delete-children').check()
  await expect(page.getByText('Child notes', { exact: true })).toBeVisible()
  await page.getByTestId('delete-children').uncheck()
  expect(requests).toEqual([])
  await page.getByTestId('confirm-delete-space').click()
  await expect(page.getByTestId('confirm-delete-space')).toHaveCount(0)
  expect(requests).toEqual([{ expectedSpaceIds: ['mobile'], deleteChildren: false, deleteSessions: false }])
  await expect(sidebar.getByTestId('space-toggle-mobile')).toHaveCount(0)
  await expect(sidebar.getByTestId('space-toggle-nested')).toBeVisible()
})

test('wake and keep-alive affect the project sandbox while close and restart target only the chat', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  const sandbox = {
    id: 72, name: 'shop-runtime', status: 'stopped', containerStatus: 'exited',
    recoveryKind: 'snapshot', keepAlive: false, connected: false, hasCodeServer: false,
  }
  const chat = {
    id: 'checkout', title: 'Checkout', agentName: 'Assistant', userId: 'installation-config-test',
    projectId: shop.id, spaceId: root.id, status: 'running', sandboxId: sandbox.id, busy: false, waiting: 0,
  }
  const snapshot = () => ({ ...chat, sandbox: { ...sandbox, paused: sandbox.status === 'stopped' } })
  const writes: string[] = []
  await routeApi(page, '**/api/sandboxes/72/{wake,keep-alive}', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    writes.push(`${request.method()} ${path}`)
    if (path.endsWith('/wake')) {
      expect(request.postData()).toBeNull()
      Object.assign(sandbox, { status: 'running', containerStatus: 'running', connected: true })
    } else {
      expect(request.postDataJSON()).toEqual({ keepAlive: true })
      sandbox.keepAlive = true
    }
    await route.fulfill({ json: { ...sandbox, busy: false, hasAcp: true, createdAt: '', updatedAt: '' } })
  })
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [snapshot()], maxSandboxes: 5, usedSandboxes: 1 } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { artifacts: [] } })
    if (route.request().method() === 'POST') {
      writes.push(`POST ${path}`)
      chat.status = path.endsWith('/close') ? 'closed' : 'running'
    }
    await route.fulfill({ json: snapshot() })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', socket => {
    socket.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await page.goto('/installation-config.html?view=/conversations/checkout')
  await page.getByTestId('conversation-wake-sandbox').click()
  await expect(page.getByTestId('conversation-wake-sandbox')).toHaveCount(0)
  await page.getByTestId('sandbox-info-toggle').click()
  const toggle = page.getByTestId('sandbox-info-keep-alive')
  await toggle.click()
  await expect(toggle).toBeChecked()
  await page.getByTestId('conversation-close').click()
  await page.getByTestId('conversation-close-confirm').click()
  await page.getByTestId('conversation-restart').click()
  await expect(page.getByTestId('conversation-input')).toBeEditable()
  expect(writes).toEqual([
    'POST /api/sandboxes/72/wake', 'PUT /api/sandboxes/72/keep-alive',
    'POST /api/conversations/checkout/close', 'POST /api/conversations/checkout/restart',
  ])
})
