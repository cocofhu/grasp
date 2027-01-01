import type { Page } from '@playwright/test'
import { routeApi } from './apiRoute'
import { seedOnboardingDismissed } from './onboarding'

/** Shell defaults; tests register their behavior-specific API handlers afterwards. */
export async function mockInstallationApi(page: Page) {
  await seedOnboardingDismissed(page)
  await routeApi(page, '**/api/**', async (route) => {
    const path = new URL(route.request().url()).pathname
    const pageResult = { items: [], total: 0, page: 1, pageSize: 20, hasMore: false }
    let body: unknown = pageResult
    if (path === '/api/installation') body = { name: '工作区', description: '', variables: [] }
    else if (path === '/api/auth/me') body = { username: 'installation-config-test', expires_at: '2099-01-01T00:00:00Z', is_admin: true }
    else if (path === '/api/auth/setup') body = { required: false }
    else if (path === '/api/admin/accounts') body = []
    else if (path === '/api/health') body = { status: 'ok', accepting: true }
    else if (path === '/api/settings/brand') body = { productName: 'Grasp' }
    else if (path === '/api/notifications') body = { ...pageResult, allCount: 0, unreadCount: 0, readCount: 0 }
    else if (path === '/api/agents') body = []
    else if (path === '/api/sandboxes') body = []
    else if (/^\/api\/projects\/[^/]+\/sandbox\/metrics\/summary$/.test(path)) body = { from: 0, to: 0, step: 10000, summary: {}, points: [] }
    else if (/^\/api\/projects\/[^/]+\/previews$/.test(path)) body = { items: [], total: 0, auto: true }
    else if (path === '/api/projects') body = {projects:[{ id: 'notes', name: 'Notes', defaultSpaceId: 'root', spaces: [{ id: 'root', projectId: 'notes', taskId:'baseline',kind:'default',revision:1,name: 'Notes', repos: [], ready: true }] }]}
    else if(path === '/api/conversations') body = {sessions:[],maxSandboxes:15,usedSandboxes:0}
    await route.fulfill({ json: body })
  })
}
