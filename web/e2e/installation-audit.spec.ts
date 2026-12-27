import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'
import { test, expect, type Page } from '@playwright/test'

test.beforeEach(async ({ page }) => { await mockInstallationApi(page) })
import path from 'node:path'
import fs from 'node:fs'
import { dismissOnboardingIfOpen, seedOnboardingDismissed } from './helpers/onboarding'

const MOCK_INSTALLATION = {
  name: 'Grasp Installation',
  description: 'Audit dual-mode e2e',
  variables: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
}

const SESSION_A = 'run-8f2a1111'
const SESSION_B = 'run-3c911111'
const SESSION_C = 'run-aa11cccc'
const SESSION_D = 'run-bb22dddd'

const MOCK_EVENTS = [
  {
    id: 'e1',
    occurredAt: '2026-07-26T10:42:03Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'session.start',
    resourceType: 'session',
    resourceId: SESSION_A,
    resource: `session/${SESSION_A}`,
    sessionId: SESSION_A,
    outcome: 'ok',
    summary: '会话开始',
    payload: { sessionId: SESSION_A },
  },
  {
    id: 'e2',
    occurredAt: '2026-07-26T10:42:11Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'read_artifact',
    resource: 'mcp/read_artifact',
    sessionId: SESSION_A,
    outcome: 'ok',
    summary: '读取产物 research.json',
    payload: { tool: 'read_artifact', sessionId: SESSION_A },
  },
  {
    id: 'e3',
    occurredAt: '2026-07-26T10:43:02Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'register_artifact',
    resource: 'mcp/register_artifact',
    sessionId: SESSION_A,
    outcome: 'ok',
    summary: '登记产物 page.html',
    payload: { tool: 'register_artifact' },
  },
  {
    id: 'e4',
    occurredAt: '2026-07-26T10:44:18Z',
    actor: 'alice',
    actorDisplay: 'alice',
    unattributable: false,
    callerKind: 'member',
    action: 'session.update',
    resourceType: 'session',
    resourceId: 'demo',
    resource: 'session/demo',
    sessionId: SESSION_A,
    outcome: 'ok',
    summary: '更新会话',
    payload: { decision: 'approve' },
  },
  {
    id: 'e8',
    occurredAt: '2026-07-26T10:43:20Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'register_artifact',
    resource: 'mcp/register_artifact',
    sessionId: SESSION_A,
    outcome: 'fail',
    summary: '登记产物 page.html 失败 · content too large',
    payload: { tool: 'register_artifact', error: 'content too large' },
  },
  {
    id: 'e5',
    occurredAt: '2026-07-26T06:05:22Z',
    actor: 'apikey',
    actorDisplay: 'API Key',
    unattributable: false,
    callerKind: 'apikey',
    action: 'session.start',
    resourceType: 'session',
    resourceId: SESSION_B,
    resource: `session/${SESSION_B}`,
    sessionId: SESSION_B,
    outcome: 'ok',
    summary: 'API Key 触发',
    payload: {},
  },
  {
    id: 'e6',
    occurredAt: '2026-07-26T06:06:01Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'read_artifact',
    resource: 'mcp/read_artifact',
    sessionId: SESSION_B,
    outcome: 'fail',
    summary: '读取产物 research.json 失败 · not found',
    payload: { error: 'not_found' },
  },
  {
    id: 'e7',
    occurredAt: '2026-07-25T12:01:33Z',
    actor: 'apikey',
    actorDisplay: 'API Key',
    unattributable: false,
    callerKind: 'apikey',
    action: 'installation.config',
    resourceType: 'installation',
    resourceId: '',
    resource: 'installation',
    sessionId: '',
    outcome: 'ok',
    summary: '修改可见性',
    payload: {},
  },
  {
    id: 'e10',
    occurredAt: '2026-07-26T08:10:00Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'session.start',
    resourceType: 'session',
    resourceId: SESSION_C,
    resource: `session/${SESSION_C}`,
    sessionId: SESSION_C,
    outcome: 'ok',
    summary: '会话 C 开始',
    payload: { sessionId: SESSION_C },
  },
  {
    id: 'e11',
    occurredAt: '2026-07-26T08:10:08Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'read_artifact',
    resource: 'mcp/read_artifact',
    sessionId: SESSION_C,
    outcome: 'ok',
    summary: '读取产物 research.json',
    payload: { tool: 'read_artifact', sessionId: SESSION_C },
  },
  {
    id: 'e12',
    occurredAt: '2026-07-26T08:10:16Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'register_artifact',
    resource: 'mcp/register_artifact',
    sessionId: SESSION_C,
    outcome: 'ok',
    summary: '登记产物 page.html',
    payload: { tool: 'register_artifact' },
  },
  {
    id: 'e20',
    occurredAt: '2026-07-26T09:00:00Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'session.start',
    resourceType: 'session',
    resourceId: SESSION_D,
    resource: `session/${SESSION_D}`,
    sessionId: SESSION_D,
    outcome: 'ok',
    summary: '会话 D 开始',
    payload: { sessionId: SESSION_D },
  },
  {
    id: 'e21',
    occurredAt: '2026-07-26T09:00:04Z',
    actor: 'system',
    actorDisplay: '系统',
    unattributable: true,
    callerKind: 'system',
    action: 'installation.config',
    resourceType: 'installation',
    resourceId: '',
    resource: 'installation',
    sessionId: SESSION_D,
    outcome: 'ok',
    summary: '配置变更',
    payload: {},
  },
]

function facetsFor(sessionId?: string | null) {
  const sessions = [
    {
      sessionId: SESSION_A,
      label: '2026-07-26 18:42 · 8f2a1111',
    },
    {
      sessionId: SESSION_B,
      label: '2026-07-26 14:05 · 3c911111',
    },
    {
      sessionId: SESSION_C,
      label: '2026-07-26 16:10 · aa11cccc',
    },
    {
      sessionId: SESSION_D,
      label: '2026-07-26 17:00 · bb22dddd',
    },
  ]
  const inSession = sessionId
    ? MOCK_EVENTS.filter((e) => e.sessionId === sessionId)
    : MOCK_EVENTS
  const resources = [
    ...new Map(
      inSession
        .filter((e) => e.resource)
        .map((e) => [
          e.resource,
          {
            resource: e.resource,
            resourceType: e.resourceType,
            resourceId: e.resourceId,
          },
        ]),
    ).values(),
  ]
  return {
    sessions,
    resources,
    actors: ['alice', 'system'],
  }
}

function filterEvents(url: URL) {
  const sessionId = url.searchParams.get('sessionId') || ''
  const callerKind = url.searchParams.get('callerKind') || ''
  const resource = url.searchParams.get('resource') || ''
  const search = (url.searchParams.get('search') || '').toLowerCase()
  let rows = MOCK_EVENTS.slice()
  if (sessionId) rows = rows.filter((e) => e.sessionId === sessionId)
  if (callerKind) rows = rows.filter((e) => e.callerKind === callerKind)
  if (resource) {
    rows = rows.filter(
      (e) =>
        e.resource === resource ||
        e.resource.startsWith(resource + '/') ||
        e.resource.includes(resource),
    )
  }
  if (search) {
    rows = rows.filter((e) =>
      `${e.summary} ${e.resource} ${e.action}`.toLowerCase().includes(search),
    )
  }
  rows.sort((a, b) => (a.occurredAt < b.occurredAt ? 1 : -1))
  const mcp = rows.filter((e) => e.action === 'mcp.call').length
  const fail = rows.filter((e) => e.outcome === 'fail').length
  const page = Number(url.searchParams.get('page') || 1)
  const pageSize = Number(url.searchParams.get('pageSize') || 10)
  const start = (page - 1) * pageSize
  return {
    items: rows.slice(start, start + pageSize),
    total: rows.length,
    page,
    pageSize,
    hasMore: start + pageSize < rows.length,
    stats: { total: rows.length, mcp, fail },
  }
}

async function stubInstallationApis(page: Page) {
  await seedOnboardingDismissed(page)
  await routeApi(page, '**/api/installation', async (route) => {
    if (route.request().method() === 'GET') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(MOCK_INSTALLATION),
      })
      return
    }
    await route.continue()
  })

  await routeApi(page, '**/api/installation/audit/facets**', async (route) => {
    const url = new URL(route.request().url())
    const sessionId = url.searchParams.get('sessionId')
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(facetsFor(sessionId)),
    })
  })
  await routeApi(page, '**/api/installation/audit?**', async (route) => {
    const url = new URL(route.request().url())
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(filterEvents(url)),
    })
  })
  await routeApi(page, '**/api/installation/audit/export**', async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ exported: true }),
    })
  })
}

const SHOT_DIR = '/tmp/audit-e2e-shots'

test.describe('审计 Tab 双模式 Demo 验收', () => {
  test.beforeAll(() => {
    fs.mkdirSync(SHOT_DIR, { recursive: true })
  })

  test('会话审计支持分页、资源筛选及查看详情', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)

    const panel = page.getByTestId('installation-audit-panel')
    await expect(panel).toBeVisible({ timeout: 15_000 })

    await expect(page.getByTestId('installation-audit-mode-session')).toHaveClass(/on/)
    await expect(page.getByRole('button', { name: '按会话' })).toBeVisible()
    await expect(page.getByRole('button', { name: '全部日志' })).toBeVisible()
    await expect(page.locator('body')).not.toContainText('张三')
    await expect(page.locator('body')).not.toContainText('动作类型')
    await expect(page.locator('body')).not.toContainText('旧摘要')

    await expect(page.getByTestId('installation-audit-stats')).toBeVisible()
    await expect(page.getByTestId('installation-audit-page-size')).toBeVisible()

    const list = page.getByTestId('installation-audit-list')
    await expect(list).toBeVisible()
    await expect(list).toHaveAttribute('data-layout', 'table')
    const columnLabels = list.locator('thead')
    await expect(columnLabels).toHaveCount(1)
    await expect(columnLabels.getByText('时间', { exact: true })).toBeVisible()
    await expect(columnLabels.getByText('摘要', { exact: true })).toBeVisible()
    await expect(columnLabels.getByText('结果', { exact: true })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '调用者' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '动作' })).toHaveCount(0)
    await expect(page.getByRole('columnheader', { name: '资源' })).toHaveCount(0)
    await expect(page.getByText('mcp.call')).toHaveCount(0)
    await expect(page.getByTestId('installation-audit-stats')).toContainText('MCP')
    await expect(page.getByTestId('installation-audit-stats')).toContainText('成功')

    await expect(page.getByTestId('installation-audit-session')).toContainText('会话')
    await expect(page.getByTestId('installation-audit-session')).toContainText('2026-07-26 18:42 · 8f2a1111')
    await expect(page.getByTestId('installation-audit-resource')).toContainText('资源')
    await expect(page.getByTestId('installation-audit-time')).toContainText('时间')
    await expect(panel.locator('h4')).toHaveCount(0)
    await expect(panel.locator('.chip').filter({ hasText: /^会话\b/ })).toHaveCount(0)

    const exportBtn = page.getByTestId('installation-audit-export')
    await expect(exportBtn).toHaveText('导出')
    await expect(page.getByRole('button', { name: '导出 JSON' })).toHaveCount(0)

    await page.screenshot({ path: path.join(SHOT_DIR, '01-session-mode-mcp.png'), fullPage: true })

    await page.getByTestId('installation-audit-resource').locator('button.audit-dd-trig').click()
    const resPanel = page.locator('.audit-dd-panel').filter({ visible: true })
    await expect(resPanel).toBeVisible()
    await resPanel.locator('.audit-dd-opt', { hasText: 'mcp/read_artifact' }).first().click()
    await expect(page.getByTestId('installation-audit-list').locator('tbody tr.row')).toHaveCount(1)
    await expect(page.getByText('读取产物 research.json')).toBeVisible()
    await expect(page.getByText('mcp / read_artifact').first()).toBeVisible()
    await expect(page.getByTestId('installation-audit-chips')).toContainText('mcp/read_artifact')

    await page.getByTestId('installation-audit-event-e2').click()
    await expect(page.getByTestId('installation-audit-payload')).toBeVisible()
    await expect(page.locator('.detail-meta code').filter({ hasText: 'mcp.call' })).toBeVisible()

    await page.screenshot({ path: path.join(SHOT_DIR, '01b-resource-narrow.png'), fullPage: true })
  })

  test('全部日志：四列扁表时间/调用者/摘要/结果；保留调用者筛选与分页', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByTestId('installation-audit-panel')).toBeVisible({ timeout: 15_000 })

    await page.getByTestId('installation-audit-mode-all').click()
    await expect(page.getByTestId('installation-audit-mode-all')).toHaveClass(/on/)
    await expect(page.getByTestId('installation-audit-caller')).toBeVisible()
    await expect(page.getByTestId('installation-audit-session')).toHaveCount(0)
    await expect(page.getByTestId('installation-audit-page-size')).toBeVisible()
    await expect(page.getByTestId('installation-audit-pager-info')).toBeVisible()

    const wrap = page.getByTestId('installation-audit-list')
    await expect(wrap).toHaveAttribute('data-layout', 'table')
    await expect(page.getByRole('columnheader', { name: '时间' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '调用者' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '摘要' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '结果' })).toBeVisible()
    await expect(page.getByRole('columnheader', { name: '动作' })).toHaveCount(0)
    await expect(page.getByText('读取产物 research.json').first()).toBeVisible()

    await page.getByTestId('installation-audit-caller').locator('button.audit-dd-trig').click()
    const callerPanel = page.locator('.audit-dd-panel').filter({ visible: true })
    await expect(callerPanel).toBeVisible()
    await expect(callerPanel.locator('.audit-dd-opt', { hasText: '成员' })).toBeVisible()
    await expect(callerPanel.locator('.audit-dd-opt', { hasText: '用户 API Key' })).toBeVisible()
    await expect(callerPanel.locator('.audit-dd-opt', { hasText: '系统' })).toBeVisible()
    await callerPanel.locator('.audit-dd-opt', { hasText: '系统' }).click()

    await expect(page.locator('body')).not.toContainText('张三')
    await page.screenshot({ path: path.join(SHOT_DIR, '02-all-mode-caller.png'), fullPage: true })
  })

  test('无会话空态可切全部日志', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await routeApi(page, '**/api/installation/audit/facets**', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ sessions: [], resources: [] }),
      })
    })
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByTestId('installation-audit-empty-sessions')).toBeVisible({ timeout: 15_000 })
    await page.getByTestId('installation-audit-empty-sessions').getByRole('button', { name: '全部日志' }).click()
    await expect(page.getByTestId('installation-audit-mode-all')).toHaveClass(/on/)
    await page.screenshot({ path: path.join(SHOT_DIR, '03-empty-runs.png'), fullPage: true })
  })

  test('移动视口 ~390px：筛选摘要默认收起 + 事件卡片（plan g5.2）', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await stubInstallationApis(page)
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)

    const panel = page.getByTestId('installation-audit-panel')
    await expect(panel).toBeVisible({ timeout: 15_000 })

    // Default: one-line summary, not four stacked dropdowns
    const summary = page.getByTestId('installation-audit-filter-summary')
    await expect(summary).toBeVisible()
    await expect(summary).toContainText('会话')
    await expect(page.getByTestId('installation-audit-filters-editor')).toBeHidden()
    await expect(page.getByTestId('installation-audit-search')).toBeVisible()
    await expect(page.getByTestId('installation-audit-export')).toBeVisible()
    await expect(page.getByTestId('installation-audit-mode-session')).toBeVisible()

    // Event cards (no wide table)
    const list = page.getByTestId('installation-audit-list')
    await expect(list).toHaveAttribute('data-layout', 'cards')
    await expect(list.locator('table')).toHaveCount(0)
    await expect(page.getByTestId('installation-audit-event-e1')).toBeVisible()
    await expect(page.getByTestId('installation-audit-event-e2')).toBeVisible()

    // Collapsed filters keep panel chrome compact (search/export/meta only — not 4 stacked dropdowns).
    // Measure gap from summary to the first event card (newest), not a specific id.
    const layoutGap = await page.evaluate(() => {
      const s = document.querySelector('[data-testid="installation-audit-filter-summary"]')
      const c = document.querySelector('[data-testid="installation-audit-list"] .event-card')
      if (!s || !c) return -1
      return c.getBoundingClientRect().top - s.getBoundingClientRect().top
    })
    expect(layoutGap).toBeGreaterThan(0)
    expect(layoutGap).toBeLessThan(280)

    await page.screenshot({ path: path.join(SHOT_DIR, '04-mobile-collapsed.png'), fullPage: true })

    // Expand filters → full-width triggers align with search
    await summary.click()
    const editor = page.getByTestId('installation-audit-filters-editor')
    await expect(editor).toBeVisible()
    await expect(page.getByTestId('installation-audit-session')).toBeVisible()
    await expect(page.getByTestId('installation-audit-resource')).toBeVisible()
    await expect(page.getByTestId('installation-audit-time')).toBeVisible()

    const searchBox = page.getByTestId('installation-audit-search')
    const sessionTrig = page.getByTestId('installation-audit-session').locator('button.audit-dd-trig')
    const searchW = await searchBox.evaluate((el) => {
      const wrap = el.closest('.search') || el
      return wrap.getBoundingClientRect().width
    })
    const sessionW = await sessionTrig.evaluate((el) => el.getBoundingClientRect().width)
    expect(Math.abs(searchW - sessionW)).toBeLessThan(12)

    // Dropdown panel stays within viewport
    await sessionTrig.click()
    const ddPanel = page.locator('.audit-dd-panel').filter({ visible: true })
    await expect(ddPanel).toBeVisible()
    const panelBox = await ddPanel.boundingBox()
    expect(panelBox).toBeTruthy()
    expect(panelBox!.x).toBeGreaterThanOrEqual(0)
    expect(panelBox!.x + panelBox!.width).toBeLessThanOrEqual(390 + 2)
    await page.keyboard.press('Escape')

    await page.screenshot({ path: path.join(SHOT_DIR, '04b-mobile-filters-open.png'), fullPage: true })

    // Card inline expand
    await page.getByTestId('installation-audit-event-e2').click()
    await expect(page.getByTestId('installation-audit-payload')).toBeVisible()
    await expect(page.getByTestId('installation-audit-event-e2')).toContainText('调用者')

    // All-logs mode shares card layout
    await page.getByTestId('installation-audit-mode-all').click()
    await expect(page.getByTestId('installation-audit-mode-all')).toHaveClass(/on/)
    await expect(page.getByTestId('installation-audit-list')).toHaveAttribute('data-layout', 'cards')
    await expect(page.getByTestId('installation-audit-filter-summary')).toContainText('调用者')

    await page.screenshot({ path: path.join(SHOT_DIR, '04c-mobile-all-mode.png'), fullPage: true })
  })

  test('宽屏仍为表 + 横向筛选（plan g4.1 / g5.2）', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByTestId('installation-audit-panel')).toBeVisible({ timeout: 15_000 })

    await expect(page.getByTestId('installation-audit-filter-summary')).toHaveCount(0)
    await expect(page.getByTestId('installation-audit-list')).toHaveAttribute('data-layout', 'table')
    await expect(page.getByTestId('installation-audit-session')).toBeVisible()
    await expect(page.getByTestId('installation-audit-search')).toBeVisible()
  })

  test('切换会话加载对应的审计事件', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByTestId('installation-audit-panel')).toBeVisible({ timeout: 15_000 })

    async function pickSession(label: string) {
      await page.getByTestId('installation-audit-session').locator('button.audit-dd-trig').click()
      const panel = page.locator('.audit-dd-panel').filter({ visible: true })
      await expect(panel).toBeVisible()
      await panel.locator('.audit-dd-opt', { hasText: label }).first().click()
    }

    await pickSession('2026-07-26 16:10 · aa11cccc')
    await expect(page.getByTestId('installation-audit-event-e10')).toBeVisible()
    await expect(page.getByTestId('installation-audit-event-e11')).toBeVisible()
    await expect(page.getByTestId('installation-audit-event-e12')).toBeVisible()
    await expect(page.getByText('会话 C 开始')).toBeVisible()

    await pickSession('2026-07-26 17:00 · bb22dddd')
    await expect(page.getByTestId('installation-audit-event-e20')).toBeVisible()
    await expect(page.getByTestId('installation-audit-event-e21')).toBeVisible()
    await expect(page.getByText('配置变更')).toBeVisible()
    await expect(page.getByTestId('installation-audit-panel').locator('h4')).toHaveCount(0)
    await expect(page.getByTestId('installation-audit-panel').locator('.chip').filter({ hasText: /^会话\b/ })).toHaveCount(0)
  })

  test('有权但 0 条事件时空态可切全部日志', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await stubInstallationApis(page)
    await routeApi(page, '**/api/installation/audit?**', async (route) => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          items: [],
          total: 0,
          page: 1,
          pageSize: 10,
          hasMore: false,
          stats: { total: 0, mcp: 0, fail: 0 },
        }),
      })
    })
    await page.goto('/installation-config.html?view=/settings/audit&theme=light')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByTestId('installation-audit-empty')).toBeVisible({ timeout: 15_000 })
    await expect(page.getByTestId('installation-audit-empty-all')).toBeVisible()
    await expect(page.getByTestId('installation-audit-list')).toHaveCount(0)
    await page.getByTestId('installation-audit-empty-all').click()
    await expect(page.getByTestId('installation-audit-mode-all')).toHaveClass(/on/)
  })
})
