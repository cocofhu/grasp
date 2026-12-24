import { expect, test, type Page } from '@playwright/test'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { mkdirSync } from 'node:fs'

const shotDir = path.join(path.dirname(fileURLToPath(import.meta.url)), '../../../test-screenshots')
mkdirSync(shotDir, { recursive: true })

const PAGE_READY_MS = 30_000

async function mockApi(page: Page) {
  await page.route('**/api/**', async (route) => {
    if (!new URL(route.request().url()).pathname.startsWith('/api/')) {
      await route.continue()
      return
    }
    const p = new URL(route.request().url()).pathname
    if (p.includes('/projects')) return route.fulfill({ json: { projects: [] } })
    if (p.includes('/conversations')) return route.fulfill({ json: { sessions: [] } })
    if (p.includes('/health') || p.includes('/live')) {
      await route.fulfill({ json: { status: 'ok', ready: true } })
      return
    }
    if (p.includes('/platform') || p.includes('/status')) {
      await route.fulfill({
        json: {
          cumulativeTokens: null,
          todayTokens: null,
          runningCount: 0,
          queuedCount: 0,
          asOf: '2026-08-19T00:00:00Z',
          timezone: 'UTC',
        },
      })
      return
    }
    await route.fulfill({ json: {} })
  })
}

test.describe('hover-ink scroll-shift fix', () => {
  test('drawer New request stays aligned through left-edge hover and navigation', async ({ page }) => {
    await mockApi(page)
    // A narrow window with a mouse still uses hover ink in the drawer.
    await page.setViewportSize({ width: 640, height: 800 })
    await page.goto('/hover-ink-scroll-shift.html?start=/dashboard')
    await expect(page.getByTestId('page-dashboard')).toBeVisible({ timeout: PAGE_READY_MS })
    const toggle = page.getByTestId('floating-nav-ball')
    const drawer = page.getByTestId('mobile-nav-drawer')
    const action = drawer.getByTestId('nav-new-request')
    const icon = action.locator('svg').first()
    const offset = () => icon.evaluate(el =>
      el.getBoundingClientRect().left - el.closest('button')!.getBoundingClientRect().left)

    await toggle.click()
    await expect(action).toHaveAccessibleName('新需求')
    await expect(action).toHaveCSS('overflow', 'clip')
    await expect(drawer).toBeInViewport({ ratio: 1 })
    const before = await offset()
    await action.hover({ position: { x: 2, y: 18 } })
    await expect(action).toHaveClass(/is-hover-ink/)
    expect(await action.evaluate(el => el.scrollLeft)).toBe(0)
    expect(Math.abs(await offset() - before)).toBeLessThanOrEqual(1)
    await page.mouse.move(500, 400)
    await expect.poll(() => action.evaluate(el => el.style.getPropertyValue('--ink-d'))).toBe('0px')
    expect(Math.abs(await offset() - before)).toBeLessThanOrEqual(1)

    await drawer.locator('a[href="/stats"]').click()
    await expect(page.getByTestId('page-stats')).toBeVisible()
    await expect(drawer).toHaveCount(0)
    await toggle.click()
    await expect(action).toBeVisible()
    expect(Math.abs(await offset() - before)).toBeLessThanOrEqual(1)
    await action.click()
    await expect(page.getByTestId('page-dashboard')).toBeVisible()
    await expect(drawer).toHaveCount(0)
  })

  test('desktop rail and settings directory icons stay aligned after navigation', async ({ page }) => {
    await mockApi(page)
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto('/hover-ink-scroll-shift.html?start=/dashboard')
    await expect(page.getByTestId('page-dashboard')).toBeVisible({ timeout: PAGE_READY_MS })
    const rail = page.getByTestId('sidebar-app-rail')
    const home = rail.locator('a[href="/dashboard"]')
    await expect(home).toHaveAttribute('aria-current', 'page')
    const icon = home.locator('[data-icon="home-start"]')
    const before = await icon.boundingBox()
    const statsLink = rail.locator('a[href="/stats"]')
    await statsLink.click({ position: { x: 2, y: 22 } })
    await expect(page.getByTestId('page-stats')).toBeVisible()
    await expect(statsLink).toHaveAttribute('aria-current', 'page')
    await page.mouse.move(900, 100)
    expect(await icon.boundingBox()).toEqual(before)

    const settingsLink = page.getByTestId('sidebar-app-rail').getByRole('link', { name: '设置', exact: true })
    const settingsBox = await settingsLink.boundingBox()
    expect(settingsBox).toBeTruthy()
    await page.mouse.click(settingsBox!.x + 2, settingsBox!.y + settingsBox!.height / 2)
    await expect(page.getByTestId('page-settings')).toBeVisible({ timeout: PAGE_READY_MS })
    await page.screenshot({
      path: path.join(shotDir, 'hover-ink-after-settings.png'),
      fullPage: false,
    })

    // plan g2.2: settings chrome — click General, leave, real icon offset ≤ 1px vs siblings / self.
    await expect(page.getByTestId('nav-settings-chrome')).toBeVisible()
    await page.waitForTimeout(350)

    const measureSettings = async () =>
      page.evaluate(() => {
        const chrome = document.querySelector('[data-testid="nav-settings-chrome"]')
        if (!chrome) return null
        // Exclude back-home: different density/classes; compare category rows only.
        const links = [...chrome.querySelectorAll('a.nav-item:not([data-testid="nav-back-home"])')] as HTMLAnchorElement[]
        return links.map((a) => {
          const icon = a.querySelector('svg, [class*="icon"], i') as HTMLElement | null
          if (!icon) return null
          const host = a.getBoundingClientRect()
          const ir = icon.getBoundingClientRect()
          return {
            text: (a.textContent || '').trim(),
            active: a.classList.contains('active'),
            iconLeft: ir.left,
            offset: ir.left - host.left,
            scrollLeft: a.scrollLeft,
            inkD: a.style.getPropertyValue('--ink-d'),
          }
        }).filter(Boolean) as Array<{
          text: string
          active: boolean
          iconLeft: number
          offset: number
          scrollLeft: number
          inkD: string
        }>
      })

    const beforeSettings = await measureSettings()
    expect(beforeSettings).not.toBeNull()
    expect(beforeSettings!.length).toBeGreaterThanOrEqual(2)
    const baselineOffset = beforeSettings![0].offset
    expect(beforeSettings!.every((x) => Math.abs(x.offset - baselineOffset) <= 1)).toBe(true)

    const general = page.locator('[data-testid="nav-settings-chrome"] a.nav-item').filter({ hasText: '常规' })
    const gBox = await general.boundingBox()
    expect(gBox).toBeTruthy()
    await page.mouse.click(gBox!.x + 2, gBox!.y + gBox!.height / 2)
    await page.waitForTimeout(100)
    await page.mouse.move(gBox!.x + gBox!.width + 40, gBox!.y + gBox!.height / 2)
    await page.waitForTimeout(400)
    const afterGeneral = await measureSettings()
    expect(afterGeneral).not.toBeNull()
    const clicked = afterGeneral!.find((x) => x.text.includes('常规')) ?? afterGeneral!.find((x) => x.active)
    expect(clicked).toBeTruthy()
    expect(Math.abs(clicked!.offset - baselineOffset)).toBeLessThanOrEqual(1)
    expect(afterGeneral!.every((x) => Math.abs(x.offset - baselineOffset) <= 1)).toBe(true)
    expect(clicked!.inkD === '' || clicked!.inkD === '0px').toBe(true)

    const back = page.getByTestId('nav-back-home')
    const backBox = await back.boundingBox()
    expect(backBox).toBeTruthy()
    const backBefore = await back.evaluate((el) => {
      const icon = el.querySelector('svg')
      if (!icon) throw new Error('back-home svg missing')
      const host = el.getBoundingClientRect()
      return {
        offset: icon.getBoundingClientRect().left - host.left,
        scrollLeft: (el as HTMLElement).scrollLeft,
        overflow: getComputedStyle(el).overflow,
      }
    })
    expect(backBefore.overflow).toBe('clip')
    // Left-edge hover then leave without navigating away (move back into chrome first).
    await page.mouse.move(backBox!.x + 2, backBox!.y + backBox!.height / 2)
    await page.waitForTimeout(80)
    await page.mouse.move(backBox!.x + backBox!.width + 40, backBox!.y + backBox!.height / 2)
    await page.waitForTimeout(400)
    const backAfterLeave = await back.evaluate((el) => {
      const icon = el.querySelector('svg')
      if (!icon) throw new Error('back-home svg missing')
      const host = el.getBoundingClientRect()
      return {
        offset: icon.getBoundingClientRect().left - host.left,
        scrollLeft: (el as HTMLElement).scrollLeft,
        inkD: (el as HTMLElement).style.getPropertyValue('--ink-d'),
      }
    })
    expect(backAfterLeave.scrollLeft).toBe(0)
    expect(Math.abs(backAfterLeave.offset - backBefore.offset)).toBeLessThanOrEqual(1)
    expect(backAfterLeave.inkD === '' || backAfterLeave.inkD === '0px').toBe(true)

    await page.screenshot({
      path: path.join(shotDir, 'hover-ink-settings-chrome.png'),
      fullPage: false,
    })
  })

  test('AppButton left-edge ink does not shift label', async ({ page }) => {
    await page.setViewportSize({ width: 800, height: 400 })
    await page.setContent(`
      <!DOCTYPE html>
      <html>
      <head>
        <style>
          :root { --c-elevated: 40 40 48; --ease-out-expo: cubic-bezier(0.16, 1, 0.3, 1); }
          body { margin: 40px; font-family: system-ui; background: #111; color: #eee; }
          .hover-ink-host {
            position: relative;
            overflow: clip;
            isolation: isolate;
            display: inline-flex;
            align-items: center;
            gap: 8px;
            padding: 10px 16px;
            border-radius: 10px;
            border: 1px solid #444;
            background: #1a1a22;
          }
          .hover-ink-host > .hover-ink {
            position: absolute;
            left: var(--ink-x, 50%);
            top: var(--ink-y, 50%);
            width: var(--ink-d, 0px);
            height: var(--ink-d, 0px);
            margin: 0;
            border-radius: 50%;
            background: rgb(var(--c-elevated));
            transform: translate(-50%, -50%) scale(0);
            transform-origin: center;
            transition: transform 350ms var(--ease-out-expo);
            pointer-events: none;
            z-index: -1;
          }
          .hover-ink-host.is-hover-ink > .hover-ink { transform: translate(-50%, -50%) scale(1); }
          .hover-ink-host.is-leave-ink > .hover-ink { transform: translate(-50%, -50%) scale(0); }
          .hover-ink-host > :not(.hover-ink) { position: relative; z-index: 1; }
        </style>
      </head>
      <body>
        <button id="btn" class="hover-ink-host" type="button">
          <span class="hover-ink"></span>
          <span id="label">Primary</span>
        </button>
        <script>
          const btn = document.getElementById('btn');
          btn.addEventListener('pointerenter', (e) => {
            const r = btn.getBoundingClientRect();
            const x = e.clientX - r.left;
            const y = e.clientY - r.top;
            const d = Math.ceil(2 * Math.max(
              Math.hypot(x, y),
              Math.hypot(r.width - x, y),
              Math.hypot(x, r.height - y),
              Math.hypot(r.width - x, r.height - y),
            ));
            btn.style.setProperty('--ink-x', x + 'px');
            btn.style.setProperty('--ink-y', y + 'px');
            btn.style.setProperty('--ink-d', d + 'px');
            btn.classList.remove('is-leave-ink');
            btn.classList.add('is-hover-ink');
          });
          btn.addEventListener('pointerleave', () => {
            btn.classList.remove('is-hover-ink');
            btn.classList.add('is-leave-ink');
            setTimeout(() => {
              if (!btn.classList.contains('is-hover-ink')) btn.style.setProperty('--ink-d', '0px');
            }, 350);
          });
        </script>
      </body>
      </html>
    `)

    const btn = page.locator('#btn')
    const label = page.locator('#label')
    const before = await label.evaluate((el) => el.getBoundingClientRect().left)
    const box = await btn.boundingBox()
    expect(box).toBeTruthy()
    await page.mouse.move(box!.x + 2, box!.y + box!.height / 2)
    await page.waitForTimeout(100)
    const after = await label.evaluate((el) => el.getBoundingClientRect().left)
    const scrollLeft = await btn.evaluate((el) => (el as HTMLElement).scrollLeft)
    expect(scrollLeft).toBe(0)
    expect(Math.abs(after - before)).toBeLessThanOrEqual(1)

    await page.mouse.move(box!.x + box!.width + 40, box!.y + box!.height / 2)
    await page.waitForTimeout(400)
    const afterLeave = await label.evaluate((el) => el.getBoundingClientRect().left)
    expect(Math.abs(afterLeave - before)).toBeLessThanOrEqual(1)
    const inkD = await btn.evaluate((el) => (el as HTMLElement).style.getPropertyValue('--ink-d'))
    expect(inkD === '' || inkD === '0px').toBe(true)

    await page.screenshot({
      path: path.join(shotDir, 'hover-ink-appbutton-left.png'),
      fullPage: false,
    })
  })
})
