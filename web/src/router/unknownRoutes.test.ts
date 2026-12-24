// @vitest-environment happy-dom
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'

vi.mock('@/lib/shared/authGuard', () => ({ installAuthGuard: () => {} }))
vi.mock('@/lib/shared/routePending', () => ({ installRoutePendingGuards: () => {} }))

// These tests exercise the real route table, redirects and URL state. Stub view
// rendering so navigating lazy routes does not compile their unrelated UI trees.
vi.mock('@plugins/identity/web/views/LoginView.vue', () => ({ default: { render: () => null } }))
vi.mock('@plugins/conversation/web/views/DashboardView.vue', () => ({ default: { render: () => null } }))
vi.mock('@plugins/conversation/web/views/ConversationPage.vue', () => ({ default: { render: () => null } }))
vi.mock('@plugins/identity/web/views/SettingsView.vue', () => ({ default: { render: () => null } }))

const { createAppRouter } = await import('./index')

describe('unknown routes', () => {
  it('redirects unknown paths to the dashboard instead of a blank page', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/no-such-page')
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })

  it('sends a retired /gates bookmark to the dashboard without a node path', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/gates?run=run-1&node=clarify&wf=wf-1&tag=urgent&share=1')
    expect(router.currentRoute.value.path).toBe('/dashboard')
    expect(router.currentRoute.value.fullPath).not.toContain('/nodes/')
  })

  it.each(['/board', '/runs/run-1', '/runs/run-1/live', '/sessions', '/runs/run-1/nodes/clarify', '/public/approvals', '/public/approvals/app'])(
    'does not expose %s', async (path) => {
      const router = createAppRouter(createMemoryHistory())
      await router.push(path + '?share=secret')
      expect(router.currentRoute.value.fullPath).toBe('/dashboard')
    },
  )

  it('accepts workspace creation parameters only on a current route', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/conversations?q=past#list')
    expect(router.currentRoute.value.fullPath).toBe('/dashboard')
    await router.push('/conversations?new=1&space=branch&agent=Builder')
    expect(router.currentRoute.value.fullPath).toBe('/dashboard')
    await router.push('/dashboard?new=1&space=branch&agent=Builder')
    expect(router.currentRoute.value.fullPath).toBe('/dashboard?new=1&space=branch&agent=Builder')
  })

  it('opens a session directly by id', async () => {
    const router = createAppRouter(createMemoryHistory())
    await router.push('/conversations/s-1')
    expect(router.currentRoute.value.name).toBe('conversation-session')
  })
})
