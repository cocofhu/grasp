import { test, expect, type Page } from '@playwright/test'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'
import { routeApi } from './helpers/apiRoute'

const MOCK_STATS = {
  window: '30d',
  bucketWidth: 'day',
  timezone: 'UTC',
  empty: false,
  kpi: {
    total: 9000,
    deltaPct: 10,
    inputTokens: 5000,
    outputTokens: 3000,
    cacheReadTokens: 800,
    cacheWriteTokens: 200,
    soloTotal: 9000,
    threadCount: 1,
    modelCount: 1,
    failedTotal: 300,
    eventCount: 12,
    cacheHitRate: 0.133,
    cost: 4.56,
    costDeltaPct: 8,
  },
  currency: 'USD',
  sources: [
    { key: 'solo', name: 'solo', total: 9000 },
  ],
  statuses: [
    { key: 'ok', name: 'ok', total: 8700 },
    { key: 'failed', name: 'failed', total: 300 },
  ],
  phases: [
    { key: 'production', name: 'production', total: 6000 },
    { key: 'interactive', name: 'interactive', total: 1000 },
    { key: 'chat', name: 'chat', total: 2000 },
  ],
  weekHour: Array.from({ length: 7 }, (_, d) => Array.from({ length: 24 }, (_, h) => (d < 5 && h >= 9 && h <= 19 ? (h * 37 + d * 11) % 400 : 0))),
  tree: [
    { key: '_solo', name: 'Solo', kind: 'solo', value: 9000, children: [
      { key: 's1', name: 'Release notes', kind: 'session', value: 9000 },
    ] },
  ],
  unpricedModels: ['m2'],
  trend: [
    {
      bucket: '2026-07-01',
      total: 9000,
      soloTotal: 9000,
      inputTokens: 5000,
      outputTokens: 3000,
      cacheReadTokens: 800,
      cacheWriteTokens: 200,
    },
  ],
  prevTrend: [],
  composition: {
    total: 9000,
    inputTokens: 5000,
    outputTokens: 3000,
    cacheReadTokens: 800,
    cacheWriteTokens: 200,
  },
  modelRanking: [
    { modelKey: 'm1', name: 'Model', total: 7000, inputTokens: 4000, outputTokens: 2200, cacheReadTokens: 600, cacheWriteTokens: 200, cost: 4.56 },
    { modelKey: 'm2', name: 'Model Mini', total: 2000, inputTokens: 1000, outputTokens: 800, cacheReadTokens: 200, cacheWriteTokens: 0 },
  ],
  modelTrends: [],
  filterOptions: {
    models: [{ key: 'm1', name: 'Model' }],
  },
}

const MOCK_EVENTS = {
  total: 1,
  page: 1,
  pageSize: 20,
  currency: 'USD',
  items: [
    {
      id: 1,
      at: '2026-07-01T10:00:00Z',
      source: 'solo',
      phase: 'production',
      status: 'ok',
      sessionId: 'r1',
      title: 'Release notes',
      modelKey: 'm1',
      total: 9000,
      inputTokens: 5000,
      outputTokens: 3000,
      cacheReadTokens: 800,
      cacheWriteTokens: 200,
      cost: 0,
      priced: false,
    },
  ],
}

async function openStatsPage(page: Page, overrides: Record<string, unknown> = {}) {
  await installWorkspaceApiDefaults(page)
  await routeApi(page, '**/api/stats/token**', route => {
    const url = new URL(route.request().url())
    if (url.pathname.endsWith('/events')) return route.fulfill({json: MOCK_EVENTS})
    if (url.pathname.endsWith('/pricing')) {
      return route.fulfill({json:{currency:'USD', models:{m1:{input:3, output:15, cacheRead:0.3, cacheWrite:3}}}})
    }
    return route.fulfill({json: { ...MOCK_STATS, ...overrides, window:url.searchParams.get('window') || '30d' }})
  })
  await page.goto('/workspace-config.html?view=/dashboard')
  const statsLink = page.getByTestId('sidebar-app-rail').locator('a[href="/stats"]')
  await statsLink.click()
  await expect(page.getByTestId('token-analytics-page')).toBeVisible({timeout:15000})
  await expect(statsLink).toHaveAttribute('aria-current', 'page')
}

const SKEWED_STATS = {
  kpi: { ...MOCK_STATS.kpi, total: 1_000_000, soloTotal: 1_000_000, threadCount: 3 },
  tree: [
    { key:'w-dominant', name:'前端开发', kind:'session', value:981_000 },
    { key:'w-small', name:'回归测试', kind:'session', value:10_000 },
    { key:'_solo', name:'Solo', kind:'session', value:9_000 },
  ],
}

test.describe('Global token analytics', () => {
  test('sidebar stats entry navigates to /stats with chart sections', async ({ page }) => {
    await openStatsPage(page)
    await expect(page.getByTestId('token-analytics-lines')).toBeVisible({ timeout: 15_000 })
    await expect(page.getByTestId('token-analytics-pies')).toBeVisible()
    await expect(page.getByTestId('token-analytics-kpis')).toBeVisible()
    await expect(page.getByTestId('token-analytics-section-nav')).toHaveCount(0)
    await expect(page.getByRole('heading', { name: '用量统计', exact: true })).toBeVisible()
  })

  test('input-side total plus output matches total KPI', async ({ page }) => {
    await openStatsPage(page)
    const input = page.getByTestId('token-analytics-kpi-input')
    const output = page.getByTestId('token-analytics-kpi-output')
    const total = page.getByTestId('token-analytics-kpi-total')

    await expect(input).toHaveText('6K')
    await expect(output).toHaveText('3K')
    await expect(input).toHaveAttribute('data-token-count', '6000')
    await expect(output).toHaveAttribute('data-token-count', '3000')
    await expect(total).toHaveAttribute('data-token-count', '9000')
    const merge = page.getByTestId('token-analytics-kpi-merge')
    await expect(merge.getByText('缓存读', { exact: true })).not.toBeVisible()
    await expect(merge.getByText('缓存写', { exact: true })).not.toBeVisible()
  })

  test('tablet viewport has no section nav and shows main chart sections', async ({ page }) => {
    await page.setViewportSize({ width: 1024, height: 768 })
    await openStatsPage(page)
    await expect(page.getByTestId('token-analytics-section-nav-mobile')).toHaveCount(0)
    await expect(page.getByTestId('token-analytics-section-nav')).toHaveCount(0)
    await expect(page.getByTestId('token-analytics-lines')).toBeVisible()
  })

  test('line mode tabs switch visible labels', async ({ page }) => {
    await openStatsPage(page)
    await page.getByRole('button', { name: '按模型' }).click()
    await expect(page.getByRole('button', { name: '按模型' })).toHaveClass(/font-semibold/)
    await page.getByRole('button', { name: '总量（对比上一周期）' }).click()
    await expect(page.getByRole('button', { name: '总量（对比上一周期）' })).toHaveClass(/font-semibold/)
  })

  test('model bars display without page errors', async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', (error) => errors.push(error.message))
    await openStatsPage(page)
    const bars = page.getByTestId('token-analytics-bars')
    await expect(bars).toBeVisible()

    await expect(bars).toContainText('各模型用量堆叠对比')
    expect(errors).toEqual([])
  })

  test('pricing modal opens for admins with editable rows', async ({ page }) => {
    await openStatsPage(page)
    await page.getByTestId('token-analytics-pricing').click()
    await expect(page.getByTestId('token-pricing-modal')).toBeVisible()
    await expect(page.getByTestId('token-pricing-row').first()).toBeVisible()
    await expect(page.getByTestId('token-pricing-save')).toBeEnabled()
  })

  test('model detail opens the drill-down modal with ledger events and applies the filter', async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', (error) => errors.push(error.message))
    await openStatsPage(page)
    await page.getByTestId('token-analytics-models-table').getByRole('button', { name: 'Model', exact: true }).click()
    const modal = page.getByTestId('token-drill-modal')
    await expect(modal).toBeVisible()
    await expect(page.getByTestId('token-drill-breadcrumb')).toContainText('模型：Model')
    await page.getByTestId('token-drill-tab-events').click()
    await expect(page.getByTestId('token-events-table')).toContainText('m1')

    await page.getByTestId('token-drill-apply').click()
    await expect(modal).toHaveCount(0)
    await expect(page.getByTestId('token-analytics-chip-modelKey')).toContainText('模型：Model')
    await page.getByTestId('token-analytics-filter-btn').click()
    await expect(page.getByTestId('token-analytics-filter-model').getByRole('combobox')).toHaveText('Model')
    expect(errors).toEqual([])
  })

  for (const viewport of [{ width: 1440, height: 1000 }, { width: 390, height: 844 }]) {
    test(`skewed usage keeps small sources readable at ${viewport.width}px`, async ({ page }) => {
      // Enter through the desktop app rail, then exercise the responsive stats view.
      await page.setViewportSize({ width: 1440, height: viewport.height })
      await openStatsPage(page, SKEWED_STATS)
      await page.setViewportSize(viewport)
      const structure = page.getByTestId('token-analytics-structure')
      await structure.scrollIntoViewIfNeeded()
      await expect(structure.getByTestId('token-structure-row')).toHaveCount(3)
      for (const [key, name, total, share] of [
        ['w-dominant', '前端开发', '981K', '98.1%'],
        ['w-small', '回归测试', '10K', '1.0%'],
        ['_solo', 'Solo', '9K', '0.9%'],
      ]) {
        const row = structure.locator(`[data-testid="token-structure-row"][data-key="${key}"]`)
        await expect(row.getByTestId('token-structure-source').getByText(name, { exact: true })).toBeVisible()
        await expect(row.getByTestId('token-structure-total')).toHaveText(total)
        await expect(row.getByTestId('token-structure-share')).toHaveText(share)
        const rowBox = await row.boundingBox()
        expect(rowBox!.width).toBeGreaterThan(200)
        expect(rowBox!.height).toBeGreaterThan(40)
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1)
      const structureBox = await structure.boundingBox()
      expect(structureBox!.x).toBeGreaterThanOrEqual(0)
      expect(structureBox!.x + structureBox!.width).toBeLessThanOrEqual(viewport.width + 1)
    })
  }


  test('usage structure scopes the event ledger to the selected chat', async ({page}) => {
    await openStatsPage(page)
    const scoped = page.waitForRequest(r => new URL(r.url()).searchParams.get('sessionId') === 's1')
    await page.getByTestId('token-structure-node').first().click()
    await expect(page.getByTestId('token-drill-modal')).toBeVisible()
    await expect(page.getByTestId('token-drill-breadcrumb')).toContainText('Release notes')
    await page.getByTestId('token-drill-tab-events').click()
    await expect(page.getByTestId('token-events-table')).toContainText('m1')
    await scoped
  })
})
