import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { selectedPlugins } from '../src/plugins/selection.generated'
import { routeApi } from './helpers/apiRoute'
import { dropTextFile } from './helpers/attachmentFiles'
import { mockInstallationApi } from './helpers/installationApiDefaults'

// This suite runs against the Web composition with the artifact directory removed.
if (selectedPlugins.has('web') && !selectedPlugins.has('artifact')) {
  test('artifact links fall back to the dashboard while chat, files and app preview remain usable', async ({ page }) => {
    const errors: string[] = []
    const requests: string[] = []
    page.on('pageerror', error => errors.push(error.message))
    page.on('request', request => {
      const path = new URL(request.url()).pathname
      if (/^\/(?:api|embed-api)\/(?:[^/]+\/)*artifacts(?:\/|$)/.test(path) || path.includes('/plugins/artifact/web/')) {
        requests.push(path)
      }
    })
    await page.setViewportSize({ width: 1440, height: 950 })
    await mockInstallationApi(page)
    const session = { id: 'chat-only', title: 'Composition', agentName: 'Demo', status: 'running', sandboxId: 42 }
    const preview = { sessionId: session.id, kind: 'port', port: 8899, label: 'Demo', proxyUrl: '/preview/chat-only/8899/', healthy: true }
    const file = { artifactId: 'old', revision: 1, name: 'report.md', kind: 'markdown', sizeBytes: 14 }
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: {
        messages: [{ id: 'older', role: 'assistant', content: 'Previous report', files: [file] }], hasMore: false,
      } })
      if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: session.id, preview } })
      return route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({
      type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [],
    })))
    await page.routeWebSocket('**/sandbox-vnc/42/ws', ws => ws.send(JSON.stringify({ type: 'ready', url: 'http://127.0.0.1:8899/' })))

    // Vite's E2E root normally serves the preview fixture at unknown paths.
    // Serve the real app entry there so the browser and the real router see the deep link.
    const entry = fileURLToPath(new URL('../src/main.ts', import.meta.url)).replaceAll('\\', '/')
    const html = readFileSync(new URL('../index.html', import.meta.url), 'utf8').replace('/src/main.ts', '/@fs/' + entry)
    const paths = ['/artifacts', '/embed/sessions/chat-only/artifacts', '/settings', '/conversations/chat-only']
    await page.route(url => paths.includes(url.pathname), route => route.fulfill({ contentType: 'text/html', body: html }))
    for (const link of ['/artifacts?session=chat-only', '/embed/sessions/chat-only/artifacts#theme=dark']) {
      await page.goto(link)
      await expect(page).toHaveURL(/\/dashboard$/)
      await expect(page.getByTestId('dashboard')).toBeVisible()
    }

    await page.goto('/settings')
    const nav = page.getByTestId('nav-settings-chrome')
    await expect(nav.locator('a[href="/settings"]')).toBeVisible()
    await expect(nav.locator('a[href="/artifacts"]')).toHaveCount(0)
    await page.goto('/conversations/chat-only')
    await expect(page.getByTestId('conversation-session-pane')).toBeVisible()
    await expect(page.getByTestId('historical-file-names')).toHaveText('report.md')
    await expect(page.getByTestId('conversation-panel-toggle')).toHaveCount(0)
    const input = page.getByTestId('conversation-input')
    await expect(input).toBeEnabled()
    await input.fill('Continue this conversation')
    await dropTextFile(input, 'notes.txt', 'A regular chat attachment')
    await expect(page.getByRole('button', { name: '预览附件：notes.txt' })).toBeVisible()
    await page.getByTestId('conversation-resource-toggle').click()
    await page.getByTestId('resource-card-app').click()
    await expect(page.getByTestId('app-preview')).toBeVisible()
    await expect(input).toHaveValue('Continue this conversation')
    expect(requests).toEqual([])
    expect(errors).toEqual([])
  })
}
