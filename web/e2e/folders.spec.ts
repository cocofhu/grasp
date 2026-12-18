import { expect, test } from '@playwright/test'
import { routeApi } from './helpers/apiRoute'
import { installWorkspaceApiDefaults } from './helpers/workspaceApiDefaults'

test('folder expansion is independent of drafts and a handoff needs a separate send', async ({ page }) => {
  await installWorkspaceApiDefaults(page)
  const folder = {
    id: 'shop',
    name: 'Shop',
    personal: false,
    defaultSpaceId: 'root',
    spaces: [
      { id: 'root', name: 'root', folderId: 'shop', ready: true, repos: [] },
      { id: 'mobile', name: 'Mobile', folderId: 'shop', parentId: 'root', ready: true, repos: [] },
    ],
  }
  const source = {
    id: 'source',
    title: 'Checkout',
    agentName: 'Solo',
    folderId: 'shop',
    spaceId: 'root',
    status: 'running',
    busy: false,
    waiting: 0,
  }
  const target = { ...source, id: 'target', sourceSessionId: 'source', agentName: 'Reviewer', title: 'Review' }
  const proposal = {
    id: 'handoff',
    sessionId: 'source',
    state: 'pending',
    kind: 'agent_handoff',
    agentName: 'Reviewer',
    spaceId: 'root',
    prompt: 'Review totals',
  }
  const requests: Array<{ path: string; data: Record<string, unknown> }> = []
  let accepted = false
  await routeApi(page, '**/api/folders', (route) => route.fulfill({ json: { folders: [folder] } }))
  const modelBinding = { kind: 'configuration', configurationId: 'shared' }
  await routeApi(page, '**/api/workspace/credentials', (route) =>
    route.fulfill({ json: { items: [{ id: 'key', configured: true }] } }),
  )
  await routeApi(page, '**/api/workspace/model-configurations', (route) =>
    route.fulfill({
      json: {
        items: [
          {
            id: 'shared',
            name: 'Shared',
            state: 'active',
            backend: 'claude_code',
            binding: { kind: 'platform', credentialId: 'key', modelId: 'model-a' },
          },
        ],
      },
    }),
  )
  await routeApi(page, '**/api/acp-backends/*/models*', (route) =>
    route.fulfill({ json: { models: [{ id: 'model-a', name: 'Model A' }] } }),
  )
  await routeApi(page, '**/api/agents', (route) =>
    route.fulfill({
      json: [
        { name: 'Solo', modelBinding },
        { name: 'Reviewer', modelBinding, capabilities: { tools: ['read_artifact'] } },
      ],
    }),
  )
  await routeApi(page, '**/api/solo/sessions**', async (route) => {
    const path = new URL(route.request().url()).pathname
    const post = route.request().method() === 'POST'
    if (post) requests.push({ path, data: route.request().postDataJSON() })
    if (path === '/api/solo/sessions') {
      if (post) return route.fulfill({ json: source })
      return route.fulfill({
        json: { sessions: accepted ? [target, source] : [source], maxSandboxes: 5, usedSandboxes: 1 },
      })
    }
    if (path.endsWith('/messages')) return route.fulfill({ json: [] })
    if (path.endsWith('/turns')) return route.fulfill({ json: { userMsgId: 'sent', waiting: 0 } })
    if (path.endsWith('/proposals')) return route.fulfill({ json: post ? proposal : [] })
    if (path.endsWith('/confirm')) {
      accepted = true
      return route.fulfill({ json: { ...proposal, state: 'accepted', targetSessionId: 'target' } })
    }
    return route.fulfill({ json: path.endsWith('/source') ? source : target })
  })
  await page.routeWebSocket('**/api/solo/sessions/*/chat*', () => {})
  await page.goto('/workspace-config.html?view=/dashboard')
  const home = page.getByTestId('home-input')
  await expect(home).toBeEnabled()
  await home.fill('    Inspect totals  \n')
  if (page.viewportSize()!.width > 940) {
    const toggle = page.getByTestId('space-toggle-root')
    await expect(toggle).toHaveText('Shop')
    await toggle.click()
    await expect(page.getByTestId('folder-chat-source')).toHaveCount(0)
    await expect(home).toHaveValue('    Inspect totals  \n')
    await toggle.click()
    await expect(page.getByTestId('folder-chat-source')).toBeVisible()
  }
  await page.getByTestId('home-send').click()
  await page.getByTestId('conversation-options-trigger').click()
  await page.getByTestId('manual-handoff').click()
  await expect(page.getByTestId('handoff')).toContainText('read_artifact')
  await expect(page.locator('#handoff-notes')).toHaveValue('')
  await page.locator('#handoff-notes').fill('Review totals')
  await page.getByTestId('handoff-confirm').click()
  const composer = page.getByTestId('solo-input')
  await expect(composer).toHaveValue('Review totals')
  const targetRow = page.getByTestId('folder-chat-target')
  if (page.viewportSize()!.width > 940) await expect(targetRow).toContainText('草稿')
  expect(requests.map((item) => item.path)).toEqual([
    '/api/solo/sessions',
    '/api/solo/sessions/source/turns',
    '/api/solo/sessions/source/proposals',
    '/api/solo/sessions/source/proposals/handoff/confirm',
  ])
  expect(requests[0]?.data).toMatchObject({ folderId: 'shop', spaceId: 'root' })
  expect(requests[0]?.data).not.toHaveProperty('text')
  expect(requests[1]?.data.text).toBe('    Inspect totals  \n')
  expect(requests[3]?.data).toMatchObject({ spaceId: 'root', prompt: 'Review totals', agentName: 'Reviewer' })
  await composer.fill('    Review tax rounding  \n')
  await page.getByTestId('solo-send').click()
  await expect.poll(() => requests.length).toBe(5)
  if (page.viewportSize()!.width > 940) {
    await expect(targetRow).toContainText('Review')
    await expect(targetRow).not.toContainText('草稿')
  }
  expect(requests[4]?.path).toBe('/api/solo/sessions/target/turns')
  expect(requests[4]?.data).toEqual({ text: '    Review tax rounding  \n', images: [], clientMessageId: expect.any(String) })
})
