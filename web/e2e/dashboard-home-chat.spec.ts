/** The opening message travels with the run. No second delivery from the browser. */
import { expect, test, type Page } from '@playwright/test'
import { CLARIFY_CAPS } from '../src/test/capsFixtures'

function approveWorkflow() {
  return {
    id: 'wf-approve',
    name: '自我迭代PRO',
    description: '开发前澄清 + 计划',
    status: 'published',
    version: 1,
    updatedAt: '2026-08-10T12:00:00Z',
    needsRepo: false,
    showOnHome: true,
    nodes: [
      { id: 'in', type: 'input', label: '开始', position: { x: 0, y: 0 }, config: {} },
      { id: 'ap', type: 'agent', caps: CLARIFY_CAPS, label: '澄清', position: { x: 0, y: 0 }, config: {} },
      { id: 'out', type: 'output', label: '结束', position: { x: 0, y: 0 }, config: {} },
    ],
    edges: [
      { id: 'e1', source: 'in', target: 'ap' },
      { id: 'e2', source: 'ap', target: 'out' },
    ],
  }
}

async function mockHomeApis(page: Page) {
  await page.route('**/api/workflows**', async (route) => {
    const req = route.request()
    const url = req.url()
    if (req.method() === 'POST' && url.includes('/runs')) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ id: 'run-home', status: 'queued' }),
      })
      return
    }
    if (req.method() === 'GET') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify([approveWorkflow()]),
      })
      return
    }
    await route.continue()
  })

  await page.route('**/api/runs/**', async (route) => {
    const req = route.request()
    const url = req.url()
    if (req.method() === 'POST' && url.includes('/nodes/') && url.includes('/reply')) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ status: 'ok' }),
      })
      return
    }
    if (req.method() === 'GET' && url.includes('/runs/run-home')) {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          id: 'run-home',
          status: 'waiting_human',
          nodes: approveWorkflow().nodes,
          edges: approveWorkflow().edges,
          nodeRuns: { ap: { nodeId: 'ap', status: 'waiting_human' } },
          artifacts: [],
        }),
      })
      return
    }
    await route.continue()
  })

  await page.route('**/api/workspace', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ name: '工作区', description: '', variables: [] }),
      })
      return
    }
    await route.continue()
  })
}

test.describe('首页对话启动工作流', () => {
  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('grasp.home.mode', 'workflow'))
  })

  test('加载工作区工作流并可发送', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await mockHomeApis(page)
    await page.goto('/dashboard-home-chat.html')
    await expect(page.getByTestId('dashboard-view')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByTestId('home-workflow-card-wf-approve')).toContainText('自我迭代PRO')
    await page.getByTestId('home-composer-input').fill('直接开跑')
    await page.getByTestId('home-composer-send').click()
    await expect(page.getByTestId('conversation-page')).toBeVisible({ timeout: 10_000 })
  })

  test('首条消息只由启动请求投递一次，随后进入运行会话', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await mockHomeApis(page)
    await page.goto('/dashboard-home-chat.html')
    await expect(page.getByTestId('dashboard-view')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByTestId('home-workflow-card-wf-approve')).toContainText('自我迭代PRO')

    const replies: string[] = []
    page.on('request', request => {
      if (request.method() === 'POST' && request.url().endsWith('/reply')) replies.push(request.url())
    })
    const delivered = page.waitForRequest(r => r.method() === 'POST' && r.url().endsWith('/runs'))
    await page.getByTestId('home-composer-input').fill('把登录做清楚')
    await page.getByTestId('home-composer-send').click()

    await expect(page.getByTestId('conversation-page')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByTestId('conversation-run-id')).toHaveText('run-home')
    expect((await delivered).postDataJSON().firstMessage.text).toBe('把登录做清楚')
    expect(replies).toEqual([])
    await expect(page.getByTestId('run-detail-page')).toHaveCount(0)
  })

  test('临界高度加一张图片：顶部间距收缩，不出现滚动条', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 1200 })
    await mockHomeApis(page)
    await page.goto('/dashboard-home-chat.html')
    // The harness root wrapper has no height, so the view would never be height-bound.
    await page.addStyleTag({ content: '#app > div { height: 100%; }' })
    await expect(page.getByTestId('home-workflow-card-wf-approve')).toBeVisible({ timeout: 10_000 })

    const content = page.locator('.home-shell__content')
    const naturalHeight = await content.evaluate((el) => {
      const top = el.getBoundingClientRect().top
      const rail = el.querySelector('[data-testid="home-workflow-rail-wrap"]')!
      return Math.ceil(rail.getBoundingClientRect().bottom - top + parseFloat(getComputedStyle(el, '::after').height))
    })
    await page.setViewportSize({ width: 1280, height: naturalHeight + 1 })

    const overflow = () =>
      content.evaluate((el) => ({
        y: el.scrollHeight - el.clientHeight,
        x: el.scrollWidth - el.clientWidth,
      }))
    expect((await overflow()).y).toBeLessThanOrEqual(0)

    await page.getByTestId('home-composer-file').setInputFiles({
      name: 'shot.png',
      mimeType: 'image/png',
      buffer: Buffer.from(
        'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
        'base64',
      ),
    })
    await expect(page.getByTestId('home-draft-image-thumb')).toBeVisible()

    const after = await overflow()
    expect(after.y).toBeLessThanOrEqual(0)
    expect(after.x).toBeLessThanOrEqual(0)
    await expect(page.getByTestId('home-attach-remove')).toBeInViewport()
  })
})
