import { expect, test, type Page } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { mockInstallationApi } from './helpers/installationApiDefaults'

const root = { id: 'root', name: 'root', taskId:'baseline',kind:'default',revision:1, projectId: 'shop', ready: true, repos: [] }
const mobile = { ...root, id: 'mobile', name:'Mobile',taskId:'mobile-task' }
const shop = { id: 'shop', name: 'Shop',revision:1, defaultSpaceId: root.id, spaces: [root, mobile] }

async function openSidebar(page: Page) {
  if (page.viewportSize()!.width > 940) return page.getByTestId('app-shell-sidebar-slot')
  const inline = page.getByTestId('conversation-mobile-nav')
  if (await inline.isVisible()) await inline.click()
  else await page.getByTestId('floating-nav-ball').click()
  const drawer = page.getByTestId('mobile-nav-drawer')
  // Its contents can enter the viewport before the drawer finishes sliding.
  await expect(drawer).toHaveCSS('transform', 'none')
  return drawer
}

async function useAppFonts(page: Page) {
  // The test server uses e2e/ as its root. Exercise the same Latin fonts as the built app.
  for (const weight of [400, 500, 600, 700]) {
    const file = 'inter-latin-' + weight + '-normal.woff2'
    await page.route('**/fonts/' + file, route => route.fulfill({ path: 'public/fonts/' + file, contentType: 'font/woff2' }))
  }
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
  const selectedIcon = picker.locator('[data-icon=project]')
  const selectedColor = await selectedIcon.evaluate(el => getComputedStyle(el).color)
  const selectedMark = await selectedIcon.getAttribute('data-mark')
  expect(selectedMark).toBeTruthy()
  const notesIcon = page.getByTestId('home-project-row').filter({ hasText: 'Notes' }).locator('[data-icon=project]')
  await expect(notesIcon).toHaveCSS('color', selectedColor)
  await expect(notesIcon).toHaveAttribute('data-mark', selectedMark!)
  await input.fill('Notes draft')
  await picker.click()
  const panel = page.getByTestId('home-project-panel')
  await expect(panel).toBeInViewport({ ratio: 1 })
  await expect(panel.locator('[data-icon=project]')).toHaveCount(2)
  const optionIcon = panel.getByRole('option').first().locator('[data-icon=project]')
  await expect(optionIcon).toHaveCSS('color', selectedColor)
  await expect(optionIcon).toHaveAttribute('data-mark', selectedMark!)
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
  await expect(selectedIcon).toHaveCSS('color', selectedColor)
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
  const create = page.getByTestId('home-create-project')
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
  const notesRow = page.getByTestId('home-project-row').filter({ hasText: 'Notes' })
  await notesRow.click()
  await expect(notesRow).toHaveAttribute('aria-pressed', 'true')
  await expect(notesRow).toHaveCSS('border-top-width', '0px')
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
  expect(requests).toEqual([{ name: 'Shop', repos: [], icon:expect.objectContaining({type:'preset'}), requestId: expect.any(String) }])
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('project-group')).toHaveCount(0)
  await expect(sidebar.getByTestId('space-toggle-mobile')).toHaveText('Mobile')
  await expect(sidebar.getByTestId('space-toggle-root')).toHaveCount(0)
  await expect(sidebar.getByRole('button', { name: '搜索会话', exact: true })).toHaveCount(0)
  await sidebar.getByTestId('task-project-trigger').click()
  await page.getByTestId('new-project').click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
})

async function holdProjectCreation(page: Page) {
  await mockInstallationApi(page)
  const repositories = ['api', 'web', 'docs'].map(id => ({ id, name: id, repoUrl: `https://example.org/${id}.git`, defaultBranch: 'main' }))
  const notes = { id: 'notes', name: 'Notes', defaultSpaceId: 'home', spaces: [{ ...root, id: 'home', projectId: 'notes' }] }
  const created = { id: 'new', name: '多仓项目', defaultSpaceId: 'new-root', spaces: [{ ...root, id: 'new-root', projectId: 'new' }] }
  const projects = [shop, notes]
  const requests: { requestId: string }[] = []
  let finish!: () => void
  const checkout = new Promise<void>(resolve => { finish = resolve })
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: repositories }))
  await routeApi(page, '**/api/projects', async route => {
    if (route.request().method() !== 'POST') return route.fulfill({ json: { projects } })
    requests.push(route.request().postDataJSON())
    await checkout
    projects.unshift(created)
    await route.fulfill({ json: created })
  })
  await routeApi(page, '**/api/projects?creationRequestId=*', route => {
    expect(new URL(route.request().url()).searchParams.get('creationRequestId')).toBe(requests[0]?.requestId)
    return route.fulfill({ json: { projects: [], creation: { projectId: 'new', ready: ['api'], activeRepositoryId: 'web' } } })
  })
  return { finish, requests, repositories }
}

test('starting from a different repository keeps its own draft while the first checkout finishes', async ({ page }) => {
  const { finish } = await holdProjectCreation(page)
  await page.goto('/installation-config.html?view=/settings/repositories')
  const name = page.getByTestId('workspace-name')
  await page.getByTestId('repository-start-api').click()
  await name.fill('多仓项目')
  await page.getByTestId('workspace-create').click()
  await page.getByTestId('project-background').click()
  const notice = page.getByTestId('project-creation-notice')
  await expect(notice).toContainText('查看进度')
  await page.getByTestId('repository-start-web').click()
  await expect(name).toHaveValue('')
  await expect(page.getByTestId('repository-switch-api')).toHaveAttribute('aria-checked', 'false')
  await expect(page.getByTestId('repository-switch-web')).toHaveAttribute('aria-checked', 'true')
  await name.fill('前端草稿')
  const response = page.waitForResponse(r => r.url().endsWith('/api/projects') && r.request().method() === 'POST')
  finish()
  await (await response).finished()
  await expect(name).toHaveValue('前端草稿')
  await page.getByRole('button', { name: '取消', exact: true }).click()
  await expect(notice).toContainText('打开项目')
  await expect(page.getByTestId('repository-start-web')).toBeVisible()
  await notice.click()
  await expect(page.getByTestId('home-project-trigger')).toContainText('多仓项目')
})

test('a multi-repository creation can run in the background without switching drafts', { tag: '@mobile-ci' }, async ({ page }) => {
  const { finish, requests, repositories } = await holdProjectCreation(page)
  await page.goto('/installation-config.html?view=/dashboard')
  const composer = page.getByTestId('home-input')
  await composer.fill('保留在原项目')
  await page.getByTestId('home-create-project').click()
  const name = page.getByTestId('workspace-name')
  await expect(name).toBeFocused()
  const intro = page.getByRole('dialog', { name: /新建项目/ })
  await expect(intro).toBeVisible()
  await expect(intro.getByText('给项目起个名字，仓库可稍后添加。')).toBeVisible()
  await expect(page.getByTestId('workspace-create')).toBeDisabled()
  await name.fill('多仓项目')
  await name.dispatchEvent('keydown', { key: 'Enter', isComposing: true })
  await page.getByTestId('project-icon-trigger').click()
  const picker = page.getByRole('dialog', { name: '选择项目图标' })
  await picker.getByRole('button', { name: '图标库' }).click()
  await picker.locator('button:has([data-icon="flask"])').click()
  await picker.getByRole('button', { name: '应用' }).click()
  await expect(page.getByTestId('new-project-mark')).toHaveAttribute('data-mark', 'flask')
  await page.getByRole('button', { name: '全选', exact: true }).click()
  const branch = page.getByTestId('repository-branch-web')
  const repo = page.getByTestId('repository-switch-web')
  const row = intro.getByRole('group', { name: 'web', exact: true })
  await expect(repo).toHaveRole('switch')
  await expect(repo).toHaveAccessibleName('web')
  const switchBox = await repo.boundingBox()
  const branchBox = await branch.boundingBox()
  expect(switchBox!.x).toBeGreaterThan(branchBox!.x + branchBox!.width)
  await branch.fill('feature')
  await row.getByText('web', { exact: true }).click()
  await expect(repo).toHaveAttribute('aria-checked', 'false')
  await expect(branch).toBeDisabled()
  await repo.click()
  await expect(repo).toHaveAttribute('aria-checked', 'true')
  await expect(branch).toHaveValue('feature')
  await expect(intro.getByText('已选 3 个')).toBeVisible()
  expect(await intro.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.getByRole('button', { name: '取消全选', exact: true }).click()
  await page.getByRole('button', { name: '全选', exact: true }).click()
  await name.press('Enter')
  const progress = page.getByTestId('project-creation-progress')
  await expect(progress).toContainText('1 / 3 已就绪')
  await expect(progress.getByRole('listitem').filter({ hasText: 'feature' })).toContainText('检出中')
  await expect(page.getByTestId('workspace-create')).toHaveCount(0)
  const minimize = page.getByTestId('project-background')
  await expect(minimize).toHaveAccessibleName('收起到后台')
  await minimize.click()
  const notice = page.getByTestId('project-creation-notice')
  await expect(notice).toContainText('查看进度')
  await expect(notice).toBeInViewport({ ratio: 1 })
  await composer.fill('继续写草稿')
  await notice.click()
  await expect(progress).toContainText('1 / 3 已就绪')
  await page.keyboard.press('Escape')
  await expect(notice).toBeVisible()
  finish()
  await expect(notice).toContainText('打开项目')
  await expect(composer).toHaveValue('继续写草稿')
  await expect(page.getByTestId('home-project-trigger')).toContainText('Shop')
  await notice.click()
  await expect(page.getByTestId('home-project-trigger')).toContainText('多仓项目')
  await expect(composer).toBeFocused()
  await expect(composer).toHaveValue('')
  expect(requests).toEqual([{
    requestId: expect.any(String), name: '多仓项目', icon: expect.objectContaining({ type: 'icon', name: 'flask' }),
    repos: repositories.map(({ id }) => ({ repositoryId: id, branch: id === 'web' ? 'feature' : 'main' })),
  }])
})

test('foreground project creation follows motion preferences and confirms checkout before opening', { tag: '@mobile-ci' }, async ({ page }) => {
  const { finish } = await holdProjectCreation(page)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto('/installation-config.html?view=/dashboard')
  await page.getByTestId('home-create-project').click()
  await page.getByTestId('workspace-name').fill('多仓项目')
  const form = page.getByRole('dialog', { name: /新建项目/ })
  expect(await form.evaluate(el => el.getAnimations({ subtree: true }).some(a =>
    a.effect?.getTiming().iterations === Infinity))).toBe(false)
  await page.getByRole('button', { name: '全选', exact: true }).click()
  await page.getByTestId('workspace-create').click()
  const progress = page.getByTestId('project-creation-progress')
  const hasLoop = () => progress.evaluate(el => el.getAnimations({ subtree: true }).some(animation =>
    animation.effect?.getTiming().iterations === Infinity))
  await expect(progress).toContainText('1 / 3 已就绪')
  await expect(page.getByTestId('project-background')).toBeFocused()
  await expect(progress.getByRole('listitem').last()).toBeInViewport()
  expect(await hasLoop()).toBe(false)
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await expect.poll(hasLoop).toBe(true)
  await expect(progress).toContainText('检出中')
  finish()
  await expect(page.getByRole('dialog', { name: '项目已创建' })).toContainText('3 / 3 已就绪')
  await expect(progress).toHaveCount(0)
  await expect(page.getByTestId('home-project-trigger')).toContainText('多仓项目')
  await expect(page.getByTestId('home-input')).toBeFocused()
})

test('repository search reaches the whole catalog and keeps the branch draft while scrolling', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  const repositories = Array.from({ length: 120 }, (_, i) => ({
    id: String(i), name: 'repo-' + i, defaultBranch: 'main', repoUrl: `https://example.org/${i > 117 ? 'studio' : 'app'}/repo-${i}.git`,
  }))
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [] } }))
  await routeApi(page, '**/api/repositories', route => route.fulfill({ json: repositories }))
  await page.goto('/installation-config.html?view=/dashboard')
  await page.getByTestId('home-new-project').click()
  const name = page.getByTestId('workspace-name')
  await name.fill('Studio')
  const search = page.getByTestId('repository-search')
  const dialog = page.getByRole('dialog')
  const list = dialog.locator('.repo-list')
  const buttons = list.getByRole('switch')
  await expect(buttons.first()).toBeVisible()
  const rendered = await buttons.count()
  expect(rendered).toBeLessThan(repositories.length)
  const height = await dialog.evaluate(el => el.clientHeight)
  await list.evaluate(el => { el.scrollTop = el.scrollHeight })
  await expect.poll(() => buttons.count()).toBeGreaterThan(rendered)
  await expect(search).toBeInViewport()
  await search.fill('STUDIO')
  await expect(buttons).toHaveCount(2)
  await expect(list.getByText('example.org/studio/repo-119')).toBeVisible()
  await page.getByTestId('repository-bulk').click()
  const branch = page.getByTestId('repository-branch-119')
  await branch.fill('feature/search')
  await search.fill('no matching repository')
  await expect(dialog.getByText('没有匹配的仓库')).toBeVisible()
  expect(await dialog.evaluate(el => el.clientHeight)).toBe(height)
  await search.press('Escape')
  await expect(search).toHaveValue('')
  await page.getByTestId('repository-selected-only').click()
  await expect(buttons).toHaveCount(2)
  await expect(branch).toHaveValue('feature/search')
  await expect(name).toHaveValue('Studio')
  expect(await list.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
})

test('adding a repository inside project creation keeps the project draft', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [] } }))
  await routeApi(page, '**/api/repositories', route => route.fulfill({
    json: route.request().method() === 'POST' ? { ...route.request().postDataJSON(), id: 'repo' } : [],
  }))
  await routeApi(page, '**/api/installation/credentials', route => route.fulfill({ json: { items: [] } }))
  await page.goto('/installation-config.html?view=/dashboard')
  await page.getByTestId('home-new-project').click()
  await page.getByTestId('workspace-name').fill('Shop')
  await page.getByRole('button', { name: '添加仓库' }).click()
  const form = page.getByTestId('repository-form')
  await form.getByTestId('repository-form-name').fill('Backend')
  await form.getByTestId('repository-form-repo').fill('https://example.org/backend.git')
  await form.getByTestId('repository-form-save').click()
  await expect(form).toHaveCount(0)
  await expect(page.getByTestId('repository-switch-repo')).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByTestId('workspace-name')).toHaveValue('Shop')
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
      expect(route.request().postDataJSON().repos).toEqual([{ repositoryId: 'api', branch: 'typo' }])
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
  const repository = page.getByRole('switch', { name: 'API', exact: true })
  const projectBranch = page.getByLabel('Branch', { exact: true })
  const submit = page.getByTestId('workspace-create')
  const dialog = page.getByRole('dialog').filter({ has: submit })
  await expect(repository).toHaveAttribute('aria-checked', 'false')
  await expect(projectBranch).toBeDisabled()
  await page.evaluate(() => document.fonts.ready)
  await repository.scrollIntoViewIfNeeded()
  const layout = () => Promise.all([dialog, repository, projectBranch, submit].map(element => element.boundingBox()))
  const initial = await layout()
  await repository.click()
  await expect(repository).toHaveAttribute('aria-checked', 'true')
  await expect(projectBranch).toBeEditable()
  expect(await layout()).toEqual(initial)
  await repository.press('Space')
  await expect(projectBranch).toBeDisabled()
  expect(await layout()).toEqual(initial)
  await repository.press('Enter')
  await projectBranch.fill('typo')
  await submit.click()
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
  await page.getByTestId('home-new-project').click()
  await expect(page.getByTestId('workspace-name')).toBeEditable()
  await expect(page.getByTestId('conversation-create-modal')).toHaveCount(0)
})

test('the sidebar project switcher keeps long names above usage and the theme and notification buttons', { tag: '@mobile-ci' }, async ({ page }) => {
  if (page.viewportSize()!.width <= 940) await page.setViewportSize({ width: 320, height: 640 })
  await mockInstallationApi(page)
  await useAppFonts(page)
  const project = { ...shop, name: 'Grasp子迭代', icon: { type: 'icon', name: 'flask', color: 2 } }
  const design = { ...root, id: 'design', projectId: 'team', taskId: 'design-task' }
  const shared = { id: 'team', name: 'Design Kit 组件库 · Mobile and desktop checkout', shared: true, defaultSpaceId: design.id, spaces: [design] }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project, shared] } }))
  await page.goto('/installation-config.html?view=/dashboard')
  const sidebar = await openSidebar(page)
  const trigger = sidebar.getByTestId('task-project-trigger')
  const arrow = trigger.locator('[data-icon="chevron-down"]')
  const canHover = await page.evaluate(() => matchMedia('(hover: hover) and (pointer: fine)').matches)
  const theme = sidebar.getByTestId('shell-theme-toggle')
  await expect(trigger).toBeVisible({ timeout: 20_000 })
  await expect(trigger).toHaveAccessibleName(project.name)
  await expect(trigger.locator('[data-mark="flask"]')).toBeVisible()
  await expect(arrow).toHaveCount(1)
  await expect(arrow).toBeVisible()
  await expect(arrow).toHaveCSS('transform', 'none')
  await expect(theme).toBeInViewport({ ratio: 1 })
  await page.evaluate(() => document.fonts.ready)
  expect(await trigger.getByTitle(project.name).evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  const initial = (await arrow.boundingBox())!
  if (canHover) {
    await expect(arrow).toHaveCSS('opacity', '0')
    await trigger.hover()
    await expect(arrow).toHaveCSS('opacity', '1')
    expect((await arrow.boundingBox())!.x).toBeCloseTo(initial.x, 0)
    await page.mouse.move(0, 0)
    await expect(arrow).toHaveCSS('opacity', '0')
  } else {
    await expect(arrow).not.toHaveCSS('opacity', '0')
  }
  await trigger.click()
  const panel = page.getByTestId('task-project-panel')
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  if (canHover) await page.mouse.move(0, 0)
  await expect(arrow).toHaveCSS('opacity', '1')
  await expect(arrow).not.toHaveCSS('transform', 'none')
  await expect(panel.getByTestId('switch-shop')).toHaveAttribute('aria-selected', 'true')
  await expect(panel.getByTestId('new-project')).toBeVisible()
  await expect(panel.getByTestId('project-archives')).toBeVisible()
  // WebKit rounds the intersection ratio for fractional button widths.
  const actions = await panel.evaluate(el => {
    const create = el.querySelector('[data-testid="new-project"]')!.getBoundingClientRect()
    const archives = el.querySelector('[data-testid="project-archives"]')!.getBoundingClientRect()
    return {
      sideBySide: create.top === archives.top && create.right <= archives.left,
      inView: [create, archives].every(box =>
        box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight,
      ),
    }
  })
  expect(actions).toEqual({ sideBySide: true, inView: true })
  await panel.getByRole('searchbox').fill('design')
  await expect(panel.getByRole('option')).toHaveCount(1)
  await panel.getByRole('option').click()
  await expect(panel).toBeHidden()
  await expect(trigger).toHaveAccessibleName(shared.name + ' 与我共享')
  await expect(trigger.locator('[data-icon="users"]')).toBeVisible()
  const label = trigger.getByTitle(shared.name)
  await expect(label).toHaveCSS('text-overflow', 'ellipsis')
  expect(await label.evaluate(el => el.scrollWidth > el.clientWidth && el.clientWidth > 0)).toBe(true)
  const bell = sidebar.getByTestId('session-notifications-bell')
  const tokens = sidebar.getByTestId('status-metrics-compact-token')
  const running = sidebar.getByTestId('status-metrics-compact-run')
  await expect(bell).toBeInViewport({ ratio: 1 })
  await expect(tokens).toHaveAccessibleName(/累计 Token/)
  const box = (await trigger.boundingBox())!
  expect(box.y + box.height).toBeLessThanOrEqual((await tokens.boundingBox())!.y)
  const runBox = (await running.boundingBox())!
  const themeBox = (await theme.boundingBox())!
  expect(runBox.x + runBox.width).toBeLessThanOrEqual(themeBox.x)
  expect(themeBox.y).toBeCloseTo(runBox.y, 0)
  expect(themeBox.x + themeBox.width).toBeLessThanOrEqual((await bell.boundingBox())!.x)
  await expect.poll(async () => (await arrow.boundingBox())!.x).toBeCloseTo(initial.x, 0)
  await trigger.click()
  await expect(panel.getByTestId('switch-team')).toHaveAttribute('aria-selected', 'true')
  if (canHover) await page.mouse.move(0, 0)
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
  await expect(trigger).toBeFocused()
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await expect(arrow).toHaveCSS('transform', 'none')
  if (canHover) {
    await expect(arrow).toHaveCSS('opacity', '1')
    await page.keyboard.press('Tab')
    await expect(arrow).toHaveCSS('opacity', '0')
  }
})

test('sidebar usage and running counts fit in a narrow drawer', { tag: '@mobile-ci' }, async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  // The running dot's decorative pulse grows beyond its 6px anchor.
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await mockInstallationApi(page)
  await useAppFonts(page)
  await routeApi(page, '**/api/stats/platform-status*', route => route.fulfill({
    json: { cumulativeTokens: 932109761, todayTokens: 120000, runningCount: 12 },
  }))
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  const tokens = sidebar.getByTestId('status-metrics-compact-token')
  const running = sidebar.getByTestId('status-metrics-compact-run')
  await expect(tokens).toContainText('932.11M')
  await expect(running).toContainText('Running')
  await page.evaluate(() => document.fonts.ready)
  const strip = sidebar.getByTestId('status-metrics-compact')
  expect(await strip.evaluate(el => [el, ...el.querySelectorAll('button, span')].every(node =>
    node.scrollWidth <= node.clientWidth + 1,
  ))).toBe(true)
  await tokens.click()
  await expect(page.getByTestId('token-analytics-page')).toBeVisible()
})

test('project chat search previews on selection and keeps the draft', { tag: '@mobile-ci' }, async ({ page }, testInfo) => {
  await mockInstallationApi(page)
  const compact = testInfo.project.name.startsWith('mobile')
  const current = {
    id: 'first', title: 'Configure preview', agentName: 'Builder', projectId: shop.id, spaceId: mobile.id, taskId: mobile.taskId,
    workspaceKind: 'default', status: 'running', updatedAt: '2026-12-20T18:04:00Z',
  }
  const other = { ...current, id: 'second', title: 'Release notes', status: 'closed', updatedAt: '2026-12-19T18:04:00Z' }
  const sessions = [current, other, { ...current, id: 'hidden', projectId: 'other' }]
  const previews: string[] = []
  let release!: () => void
  let releaseList!: () => void
  const waitPreview = new Promise<void>(resolve => { release = resolve })
  const waitList = new Promise<void>(resolve => { releaseList = resolve })
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/conversations', route => route.fulfill({ json: { sessions } }))
  await routeApi(page, '**/api/conversations/search', async route => {
    expect(route.request().postDataJSON()).toEqual({ projectId: 'shop', query: 'preview' })
    await waitList
    await route.fulfill({ json: { matches: [{ sessionId: 'second', messageId: 'a2', snippet: 'Check preview' }] } })
  })
  await routeApi(page, '**/api/conversations/*/messages*', async route => {
    const url = new URL(route.request().url())
    const id = url.pathname.split('/')[3]
    previews.push(id + (url.searchParams.get('around') || ''))
    if (id === 'first') await waitPreview
    await route.fulfill({ json: { messages: [
      { id: 'u1', role: 'user', content: id === 'first' ? 'First prompt' : 'Second prompt' },
      { id: 'a2', role: 'assistant', content: '**Check preview**' },
    ], hasMore: false } })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const draft = page.getByTestId('home-input')
  await draft.fill('Unsent draft')
  const sidebar = await openSidebar(page)
  const trigger = sidebar.getByTestId('nav-find-chat')
  await trigger.click()
  const input = page.getByTestId('chat-search-input')
  const preview = page.getByTestId('chat-search-preview')
  const options = page.getByTestId('chat-search').getByRole('option')
  await expect(input).toBeFocused()
  await expect(options).toHaveCount(2)
  if (compact) {
    await expect(preview).toHaveCount(0)
    await options.first().click()
  }
  await expect(preview.getByTestId('chat-search-loading')).toBeVisible()
  release()
  await expect(preview.locator('.chat-user-message')).toContainText('First prompt')
  if (compact) {
    await preview.getByRole('button', { name: 'Back to results' }).click()
  } else {
    await options.last().hover()
    await expect(options.last()).toHaveClass(/is-hover-ink/)
    await expect(options.first()).toHaveAttribute('aria-selected', 'true')
    expect(previews).toEqual(['first'])
    await input.press('ArrowDown')
    await expect(preview).toContainText('Second prompt')
  }
  await input.fill('preview')
  await expect(page.getByTestId('chat-results-loading')).toBeVisible()
  releaseList()
  await expect(options).toHaveCount(2)
  await options.last().click()
  await expect(preview.locator('.chat-prose strong')).toHaveText('Check preview')
  expect(previews).toContain('seconda2')
  await page.keyboard.press('Escape')
  await expect(input).toHaveCount(0)
  await expect(draft).toHaveValue('Unsent draft')
  if (!compact) {
    await expect(trigger).toBeFocused()
    await page.keyboard.press('Control+k')
    await expect(input).toBeFocused()
  }
})

test('the sidebar shows tasks directly and filters chats from the running count', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  const chat = { id: 'abc', projectId: shop.id, spaceId: mobile.id, taskId:mobile.taskId,workspaceKind:'default', title: 'Current chat', agentName: 'Builder', status: 'running', busy: true }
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
  await expect(sidebar.getByRole('button', { name: '搜索会话', exact: true })).toHaveCount(0)
  await expect(sidebar.getByRole('searchbox')).toHaveCount(0)
  await sidebar.getByTestId('status-metrics-compact-run').click()
  const search = sidebar.getByRole('searchbox')
  await expect(search).toBeFocused()
  await expect(sidebar.getByTestId('chat-result-abc')).toBeVisible()
  await expect(sidebar.getByTestId('chat-result-abc')).toHaveAttribute('href', '/conversations/abc')
  await expect(sidebar.getByTestId('chat-result-old')).toHaveCount(0)
  await expect(sidebar.getByTestId('project-chat-abc')).toHaveCount(0)
  await page.keyboard.type('old notes')
  await page.keyboard.press('Enter')
  await expect(search).toHaveValue('old notes')
  await expect(sidebar.getByTestId('chat-result-old')).toHaveAttribute('href', '/conversations/old')
  await expect(sidebar.getByTestId('chat-result-abc')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(search).toHaveCount(0)
  await expect(sidebar.getByTestId('project-chat-abc')).toBeVisible()
  const child = sidebar.locator('.space-heading').filter({ has: page.getByTestId('space-toggle-mobile') })
  if (await page.evaluate(() => matchMedia('(hover: hover)').matches)) await child.hover()
  await child.getByTestId('space-toggle-mobile').click()
  await expect(page.getByTestId('conversation-create-modal')).toHaveCount(0)
  await expect(page.getByTestId('home-workspace-name')).toContainText('Mobile')
  await expect(page.getByTestId('home-input')).toBeFocused()
  await expect(page.getByTestId('home-input')).toHaveValue('')
  await page.getByTestId('home-input').fill('Collaborative draft')
  await page.getByTestId('home-independent').click()
  await expect(page.getByTestId('home-input')).toHaveValue('Unsent draft')
})

test('task rows show only the main chat of each checkout without workspace badges', async ({ page }) => {
  await mockInstallationApi(page)
  const repos = ['web', 'api'].map(name => ({ repositoryId: name, repoDirName: name, name, branch: 'main', ready: true }))
  const child = { ...mobile, name: '菜单改版', repos: repos.map(repo => ({ ...repo, branch: 'menu-v2' })) }
  const project = { ...shop, name: '周末咖啡馆', spaces: [{ ...root, repos }, child] }
  const chat = {
    id: 'intro', avatar: { shape: 'spark', color: 'clay' }, projectId: shop.id, spaceId: mobile.id,taskId:mobile.taskId,workspaceKind:'default', title: '从这里开始 · 网页和菜单', agentName: 'Builder',
    status: 'running', backend: 'opencode', initialModelId: 'deepseek/deepseek-flash', createdAt: new Date().toISOString(),
  }
  const isolated={...child,id:'review',kind:'isolated',sourceSpaceId:child.id}
  project.spaces.push(isolated)
  const reviewer={...chat,id:'reviewer',title:'审查',spaceId:isolated.id,workspaceKind:'isolated',busy:true}
  const qa={...reviewer,id:'qa',title:'测试',busy:false,sourceSessionId:reviewer.id}
  await routeApi(page,'**/api/projects',route=>route.fulfill({json:{projects:[project]}}))
  await routeApi(page,'**/api/conversations',route=>route.fulfill({json:{sessions:[chat,reviewer,qa]}}))
  await page.goto('/installation-config.html?view=/dashboard')
  const sidebar = await openSidebar(page)
  await expect(sidebar.locator('.space-heading')).toHaveCount(1)
  const heading=sidebar.getByTestId('space-toggle-mobile')
  await expect(heading).toHaveText(child.name)
  await expect(heading.locator('[data-icon="task-list"]')).toBeVisible()
  await expect(sidebar).not.toContainText(/menu-v2|主工作区|deepseek|flash/i)
  const link=sidebar.getByTestId('project-chat-intro')
  await expect(link).toHaveAttribute('title', chat.title+' · Builder · OpenCode')
  await expect(link.locator('time,.vendor-mark')).toHaveCount(0)
  await expect(link.locator('[data-avatar="spark-clay"]')).toBeVisible()
  await expect(sidebar.getByTestId('ws-tree-intro')).toHaveCount(0)
  await expect(sidebar.getByTestId('project-chat-qa')).toHaveCount(0)
  await expect(sidebar).not.toContainText('独立')
  await expect(sidebar.getByTestId('project-chat-reviewer').locator('.conversation-dot--busy')).toBeVisible()
  // The mobile drawer translates both titles while opening. Measure them in the same frame.
  await expect.poll(() => sidebar.evaluate(root => {
    const chat = root.querySelector('[data-testid="project-chat-intro"] .chat-title')
    const task = root.querySelector('[data-testid="space-toggle-mobile"] .space-title')
    if (!chat || !task) return 0
    return chat.getBoundingClientRect().left - task.getBoundingClientRect().left
  })).toBeGreaterThan(16)
  await sidebar.getByTestId('space-expand-mobile').click()
  await expect(link).toHaveCount(0)
  await expect(heading).toBeVisible()
  await heading.click()
  await expect(page.getByTestId('workspace-conversations').locator('.ws-continue')).toHaveCount(2)
  await expect(page.getByTestId('workspace-mode-trigger')).toHaveCount(0)
  await expect(page.getByTestId('workspace-conversations')).not.toContainText('独立')
})

for (const grantAt of ['workspace', 'chat'] as const) {
  test(`a project shared in another tab during ${grantAt} creation requires confirmation`, async ({ page }) => {
    await checkSharingChange(page, grantAt)
  })
}

async function checkSharingChange(page: Page, grantAt: 'workspace' | 'chat') {
  await mockInstallationApi(page)
  let collaborative = false
  const spaces: Array<{ requestId: string; name: string; expectedShared: boolean }> = []
  const project = { ...shop, spaces: [...shop.spaces] }
  const changed = { status: 409, json: { code: 'request_conflict', params: { reason: 'projectSharingChanged' } } }
  const chats: Array<{ expectedShared: boolean }> = []
  const messages: string[] = []
  await routeApi(page, '**/api/agents', (route) => route.fulfill({ json: [{ name: 'Assistant' }] }))
  await routeApi(page, '**/api/projects', (route) =>
    route.fulfill({ json: { projects: [{ ...project, collaborative }] } }),
  )
  await routeApi(page, '**/api/projects/shop/spaces', (route) => {
    const input = route.request().postDataJSON()
    spaces.push(input)
    if (grantAt === 'workspace') collaborative = true
    if (input.expectedShared !== collaborative) return route.fulfill(changed)
    const space = { ...root, id: 'new', taskId: 'new-task', name: input.name }
    project.spaces.push(space)
    return route.fulfill({ json: space })
  })
  await routeApi(page, '**/api/conversations', (route) => {
    if (route.request().method() !== 'POST') return route.fallback()
    const input = route.request().postDataJSON()
    chats.push(input)
    if (grantAt === 'chat') collaborative = true
    if (input.expectedShared !== collaborative) return route.fulfill(changed)
    return route.fulfill({ json: {
      id: 'team', projectId: shop.id, shared: collaborative, spaceId: 'new', taskId: 'new-task',
      agentName: 'Assistant', status: 'running', title: 'Draft', userId: 'installation-config-test',
    } })
  })
  await routeApi(page, '**/api/conversations/team/turns', (route) => {
    messages.push(route.request().postDataJSON().text)
    return route.fulfill({ json: { userMsgId: 'sent', waiting: 0 } })
  })
  await page.goto('/installation-config.html?view=/dashboard')
  const input = page.getByTestId('home-input')
  const send = page.getByTestId('home-send')
  await input.fill('Private draft')
  await send.click()
  const confirm = page.getByTestId('confirm-chat-audience')
  await expect(confirm).toBeEnabled()
  await expect(page.getByTestId('project-chat-audience')).toBeVisible()
  await expect(send).toBeDisabled()
  await input.press('Enter')
  await expect(input).toHaveValue('Private draft')
  await confirm.click()
  await expect(send).toBeEnabled()
  expect(spaces).toHaveLength(1)
  expect(spaces[0]!.expectedShared).toBe(false)
  expect(spaces[0]!.name).toBe(`新任务 ${spaces[0]!.requestId.slice(0, 8)}`)
  expect(chats).toHaveLength(grantAt === 'chat' ? 1 : 0)
  expect(JSON.stringify({ spaces, chats, project })).not.toContain('Private draft')
  expect(messages).toHaveLength(0)
  await send.click()
  await expect.poll(() => messages).toEqual(['Private draft'])
  if (grantAt === 'workspace') {
    expect(spaces).toHaveLength(2)
    expect(spaces[1]).toEqual({ ...spaces[0], expectedShared: true })
    expect(chats).toEqual([expect.objectContaining({ expectedShared: true })])
  } else {
    expect(spaces).toHaveLength(1)
    expect(chats.map((request) => request.expectedShared)).toEqual([false, true])
  }
}

test('a new request keeps its draft when the previous workspace fails to start', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/agents', route => route.fulfill({ json: [{ name: 'Assistant' }] }))
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  const creation = Promise.withResolvers<void>()
  await routeApi(page, '**/api/projects/shop/spaces', async route => {
    await creation.promise
    await route.fulfill({ status: 409, json: { message: 'Workspace is recovering' } })
  })
  await page.goto('/installation-config.html?view=/dashboard')
  const input = page.getByTestId('home-input')
  await expect(page.getByTestId('conversation-agent-select')).toContainText('Assistant')
  await input.fill('原任务')
  await page.getByTestId('home-send').click()
  await expect(page.getByTestId('launching-conversation')).toBeVisible()
  await (await openSidebar(page)).getByTestId('nav-new-request').click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('')
  await input.fill('另一个任务')
  creation.resolve()
  const failed = page.getByTestId('home-failed-draft')
  await expect(failed).toContainText('原任务')
  await expect(input).toHaveValue('另一个任务')
  const recover = failed.getByRole('button', { name: '取回草稿' })
  await expect(recover).toBeDisabled()
  await input.clear()
  await recover.click()
  await expect(input).toHaveValue('原任务')
  await expect(failed).toHaveCount(0)
})

test('a first message stays visible through workspace creation, delivery and history', { tag: '@mobile-ci' }, async ({ page }) => {
  await checkFirstMessage(page, 'home')
})

test('a first message stays visible while copying an occupied task workspace', async ({ page }) => {
  await checkFirstMessage(page, 'task')
})

test('a first message stays in place through sandbox startup and a queued receipt', { tag: '@mobile-ci' }, async ({ page }) => {
  await checkFirstMessage(page, 'cold')
})

async function checkFirstMessage(page: Page, source: 'home' | 'task' | 'cold') {
  await mockInstallationApi(page)
  const cold = source === 'cold'
  let waiting = cold
  const text = '请检查这张截图里的布局'
  const current = {
    id: 'current', projectId: shop.id, taskId: mobile.taskId, spaceId: mobile.id, agentName: 'Assistant',
    userId: 'installation-config-test', status: 'running', title: '已有对话', busy: false, waiting: 0,
  }
  const session = {
    ...current, id: 'new', title: 'Assistant · 12-31 10:00',
    status: cold ? 'starting' : 'running',
    ...(source === 'task' && { spaceId: 'copy', workspaceKind: 'isolated' }),
  }
  const rows = source === 'task' ? [current] : []
  const creation = Promise.withResolvers<void>()
  const delivery = Promise.withResolvers<void>()
  const history = Promise.withResolvers<void>()
  const creates: Array<{ spaceId: string; workspaceMode?: string }> = []
  const sends: Array<{ clientMessageId: string; text: string }> = []
  await routeApi(page, '**/api/agents', route => route.fulfill({ json: [{ name: 'Assistant' }] }))
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shop/spaces', async route => {
    expect(source).not.toBe('task')
    await creation.promise
    await route.fulfill({ json: mobile })
  })
  await routeApi(page, '**/api/conversations', async route => {
    if (route.request().method() !== 'POST') return route.fulfill({ json: { sessions: rows, maxSandboxes: 5 } })
    creates.push(route.request().postDataJSON())
    await creation.promise
    rows.push(session)
    await route.fulfill({ json: session })
  })
  await routeApi(page, '**/api/conversations/new', async route => {
    await history.promise
    await route.fulfill({ json: waiting ? session : { ...session, status: 'running', title: '截图布局检查', busy: true } })
  })
  await routeApi(page, '**/api/conversations/*/turns', async route => {
    sends.push(route.request().postDataJSON())
    await delivery.promise
    await route.fulfill({ json: { userMsgId: 'first', waiting: 1 } })
  })
  await routeApi(page, '**/api/conversations/new/messages*', async route => {
    await history.promise
    const messages = waiting ? [] : [{ id: 'first', role: 'user', content: text }]
    await route.fulfill({ json: { messages, hasMore: false } })
  })
  let admit!: () => void
  await page.routeWebSocket('**/api/conversations/new/chat*', socket => {
    const frame = { type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1 }
    const item = { id: 'first', clientMessageId: sends[0]?.clientMessageId, text }
    admit = () => {
      waiting = false
      socket.send(JSON.stringify({
        ...frame, revision: cold ? 2 : 1, busy: true, phase: 'preparing', activeItem: item, items: [],
        sessionChanged: cold, historyChanged: cold,
      }))
    }
    if (waiting) socket.send(JSON.stringify({ ...frame, revision: 1, busy: false, items: [item] }))
    else admit()
  })
  const previous = { id: 'old', role: 'user', content: '上次讨论的内容' }
  if (source === 'task') {
    await routeApi(page, '**/api/conversations/current', route => route.fulfill({ json: current }))
    await routeApi(page, '**/api/conversations/current/messages*', route =>
      route.fulfill({ json: { messages: [previous], hasMore: false } }))
    await page.routeWebSocket('**/api/conversations/current/chat*', () => { /* No active turn. */ })
  }
  const view = source === 'task' ? '/dashboard?space=mobile' : '/dashboard'
  await page.goto('/installation-config.html?view=' + encodeURIComponent(view))
  await expect(page.getByTestId('conversation-agent-select')).toContainText('Assistant')
  if (source === 'task') await expect(page.getByTestId('workspace-conversations')).toContainText(current.title)
  const dashboard = page.getByTestId('dashboard')
  await dashboard.locator('input[type=file]').setInputFiles({
    name: 'layout.png', mimeType: 'image/png',
    buffer: await page.screenshot({ animations: 'disabled' }),
  })
  await expect(dashboard.getByAltText('layout.png')).toBeVisible()
  await page.getByTestId('home-input').fill(text)
  if (source === 'home') await page.getByTestId('home-send').click()
  else await page.getByTestId('home-input').press('Enter')
  const transcript = page.getByTestId('conversation-transcript')
  async function expectFirstMessage(activity = '正在准备回复…') {
    await expect(transcript.locator('.chat-user-message')).toHaveText(text)
    await expect(transcript.getByAltText('layout.png')).toBeInViewport()
    await expect(transcript.getByTestId('conversation-agent-activity')).toHaveText(activity)
  }
  await expect(dashboard).toBeHidden()
  await expectFirstMessage()
  const bubble = transcript.locator('.chat-user-message')
  const position = await bubble.boundingBox()
  await expect(page.getByTestId('conversation-title')).toHaveText(text)
  expect(sends).toHaveLength(0)
  if (source === 'task') {
    // The original dashboard is unmounted. The returning one owns navigation.
    await (await openSidebar(page)).getByTestId('project-chat-current').click()
    await expect(bubble).toHaveText(previous.content)
    await (await openSidebar(page)).getByTestId('space-toggle-mobile').click()
    await expectFirstMessage()
    await expect(dashboard).toBeHidden()
  }
  creation.resolve()
  await expect.poll(() => sends.length).toBe(1)
  expect(creates).toHaveLength(1)
  expect(creates[0]?.spaceId).toBe(mobile.id)
  expect(creates[0]?.workspaceMode).toBe(source === 'task' ? 'isolated' : undefined)
  await expectFirstMessage()
  delivery.resolve()
  await expect(page.getByTestId('conversation-view')).toBeVisible()
  await expectFirstMessage(cold ? '等待沙箱就绪…' : '正在准备回复…')
  await expect.poll(() => bubble.boundingBox()).toEqual(position)
  await expect(page.getByTestId('conversation-title')).toHaveText(text)
  await expect(page.getByTestId('conversation-history-loading')).toHaveCount(0)
  history.resolve()
  if (cold) {
    const queue = transcript.getByTestId('conversation-opening-queued')
    await expect(queue).toContainText('已排队')
    await expect(queue.getByTestId('clarify-queue-edit')).toBeEnabled()
    await expect(queue.getByTestId('clarify-queue-cancel')).toBeEnabled()
    await expect(page.getByTestId('conversation-queue')).toHaveCount(0)
    await expect(transcript.getByTestId('conversation-startup-card')).toBeVisible()
    await expect(transcript.getByAltText('layout.png')).toBeInViewport()
    await expect(page.getByTestId('conversation-title')).toHaveText(text)
    await expect.poll(() => bubble.boundingBox()).toEqual(position)
    admit()
    await expect(queue).toHaveCount(0)
    await expect(transcript.getByTestId('conversation-startup-card')).toHaveCount(0)
    await expect.poll(() => bubble.boundingBox()).toEqual(position)
  }
  await expect(transcript.locator('[data-chat-message-id="u:first"]')).toBeVisible()
  await expect(page.getByTestId('conversation-title')).toHaveText('截图布局检查')
  await expectFirstMessage()
  expect(sends).toHaveLength(1)

  if (source === 'task') {
    await (await openSidebar(page)).getByTestId('space-toggle-mobile').click()
    await page.getByTestId('workspace-conversations').getByText(current.title).click()
    await expect(transcript.locator('.chat-user-message')).toHaveText(previous.content)
    await expect(page.getByTestId('conversation-title')).toHaveText(current.title)
    expect(creates).toHaveLength(1)
    expect(sends).toHaveLength(1)
  }
}

test('project expansion preserves the draft and another workspace opens normally without resending', async ({ page }) => {
  await mockInstallationApi(page)
  const source = {
    id: 'source',
    title: 'Inspect totals',
    userId: 'installation-config-test',
    agentName: 'Assistant',
    projectId: shop.id,
    spaceId: 'independent',taskId:'totals',workspaceKind:'default',
    status: 'running',
    busy: false,
    waiting: 0,
  }
  const existing = { ...source, id: 'existing', spaceId: mobile.id,taskId:mobile.taskId, title: 'Checkout' }
  const target = {
    ...source,
    id: 'target',
    spaceId:'review-copy',workspaceKind:'isolated',
    agentName: 'Reviewer',
    title: 'Review',
  }
  const requests: Array<{ path: string; data: Record<string, unknown> }> = []
  let started = false
  const project = { ...shop, spaces: [...shop.spaces] }
  await routeApi(page, '**/api/projects', (route) => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/projects/shop/spaces', (route) => {
    const input = route.request().postDataJSON()
    expect(input).toEqual({ name: `新任务 ${input.requestId.slice(0, 8)}`, requestId: expect.any(String), expectedShared: false })
    const task = { ...root, name: input.name,taskId:'totals', id: 'independent' }
    project.spaces.push(task)
    return route.fulfill({ json: task })
  })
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
        { name: 'Assistant', modelBinding, capabilities: { tools: ['send_message'] } },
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
        json: { sessions: started ? [target, source, existing] : requests.length ? [source, existing] : [existing], maxSandboxes: 5, usedSandboxes: 1 },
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
    const toggle = page.getByTestId('space-expand-mobile')
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await expect(toggle.locator('[data-icon="chevron-down"]')).toBeVisible()
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await expect(toggle.locator('[data-icon="chevron-right"]')).toBeVisible()
    await expect(page.getByTestId('project-chat-existing')).toHaveCount(0)
    await expect(home).toHaveValue('    Inspect totals  \n')
    await toggle.click()
    await expect(page.getByTestId('project-chat-existing').locator('.conversation-dot')).toBeVisible()
  }
  await page.getByTestId('home-send').click()
  const composer = page.getByTestId('conversation-input')
  await expect(composer).toBeEnabled()
  await expect.poll(() => requests.length).toBe(2)
  await expect.poll(() => !!announce).toBe(true)
  await expect(page.getByTestId('conversation-collaborate')).toHaveCount(0)
  if (page.viewportSize()!.width > 940) {
    await expect(page.getByTestId('project-chat-source')).toBeVisible()
    const workspace = page.getByTestId('space-toggle-independent')
    const chat = page.getByTestId('project-chat-source')
    await expect(workspace).toHaveText(/^新任务 [0-9a-f]{8}$/)
    await expect(chat.locator('.chat-title')).toHaveText('Inspect totals')
    await expect(chat).toHaveAttribute('title', /Inspect totals/)
    const label = await workspace.locator('.space-title').boundingBox()
    const title = await chat.locator('.chat-title').boundingBox()
    expect(title!.x-label!.x).toBeGreaterThan(16)
    const disclosure = page.getByTestId('space-expand-independent')
    const position = await disclosure.boundingBox()
    await workspace.hover()
    await expect(page.getByTestId('project-actions-independent-trigger')).toHaveCSS('opacity', '1')
    expect((await disclosure.boundingBox())!.x).toBe(position!.x)
    await disclosure.click()
    await expect(page.getByTestId('project-chat-source')).toHaveCount(0)
    await expect(page.getByTestId('project-chat-existing')).toBeVisible()
    await disclosure.click()
    await expect(page.getByTestId('project-chat-source')).toBeVisible()
  }
  await composer.fill('Keep this source note')
  announce!()
  await expect(page.getByTestId('conversation-options-trigger')).toHaveCount(0)
  const info = page.getByTestId('sandbox-info-panel')
  const toggle = page.getByTestId('sandbox-info-toggle')
  await toggle.click()
  await expect(info.getByTestId('conversation-inspect')).toBeVisible()
  await expect(info.getByTestId('conversation-child')).toHaveCount(0)
  await info.getByTestId('conversation-close').click()
  await expect(info).toHaveCount(0)
  await expect(page.getByTestId('conversation-close-modal')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('conversation-close-modal')).toHaveCount(0)
  await toggle.click()
  const link = info.getByTestId('handoff-conversation')
  await expect(link).toHaveCount(0)
  await expect(page.getByTestId('handoff-target')).toHaveCount(0)
  await expect(composer).toHaveValue('Keep this source note')
  await expect(page.getByTestId('manual-handoff')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(info).toHaveCount(0)
  if (page.viewportSize()!.width <= 940) await page.getByRole('button', { name: '打开导航菜单', exact: true }).click()
  await page.getByTestId('project-chat-target').click()
  await expect(page.getByTestId('conversation-transcript').getByText('Review totals')).toBeVisible()
  await expect(composer).toHaveValue('')
  await expect(link).toHaveCount(0)
  expect(requests.map((item) => item.path)).toEqual(['/api/conversations', '/api/conversations/source/turns'])
  expect(requests[0]?.data).toMatchObject({ projectId: 'shop', spaceId: 'independent', expectedShared: false })
  expect(requests[0]?.data).not.toHaveProperty('text')
  expect(requests[1]?.data.text).toBe('    Inspect totals  \n')
  await composer.fill('    Review tax rounding  \n')
  await page.getByTestId('conversation-send').click()
  await expect.poll(() => requests.length).toBe(3)
  expect(requests[2]?.path).toBe('/api/conversations/target/turns')
  expect(requests[2]?.data).toEqual({ text: '    Review tax rounding  \n', images: [], clientMessageId: expect.any(String) })
})

test('project icons persist after reload and can be reset on the project page', async ({page}) => {
  await mockInstallationApi(page)
  const project={...shop,icon:{type:'preset',name:'leaf',color:1}}
  await routeApi(page,'**/api/projects',route=>route.fulfill({json:{projects:[project]}}))
  await routeApi(page,'**/api/projects/shop/icon',route=>{
    expect(route.request().method()).toBe('PATCH')
    project.icon=route.request().postDataJSON()
    project.revision++
    return route.fulfill({json:project})
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  async function editIcon(){
    if (!await page.getByTestId('edit-mark').isVisible()) {
      await openSidebar(page)
      await page.locator('a[href="/project"]:visible').first().click()
    }
    await page.getByTestId('edit-mark').click()
    return page.getByRole('dialog')
  }
  const panel=await editIcon()
  await panel.getByRole('button',{name:'Icons',exact:true}).click()
  await panel.getByRole('button',{name:'Terminal',exact:true}).click()
  await panel.getByRole('button',{name:'Apply',exact:true}).click()
  await expect(panel).toHaveCount(0)
  expect(project.icon.name).toBe('terminal')
  await page.reload()
  await expect(page.getByTestId('home-project-trigger').locator('[data-mark=terminal]')).toBeVisible()
  await editIcon()
  await panel.getByRole('button',{name:'Reset',exact:true}).click()
  await panel.getByRole('button',{name:'Apply',exact:true}).click()
  await expect(panel).toHaveCount(0)
  expect(project.icon.type).toBe('preset')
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

test('only a project can create workspaces and folding a workspace affects just its chats', async ({ page }) => {
  await mockInstallationApi(page)
  const release = { ...mobile, id:'release',name:'Release',taskId:'release-task' }
  const projects = [{ ...shop, spaces: [root, mobile, release] }]
  const sessions = [mobile, release].map(({ id, name,taskId }) => ({
    id, projectId: shop.id, spaceId: id,taskId,workspaceKind:'default', title: name + ' chat', agentName: 'Builder', status: 'running',
  }))
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects } }))
  await routeApi(page, '**/api/conversations', route => route.fulfill({ json: { sessions } }))
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('project-chat-mobile')).toBeVisible()
  await expect(sidebar.getByTestId('project-chat-release')).toBeVisible()
  await expect(sidebar.locator('.workspace-run .workspace-run')).toHaveCount(0)
  await sidebar.getByTestId('space-expand-mobile').click()
  await expect(sidebar.getByTestId('project-chat-mobile')).toHaveCount(0)
  await expect(sidebar.getByTestId('project-chat-release')).toBeVisible()
  if (page.viewportSize()!.width > 940) await sidebar.getByTestId('space-toggle-mobile').hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await expect(page.getByTestId('hide-space-mobile')).toHaveCount(0)
  await expect(page.getByTestId('project-new-workspace')).toHaveCount(0)
  const menu = page.getByTestId('project-actions-mobile-panel')
  await expect(menu.getByRole('button', { name: 'New chat', exact: true })).toBeVisible()
  await expect(menu.getByRole('button', { name: /^new .*workspace$/i })).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(sidebar.getByTestId('space-toggle-root')).toHaveCount(0)
})

test('removal previews chats outside the sidebar and requires confirmation of copies and retains history by default', async ({ page }) => {
  await mockInstallationApi(page)
  const nested = { ...mobile, id: 'nested', name:'Release',kind:'isolated',sourceSpaceId:mobile.id }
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
    project = { ...shop, spaces: [root] }
    await route.fulfill({ json: project })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  if (page.viewportSize()!.width > 940) await sidebar.getByTestId('space-toggle-mobile').hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await page.getByTestId('delete-space-mobile').click()
  await expect(page.getByTestId('delete-list').locator('li')).toHaveText(['Shop / Mobile','Shop / Release'])
  await expect(page.getByText('Old notes', { exact: true })).toBeVisible()
  const confirm = page.getByTestId('confirm-delete-space')
  const copies = page.getByTestId('delete-task')
  const sessions = page.getByTestId('delete-sessions')
  const dialog = page.getByRole('dialog').filter({ has: confirm })
  const layout = () => Promise.all([dialog, copies, sessions, confirm].map(element => element.boundingBox()))
  await expect(confirm).toBeDisabled()
  for (const toggle of [copies, sessions]) {
    await expect(toggle).toHaveRole('switch')
    await expect(toggle).toHaveAccessibleName(/\S/)
    await expect(toggle).toHaveAttribute('aria-checked', 'false')
  }
  await page.evaluate(() => document.fonts.ready)
  await copies.scrollIntoViewIfNeeded()
  const beforeCopies = await layout()
  await copies.press('Space')
  await expect(copies).toHaveAttribute('aria-checked', 'true')
  await expect(page.getByText('Child notes', { exact: true })).toBeVisible()
  await expect(confirm).toBeEnabled()
  expect(await layout()).toEqual(beforeCopies)
  await sessions.scrollIntoViewIfNeeded()
  const initial = await layout()
  await sessions.click()
  await expect(sessions).toHaveAttribute('aria-checked', 'true')
  await expect(dialog.getByText(/cannot be recovered/)).toBeVisible()
  expect(await layout()).toEqual(initial)
  await sessions.press('Enter')
  await expect(sessions).toHaveAttribute('aria-checked', 'false')
  await expect(dialog.getByText(/read-only copy/)).toBeVisible()
  expect(await layout()).toEqual(initial)
  expect(requests).toEqual([])
  await confirm.click()
  await expect(confirm).toHaveCount(0)
  expect(requests).toEqual([{ expectedSpaceIds: ['mobile','nested'], deleteTask: true, closeSessions: true, deleteSessions: false, expectedSessionIds: ['old', 'keep'] }])
  await expect(sidebar.getByTestId('space-toggle-mobile')).toHaveCount(0)
  await expect(sidebar.getByTestId('space-toggle-nested')).toHaveCount(0)
})

test('workspace deletion offers scoped service cleanup only when blocked and requires a fresh confirmation', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  const copy = { ...mobile, id: 'copy', name: 'Release', kind: 'isolated', sourceSpaceId: mobile.id }
  const service = { id: 'linked', name: 'Release server', spaceId: copy.id, runId: 'run', revision: 3 }
  const unrelated = { ...service, id: 'other', name: 'Unrelated server', spaceId: root.id }
  let project = { ...shop, spaces: [root, mobile, copy] }
  let removed = false
  let reads = 0
  const deletes: unknown[] = []
  const actions: unknown[] = []
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/projects/shop/spaces/mobile/removal-preview', route => route.fulfill({ json: { sessions: [] } }))
  await routeApi(page, '**/api/projects/shop/spaces/mobile/delete', route => {
    deletes.push(route.request().postDataJSON())
    if (!removed) return route.fulfill({ status: 409, json: { code: 'request_conflict', params: { reason: 'services' } } })
    project = { ...shop, spaces: [root] }
    return route.fulfill({ json: project })
  })
  await routeApi(page, '**/api/projects/shop/services', route => {
    if (route.request().method() === 'GET') {
      reads++
      return route.fulfill({ json: removed ? [unrelated] : [unrelated, service] })
    }
    const input = route.request().postDataJSON()
    actions.push([input.action, input.service.id])
    if (input.action === 'remove') removed = true
    return route.fulfill({ json: { service, available: true, running: input.action === 'status' } })
  })
  await page.goto('/installation-config.html?view=/dashboard&lang=en')
  const sidebar = await openSidebar(page)
  if (page.viewportSize()!.width > 940) await sidebar.getByTestId('space-toggle-mobile').hover()
  await sidebar.getByTestId('project-actions-mobile-trigger').click()
  await page.getByTestId('delete-space-mobile').click()
  await page.getByTestId('delete-task').click()
  const confirm = page.getByTestId('confirm-delete-space')
  const cleanup = page.getByTestId('workspace-services')
  expect(reads).toBe(0)
  await confirm.click()
  await expect(cleanup).toContainText('Release server')
  await expect(cleanup).not.toContainText('Unrelated')
  await expect(confirm).toBeDisabled()
  await cleanup.getByRole('button', { name: 'Stop' }).click()
  await cleanup.getByRole('button', { name: 'Remove' }).click()
  expect(actions).toEqual([['status', service.id], ['stop', service.id]])
  await cleanup.getByRole('button', { name: 'Confirm removal' }).click()
  await expect(cleanup).toHaveCount(0)
  await expect(confirm).toBeEnabled()
  expect(actions).toEqual([['status', service.id], ['stop', service.id], ['remove', service.id]])
  expect(reads).toBe(2)
  expect(deletes).toHaveLength(1)
  await confirm.click()
  await expect(confirm).toHaveCount(0)
  expect(deletes).toHaveLength(2)
  expect(deletes[1]).toEqual(deletes[0])
})

test('wake and keep-alive affect the project sandbox while close and restart target only the chat', { tag: '@mobile-ci' }, async ({ page }) => {
  // Exercise both trips to project settings and reload the closed chat before restarting it.
  test.setTimeout(60_000)
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  let archiveReads = 0
  await routeApi(page, '**/api/projects/archives', route => {
    archiveReads++
    return route.fulfill({ json: [] })
  })
  const sandbox = {
    id: 72, projectId: shop.id, name: 'shop-runtime', status: 'stopped', containerStatus: 'exited',
    recoveryKind: 'snapshot', keepAlive: false, connected: false, hasCodeServer: false,
    destroyAt: new Date(Date.now() + 7200000).toISOString(),
  }
  await routeApi(page, '**/api/sandboxes', route => route.fulfill({ json: [
    { ...sandbox, id: 71, projectId: 'other', keepAlive: true }, sandbox,
  ] }))
  const chat = {
    id: 'checkout', title: 'Checkout', agentName: 'Assistant', userId: 'installation-config-test',
    projectId: shop.id, spaceId: root.id, taskId: root.taskId, workspaceKind: root.kind,
    status: 'running', sandboxId: sandbox.id, busy: false, waiting: 0,
  }
  const snapshot = () => ({ ...chat, sandbox: { ...sandbox, paused: sandbox.status === 'stopped' } })
  const writes: string[] = []
  await routeApi(page, '**/api/sandboxes/72/{wake,keep-alive}', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    writes.push(`${request.method()} ${path}`)
    if (path.endsWith('/wake')) {
      expect(request.postData()).toBeNull()
      Object.assign(sandbox, { status: 'running', containerStatus: 'running', connected: true, hasCodeServer: true })
    } else {
      expect(request.postDataJSON()).toEqual({ keepAlive: !sandbox.keepAlive })
      sandbox.keepAlive = !sandbox.keepAlive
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
  const chatUrl = '/installation-config.html?view=/conversations/checkout'
  await page.goto(chatUrl)
  await page.getByTestId('conversation-wake-sandbox').click()
  await expect(page.getByTestId('conversation-wake-sandbox')).toHaveCount(0)
  await page.getByTestId('sandbox-info-toggle').click()
  const settings = page.getByTestId('sandbox-info-project-settings')
  const toggle = page.getByTestId('project-sandbox-keep-alive')
  const webIde = page.getByTestId('sandbox-info-web-ide')
  await expect(webIde).toBeVisible()
  await expect(page.getByTestId('sandbox-info-keep-alive')).toHaveCount(0)
  await expect(settings.getByTestId('sandbox-info-reclaim')).toContainText('分钟后')
  await settings.click()
  await expect(page.locator('.project-hub h1')).toHaveText('Shop')
  await expect(toggle).toHaveAccessibleName('保持沙箱运行')
  await expect(toggle).not.toBeChecked()
  const hub = page.locator('.project-hub')
  await expect(hub.getByRole('button', { name: '服务', exact: true })).toHaveCount(0)
  await expect(hub.getByRole('switch', { name: '自动截图' })).toBeChecked()
  await expect(hub.getByRole('button', { name: '归档项目', exact: true })).toBeVisible()
  await expect(hub).not.toContainText(/已归档项目|刷新列表/)
  await hub.screenshot({ path: test.info().outputPath('project-sandbox-settings.png') })
  await toggle.click()
  await expect(toggle).toBeChecked()
  const sidebar = await openSidebar(page)
  await sidebar.getByTestId('project-chat-checkout').click()
  await page.getByTestId('sandbox-info-toggle').click()
  await expect(page.getByTestId('sandbox-info-reclaim')).toHaveText('已关闭')
  await page.getByTestId('conversation-close').click()
  await page.getByTestId('conversation-close-confirm').click()
  await expect(page.getByTestId('conversation-closed-bar')).toBeVisible()
  await page.getByTestId('sandbox-info-toggle').click()
  await expect(page.getByTestId('sandbox-info-state')).toHaveText('运行中')
  await expect(webIde).toHaveCount(0)
  await settings.click()
  await expect(toggle).toBeChecked()
  await toggle.click()
  await expect(toggle).not.toBeChecked()
  expect(archiveReads).toBe(0)
  await page.goto(chatUrl)
  await page.getByTestId('sandbox-info-toggle').click()
  await expect(page.getByTestId('sandbox-info-reclaim')).toContainText('分钟后')
  const panel = page.getByTestId('sandbox-info-panel')
  await panel.press('Escape')
  await expect(panel).toBeHidden()
  await page.getByTestId('conversation-restart').click()
  await expect(page.getByTestId('conversation-input')).toBeEditable()
  expect(writes).toEqual([
    'POST /api/sandboxes/72/wake', 'PUT /api/sandboxes/72/keep-alive',
    'POST /api/conversations/checkout/close', 'PUT /api/sandboxes/72/keep-alive',
    'POST /api/conversations/checkout/restart',
  ])
})

test('the project heading keeps counts, switching and Shell accessible with long names', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  await useAppFonts(page)
  const name = 'Shop商城 · ' + 'Checkout and payment integration '.repeat(4)
  const project = { ...shop, name, icon: { type: 'icon', name: 'flask', color: 2 } }
  const shared = { ...shop, id: 'team', name: '设计系统', shared: true, spaces: [] }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [shared] }))
  await page.goto('/installation-config.html?view=/project')
  const heading = page.locator('.project-hub .identity')
  const title = heading.getByRole('heading', { level: 1 })
  const switcher = heading.getByRole('combobox', { name: '选择项目' })
  await expect(title).toBeVisible({ timeout: 20_000 })
  await expect(title).toHaveAttribute('title', name)
  await expect(heading.locator('dt')).toHaveText(['工作区', '仓库'])
  await expect(heading.locator('dd')).toHaveText(['2', '0'])
  await expect(heading.getByRole('button', { name: 'Shell' })).toBeInViewport({ ratio: 1 })
  await page.evaluate(() => document.fonts.ready)
  const layout = await heading.evaluate(header => {
    const name = header.querySelector('h1')!
    const totals = header.querySelector('dl')!.getBoundingClientRect()
    const title = name.getBoundingClientRect()
    return {
      truncated: name.scrollWidth > name.clientWidth && name.clientWidth > 0,
      fits: header.scrollWidth <= header.clientWidth,
      stacked: totals.top >= title.bottom,
    }
  })
  expect(layout).toEqual({ truncated: true, fits: true, stacked: page.viewportSize()!.width <= 630 })
  await switcher.click()
  await page.getByRole('option').filter({ hasText: shared.name }).click()
  await expect(title).toHaveText(shared.name)
  await expect(heading.getByTestId('edit-mark')).toBeDisabled()
  await expect(heading.getByRole('button', { name: 'Shell' })).toHaveCount(0)
})

test('a rename conflict followed by a failed refresh keeps the editor until the owner saves again', async ({ page }) => {
  await mockInstallationApi(page)
  let current = shop
  let offline = false
  const writes: unknown[] = []
  await routeApi(page, '**/api/projects', route => offline
    ? route.fulfill({ status: 503, json: {} })
    : route.fulfill({ json: { projects: [current] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop', route => {
    const input = route.request().postDataJSON()
    writes.push(input)
    if (writes.length === 1) {
      current = { ...shop, name: 'Latest', revision: 2 }
      offline = true
      return route.fulfill({ status: 409, json: { code: 'request_conflict' } })
    }
    current = { ...current, name: input.name, revision: 3 }
    return route.fulfill({ json: current })
  })
  await page.goto('/installation-config.html?view=' + encodeURIComponent('/project?project=shop&tab=projects.settings'))
  await page.locator('.project-hub').getByRole('button', { name: '重命名', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '重命名项目' })
  const input = dialog.getByRole('textbox')
  await input.fill('Draft')
  await input.press('Enter')
  await expect(dialog.getByRole('alert')).toContainText('已保留你的输入')
  await expect(input).toHaveValue('Draft')
  offline = false
  await dialog.getByRole('button', { name: '重试' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Latest')
  await expect(input).toHaveValue('Draft')
  expect(writes).toEqual([{ revision: 1, name: 'Draft' }])
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.locator('.project-hub h1')).toHaveText('Draft')
  expect(writes).toEqual([{ revision: 1, name: 'Draft' }, { revision: 2, name: 'Draft' }])
})

test('owners can rename a project from settings without changing its workspaces', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  let current = shop
  const writes: unknown[] = []
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [current] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop', route => {
    const input = route.request().postDataJSON()
    writes.push([route.request().method(), input])
    current = { ...current, name: input.name, revision: current.revision + 1 }
    return route.fulfill({ json: current })
  })
  const path = '/installation-config.html?view=' + encodeURIComponent('/project?project=shop&tab=projects.settings')
  await page.goto(path)
  const hub = page.locator('.project-hub')
  const rename = hub.getByRole('button', { name: '重命名', exact: true })
  const dialog = page.getByRole('dialog', { name: '重命名项目' })
  const input = dialog.getByRole('textbox', { name: '项目名称' })
  const save = dialog.getByRole('button', { name: '保存', exact: true })
  await rename.click()
  await expect(input).toBeFocused()
  await expect(input).toHaveValue('Shop')
  await expect(input).toHaveCSS('color', await dialog.locator('label').evaluate(el => getComputedStyle(el).color))
  await expect(input).toHaveJSProperty('selectionStart', 0)
  await expect(input).toHaveJSProperty('selectionEnd', 4)
  await expect(save).toBeDisabled()
  await input.fill('   ')
  await expect(save).toBeDisabled()
  await input.press('Escape')
  await expect(dialog).toHaveCount(0)
  expect(writes).toEqual([])

  await rename.click()
  await expect(input).toHaveValue('Shop')
  await input.fill('  商城改版  ')
  await dialog.screenshot({ path: test.info().outputPath('rename-dialog.png') })
  await input.press('Enter')
  await expect(dialog).toHaveCount(0)
  await expect(hub.locator('h1')).toHaveText('商城改版')
  await expect(hub.locator('p[title="商城改版"]')).toHaveText('商城改版')
  await hub.screenshot({ path: test.info().outputPath('rename-settings.png') })
  expect(writes).toEqual([['PATCH', { revision: 1, name: '商城改版' }]])
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('task-project-trigger')).toContainText('商城改版')
  await page.goto(path)
  await expect(hub.locator('h1')).toHaveText('商城改版')
  await hub.getByRole('button', { name: '概览', exact: true }).click()
  await expect(hub.getByText('Mobile', { exact: true })).toBeVisible()
})

test('a shared project settings link does not expose the owner’s sandbox policy', async ({ page }) => {
  await mockInstallationApi(page)
  const shared = { ...shop, shared: true, execution: true }
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shared] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [shared] }))
  let requests = 0
  await routeApi(page, '**/api/sandboxes', route => {
    requests++
    return route.fulfill({ json: [] })
  })
  await page.goto('/installation-config.html?lang=en&view=' + encodeURIComponent('/project?project=shop&tab=projects.settings'))
  const hub = page.locator('.project-hub')
  await expect(hub.locator('h1')).toHaveText('Shop')
  await expect(hub.getByRole('button', { name: 'Overview', exact: true })).toHaveAttribute('aria-pressed', 'true')
  await expect(hub.getByRole('button', { name: 'Settings', exact: true })).toHaveCount(0)
  await expect(hub.getByRole('button', { name: 'Rename', exact: true })).toHaveCount(0)
  await expect(hub.getByRole('button', { name: 'Services', exact: true })).toHaveCount(0)
  await expect(hub.getByTestId('project-sandbox-keep-alive')).toHaveCount(0)
  await expect(hub.getByTestId('project-auto-screenshots')).toHaveCount(0)
  expect(requests).toBe(0)
})

test('a conversation avatar can be previewed, cancelled, saved and opened again', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  const chat = {
    id: 'colors', projectId: shop.id, spaceId:mobile.id, taskId:mobile.taskId,workspaceKind:'default',title: 'Plan', userId: 'installation-config-test',
    agentName: 'Assistant', status: 'running', avatar: { shape: 'circle', color: 'blue' },
    updatedAt: new Date().toISOString(),
  }
  const patches: unknown[] = []
  await routeApi(page, '**/api/conversations**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [chat] } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { artifacts: [] } })
    if (request.method() === 'PATCH') {
      const patch = request.postDataJSON()
      patches.push(patch)
      if (patches.length === 1) return route.fulfill({ status: 500, json: { error: 'retry' } })
      Object.assign(chat, patch, { updatedAt: new Date().toISOString() })
    }
    await route.fulfill({ json: chat })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', socket => {
    socket.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'a', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await page.goto('/installation-config.html?view=/conversations/colors')
  const edit = page.getByTestId('edit-session-avatar')
  const preview = page.getByTestId('avatar-preview')
  const save = page.getByTestId('avatar-save')
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  if (page.viewportSize()!.width > 940) {
    const chat = page.getByTestId('project-chat-colors')
    const pose = chat.locator('.pose')
    const tilt = () => pose.evaluate(el => new DOMMatrixReadOnly(getComputedStyle(el).transform).b)
    await expect.poll(tilt).toBeLessThan(-0.2)
    await chat.locator('.chat-title').hover()
    await expect.poll(tilt).toBeCloseTo(0, 2)
    await edit.hover()
    await expect.poll(tilt).toBeLessThan(-0.2)
  }
  await edit.click()
  await expect(save).toBeDisabled()
  await expect(preview.locator('.eyes')).not.toHaveCSS('animation-name', 'none')
  await page.getByTestId('shape-drop').click()
  await page.getByTestId('shape-heart').click()
  const heart = await page.getByTestId('shape-heart').locator('path').getAttribute('d')
  await expect(preview.locator('path')).toHaveAttribute('d', heart!)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await expect(preview.locator('.eyes')).toHaveCSS('animation-name', 'none')
  await page.getByTestId('shape-circle').click()
  await expect(save).toBeDisabled()
  await page.getByTestId('avatar-shuffle').click()
  await expect(preview).not.toHaveAttribute('data-avatar', 'circle-blue')
  await page.keyboard.press('Escape')
  await expect(preview).toHaveCount(0)
  expect(patches).toEqual([])
  await edit.click()
  await expect(preview).toHaveAttribute('data-avatar', 'circle-blue')
  await page.getByTestId('shape-clover').click()
  await page.getByTestId('color-teal').click()
  await save.click()
  await expect(page.getByTestId('avatar-editor').getByRole('alert')).toBeVisible()
  await expect(preview).toHaveAttribute('data-avatar', 'clover-teal')
  await expect(edit.locator('[data-avatar]')).toHaveAttribute('data-avatar', 'circle-blue')
  await save.click()
  const patch = { avatar: { shape: 'clover', color: 'teal' } }
  await expect(edit.locator('[data-avatar]')).toHaveAttribute('data-avatar', 'clover-teal')
  expect(patches).toEqual([patch, patch])
  await page.reload()
  await expect(edit.locator('[data-avatar]')).toHaveAttribute('data-avatar', 'clover-teal')
  await edit.click()
  await page.getByTestId('avatar-editor').getByRole('textbox').fill('Tasks')
  await save.click()
  await expect(page.getByTestId('conversation-title')).toHaveText('Tasks')
  expect(patches.at(-1)).toEqual({ title: 'Tasks' })
  await expect(edit.locator('[data-avatar]')).toHaveAttribute('data-avatar', 'clover-teal')
})

test('shared chats open from a card beside their main chat and keep independent drafts', async ({ page }) => {
  await mockInstallationApi(page)
  const small = page.viewportSize()!.width < 800
  if (!small) await page.setViewportSize({ width: 1440, height: 900 })
  const task = { ...mobile, name: '支付功能' }
  const copy = { ...task, kind: 'isolated', id: 'copy', sourceSpaceId: task.id }
  const project = { ...shop, name: '商城应用', spaces: [root, task, copy] }
  const main = {
    id: 'main', projectId: shop.id, taskId: task.taskId, spaceId: task.id, workspaceKind: 'default',
    title: '订单支付流程', agentName: 'Codex', backend: 'codex', currentConfigurationId: 'codex', currentModelId: 'gpt-5.4', status: 'running', busy: false,
    userId: 'installation-config-test', createdAt: '2026-01-01T09:00:00Z',
  }
  const other = { ...main, id: 'web', title: '收银台界面', workspaceKind: 'isolated', spaceId: copy.id }
  const review = { ...main, id: 'review', avatar: { shape: 'bloom', color: 'green' }, title: '代码审查', agentName: 'Claude', backend: 'claude_code', currentConfigurationId: 'claude', currentModelId: 'sonnet', sourceSessionId: main.id }
  const qa = { ...main, id: 'qa', avatar: { shape: 'spark', color: 'blue' }, title: '回归测试', createdAt: '2026-01-01T10:00:00Z' }
  const rows = [review, qa, main, other]
  const posts: Array<Record<string, unknown>> = []
  const destinations: string[] = []
  const resourceReads = new Set<string>()
  const creatingSide = Promise.withResolvers<void>()
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [project] } }))
  const agents = ['Codex', 'Claude'].map(name => ({ name, modelBinding: { kind: 'configuration', configurationId: name.toLowerCase() } }))
  await routeApi(page, '**/api/agents', route => route.fulfill({ json: agents }))
  await routeApi(page, '**/api/installation/credentials', route => route.fulfill({ json: { items: [{ id: 'key', configured: true }] } }))
  await routeApi(page, '**/api/installation/model-configurations', route => route.fulfill({ json: { items: [
    { id: 'codex', name: 'Codex', state: 'active', backend: 'codex', binding: { kind: 'platform', credentialId: 'key', modelId: 'gpt-5.4' } },
    { id: 'claude', name: 'Claude', state: 'active', backend: 'claude_code', binding: { kind: 'platform', credentialId: 'key', modelId: 'sonnet' } },
  ] } }))
  await routeApi(page, '**/api/acp-backends/*/models*', route => route.fulfill({ json: { models: [
    { id: 'gpt-5.4', name: 'GPT-5.4' }, { id: 'sonnet', name: 'Claude Sonnet' },
  ] } }))
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (route.request().method() === 'POST') {
      posts.push(route.request().postDataJSON())
      destinations.push(path)
    }
    if (path === '/api/conversations') {
      if (route.request().method() === 'POST') {
        await creatingSide.promise
        const created = { ...main, id: 'new', title: '补充测试', createdAt: new Date().toISOString() }
        rows.push(created)
        return route.fulfill({ json: created })
      }
      return route.fulfill({ json: { sessions: rows, maxSandboxes: 5, usedSandboxes: 1 } })
    }
    const id = path.split('/')[3]
    if (path.endsWith('/messages')) {
      const messages = [{ id: 'm1', role: 'user', content: 'History of ' + id }]
      return route.fulfill({ json: { messages, hasMore: false } })
    }
    if (path.endsWith('/resources')) {
      resourceReads.add(id!)
      return route.fulfill({ json: { sessionId: id, artifacts: [] } })
    }
    if (path.endsWith('/turns')) return route.fulfill({ json: { userMsgId: 'sent', waiting: 0 } })
    return route.fulfill({ json: rows.find(row => row.id === id) })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: ws.url(), sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await page.goto('/installation-config.html?view=/conversations/main&theme=dark')
  const mainInput = page.getByTestId('conversation-input').first()
  await expect(mainInput).toBeEditable({ timeout: 15000 })
  if (!small) {
    await expect(page.getByTestId('project-chat-main')).toBeVisible()
    await expect(page.getByTestId('project-chat-web')).toBeVisible()
    await expect(page.getByTestId('project-chat-review')).toHaveCount(0)
    await expect(page.getByTestId('project-chat-qa')).toHaveCount(0)
  }
  await mainInput.fill('继续检查退款流程')
  const trigger = page.getByTestId('side-chat-trigger')
  const panel = page.getByTestId('side-chat-drawer')
  const card = page.getByTestId('side-chat-card')
  const sideInput = panel.getByTestId('conversation-input')
  const before = await mainInput.boundingBox()
  await trigger.click()
  await expect(card).toBeVisible()
  await expect(panel).toHaveCount(0)
  await expect(card.getByRole('button')).toHaveCount(5)
  await expect(card.getByTestId('side-chat-delete-review')).toBeVisible()
  await expect(card.getByTestId('side-chat-delete-qa')).toBeVisible()
  await expect(card).not.toContainText(other.title)
  await expect(card).not.toContainText(/Claude|Codex/)
  await expect(card.getByTestId('side-chat-row-review').locator('[data-avatar="bloom-green"]')).toBeVisible()
  await expect(card.getByTestId('side-chat-row-qa').locator('[data-avatar="spark-blue"]')).toBeVisible()
  expect(await mainInput.boundingBox()).toEqual(before)
  await page.keyboard.press('Escape')
  await expect(card).toHaveCount(0)
  await trigger.click()
  await page.getByTestId('side-chat-row-review').click()
  await expect(card).toHaveCount(0)
  await expect(sideInput).toBeEditable()
  await expect(panel.getByText('History of review')).toBeVisible()
  await expect(page.getByTestId('side-chat-tab-review').locator('[data-avatar="bloom-green"]')).toBeVisible()
  await expect(page.locator('.conversation-toolbar')).toHaveCount(1)
  await expect(panel.getByTestId('conversation-artifact-panel')).toHaveCount(0)
  await sideInput.fill('补一个并发回调的测试')
  if (!small) {
    await expect(mainInput).toBeInViewport()
    await expect(sideInput).toBeInViewport()
    const sash = page.getByTestId('conversation-panel-sash')
    const width = Number(await sash.getAttribute('aria-valuenow'))
    await sash.press('ArrowLeft')
    await expect.poll(async () => Number(await sash.getAttribute('aria-valuenow'))).toBeGreaterThan(width)
    await mainInput.fill('检查退款流程')
    const preferred = await sash.getAttribute('aria-valuenow')
    await page.getByTestId('side-chat-expand').click()
    await expect(mainInput).not.toBeInViewport()
    await page.getByTestId('side-chat-expand').click()
    await expect(sash).toHaveAttribute('aria-valuenow', preferred!)
  }
  await page.getByTestId(small ? 'side-chat-back' : 'conversation-panel-toggle').click()
  await expect(panel).toHaveCount(0)
  await expect(mainInput).toHaveValue(small ? '继续检查退款流程' : '检查退款流程')
  await trigger.click()
  await page.getByTestId('side-chat-row-qa').click()
  await expect(page.getByTestId('side-chat-tab-qa').locator('[data-avatar="spark-blue"]')).toBeVisible()
  await expect(sideInput).toHaveValue('')
  await page.getByTestId('side-chat-tab-review').click()
  await expect(sideInput).toHaveValue('补一个并发回调的测试')
  await page.getByTestId('side-chat-close-review').click()
  await expect(page.getByTestId('side-chat-tab-qa')).toHaveAttribute('aria-selected', 'true')
  await page.getByTestId(small ? 'side-chat-back' : 'conversation-panel-toggle').click()
  await trigger.click()
  await page.getByTestId('side-chat-new').click()
  await page.getByTestId('side-chat-input').fill('补充测试')
  expect(posts).toEqual([])
  await page.getByTestId('side-chat-send').click()
  await expect(panel.locator('.chat-user-message')).toHaveText('补充测试')
  await expect(panel.getByTestId('conversation-agent-activity')).toHaveText('正在准备回复…')
  await expect(page.getByTestId('side-chat-input')).toBeHidden()
  await page.getByTestId('side-chat-tab-qa').click()
  await expect(sideInput).toBeEditable()
  await page.getByTestId('side-chat-tab-+').click()
  await expect(panel.locator('.chat-user-message')).toHaveText('补充测试')
  creatingSide.resolve()
  await expect(page.getByTestId('side-chat-tab-new')).toHaveAttribute('aria-selected', 'true')
  expect(posts).toHaveLength(2)
  expect(posts[0]).toMatchObject({ projectId: shop.id, spaceId: task.id, workspaceMode: 'inherit', parentSessionId: main.id })
  expect(posts[0]).not.toHaveProperty('title')
  expect(posts[1]).toMatchObject({ text: '补充测试' })
  expect(destinations).toEqual(['/api/conversations', '/api/conversations/new/turns'])
  if (!small) {
    await page.getByTestId('side-chat-tab-qa').click()
    await sideInput.fill('检查支付')
    // Dispatch both sends in one turn without racing the browser's single pointer.
    await page.getByTestId('conversation-send').evaluateAll(buttons => {
      for (const button of buttons) (button as HTMLButtonElement).click()
    })
    await expect.poll(() => posts.length).toBe(4)
    expect(posts[destinations.indexOf('/api/conversations/qa/turns')]?.text).toBe('检查支付')
    expect(posts[destinations.indexOf('/api/conversations/main/turns')]?.text).toBe('检查退款流程')
  }
  expect([...resourceReads]).toEqual([main.id])
  if (!small) {
    const toggle = page.getByTestId('conversation-panel-toggle')
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await toggle.click()
    await expect(panel).toHaveCount(0)
    await toggle.click()
    await expect(page.getByTestId('side-chat-tab-qa')).toHaveAttribute('aria-selected', 'true')
    await page.getByTestId('react-artifact-tab-new').click()
    await expect(page.getByTestId('conversation-artifact-panel')).toHaveAttribute('data-drawer-mode', 'artifacts')
    await expect(panel).toHaveCount(0)
    await expect(page.getByTestId('react-artifact-card-side')).toHaveCount(0)
    await trigger.click()
    await page.getByTestId('side-chat-search').fill('代码')
    await expect(page.getByTestId('side-chat-row-qa')).toHaveCount(0)
    await page.getByTestId('side-chat-row-review').click()
    await expect(sideInput).toHaveValue('补一个并发回调的测试')
    await expect(page.getByTestId('side-chat-tab-qa')).toHaveCount(1)
    await page.getByTestId('sidebar-tabs-trigger').click()
    const qaTab = page.getByTestId('sidebar-tabs-panel').getByRole('button', { name: qa.title })
    await expect(qaTab.locator('[data-avatar="spark-blue"]')).toBeVisible()
    await qaTab.click()
    await expect(page.getByTestId('side-chat-tab-qa')).toHaveAttribute('aria-selected', 'true')
    // This fixture uses memory history. A cold load needs the selected route
    // in "view", just as browser history would supply it in the real app.
    await page.goto('/installation-config.html?view=' + encodeURIComponent('/conversations/main?side=qa'))
    await page.reload()
    await expect(page.getByTestId('side-chat-tab-qa')).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByTestId('side-chat-tab-review')).toHaveCount(1)
    await page.getByTestId('side-chat-tab-qa').press('ArrowRight')
    await expect(page.getByTestId('side-chat-tab-new')).toHaveAttribute('aria-selected', 'true')
  }
  await page.goto('/installation-config.html?view=/conversations/review')
  await expect(panel.getByText('History of review')).toBeVisible()
  await page.getByTestId(small ? 'side-chat-back' : 'conversation-panel-toggle').click()
  await expect(page.getByText('History of main')).toBeVisible()
})

async function openDeletionFixture(page: Page, status = 'running') {
  await mockInstallationApi(page)
  const task = { ...mobile, name: '支付功能' }
  const copy = { ...task, kind: 'isolated', id: 'copy', sourceSpaceId: mobile.id }
  const main = {
    id: 'primary', projectId: shop.id, taskId: mobile.taskId, spaceId: mobile.id, workspaceKind: 'default',
    title: '支付接口', agentName: 'Assistant', userId: 'installation-config-test', status,
    avatar: { shape: 'heart', color: 'blue' },
    createdAt: '2026-01-01T09:00:00Z', sandboxId: 7, busy: false,
  }
  const review = { ...main, id: 'review', title: '代码审查', avatar: { shape: 'bloom', color: 'green' }, sourceSessionId: main.id, status: 'running' }
  const tests = { ...main, id: 'tests', title: '测试记录', status: 'closed', avatar: { shape: 'drop', color: 'orange' }, sourceSessionId: main.id }
  const other = { ...main, id: 'separate', title: '收银台界面', avatar: { shape: 'bloom', color: 'violet' }, status: 'running', spaceId: copy.id, workspaceKind: 'isolated' }
  const requests: string[] = []
  let rows = [main, review, tests, other]
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [{ ...shop, name: '商城应用', spaces: [root, task, copy] }] } }))
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: rows, maxSandboxes: 5, usedSandboxes: 1 } })
    const id = path.split('/')[3]
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: id, artifacts: [] } })
    if (path.endsWith('/close') && route.request().method() === 'POST') {
      requests.push(path)
      rows = rows.map(row => row.id === id ? { ...row, status: 'closed' } : row)
    }
    if (route.request().method() === 'DELETE') {
      requests.push(path)
      const deletedSessionIds = id === main.id ? [main.id, review.id, tests.id] : [id]
      rows = rows.filter(row => !deletedSessionIds.includes(row.id))
      return route.fulfill({ json: { ok: true, deletedSessionIds } })
    }
    return route.fulfill({ json: rows.find(row => row.id === id) })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: ws.url(), sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await page.goto('/installation-config.html?view=/conversations/primary&lang=zh-CN')
  await expect(page.getByTestId('side-chat-trigger')).toBeVisible()
  return { main, review, tests, requests }
}

test('deleting a main chat confirms and removes its side chats but keeps the other checkout', async ({ page }) => {
  const { main, review, tests, requests } = await openDeletionFixture(page, 'closed')
  await page.getByTestId('side-chat-trigger').click()
  await expect(page.getByTestId('side-chat-row-review')).toBeVisible()
  await expect(page.getByTestId('side-chat-row-tests')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByTestId('sandbox-info-toggle').click()
  await page.getByTestId('conversation-delete').click()
  await expect(page.getByTestId('conversation-delete-sides')).toContainText('全部侧聊')
  await expect(page.getByTestId('conversation-delete-sides')).toContainText('排队的任务会取消')
  await expect(page.getByTestId('conversation-delete-sides')).toContainText('项目文件会保留')
  expect(requests).toEqual([])
  await page.getByTestId('conversation-delete-confirm').click()
  await expect(page.getByTestId('home-input')).toBeVisible()
  expect(requests).toEqual(['/api/conversations/primary'])
  const sidebar = await openSidebar(page)
  await expect(sidebar.getByTestId('project-chat-separate')).toBeVisible()
  for (const row of [main, review, tests]) await expect(sidebar.getByTestId('project-chat-' + row.id)).toHaveCount(0)
})

test('deleting a running chat from its own row leaves the workspace intact', async ({ page }) => {
  const { requests } = await openDeletionFixture(page)
  await page.getByTestId('sandbox-info-toggle').click()
  await expect(page.getByTestId('conversation-close')).toBeVisible()
  await page.getByTestId('conversation-delete').click()
  await expect(page.getByTestId('conversation-delete-name')).toHaveText('支付接口')
  await page.getByTestId('conversation-delete-cancel').click()
  expect(requests).toEqual([])

  const sidebar = await openSidebar(page)
  const chat = sidebar.getByTestId('project-chat-primary')
  if (page.viewportSize()!.width > 940) await chat.hover()
  await sidebar.getByTestId('chat-actions-primary-trigger').click()
  const remove = page.getByTestId('chat-delete-primary')
  await expect(remove).toContainText('删除会话')
  await expect(page.getByTestId('delete-space-mobile')).toHaveCount(0)
  await remove.click()
  await expect(page.getByTestId('conversation-delete-sides')).toContainText('全部侧聊')
  expect(requests).toEqual([])
  await page.getByTestId('conversation-delete-confirm').click()
  await expect(page.getByTestId('home-input')).toBeVisible()
  expect(requests).toEqual(['/api/conversations/primary/close', '/api/conversations/primary'])
  const remaining = await openSidebar(page)
  await expect(remaining.getByTestId('project-chat-primary')).toHaveCount(0)
  await expect(remaining.getByTestId('space-toggle-mobile')).toBeVisible()
  await expect(remaining.getByTestId('project-chat-separate')).toBeVisible()
})

test('deleting a side chat from the card preserves the parent and sibling', async ({ page }) => {
  const { requests } = await openDeletionFixture(page)
  const trigger = page.getByTestId('side-chat-trigger')
  await trigger.click()
  await page.getByTestId('side-chat-row-review').click()
  const drawer = page.getByTestId('side-chat-drawer')
  await expect(drawer).toBeVisible()
  if (page.viewportSize()!.width <= 940) await page.getByTestId('side-chat-back').click()
  await trigger.click()
  await page.getByTestId('side-chat-delete-review').click()
  await expect(page.getByTestId('conversation-delete-name')).toHaveText('代码审查')
  await expect(page.getByTestId('conversation-delete-side-only')).toContainText('主会话、其他侧聊和项目文件会保留')
  await expect(page.getByTestId('conversation-delete-sides')).toHaveCount(0)
  expect(requests).toEqual([])
  await page.getByTestId('conversation-delete-confirm').click()
  await expect(page.getByTestId('conversation-delete-name')).toHaveCount(0)
  expect(requests).toEqual(['/api/conversations/review/close', '/api/conversations/review'])
  await expect(drawer).toHaveCount(0)
  await trigger.click()
  await expect(page.getByTestId('side-chat-row-review')).toHaveCount(0)
  await expect(page.getByTestId('side-chat-row-tests')).toBeVisible()
  await expect(page.getByTestId('side-chat-new')).toBeVisible()
})

test('the owner changes automatic screenshots in Settings and manages thumbnails in Previews', async ({ page }) => {
  await mockInstallationApi(page)
  let enabled = true
  const writes: boolean[] = []
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop/preview-policy', route => {
    expect(route.request().method()).toBe('PATCH')
    const input = route.request().postDataJSON()
    expect(input).toEqual({ enabled: !enabled })
    enabled = input.enabled
    writes.push(enabled)
    return route.fulfill({ json: { ok: true } })
  })
  await routeApi(page, '**/api/projects/shop/previews?**', route => route.fulfill({ json: {
    auto: enabled, total: 1,
    items: [{ registration: 1, sessionId: 'checkout', title: 'Checkout', label: 'Shop app', spaceId: 'root',
      port: 3000, running: true, thumbnail: enabled ? {} : undefined }],
  } }))
  await page.goto('/installation-config.html?view=/project&lang=en')
  const hub = page.locator('.project-hub')
  const tab = (name: string) => hub.locator('.tabs').getByRole('button', { name, exact: true }).click()
  const toggle = hub.getByRole('switch', { name: 'Automatic screenshots' })
  await tab('Previews')
  await expect(hub.getByRole('button', { name: 'Shop app', exact: true })).toBeVisible()
  const menu = hub.getByTestId('preview-actions-1-trigger')
  const retake = page.getByRole('button', { name: 'Retake screenshot' })
  await menu.click()
  await expect(retake).toBeEnabled()
  await page.keyboard.press('Escape')
  await expect(menu).toHaveAttribute('aria-expanded', 'false')
  await expect(toggle).toHaveCount(0)
  await tab('Settings')
  await expect(toggle).toBeChecked()
  await expect(toggle).toHaveAccessibleDescription(/deletes existing preview screenshots/)
  await toggle.click()
  await expect(toggle).not.toBeChecked()
  await tab('Previews')
  await expect(hub.getByRole('button', { name: 'Shop app', exact: true })).toBeVisible()
  await menu.click()
  await expect(page.getByTestId('preview-actions-1-panel')).toBeVisible()
  await expect(retake).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(menu).toHaveAttribute('aria-expanded', 'false')
  await tab('Settings')
  await expect(toggle).toHaveAttribute('aria-checked', 'false')
  await toggle.click()
  await expect(toggle).toBeChecked()
  expect(writes).toEqual([false, true])
})

test('project previews link to the right chat and confirm before stopping a service @mobile-ci', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop/sandbox/metrics**', route =>
    route.fulfill({ json: { summary: {}, points: [], step: 10000 } }))
  const app = {
    sessionId: 'checkout', registration: 71, spaceId: 'mobile', title: '调整结账页按钮在小屏设备上的位置与文字换行',
    label: '结账页 · 手机布局', port: 5173, running: true, healthy: true,
    thumbnail: { version: 'v1', takenAt: 1798673400000 },
  }
  const external = {
    sessionId: 'docs', registration: 72, spaceId: 'root', title: '订单接口文档', label: '开发文档', domain: 'docs.example.org', port: 0,
  }
  let stopped = false
  await routeApi(page, '**/api/projects/shop/previews?*', route => {
    const items = stopped ? [external] : [app, external]
    return route.fulfill({ json: { items, total: items.length, auto: true } })
  })
  await routeApi(page, '**/api/conversations/checkout/preview?*', route => {
    const url = new URL(route.request().url())
    expect(route.request().method()).toBe('DELETE')
    expect(url.searchParams.get('registration')).toBe('71')
    expect(url.searchParams.get('stop')).toBe('true')
    stopped = true
    return route.fulfill({ json: { result: 'stopped' } })
  })
  await page.goto('/installation-config.html?view=/project')
  const hub = page.locator('.project-hub')
  const tab = hub.getByRole('button', { name: '预览', exact: true })
  await tab.waitFor()
  const screenshot = await hub.screenshot()
  await routeApi(page, '**/api/conversations/checkout/preview/thumbnail?*', route =>
    route.fulfill({ contentType: 'image/png', body: screenshot }))
  await tab.click()
  const card = hub.getByRole('article').filter({ hasText: app.label })
  const link = card.getByRole('link', { name: /进入会话/ })
  await expect(link).toHaveAttribute('href', '/conversations/checkout')
  await expect(link).toContainText(app.title)
  await expect(hub.getByRole('switch', { name: '自动截图' })).toHaveCount(0)
  const options = card.getByTestId('preview-actions-71-trigger')
  await options.click()
  await expect(page.getByRole('link', { name: '进入会话', exact: true })).toHaveAttribute('href', '/conversations/checkout')
  await expect(page.getByRole('button', { name: '刷新缩略图' })).toBeVisible()
  await expect(page.getByRole('button', { name: '清除缩略图' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(options).toHaveAttribute('aria-expanded', 'false')
  expect(await card.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await card.getByRole('button', { name: '停止预览' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText(app.title)
  await expect(dialog.getByRole('switch')).toBeChecked()
  expect(stopped).toBe(false)
  await dialog.getByRole('button', { name: '停止预览' }).click()
  await expect(card).toHaveCount(0)
  await expect(hub.getByRole('link', { name: /进入会话/ })).toHaveAttribute('href', '/conversations/docs')
  await expect(hub.getByRole('button', { name: '移除预览' })).toBeVisible()
  expect(stopped).toBe(true)
  // The conversation is not in the sidebar's initial page.
  const chat = {
    id: external.sessionId, projectId: shop.id, spaceId: root.id, taskId: root.taskId,
    title: external.title, userId: 'installation-config-test', agentName: 'Assistant', status: 'running',
  }
  const message = { id: 'first', sessionId: chat.id, role: 'user', content: '请整理订单接口的参数', createdAt: '2026-12-29T00:00:00Z' }
  await routeApi(page, '**/api/conversations/docs**', route => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [message], hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { artifacts: [] } })
    if (path.endsWith('/preview')) return route.fulfill({ json: { preview: null } })
    return route.fulfill({ json: chat })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', socket => {
    socket.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'docs', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  await Promise.all([
    page.waitForResponse(response => new URL(response.url()).pathname === '/api/conversations/docs/messages' && response.ok()),
    hub.getByRole('link', { name: /进入会话/ }).click(),
  ])
  await expect(page.getByText(message.content, { exact: true }).first()).toBeVisible()
})

test('the project roster uses current revisions and refreshes on removal', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  const joinedAt = new Date().toISOString()
  let revision = 1
  const members = [{ username: 'alice', role: 'owner', joinedAt }]
  await routeApi(page, '**/api/projects/shop/members', route => {
    if (route.request().method() === 'GET') {
      return route.fulfill({ json: { revision, actor: 'alice', role: 'owner', members } })
    }
    const body = route.request().postDataJSON()
    expect(body.revision).toBe(revision++)
    expect(body.username).toBe('bob')
    if (body.remove) members.pop()
    else {
      expect(body.role).toBe('viewer')
      members.push({ username: body.username, role: body.role, joinedAt })
    }
    return route.fulfill({ json: { ok: true } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  await page.getByRole('button', { name: 'Members', exact: true }).click()
  await page.getByRole('button', { name: 'Add member', exact: true }).click()
  const modal = page.getByRole('dialog')
  await modal.getByRole('textbox', { name: 'Exact account name' }).fill('bob')
  await expect(page.getByText(/Members can view the project overview|projects\.members\.note/)).toHaveCount(0)
  await modal.getByRole('button', { name: 'Add member' }).click()
  await page.getByRole('button', { name: 'Remove bob' }).click()
  await modal.getByRole('button', { name: 'Remove' }).click()
  await expect(page.getByRole('row')).toHaveCount(2)
  expect(revision).toBe(3)
})

test('monitor uses the selected interval and displays server peak values', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  const now = Date.now()
  await routeApi(page, '**/api/projects/shop/sandbox/metrics**', route => {
    const params = new URL(route.request().url()).searchParams
    const to = Number(params.get('to')) || now
    const from = Number(params.get('from')) || to - 900000
    const cpu = { avg: 30, peak: to - from === 3600000 ? 97 : 40, peakAt: now, lastAt: now, duration: 10000, min: 15, count: 1, last: 30 }
    return route.fulfill({ json: { from, to, step: 10000, summary: { cpu }, points: [{ at: now, values: { cpu } }] } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  await page.getByRole('button', { name: 'Resource usage', exact: true }).first().click()
  await expect(page.getByText('40.0%')).toBeVisible()
  const disk = page.getByRole('button', { name: /Workspace disk/ })
  await expect(disk.locator('strong')).toHaveText('—')
  await page.getByRole('button', { name: '1h', exact: true }).click()
  await expect(page.getByText('97.0%')).toBeVisible()
  await expect(page.locator('.chart canvas').first()).toBeVisible()
  await disk.click()
  await expect(page.locator('.chart.empty-row')).toBeVisible()
})

test('a replacement sandbox shows only current metrics and retains the previous disk history', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop/sandbox/metrics**', route => {
    const params = new URL(route.request().url()).searchParams
    const to = Number(params.get('to')) || Date.now()
    const from = Number(params.get('from')) || to - 900000
    const stat = (v: number, age: number) => ({
      avg: v, peak: v, min: v, last: v, peakAt: to - age, lastAt: to - age, duration: 10000, count: 1,
    })
    const cpu = stat(17, 5000)
    const early = { ...stat(40, 35000), duration: 5000 }
    const disk = stat(88, 25000)
    const resumed = to - from === 21600000
    const latest = resumed ? { cpu, disk: stat(0, 5000) } : { cpu }
    // The one-hour window simulates an older server during a rolling upgrade.
    const summary = to - from === 3600000
      ? { cpu, disk: { ...disk, min: 40, avg: 72, duration: 15000, count: 2 } }
      : latest
    const points = [
      { at: early.lastAt, values: { disk: early } },
      { at: disk.lastAt, values: { disk } },
      { at: cpu.lastAt, values: latest },
    ]
    return route.fulfill({ json: { from, to, step: 10000, summary, points } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  const disk = page.getByRole('button', { name: /Workspace disk/ }).first()
  await expect(disk.locator('strong')).toHaveText('—')
  await page.getByRole('button', { name: 'Resource usage', exact: true }).first().click()
  await expect(page.getByRole('button', { name: /CPU/ })).toContainText('17.0%')
  await expect(disk.locator('strong')).toHaveText('—')
  await disk.click()
  await expect(page.locator('.monitor .stats b').nth(1)).toHaveText('88.0%')
  await expect(page.locator('.monitor .stats b').first()).toHaveText('72.0%')
  await expect(page.locator('.chart canvas').first()).toBeVisible()
  await page.getByRole('button', { name: '1h', exact: true }).click()
  await expect(page.locator('.monitor .stats b').first()).toHaveText('72.0%')
  await expect(disk.locator('strong')).toHaveText('—')
  await expect(disk.locator('small')).toHaveCount(0)
  await page.getByRole('button', { name: '6h', exact: true }).click()
  await expect(disk.locator('strong')).toHaveText('0.0%')
})

test('a retired services link falls back to Overview and the project Shell survives tab changes', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, /\/api\/sandboxes\?projectId=shop$/, async route => {
    expect(route.request().method()).toBe('GET')
    await route.fulfill({ json: [{ id: 23, projectId: shop.id, status: 'stopped' }] })
  })
  let serviceReads = 0
  await routeApi(page, '**/api/projects/shop/services', route => {
    serviceReads++
    return route.fulfill({ json: [] })
  })
  await page.goto('/installation-config.html?lang=en&view=' + encodeURIComponent('/project?project=shop&tab=sandbox.services'))
  const hub = page.locator('.project-hub')
  const overview = hub.getByRole('button', { name: 'Overview', exact: true })
  await expect(overview).toHaveAttribute('aria-pressed', 'true')
  await expect(hub.getByRole('button', { name: 'Services', exact: true })).toHaveCount(0)
  const shell = page.getByRole('button', { name: 'Shell', exact: true })
  await shell.click()
  await expect(shell).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText('Waking this sandbox consumes compute.')).toBeVisible()
  await hub.getByRole('button', { name: 'Settings', exact: true }).first().click()
  await expect(hub.getByRole('button', { name: 'Archive project', exact: true })).toBeVisible()
  await expect(shell).toHaveAttribute('aria-pressed', 'true')
  await overview.click()
  await expect(page.getByRole('button', { name: 'Wake sandbox' })).toBeVisible()
  await page.getByRole('button', { name: 'Expand', exact: true }).click()
  await page.getByRole('button', { name: 'Restore', exact: true }).click()
  await page.locator('.project-hub aside').getByRole('button', { name: 'Close' }).click()
  await expect(shell).toBeFocused()
  await expect(shell).toHaveAttribute('aria-pressed', 'false')
  expect(serviceReads).toBe(0)
})

test('project lifecycle requires the exact name and restores the last archived project', async ({ page }) => {
  await mockInstallationApi(page)
  let active = true
  let removed = false
  let chatsRefreshed = false
  let action = ''
  const info = () => ({ id: 'shop', name: 'Shop', action, members: 1, spaces: 2, repositories: 0, sessions: 1, otherSessions: 0, services: 0, points: 1,
    running: false, blockers: [], pending: false, failed: false, operation: 'op-1' })
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: active ? [shop] : [] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({ json: active || removed ? [] : [{ ...info(), complete: true }] }))
  await routeApi(page, '**/api/conversations**', route => {
    if (removed) chatsRefreshed = true
    return route.fulfill({ json: { sessions: [] } })
  })
  await routeApi(page, '**/api/projects/shop/lifecycle', route => {
    const input = route.request().postDataJSON()
    action = input.action
    expect(input.cascade).toBe(action === 'delete' ? true : undefined)
    if (!input.confirmation) return route.fulfill({ json: { ...info(), confirmation: 'check-' + action, expires: 123 } })
    expect(input.confirmation).toBe('check-' + action)
    expect(input.expires).toBe(123)
    if (action === 'delete') expect(input.name).toBe('Shop')
    active = action === 'restore'
    removed = action === 'delete'
    return route.fulfill({ json: { ...info(), complete: true } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  const panel = page.locator('.project-hub')
  const click = (name: string) => panel.getByRole('button', { name, exact: true }).first().click()
  const confirmation = page.getByTestId('project-confirm')
  await click('Settings')
  await expect(panel.getByText('Archived projects', { exact: true })).toHaveCount(0)
  await click('Archive project')
  await confirmation.getByRole('button', { name: 'Archive project' }).click()
  await expect(panel.getByText('Archived projects', { exact: true }).first()).toBeVisible()
  if (!(await panel.getByRole('button', { name: 'Restore project' }).count())) await click('Archived projects')
  await click('Restore project')
  const restore = confirmation.getByRole('button', { name: 'Restore project' })
  await expect(restore).toBeEnabled()
  if (page.viewportSize()!.width > 940) {
    // The sidebar refreshes the active projects on return to this tab.
    const refreshed = page.waitForResponse(res => new URL(res.url()).pathname.endsWith('/api/projects'))
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await refreshed
    await expect(restore).toBeEnabled()
  }
  await restore.click()
  await expect(panel.locator('h1')).toHaveText('Shop')
  await click('Settings')
  await click('Delete permanently')
  const submit = confirmation.getByRole('button', { name: 'Delete permanently' })
  const name = confirmation.getByRole('textbox', { name: 'Type Shop to confirm deletion' })
  await expect(confirmation.getByRole('dialog', { name: 'Delete project permanently' })).toBeVisible()
  await expect(confirmation).toContainText('queued tasks will be canceled')
  const scope = confirmation.getByTestId('project-scope')
  await expect(scope).toHaveAttribute('aria-expanded', 'false')
  await expect(scope).toContainText('Workspaces · 2')
  await expect(confirmation.getByText('Repositories', { exact: true })).toHaveCount(0)
  await scope.click()
  await expect(scope).toHaveAttribute('aria-expanded', 'true')
  await expect(confirmation.getByText('Repositories', { exact: true })).toBeVisible()
  await scope.click()
  await name.fill('shop')
  await expect(submit).toBeDisabled()
  await name.fill('Shop')
  await expect(submit).toBeEnabled()
  await submit.click()
  await expect(panel.locator('h1')).toHaveCount(0)
  expect(removed).toBe(true)
  await expect.poll(() => chatsRefreshed).toBe(true)
})

test('selecting the current project leaves the archive list and closes mobile navigation', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({ json: [] }))
  await page.goto('/installation-config.html?view=/project')
  const header = page.locator('.project-hub h1')
  await expect(header).toHaveText('Shop')
  const openPicker = async () => {
    const sidebar = await openSidebar(page)
    await sidebar.getByTestId('task-project-trigger').click()
    return page.getByTestId('task-project-panel')
  }
  await (await openPicker()).getByTestId('project-archives').click()
  await expect(header).toHaveText('已归档项目')
  await expect(page.getByTestId('mobile-nav-drawer')).toBeHidden()
  const selected = (await openPicker()).getByTestId('switch-shop')
  await expect(selected).toHaveAttribute('aria-selected', 'true')
  await selected.click()
  await expect(header).toHaveText('Shop')
  await expect(page.getByTestId('mobile-nav-drawer')).toBeHidden()
})

test('the archive list has a single accessible refresh icon and keeps the current view while refreshing', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  let reads = 0
  let release!: () => void
  const longName = 'Shop-mobile-checkout-and-payment-integration-for-the-new-storefront'
  const wait = new Promise<void>(resolve => { release = resolve })
  await routeApi(page, '**/api/projects/archives', async route => {
    reads++
    if (reads === 1) return route.fulfill({ json: [] })
    if (reads === 2) await wait
    if (reads === 3) return route.fulfill({ status: 503, json: {} })
    return route.fulfill({ json: [
      { id: 'shop', name: 'Shop', action: 'archive', operation: 'op-728fa134', complete: true },
      { id: 'notes', name: reads > 3 ? longName : 'Notes', action: 'archive', operation: 'op-dd6814af', pending: true, failed: true },
    ] })
  })
  await page.goto('/installation-config.html?view=' + encodeURIComponent('/project?tab=archives'))
  const panel = page.locator('.project-hub')
  const empty = panel.getByText('暂无已归档项目')
  const refresh = panel.getByRole('button', { name: '刷新列表' })
  await expect(empty).toBeVisible()
  await expect(panel.getByRole('heading', { name: '已归档项目', level: 1 })).toBeVisible()
  await expect(panel.getByRole('button')).toHaveCount(1)
  await expect(refresh).toHaveText('')
  await expect(refresh.locator('[data-icon=refresh]')).toBeVisible()
  await expect(panel.getByTestId('project-auto-screenshots')).toHaveCount(0)
  await panel.screenshot({ path: test.info().outputPath('archives-empty.png') })
  await refresh.focus()
  await page.keyboard.press('Enter')
  await expect(refresh).toBeDisabled()
  await expect(refresh).toHaveAttribute('aria-busy', 'true')
  await expect(empty).toBeVisible()
  release()
  await expect(panel.getByRole('button', { name: '恢复项目' })).toBeVisible()
  await expect(panel.getByRole('button', { name: '继续处理' })).toBeVisible()
  await panel.screenshot({ path: test.info().outputPath('archives-list.png') })
  await refresh.click()
  await expect(panel.getByRole('alert')).toBeVisible()
  await refresh.click()
  await expect(panel.getByText(longName)).toBeVisible()
  await expect(panel.getByRole('button', { name: '继续处理' })).toBeInViewport()
  expect(await panel.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
  expect(reads).toBe(4)
})

test('an incomplete archive opens the standalone archive list once and refreshes it in place', async ({ page }) => {
  await mockInstallationApi(page)
  const info = { id: shop.id, name: shop.name, action: 'archive', operation: 'op-1', members: 1, spaces: 2,
    repositories: 0, sessions: 0, otherSessions: 0, services: 0, points: 1, running: false, blockers: [] }
  let reads = 0
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop/lifecycle', route => route.fulfill({
    json: route.request().postDataJSON().confirmation
      ? { ...info, pending: true, complete: false }
      : { ...info, confirmation: 'check-archive', expires: 123 },
  }))
  await routeApi(page, '**/api/projects/archives', route => {
    reads++
    return route.fulfill({ json: [{ ...info, pending: reads === 1, complete: reads > 1 }] })
  })
  await page.goto('/installation-config.html?lang=en&view=' + encodeURIComponent('/project?project=shop&tab=projects.settings'))
  const panel = page.locator('.project-hub')
  const archive = { name: 'Archive project', exact: true }
  await panel.getByRole('button', archive).click()
  await page.getByTestId('project-confirm').getByRole('button', archive).click()
  await expect(panel.getByRole('heading', { name: 'Archived projects' })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Resume' })).toBeVisible()
  expect(reads).toBe(1)
  await panel.getByRole('button', { name: 'Refresh' }).click()
  await expect(panel.getByRole('button', { name: 'Restore project' })).toBeVisible()
  expect(reads).toBe(2)
  await expect(panel.getByRole('button', { name: 'Back to projects' })).toHaveCount(0)
})

test('project deletion requests a fresh confirmation for expired or invalid tokens', async ({ page }) => {
  await mockInstallationApi(page)
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({ json: [] }))
  const conflicts = [
    { reason: 'changed', message: '重新检查影响范围' },
    { reason: undefined, message: '当前确认已失效' },
  ]
  let reviews = 0
  await routeApi(page, '**/api/projects/shop/lifecycle', route => {
    const input = route.request().postDataJSON()
    if (!input.confirmation) {
      return route.fulfill({ json: {
        id: shop.id, name: shop.name, action: 'delete', running: true, blockers: [],
        spaces: 1, sessions: 0, points: 0, confirmation: 'review-' + ++reviews, expires: 123,
      } })
    }
    expect(input.confirmation).toBe('review-' + reviews)
    const { reason } = conflicts[reviews - 1]
    return route.fulfill({ status: 409, json: { code: 'request_conflict', params: reason ? { reason } : undefined } })
  })
  await page.goto('/installation-config.html?view=/project')
  const panel = page.locator('.project-hub')
  await panel.getByRole('button', { name: '设置', exact: true }).first().click()
  await panel.getByRole('button', { name: '永久删除', exact: true }).click()
  const modal = page.getByTestId('project-confirm')
  const submit = modal.getByTestId('project-lifecycle-submit')
  const name = modal.getByTestId('project-delete-name')
  for (const [i, conflict] of conflicts.entries()) {
    if (i) await modal.getByRole('button', { name: '重新检查' }).click()
    await expect(name).toHaveValue('')
    await expect(submit).toBeDisabled()
    await name.fill(shop.name)
    await submit.click()
    await expect(modal.getByRole('alert')).toContainText(conflict.message)
    await expect(submit).toBeDisabled()
  }
  expect(reviews).toBe(conflicts.length)
})

test('project deletion warns about activity and resumes after a lost response without another switch', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  const info = { id: 'shop', name: 'Grasp', action: 'delete', members: 1, spaces: 8, isolatedSpaces: 2, busySpaces: 0,
    repositories: 1, sessions: 8, otherSessions: 0, services: 0, points: 1, running: false, blockers: [] }
  let pending = false
  let resumed = false
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: resumed ? [] : [{ ...shop, name: info.name }] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({
    json: pending ? [{ ...info, pending: true, failed: true, operation: 'op-1' }] : [],
  }))
  await routeApi(page, '**/api/projects/shop/lifecycle', route => {
    const input = route.request().postDataJSON()
    if (input.resume) {
      expect(input).toEqual({ action: 'delete', name: info.name, resume: 'op-1', cascade: true })
      resumed = true
      return route.fulfill({ json: { ...info, complete: true } })
    }
    if (input.confirmation) {
      expect(input).toEqual({ action: 'delete', name: info.name, confirmation: 'ordinary-check', expires: 123, cascade: true })
      pending = true
      return route.fulfill({ status: 503, json: {} })
    }
    expect(input).toEqual({ action: 'delete', cascade: true })
    return route.fulfill({ json: {
      ...info, running: true, warnings: ['runtime', 'changes', 'team', 'workspace', 'sessions'],
      confirmation: 'ordinary-check', expires: 123,
    } })
  })
  await page.goto('/installation-config.html?view=/project')
  const panel = page.locator('.project-hub')
  await panel.getByRole('button', { name: '设置', exact: true }).first().click()
  await panel.getByRole('button', { name: '永久删除', exact: true }).click()
  const modal = page.getByTestId('project-confirm')
  const submit = modal.getByRole('button', { name: '永久删除', exact: true })
  const warnings = modal.getByRole('alert')
  await expect(warnings).toContainText('活动终端')
  await expect(warnings).toContainText('发现本地改动或未推送的提交')
  await expect(warnings).toContainText('其他账号的私人会话会保留')
  await expect(warnings).toContainText('工作区操作尚未完成')
  await expect(warnings).toContainText('活动会话或排队中的任务')
  await expect(modal).toContainText('包括本次检查后新增的内容')
  await expect(modal.getByRole('switch')).toHaveCount(0)
  const name = modal.getByRole('textbox')
  await expect(name).toBeVisible()
  await expect(submit).toBeDisabled()
  await name.fill(info.name)
  await expect(submit).toBeEnabled()
  await submit.click()
  await expect(modal.getByRole('alert')).toContainText('操作结果未确认。请从项目切换器打开「已归档项目」')
  await expect(submit).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(modal).toHaveCount(0)
  await (await openSidebar(page)).getByTestId('task-project-trigger').click()
  await page.getByTestId('project-archives').click()
  await expect(page.getByTestId('mobile-nav-drawer')).toBeHidden()
  await expect(panel.getByRole('heading', { name: '已归档项目' })).toBeVisible()
  await panel.getByRole('button', { name: '继续处理' }).click()
  await expect(modal).toContainText('op-1')
  await expect(name).toHaveValue('')
  await expect(modal.getByRole('switch')).toHaveCount(0)
  await name.fill('grasp')
  await expect(submit).toBeDisabled()
  await name.fill(info.name)
  await submit.click()
  await expect(modal).toHaveCount(0)
  expect(resumed).toBe(true)
})

test('project deletion can proceed with an offline sandbox without waking it', { tag: '@mobile-ci' }, async ({ page }) => {
  await mockInstallationApi(page)
  let confirmed = false
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: confirmed ? [] : [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/shop/lifecycle', route => {
    const input = route.request().postDataJSON()
    if (input.confirmation) {
      expect(input).toEqual({ action: 'delete', name: shop.name, confirmation: 'review', expires: 123, cascade: true })
      confirmed = true
    }
    return route.fulfill({ json: {
      ...shop, action: 'delete', running: false, blockers: [], warnings: ['unknown', 'checkout'],
      confirmation: 'review', directConfirmation: 'legacy', expires: 123, complete: confirmed,
    } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  const panel = page.locator('.project-hub')
  await panel.getByRole('button', { name: 'Settings', exact: true }).first().click()
  await panel.getByRole('button', { name: 'Delete permanently', exact: true }).click()
  const modal = page.getByTestId('project-confirm')
  await expect(modal.getByRole('alert')).toContainText('You can delete now')
  await expect(modal.getByRole('button', { name: 'Wake sandbox', exact: true })).toBeVisible()
  await modal.getByRole('textbox').fill(shop.name)
  await modal.getByTestId('project-lifecycle-submit').click()
  await expect(modal).toHaveCount(0)
  expect(confirmed).toBe(true)
})

test('project deletion wakes only its stopped sandbox and checks the checkout again', async ({ page }) => {
  await mockInstallationApi(page)
  const guest = { id: 23, projectId: shop.id, status: 'stopped' }
  let wakeCount = 0
  let reviews = 0
  let confirmed = false
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/projects/shared', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/projects/archives', route => route.fulfill({ json: [] }))
  await routeApi(page, '**/api/sandboxes', route => route.fulfill({ json: [
    { ...guest, projectId: 'other', id: 22 }, guest,
  ] }))
  await routeApi(page, '**/api/sandboxes/23/wake', route => {
    expect(route.request().method()).toBe('POST')
    wakeCount++
    if (wakeCount === 1) return route.fulfill({ status: 503, json: {} })
    guest.status = 'running'
    return route.fulfill({ json: guest })
  })
  await routeApi(page, '**/api/projects/shop/lifecycle', route => {
    const input = route.request().postDataJSON()
    if (input.confirmation) confirmed = true
    const running = guest.status === 'running'
    reviews++
    return route.fulfill({ json: {
      id: 'shop', name: 'Shop', action: 'delete', running, blockers: [], warnings: running ? [] : ['checkout'],
      members: 1, spaces: 1, repositories: 1, sessions: 0, otherSessions: 0, services: 0, points: 1,
      confirmation: 'review-' + reviews, expires: 123,
    } })
  })
  await page.goto('/installation-config.html?view=/project&lang=en')
  const panel = page.locator('.project-hub')
  await panel.getByRole('button', { name: 'Settings', exact: true }).first().click()
  await panel.getByRole('button', { name: 'Delete permanently', exact: true }).click()
  const review = page.getByTestId('project-confirm')
  const wake = review.getByRole('button', { name: 'Wake sandbox', exact: true })
  const submit = review.getByRole('button', { name: 'Delete permanently', exact: true })
  await expect(submit).toBeDisabled()
  await review.locator('input').fill('Shop')
  await expect(submit).toBeEnabled()
  await wake.click()
  await expect(review.getByText('The sandbox is not ready. Check its status and try again.')).toBeVisible()
  await expect(submit).toBeEnabled()
  await wake.click()
  await expect(review.locator('input')).toHaveValue('')
  await expect(wake).toHaveCount(0)
  await expect(submit).toBeDisabled()
  await review.locator('input').fill('Shop')
  await expect(submit).toBeEnabled()
  expect(wakeCount).toBe(2)
  expect(reviews).toBe(2)
  expect(confirmed).toBe(false)
})

test('shared project history identifies both authors and survives a reload', async ({ page }) => {
  await mockInstallationApi(page)
  const chat = {
    id: 'conversation-team-demo', projectId: shop.id, spaceId: root.id, taskId: root.taskId,
    title: 'Review', userId: 'owner', agentName: 'Assistant', status: 'running', shared: true,
    createdAt: '2026-12-29T00:00:00Z', updatedAt: '2026-12-29T00:04:00Z',
  }
  const messages = ['owner', 'developer'].flatMap((sender, index) => [
    { id: 'm' + index, sessionId: chat.id, role: 'user', sender, content: 'Step ' + index, createdAt: chat.createdAt },
    { id: 'a' + index, sessionId: chat.id, role: 'assistant', turnId: 'm' + index, content: 'Done', status: 'ok', createdAt: chat.updatedAt },
  ])
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/conversations**', route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/conversations') return route.fulfill({ json: { sessions: [chat] } })
    if (path.endsWith('/messages')) return route.fulfill({ json: { messages, hasMore: false } })
    if (path.endsWith('/resources')) return route.fulfill({ json: { artifacts: [] } })
    return route.fulfill({ json: chat })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', socket => {
    socket.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: 'team', sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  const waitForHistory = () => page.waitForResponse(response =>
    new URL(response.url()).pathname === `/api/conversations/${chat.id}/messages` && response.ok(),
  )
  await Promise.all([waitForHistory(), page.goto('/installation-config.html?view=/conversations/' + chat.id)])
  await expect(page.getByTestId('project-chat-notice')).toBeVisible()
  await expect(page.getByTestId('project-chat-sender')).toHaveText(['owner', 'developer'])
  await Promise.all([waitForHistory(), page.reload()])
  await expect(page.getByTestId('project-chat-sender')).toHaveText(['owner', 'developer'])
})

test('subagents reuse chat history without creating sessions or replacing a side draft', async ({ page }) => {
  await mockInstallationApi(page)
  const small = page.viewportSize()!.width < 800
  if (!small) await page.setViewportSize({ width: 1440, height: 900 })
  const main = {
    id: 'parent', projectId: shop.id, taskId: mobile.taskId, spaceId: mobile.id, workspaceKind: 'default',
    title: 'Review', agentName: 'Demo', status: 'running', userId: 'installation-config-test',
  }
  const side = { ...main, id: 'side', sourceSessionId: main.id, title: 'Independent chat' }
  const sessions = [main, side]
  const opened = new Set<string>()
  const submitted: string[] = []
  const event = (update: object) => ({ op: 'event', data: { type: 'session_update', update } })
  const task = (id: string, data: object) => event({ sessionUpdate: 'subagent_update', subagent: { version: 1, id, ...data } })
  const chunk = (text: string) => event({ sessionUpdate: 'agent_message_chunk', content: { type: 'text', text } })
  await routeApi(page, '**/api/projects', route => route.fulfill({ json: { projects: [shop] } }))
  await routeApi(page, '**/api/conversations**', async route => {
    const path = new URL(route.request().url()).pathname
    if (route.request().method() === 'POST') submitted.push(path)
    if (path === '/api/conversations') return route.fulfill({ json: { sessions, maxSandboxes: 5 } })
    const id = path.split('/')[3]!
    opened.add(id)
    if (path.endsWith('/messages')) {
      const events = id === 'parent' ? [
        chunk('[guide](https://example.'),
        task('check', { name: 'Build', status: 'running', prompt: 'Check the build', backend: 'codex',
          modelId: 'child-model', updatedAt: '2026-01-01T08:59:00Z' }),
        task('check', { toolId: 'build', toolTitle: 'Build project', toolStatus: 'completed', toolOutput: 'exit=0' }),
        task('check', { status: 'completed', updatedAt: '2026-01-01T08:59:43Z', durationMs: 42000,
          usage: { inputTokens: 104, outputTokens: 32, cacheReadTokens: 24, cacheWriteTokens: 0 },
          result: 'Build verified. All checks passed.\n\n'.repeat(130) }),
        task('prs', { name: 'prs', status: 'completed' }),
        task('lint', { name: 'Lint', status: 'failed', result: 'Missing import' }),
        ...Array.from({ length: 35 }, (_, i) => task('check-' + i, { name: 'Check ' + i, status: 'unknown' })),
        chunk('org/guide)'),
      ] : [task('check', { name: 'Nested check', status: 'completed', result: 'Independent result' })]
      return route.fulfill({ json: { messages: [{ id: 'reply:turn', turnId: 'turn', role: 'assistant', sessionId: id, createdAt: '2026-01-01T09:00:00Z', status: 'ok', events, content: 'Report' }], hasMore: false } })
    }
    if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: id, artifacts: [] } })
    await route.fulfill({ json: sessions.find(row => row.id === id) || {} })
  })
  await page.routeWebSocket('**/api/conversations/*/chat*', ws => {
    opened.add(new URL(ws.url()).pathname.split('/')[3]!)
    ws.send(JSON.stringify({ type: 'session', event: 'queue_state', streamId: ws.url(), sessionGeneration: 1, revision: 1, busy: false, items: [] }))
  })
  const t = (id: string) => page.getByTestId(id)
  const history = page.waitForResponse(r => new URL(r.url()).pathname === '/api/conversations/parent/messages' && r.ok())
  await page.goto('/installation-config.html?view=/conversations/parent')
  await history
  await expect(t('conversation-agent-message').getByRole('link', { name: 'guide' })).toHaveAttribute('href', 'https://example.org/guide')
  const draft = t('conversation-input').first()
  await draft.fill('Main draft')
  await t('side-chat-trigger').click()
  await expect(t('subagents-open')).toContainText('1 失败')
  await t('side-chat-row-side').click()
  const drawer = t('side-chat-drawer').first()
  const sideInput = drawer.getByTestId('conversation-input')
  await sideInput.fill('Side draft')
  await drawer.getByTestId('subagents-inline').click()
  await expect(t('subagent-row')).toHaveCount(1)
  await t('subagent-row').filter({ hasText: 'Nested check' }).click()
  const child = t('subagent-chat')
  await expect(child).toContainText('Independent result')
  await t('subagent-back').click()
  await t('subagents-back').click()
  await expect(sideInput).toHaveValue('Side draft')
  await t(small ? 'side-chat-back' : 'conversation-panel-toggle').first().click()
  await t('subagents-inline').first().click()
  await expect(t('subagent-row')).toHaveCount(8)
  const statusOnly = t('subagent-row').filter({ hasText: 'prs' })
  await expect(statusOnly).toContainText('未收到公开回复')
  await statusOnly.click()
  await expect(child).toContainText('未收到公开回复')
  await child.getByTestId('chat-message-info').click()
  await expect(t('chat-message-token-total')).toHaveText('未单独上报')
  await t('subagent-back').click()
  await t('subagent-row').filter({ hasText: 'Build' }).click()
  await expect(child.locator('textarea, input, [contenteditable=true], .chat-pane-composer')).toHaveCount(0)
  await expect(child).not.toContainText('Independent result')
  await expect(child).toContainText('Check the build')
  await expect(child.getByTestId('agent-timeline-elapsed-time')).toHaveText('用时 42s')
  await child.getByTestId('chat-message-info').click()
  const panel = t('chat-message-info-panel')
  await expect(panel.locator('[data-info-row="agent"] dd')).toHaveText('Build')
  await expect(panel.locator('[data-info-row="tool"] dd')).toHaveText('Codex')
  await expect(panel.locator('[data-info-row="model"] dd')).toHaveText('child-model')
  await expect(panel.locator('[data-info-row="duration"] dd')).toHaveText('42s')
  await expect(t('chat-message-token-total')).toHaveText('160')
  await child.getByTestId('chat-message-info').press('Escape')
  await child.getByTestId('agent-timeline-elapsed').click()
  await child.getByTestId('agent-tool-row-toggle').click()
  await expect(child.getByTestId('agent-tool-output')).toHaveText('exit=0')
  const reader = child.getByTestId('conversation-transcript')
  await expect.poll(() => reader.evaluate(el => el.scrollHeight - el.clientHeight)).toBeGreaterThan(1500)
  await reader.evaluate(el => { el.scrollTop = 650 })
  await expect.poll(() => reader.evaluate(el => el.scrollTop)).toBe(650)
  await t('side-chat-tab-side').click()
  await expect(sideInput).toHaveValue('Side draft')
  await page.getByRole('tab', { name: 'Build', exact: true }).click()
  await expect(child.getByTestId('agent-tool-output')).toBeVisible()
  await expect.poll(() => reader.evaluate(el => el.scrollTop)).toBe(650)
  await t('subagent-switch-trigger').click()
  await t('subagent-switch-option').filter({ hasText: 'Lint' }).click()
  await expect(child.getByTestId('conversation-agent-message')).toHaveText('Missing import')
  await expect(child.getByTestId('agent-timeline-elapsed')).toHaveCount(0)
  await t('subagent-back').click()
  const list = t('subagents-list')
  await list.getByTestId('subagents-more').click()
  await expect(list.getByTestId('subagent-row')).toHaveCount(38)
  await list.evaluate(el => { el.scrollTop = 320 })
  await expect.poll(() => list.evaluate(el => el.scrollTop)).toBe(320)
  await t('side-chat-tab-side').click()
  await expect(sideInput).toHaveValue('Side draft')
  await t('side-chat-tab-:subagents').click()
  await expect.poll(() => list.evaluate(el => el.scrollTop)).toBe(320)
  await t(small ? 'side-chat-back' : 'conversation-panel-toggle').first().click()
  await expect(draft).toHaveValue('Main draft')
  await page.reload()
  await t('side-chat-trigger').click()
  await t('subagents-open').click()
  await expect(t('subagent-row')).toHaveCount(8)
  expect([...opened].sort()).toEqual(['parent', 'side'])
  expect(submitted).toEqual([])
})
