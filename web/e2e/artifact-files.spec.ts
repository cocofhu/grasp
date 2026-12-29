import { test, expect, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const media = (path: string) => readFileSync(fileURLToPath(new URL(`../../docs/media/${path}`, import.meta.url)))
const video = readFileSync(new URL('../../docs/site/assets/help/video/deploy-docker-en.mp4', import.meta.url))
const image = media('yume-mark.png')
const wide = media('screenshots/artifacts.webp')
const small = '<svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" viewBox="0 0 24 24"><path d="M13 2 5 13h6l-2 9 10-13h-6z" fill="none" stroke="#71717a" stroke-width="2"/></svg>'
function wav() {
  const data = Buffer.alloc(8044)
  data.write('RIFF'); data.writeUInt32LE(8036, 4); data.write('WAVEfmt ', 8)
  data.writeUInt32LE(16, 16); data.writeUInt16LE(1, 20); data.writeUInt16LE(1, 22)
  data.writeUInt32LE(8000, 24); data.writeUInt32LE(8000, 28); data.writeUInt16LE(1, 32); data.writeUInt16LE(8, 34)
  data.write('data', 36); data.writeUInt32LE(8000, 40); data.fill(128, 44)
  return data
}
const bodies: Record<string, { body: Buffer | string; type: string }> = {
  report: { body: '# 已交付的版本\n\n报告正文。', type: 'text/markdown' },
  config: { body: '{"fast": true}', type: 'application/json' },
  image: { body: image, type: 'image/png' },
  wide: { body: wide, type: 'image/webp' },
  small: { body: small, type: 'image/svg+xml' },
  video: { body: video, type: 'video/mp4' },
  audio: { body: wav(), type: 'audio/wav' },
  pdf: { body: '%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\n%%EOF', type: 'application/pdf' },
  zip: { body: 'archive-data', type: 'application/octet-stream' },
}

async function mockArtifacts(page: Page) {
  const seen: string[] = []
  await page.route('**/api/artifacts/*/*?revision=*', async route => {
    const url = new URL(route.request().url())
    const id = url.pathname.split('/')[3]
    seen.push(url.pathname + url.search)
    const row = bodies[id]
    if (!row) { await route.fulfill({ status: 503, body: 'unavailable' }); return }
    const body = Buffer.from(row.body)
    const headers: Record<string, string> = { 'Content-Type': row.type, 'Accept-Ranges': 'bytes' }
    if (url.pathname.endsWith('/download')) headers['Content-Disposition'] = `attachment; filename="${id}.bin"`
    const range = route.request().headers().range?.match(/^bytes=(\d+)-(\d*)$/)
    if (range) {
      const start = Number(range[1]); const end = Math.min(Number(range[2] || body.length - 1), body.length - 1)
      headers['Content-Range'] = `bytes ${start}-${end}/${body.length}`
      await route.fulfill({ status: 206, headers, body: body.subarray(start, end + 1) })
    } else await route.fulfill({ headers, body })
  })
  return seen
}
const chip = (page: Page, name: string) => page.getByTestId('artifact-file-chip').filter({ has: page.getByText(name, { exact: true }) })
const preview = (page: Page, name: string) => chip(page, name).getByRole('button', { name: `预览 ${name}`, exact: true }).click()

test('attachments retain versions, preview common files and download originals', async ({ page }) => {
  const seen = await mockArtifacts(page)
  await page.goto('/artifact-files.html')
  await expect(page.getByTestId('artifact-file-attachments')).toBeVisible()
  await expect(page.getByTestId('artifact-file-chip').locator('.truncate.font-semibold')).toHaveText([
    '图片.png', '宽截图.webp', 'bolt-12.svg', '旧版截图.png', '视频.mp4', '报告.md', 'fast-config.json', '音频.wav', '文档.pdf', '资料.zip', '缺失.txt',
  ])
  await expect(chip(page, '报告.md')).toContainText('48 B · v1')
  await expect(chip(page, '报告.md')).toHaveAttribute('title', '报告.md\n固定发送时的版本')

  await preview(page, '报告.md')
  await expect(page.getByRole('heading', { name: '已交付的版本' })).toBeVisible()
  await expect(page.getByTestId('artifact-file-download')).toHaveAttribute('href', /report\/download\?revision=1$/)
  await page.keyboard.press('Escape')
  await preview(page, '图片.png')
  await expect.poll(() => page.getByTestId('artifact-file-preview').locator('img').evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)
  await page.keyboard.press('Escape')
  for (const [name, tag] of [['视频.mp4', 'video'], ['音频.wav', 'audio']] as const) {
    await preview(page, name)
    const el = page.getByTestId('artifact-file-preview').locator(tag)
    await expect(el).toBeVisible()
    await expect.poll(() => el.evaluate((m: HTMLMediaElement) => m.readyState)).toBeGreaterThanOrEqual(1)
    expect(await el.evaluate((m: HTMLMediaElement) => m.autoplay)).toBe(false)
    await page.keyboard.press('Escape')
  }
  await preview(page, '文档.pdf')
  await expect(page.getByTestId('artifact-file-preview').locator('iframe')).toHaveAttribute('src', /^blob:/)
  expect(seen).toContain('/api/artifacts/pdf/raw?revision=1')
  await page.keyboard.press('Escape')

  await expect(chip(page, '资料.zip').getByRole('button')).toBeDisabled()
  const zipDownload = chip(page, '资料.zip').getByRole('link', { name: '下载原文件' })
  await expect(zipDownload).toHaveCSS('opacity', '1')
  await expect(zipDownload).toHaveAttribute('href', /zip\/download\?revision=1$/)
  const downloaded = page.waitForEvent('download')
  await zipDownload.click()
  expect((await downloaded).suggestedFilename()).toBe('zip.bin')
  await expect(page.getByRole('dialog')).toHaveCount(0)

  await preview(page, '缺失.txt')
  await expect(page.getByTestId('artifact-file-error')).toBeVisible()
  await page.keyboard.press('Escape')
  expect(seen.filter(url => url.includes('/raw')).every(url => url.endsWith('?revision=1'))).toBe(true)
})

test('chips show real thumbnails, fall back to file icons and reveal download on hover or focus', async ({ page }) => {
  const seen = await mockArtifacts(page)
  await page.goto('/artifact-files.html')
  for (const name of ['图片.png', '宽截图.webp', 'bolt-12.svg']) {
    const thumb = chip(page, name).locator('img')
    await expect(thumb).toHaveAttribute('src', /\/raw\?revision=1$/)
    await expect.poll(() => thumb.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBeGreaterThan(0)
  }
  await expect.poll(() => chip(page, 'bolt-12.svg').locator('img').evaluate(el => {
    const box = el.getBoundingClientRect()
    return [box.width, box.height]
  })).toEqual([24, 24])

  const broken = chip(page, '旧版截图.png')
  await expect(broken.locator('img')).toHaveCount(0)
  await expect(broken.getByTestId('file-type-icon')).toHaveAttribute('data-tone', 'media')
  await expect(broken.getByTestId('file-type-icon')).toContainText('PNG')
  await expect(chip(page, 'fast-config.json').getByTestId('file-type-icon')).toHaveAttribute('data-tone', 'data')
  await expect(chip(page, '文档.pdf').getByTestId('file-type-icon')).toContainText('PDF')
  await preview(page, '旧版截图.png')
  await expect(page.getByTestId('artifact-file-error')).toBeVisible()
  await page.keyboard.press('Escape')

  const thumbVideo = chip(page, '视频.mp4').locator('video')
  expect(await thumbVideo.evaluate((el: HTMLVideoElement) => [el.autoplay, el.muted, el.preload])).toEqual([false, true, 'metadata'])

  const heights = await page.getByTestId('artifact-file-chip').evaluateAll(els => els.map(el => el.getBoundingClientRect().height))
  expect(new Set(heights).size).toBe(1)

  await page.mouse.move(0, 0)
  const download = chip(page, '报告.md').getByTestId('artifact-file-chip-download')
  await expect(download).toHaveCSS('opacity', '0')
  await chip(page, '报告.md').hover()
  await expect(download).toHaveCSS('opacity', '1')
  await page.mouse.move(0, 0)
  await expect(download).toHaveCSS('opacity', '0')
  await chip(page, '报告.md').getByRole('button').focus()
  await page.keyboard.press('Tab')
  await expect(download).toBeFocused()
  await expect(download).toHaveCSS('opacity', '1')
  await expect(download).toHaveAttribute('aria-label', '下载原文件')
  expect(seen.filter(url => url.includes('/raw')).every(url => url.endsWith('?revision=1'))).toBe(true)
})

test('dark theme keeps thumbnails and paper icons light; narrow screens stack full-width chips', async ({ page }) => {
  await mockArtifacts(page)
  await page.setViewportSize({ width: 375, height: 800 })
  await page.goto('/artifact-files.html?theme=dark')
  await expect(page.locator('html')).not.toHaveClass(/light/)
  const thumb = chip(page, '图片.png').locator('.artifact-chip__thumb')
  await expect(thumb).toHaveCSS('background-image', /rgb\(236, 236, 239\).*rgb\(255, 255, 255\)/)
  await expect(chip(page, '报告.md').locator('.file-type-icon__paper')).toHaveCSS('fill', 'rgb(230, 230, 235)')

  const list = page.getByTestId('artifact-file-attachments')
  const listWidth = await list.evaluate(el => el.getBoundingClientRect().width)
  const widths = await page.getByTestId('artifact-file-chip').evaluateAll(els => els.map(el => el.getBoundingClientRect().width))
  expect(widths.every(w => Math.abs(w - listWidth) < 1)).toBe(true)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)
})

test('session grid keeps same-name HTML revisions separate and discards a withdrawn tab on reload', async ({ page }) => {
  let shared = true
  const file = { name: 'page.html', kind: 'html', sizeBytes: 110, createdAt: '2026-11-03T00:00:00Z' }
  const local = { ...file, id: 'own', sessionId: 'current', local: true, revision: 1 }
  const first = { ...file, id: 'sender', sessionId: 'producer', shared: true, revision: 1 }
  const second = { ...first, revision: 2 }
  const seen: string[] = []
  await page.context().route('**/api/**', async route => {
    const path = new URL(route.request().url()).pathname
    const base = '/api/conversations/current'
    if (path === base + '/resources') return route.fulfill({
      json: { sessionId: 'current', artifacts: shared ? [local, second, first] : [local, first], preview: null, previewArtifact: null },
    })
    if (path === base + '/artifacts/own/versions') return route.fulfill({ json: [] })
    const match = path.match(/^\/api\/conversations\/current\/artifacts\/(own|sender)\/versions\/(\d+)\/download$/)
    if (!match && !path.includes('/artifacts/')) return route.continue()
    seen.push(path)
    if (!match || Number(match[2]) > (shared && match[1] === 'sender' ? 2 : 1)) {
      return route.fulfill({ status: 404, body: 'unreadable' })
    }
    const marker = match[1] === 'own' ? 'B-V1' : 'A-V' + match[2]
    return route.fulfill({ headers: { 'Content-Disposition': 'attachment; filename=page.html' }, contentType: 'text/html', body: `<title>${marker}</title><h1>${marker}</h1>` })
  })
  await page.goto('/preview-artifact-modal-harness.html?mode=catalog')
  const cards = page.getByTestId('react-artifact-card-page.html')
  const preview = page.locator('[data-testid="react-artifact-preview-page.html"]:visible').frameLocator('iframe:visible')
  await expect(cards.getByTestId('react-artifact-card-summary')).toHaveText(['B-V1', 'A-V2', 'A-V1'])
  for (const [index, marker] of ['B-V1', 'A-V1', 'A-V2'].entries()) {
    await cards.nth([0, 2, 1][index]).locator('.artifact-card-cover').click()
    await expect(preview.getByRole('heading')).toHaveText(marker)
    await page.getByTestId('react-artifact-tab-grid').click()
  }
  await expect(page.getByTestId('react-artifact-tab-page.html')).toHaveCount(3)
  await cards.nth(2).getByTestId('react-artifact-version-chip-btn-page.html').click()
  await expect(page.getByTestId('react-artifact-version-option-v3')).toHaveCount(0)
  await page.getByTestId('react-artifact-version-option-v2').click()
  await expect(preview.getByRole('heading')).toHaveText('A-V2')
  const download = page.waitForEvent('download')
  await page.locator('[data-testid="react-artifact-preview-page.html"]:visible').getByTestId('artifact-preview-download-raw').click()
  expect((await download).url()).toContain('/conversations/current/artifacts/sender/versions/2/download')
  shared = false
  await page.reload()
  await page.getByTestId('react-artifact-tab-grid').click()
  await expect(cards.getByTestId('react-artifact-card-summary')).toHaveText(['B-V1', 'A-V1'])
  await expect(cards.nth(1).getByTestId('react-artifact-version-chip')).toHaveCount(0)
  await expect(page.getByTestId('react-artifact-tab-page.html')).toHaveCount(2)
  await cards.nth(1).locator('.artifact-card-cover').click()
  await expect(preview.getByRole('heading')).toHaveText('A-V1')
  expect(seen.every(path => /\/current\/artifacts\/(own|sender)\/versions\/[12]\/download$/.test(path))).toBe(true)
})

for (const surface of ['session', 'library'] as const) {
  test(surface + ' displays JSON and its history without fetching named images', async ({ page }) => {
    const session = surface === 'session'
    const base = '/api/conversations/current'
    const file = { sessionId: 'current', local: true, revision: 2, sizeBytes: 110, createdAt: '2026-11-03T00:00:00Z' }
    const files = ['test_result.json', 'notes.json', 'plan.json'].map(name => ({
      ...file, id: name.split('.')[0], name, kind: 'json',
    }))
    const artifacts = [...files, { ...file, id: 'shot', revision: 1, name: 'shot.png', kind: 'image' }]
    const reads: string[] = []
    function content(id: string, revision: number) {
      const fields = id === 'plan'
        ? { architecture: { diagrams: [{ format: 'image', source: 'diagram', fallback_artifact: 'shot.png' }] } }
        : { screenshots: [{ artifact: 'shot.png' }] }
      return JSON.stringify(revision === 2 ? fields : { ...fields, archived: true })
    }

    await page.route('**/api/**', route => {
      const path = new URL(route.request().url()).pathname
      if (path === base + '/resources') {
        if (!session) reads.push(path)
        return route.fulfill({ json: { sessionId: 'current', artifacts, preview: null } })
      }
      if (path === '/api/artifacts') return route.fulfill({ json: { items: artifacts, total: artifacts.length } })
      const match = path.match(/^\/api\/(?:conversations\/current\/)?artifacts\/([^/]+)\/(.+)$/)
      if (!match) return route.continue()
      const [, id, action] = match
      const row = files.find(item => item.id === id)
      if (action === 'versions') return route.fulfill({
        json: row ? [{ ...row, artifactId: id, revision: 1 }] : [],
      })
      if (!row) {
        reads.push(path)
        return route.fulfill({ contentType: 'image/png', body: image })
      }
      const revision = action.includes('/1/') ? 1 : 2
      const body = content(id, revision)
      return session
        ? route.fulfill({ body, contentType: 'application/json' })
        : route.fulfill({ json: { ...row, artifactId: id, revision, content: body } })
    })

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(session ? '/preview-artifact-modal-harness.html?mode=catalog' : '/installation.html?view=/artifacts&artifacts=json')
    for (const { id, name } of files) {
      const grid = page.getByTestId('react-artifact-tab-grid')
      if (session) await page.getByTestId('react-artifact-card-' + name).click()
      else await page.getByTestId('artifact-list-row').getByTitle(name).click()
      const pane = session ? page.getByTestId('react-artifact-preview-' + name) : page.getByTestId('artifact-preview')
      const title = session ? page.getByTestId('react-artifact-tab-' + name) : pane.locator('.artifact-preview-file-name')
      await expect(title).toContainText(name)
      await expect(pane.getByTestId('artifact-preview-raw-json')).toHaveText(content(id, 2))
      await expect(pane.getByTestId('artifact-preview-download-raw')).toBeVisible()
      if (session) {
        await grid.click()
        await page.getByTestId('react-artifact-version-chip-btn-' + name).click()
        await page.getByTestId('react-artifact-version-option-v1').click()
      } else {
        await pane.getByTestId('artifact-preview-version-chip-btn').click()
        await page.getByTestId('artifact-preview-version-option-v1').click()
      }
      await expect(pane.getByTestId('artifact-preview-raw-json')).toHaveText(content(id, 1))
      await pane.getByTestId('artifact-preview-zoom').click()
      const modal = page.getByRole('dialog', { name, exact: true })
      await expect(modal.getByTestId('artifact-preview-zoom-raw-json')).toHaveText(content(id, 1))
      await modal.getByRole('button', { name: 'Close' }).click()
      await expect(modal).toBeHidden()
      if (session) await grid.click()
      expect(reads).toEqual([])
    }
  })
}

test('an open file gets pinned to the previous revision in the same resources refresh as a new head', async ({ page }) => {
  const base = '/api/conversations/current'
  const file = { sessionId: 'current', local: true, id: 'demo', name: 'demo.txt', kind: 'text', sizeBytes: 6, createdAt: '2026-11-03T00:00:00Z' }
  const reads: string[] = []
  let revision = 1
  await page.route('**/api/**', route => {
    const path = new URL(route.request().url()).pathname
    if (path === base + '/resources') return route.fulfill({ json: {
      sessionId: 'current', artifacts: [{ ...file, revision }], preview: null,
      previewArtifact: revision === 1 ? null : { artifactId: 'demo', revision: 1 },
    } })
    if (path === base + '/artifacts/demo/versions') return route.fulfill({
      json: revision === 1 ? [] : [{ ...file, artifactId: 'demo', revision: 1 }],
    })
    if (!path.includes('/artifacts/')) return route.continue()
    reads.push(path)
    return route.fulfill({ contentType: 'text/plain', body: path.endsWith('/1/download') ? 'DEMO-V1' : 'DEMO-V2' })
  })
  await page.goto('/preview-artifact-modal-harness.html?mode=catalog')
  await page.getByTestId('react-artifact-card-demo.txt').click()
  const preview = page.getByTestId('react-artifact-preview-demo.txt')
  await expect(preview).toContainText('DEMO-V1')
  revision = 2
  await page.getByTestId('refresh-resources').click()
  await expect(preview).toHaveAttribute('data-revision', '2')
  await expect(preview).toContainText('DEMO-V1')
  expect(reads).toEqual(Array(2).fill(base + '/artifacts/demo/versions/1/download'))
})
