import { test, expect } from '@playwright/test'
import type { Locator, Page } from '@playwright/test'
import { waveFixture } from './helpers/attachmentFiles'

async function dropFiles(page: Page, zone: Locator) {
  const transfer = await page.evaluateHandle(base64 => {
    const dt = new DataTransfer()
    dt.items.add(new File(['notes'], 'notes.txt', { type: 'text/plain' }))
    dt.items.add(new File([Uint8Array.from(atob(base64), c => c.charCodeAt(0))], '语音.wav', { type: 'audio/wav' }))
    return dt
  }, waveFixture().toString('base64'))
  await zone.dispatchEvent('dragenter', { dataTransfer: transfer })
  await expect(zone.getByTestId('attachment-drop-hint')).toBeVisible()
  await zone.dispatchEvent('drop', { dataTransfer: transfer })
  await expect(zone.getByTestId('attachment-drop-hint')).toHaveCount(0)
  await transfer.dispose()
}

test.describe('Shared attachment inputs', () => {
  test('uses the same drop intake in paragraph and home composers', async ({ page }) => {
    await page.goto('/chat-image-surfaces.html')
    await page.getByTestId('surf-tab-para').click()
    const zone = page.getByTestId('surf-panel-para').locator('[data-attachment-drop-zone]').first()
    await dropFiles(page, zone)
    await expect(zone.getByRole('button', { name: '预览附件：语音.wav' })).toBeEnabled()
    await expect(zone.getByRole('button', { name: '预览附件：notes.txt' })).toBeVisible()
    await page.goto('/installation.html?view=/dashboard')
    await expect(page.getByTestId('home-input')).toBeEnabled()
    const home = page.getByTestId('home-input').locator('xpath=ancestor::*[@data-attachment-drop-zone][1]')
    await dropFiles(page, home)
    await expect(home.getByRole('button', { name: '预览附件：语音.wav' })).toBeEnabled()
  })

})
