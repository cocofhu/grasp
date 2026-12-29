import { test, expect } from '@playwright/test'

async function vncConnectCount(page: import('@playwright/test').Page): Promise<number> {
  return page.evaluate(async () => {
    const r = await fetch('/__e2e/vnc-connect-count')
    const j = (await r.json()) as { count: number }
    return j.count
  })
}

const TAB_ORDER = ['终端', 'IDE', '浏览器', '日志'] as const

test.describe('SandboxConsole Tab / noVNC', () => {
  test('can confirm or cancel desktop takeover in fullscreen', async ({ page }) => {
    const desktop = { mode: 'desktop', shellReady: true, agentActive: true, holder: 'agent', apps: [] }
    await page.route('**/api/sandboxes/42/desktop', route => route.fulfill({ json: desktop }))
    await page.route('**/api/sandboxes/42/desktop/control', route =>
      route.fulfill({ json: { ...desktop, holder: route.request().postDataJSON().holder } }))
    await page.goto('/console.html?tab=computer')
    await page.getByRole('button', { name: '全屏', exact: true }).click()
    const panel = page.locator(':fullscreen')
    const control = panel.getByTestId('novnc-control-toggle')
    await control.click()
    await panel.getByTestId('desktop-takeover-cancel').click()
    await expect(control).toHaveAttribute('aria-pressed', 'false')
    await control.click()
    await panel.getByTestId('desktop-takeover-ok').click()
    await expect(control).toHaveAttribute('aria-pressed', 'true')
  })

  test('沙箱顶栏只展示终端、IDE、浏览器和日志', async ({ page }) => {
    await page.goto('/console.html')
    const tabs = page.locator('button[data-active]')
    await expect(tabs).toHaveCount(TAB_ORDER.length)
    for (let i = 0; i < TAB_ORDER.length; i++) {
      await expect(tabs.nth(i)).toContainText(TAB_ORDER[i])
    }
    await expect(page.getByRole('button', { name: /^Agent$/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /ACP 原生|ACP Native/ })).toHaveCount(0)
  })

  test('查看日志时缩窄再放大窗口，终端仍能在原连接上收发数据', async ({ page }) => {
    let connections = 0
    await page.routeWebSocket('**/sandboxes/42/terminal**', socket => {
      connections++
      socket.onMessage(raw => {
        const message = JSON.parse(raw.toString())
        if (message.type === 'input') socket.send(message.data)
      })
    })
    await page.goto('/console.html')
    const terminal = page.locator('.xterm')
    await expect(terminal).toBeVisible()
    await expect.poll(() => connections).toBe(1)
    await page.getByRole('button', { name: '日志', exact: true }).click()
    await page.setViewportSize({ width: 640, height: 720 })
    await expect(page.getByTestId('sandbox-console-mobile')).toBeVisible()
    await page.setViewportSize({ width: 1280, height: 720 })
    await page.getByRole('button', { name: '终端', exact: true }).click()
    await terminal.click()
    await page.keyboard.type('pwd')
    await expect(terminal).toContainText('pwd')
    expect(connections).toBe(1)
  })

  test('已移除的 ACP 标签链接回到终端，不加载未绑定会话', async ({ page }) => {
    await page.goto('/console.html?tab=acp')
    await expect(page.getByRole('button', { name: '终端', exact: true })).toHaveAttribute('data-active', 'true')
    await expect(page.locator('button[data-active="true"]')).toHaveCount(1)
    await expect(page.getByRole('button', { name: /^Agent$/ })).toHaveCount(0)
    await expect(page.locator('iframe[title="ACP bridge"]')).toHaveCount(0)
  })

  test('sandboxId 精简工具栏无 Pick', async ({ page }) => {
    await page.goto('/console.html?tab=novnc')
    await expect(page.getByPlaceholder('about:blank')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByRole('button', { name: '打开', exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: '取点标注' })).toHaveCount(0)
    await expect(page.getByText('FPS')).toHaveCount(0)
  })

  test('切 Tab 保持 noVNC 连接计数', async ({ page }) => {
    await page.goto('/console.html?tab=novnc')
    await expect(page.getByPlaceholder('about:blank')).toBeVisible({ timeout: 10_000 })
    // Wait until connecting overlay is gone (ready / live).
    await expect(page.getByText('正在检测浏览器组件…')).toHaveCount(0, { timeout: 10_000 })
    const before = await vncConnectCount(page)
    expect(before).toBeGreaterThan(0)

    await page.getByRole('button', { name: '终端' }).click()
    await page.getByRole('button', { name: /^浏览器$/ }).click()
    await expect(page.getByPlaceholder('about:blank')).toBeVisible()
    const after = await vncConnectCount(page)
    expect(after).toBe(before)
  })

  test('连接失败展示 empty-state', async ({ page }) => {
    await page.goto('/console.html?tab=novnc&vncFail=1')
    await expect(page.getByText('未启动浏览器组件')).toBeVisible({ timeout: 10_000 })
    await expect(page.getByText('当前沙箱的预览未启动或加载失败。可切换到终端继续操作。')).toBeVisible()
    // Auto-reconnect hides the button until retries finish. Either state is the empty state.
    const reconnecting = page.getByText(/正在重新连接/)
    const reconnect = page.getByRole('button', { name: '重新连接' })
    await expect(reconnecting.or(reconnect)).toBeVisible()
  })

  test('首次进入连接中加载态', async ({ page }) => {
    await page.goto('/console.html?tab=novnc&connectDelay=10000', { waitUntil: 'domcontentloaded' })
    await expect(page.getByText('正在检测浏览器组件…')).toBeVisible({ timeout: 5_000 })
  })
})
