import { mockInstallationApi } from './helpers/installationApiDefaults'
import { routeApi } from './helpers/apiRoute'
import { test, expect } from '@playwright/test'

test.beforeEach(async ({ page }) => { await mockInstallationApi(page) })
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { dismissOnboardingIfOpen, seedOnboardingDismissed } from './helpers/onboarding'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const shotDir = path.join(__dirname, '..', 'test-results', 'unknown-model-display-shots')

const BASE_INSTALLATION = {
  name: 'Demo Installation',
  description: 'Installation for unknown-model display e2e',
  variables: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
}

function aliasedTokenStats() {
  return {
    window: '30d',
    bucketWidth: 'day',
    timezone: 'Asia/Shanghai',
    empty: false,
    trend: [
      {
        bucket: '2026-07-20',
        total: 180,
        conversationTotal: 0,
        inputTokens: 80,
        outputTokens: 60,
        cacheReadTokens: 20,
        cacheWriteTokens: 20,
      },
    ],
    composition: {
      inputTokens: 80,
      outputTokens: 60,
      cacheReadTokens: 20,
      cacheWriteTokens: 20,
      total: 180,
    },
    // Backend buildModelStats: Name=alias, ModelKey stays __unknown__, Unknown=true
    modelComposition: [
      { modelKey: 'gpt-5', name: 'gpt-5', total: 100 },
      { modelKey: '__unknown__', name: 'gpt-5', total: 80, unknown: true },
    ],
    modelRanking: [
      { modelKey: 'gpt-5', name: 'gpt-5', total: 100 },
      { modelKey: '__unknown__', name: 'gpt-5', total: 80, unknown: true },
    ],
  }
}

test.describe('未知模型显示名', () => {
  test('平台信息：配置/保存/清空显示名', async ({ page }) => {
    await seedOnboardingDismissed(page)
    await page.setViewportSize({ width: 1280, height: 900 })

    let installation = { ...BASE_INSTALLATION, unknownModelDisplayName: '' as string }
    let lastPatch: Record<string, unknown> | null = null

    await routeApi(page, '**/api/installation', async (route) => {
      const method = route.request().method()
      if (method === 'GET') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(installation),
        })
        return
      }
      if (method === 'PATCH') {
        lastPatch = route.request().postDataJSON() as Record<string, unknown>
        const next = String(lastPatch.unknownModelDisplayName ?? '')
        installation = { ...installation, unknownModelDisplayName: next, name: String(lastPatch.name ?? installation.name) }
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(installation),
        })
        return
      }
      await route.continue()
    })
    await routeApi(page, '**/api/agents**', async (route) => {
      if (route.request().method() === 'GET') {
        await route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify([]),
        })
        return
      }
      await route.continue()
    })

    await routeApi(page, '**/api/settings', async (route) => {
      await route.fulfill({
        json: {
          brand: { product_name: 'Grasp', home_subtitle: '让会话协调每一次交付' },
          items: [
            { key: 'max_sandboxes', value: 3, min: 1, source: 'db', locked: false },
          ],
        },
      })
    })
    await routeApi(page, '**/api/sandboxes', async (route) => {
      await route.fulfill({ json: [] })
    })

    await page.goto('/installation-config.html?view=/settings')
    await dismissOnboardingIfOpen(page)
    await expect(page.getByRole('heading', { name: '常规', exact: true })).toBeVisible({ timeout: 15_000 })
    await expect(page.getByTestId('settings-save-actions')).toBeVisible()
    await expect(page.getByTestId('nav-settings-chrome').getByRole('link', { name: '平台信息' })).toHaveCount(0)

    const input = page.getByTestId('installation-meta-unknown-display')
    await expect(input).toBeVisible()
    await expect(page.getByText('未知模型显示名', { exact: true })).toBeVisible()
    await expect(input).toHaveAttribute('placeholder', /例如 gpt-5/)
    await expect(input).toHaveAccessibleDescription('全局统计会将未知模型的用量归入此名称。按此名称筛选时，也会包含同名模型的用量。费用按此模型的价格估算，原始用量记录保持不变。')
    await expect(page.getByTestId('installation-meta-unknown-display-clear')).toHaveCount(0)
    // 空态/帮助不出现「分桶」行话（标签「未知模型显示名」本身合规）
    const help = page.locator('label[for="installation-meta-unknown-display"]').locator('..')
    await expect(help).not.toContainText('分桶')

    await page.screenshot({ path: path.join(shotDir, '01-meta-empty.png'), fullPage: false })

    await input.fill('gpt-5')
    await page.getByTestId('settings-save-actions').getByRole('button', { name: '保存', exact: true }).click()
    await expect.poll(() => lastPatch?.unknownModelDisplayName).toBe('gpt-5')
    await expect(input).toHaveValue('gpt-5')

    await page.screenshot({ path: path.join(shotDir, '02-meta-saved-gpt5.png'), fullPage: false })

    await page.getByTestId('installation-meta-unknown-display-clear').click()
    await expect(input).toHaveValue('')
    await expect(input).toBeFocused()
    expect(lastPatch?.unknownModelDisplayName).toBe('gpt-5')
    await page.getByTestId('settings-save-actions').getByRole('button', { name: '保存', exact: true }).click()
    await expect.poll(() => lastPatch?.unknownModelDisplayName).toBe('')
    await expect(input).toHaveValue('')
  })

  function globalModelStats(stats: ReturnType<typeof aliasedTokenStats>) {
    return {
      ...stats,
      kpi: { total: 180, inputTokens: 80, outputTokens: 60, cacheReadTokens: 20, cacheWriteTokens: 20, conversationTotal: 180, threadCount: 1, modelCount: 2 },
      sources: [{ key: 'conversation', name:'conversation', total: 180 }],
      tree: [], prevTrend: [], modelTrends: [],
      filterOptions: { models: stats.modelRanking.map((model) => ({ key: model.modelKey, name: model.name })) },
    }
  }

  test('用量统计：模型别名无未知角标、非未知灰，同名两行不合并', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    await routeApi(page, '**/api/stats/token**', async (route) => route.fulfill({ json: globalModelStats(aliasedTokenStats()) }))
    await page.goto('/installation-config.html?view=/stats')
    const table = page.getByTestId('token-analytics-models-table')
    await expect(table).toBeVisible()
    const rows = table.locator('tbody tr')
    await expect(rows).toHaveCount(2)
    await expect(rows.nth(0)).toContainText('gpt-5')
    await expect(rows.nth(1)).toContainText('gpt-5')
    const unknownRow = table.locator('[data-unknown="1"]')
    await expect(unknownRow).toHaveCount(1)
    await expect(unknownRow).toHaveAttribute('data-model-key', '__unknown__')
    await expect(table.getByTestId('unknown-model-badge')).toHaveCount(0)
    await expect(unknownRow.locator('.token-model-swatch')).not.toHaveCSS('background-color', 'rgb(113, 113, 122)')
    await expect(page.getByTestId('token-analytics-model-share').locator('canvas')).toBeVisible()
    await page.screenshot({ path: path.join(shotDir, '03-usage-alias-no-badge.png'), fullPage: false })
  })

  test('用量统计：未设显示名时未知桶仍有角标与灰色', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 })
    const stats = aliasedTokenStats()
    stats.modelRanking[1] = { modelKey: '__unknown__', name: '', total: 80, unknown: true }
    await routeApi(page, '**/api/stats/token**', async (route) => route.fulfill({ json: globalModelStats(stats) }))
    await page.goto('/installation-config.html?view=/stats')
    const table = page.getByTestId('token-analytics-models-table')
    const unknownRow = table.locator('[data-unknown="1"]')
    await expect(unknownRow).toContainText('未知模型')
    await expect(unknownRow).not.toContainText('__unknown__')
    await expect(unknownRow.getByTestId('unknown-model-badge')).toHaveCount(1)
    await expect(unknownRow.locator('.token-model-swatch')).toHaveCSS('background-color', 'rgb(113, 113, 122)')
    await expect(page.getByTestId('token-analytics-model-share').locator('canvas')).toBeVisible()
  })
})
