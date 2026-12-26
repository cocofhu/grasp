import { expect, test } from '@playwright/test'
import { selectedPlugins } from '../src/plugins/selection.generated'
import { routeApi } from './helpers/apiRoute'
import { mockInstallationApi } from './helpers/installationApiDefaults'

if (selectedPlugins.has('web') && !selectedPlugins.has('desktop-browser')) {
  test('sends a chat turn and interacts with a registered app without a desktop', async ({ page }) => {
    const desktopRequests: string[] = []
    const record = (url: string) => {
      if (/\/sandbox-(vnc|audio)\/|\/sandboxes\/\d+\/desktop|\/plugins\/desktop-browser\//.test(url)) desktopRequests.push(url)
    }
    page.on('request', request => record(request.url()))
    page.on('websocket', socket => record(socket.url()))
    await mockInstallationApi(page)
    const session = { id: 'chat-only', title: 'Composition', agentName: 'Demo', status: 'running', sandboxId: 42 }
    const preview = { sessionId: session.id, kind: 'port', port: 8899, proxyUrl: '/preview/chat-only/8899/', healthy: true }
    await routeApi(page, '**/api/conversations**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path === '/api/conversations') return route.fulfill({ json: { sessions: [session], maxSandboxes: 8 } })
      if (path.endsWith('/messages')) return route.fulfill({ json: { messages: [], hasMore: false } })
      if (path.endsWith('/turns')) return route.fulfill({ json: { waiting: 1, userMsgId: 'submitted' } })
      if (path.endsWith('/resources')) return route.fulfill({ json: { sessionId: session.id, preview } })
      return route.fulfill({ json: session })
    })
    await page.routeWebSocket('**/api/conversations/*/chat*', ws => ws.send(JSON.stringify({
      type: 'session', event: 'queue_state', streamId: 'stream', sessionGeneration: 1, revision: 1, busy: false, items: [],
    })))
    await page.route('**' + preview.proxyUrl, route => route.fulfill({
      contentType: 'text/html', body: '<button onclick="this.textContent=1">Increment</button>',
    }))

    await page.setViewportSize({ width: 1440, height: 950 })
    await page.goto('/installation-config.html?view=/conversations/chat-only')
    await page.getByTestId('conversation-input').fill('Continue this conversation')
    const turn = page.waitForRequest(request => request.url().endsWith('/chat-only/turns'))
    await page.getByTestId('conversation-send').click()
    expect((await turn).postData()).toContain('Continue this conversation')
    await page.getByTestId('conversation-resource-toggle').click()
    const card = selectedPlugins.has('artifact') ? 'react-artifact-card-' : 'resource-card-'
    await expect(page.getByTestId(card + 'app')).toBeVisible()
    for (const id of ['browser', 'computer']) await expect(page.getByTestId(card + id)).toHaveCount(0)
    await page.getByTestId(card + 'app').click()
    const button = page.frameLocator('[data-testid="app-preview-proxy"]').getByRole('button')
    await button.click()
    await expect(button).toHaveText('1')
    expect(desktopRequests).toEqual([])
  })
}
