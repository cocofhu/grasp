// @vitest-environment happy-dom
import { defineComponent, h, nextTick, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, describe, expect, it } from 'vitest'
import { provideSidebarNavigation, useSidebarNavigation } from './useSidebarNavigation'
import { useAuth } from './useAuth'

const mounted: ReturnType<typeof mount>[] = []
afterEach(() => { mounted.splice(0).forEach((wrapper) => wrapper.unmount()) })
async function setup(path = '/settings') {
  useAuth().setUser({ username: 'navigation-user', expiresAt: '2099-01-01T00:00:00Z' })
  const router = createRouter({ history: createMemoryHistory(), routes: [
    ...['/settings', '/settings/credentials', '/settings/audit', '/notifications', '/agents', '/dashboard', '/conversations', '/stats'].map((path) => ({ path, component: { render: () => null } })),
    { path: '/sandboxes/:id/console', component: { render: () => null }, meta: { full: true } },
  ] })
  await router.push(path)
  const showChild = ref(true)
  let navigation!: ReturnType<typeof provideSidebarNavigation>
  const Child = defineComponent({ setup() { const child = useSidebarNavigation(); return () => h('span', { 'data-mode': child.settingsChrome.value }) } })
  const Root = defineComponent({ setup() { navigation = provideSidebarNavigation(); return () => showChild.value ? h(Child) : null } })
  const wrapper = mount(Root, { global: { plugins: [router] } })
  mounted.push(wrapper)
  return { router, navigation, wrapper, showChild }
}

describe('sidebar navigation context', () => {
  it('cancels a pending composer focus when leaving the dashboard or switching accounts', async () => {
    const { router, navigation } = await setup('/dashboard')
    navigation.newRequestPending.value = true
    await router.push('/conversations')
    expect(navigation.newRequestPending.value).toBe(false)
    await router.push('/dashboard')
    navigation.newRequestPending.value = true
    useAuth().setUser({ username: 'another-user', expiresAt: '2099-01-01T00:00:00Z' })
    await nextTick()
    expect(navigation.newRequestPending.value).toBe(false)
  })

  it('keeps settings across shared tools, drawer remounts and full editor round trips', async () => {
    const { router, navigation, wrapper, showChild } = await setup()
    expect(navigation.settingsToggleTo.value).toBe('/dashboard')
    for (const path of ['/notifications', '/agents', '/settings/credentials']) {
      await router.push(path)
      expect(navigation.settingsChrome.value).toBe(true)
    }
    showChild.value = false; await nextTick(); showChild.value = true; await nextTick()
    expect(wrapper.get('span').attributes('data-mode')).toBe('true')
    await router.push('/sandboxes/1/console')
    expect(navigation.settingsChrome.value).toBe(false)
    await router.push('/agents')
    expect(navigation.settingsChrome.value).toBe(true)
    expect(navigation.settingsToggleTo.value).toBe('/dashboard')
  })
  it('returns from settings to the last workspace address including filters and hash', async () => {
    const workspacePath = '/conversations?q=debug#chat-list'
    const { router, navigation } = await setup(workspacePath)
    expect(navigation.settingsToggleTo.value).toBe('/settings')
    navigation.requestMode(new MouseEvent('click'), navigation.settingsToggleTo.value, 'settings')
    await router.push(navigation.settingsToggleTo.value)
    expect(navigation.settingsChrome.value).toBe(true)
    expect(navigation.settingsToggleTo.value).toBe(workspacePath)
    await router.push('/settings/credentials')
    expect(navigation.settingsToggleTo.value).toBe(workspacePath)
    navigation.requestMode(new MouseEvent('click'), navigation.settingsToggleTo.value, 'workspace')
    await router.push(navigation.settingsToggleTo.value)
    expect(router.currentRoute.value.fullPath).toBe(workspacePath)
    expect(navigation.settingsChrome.value).toBe(false)
    expect(navigation.settingsToggleTo.value).toBe('/settings')
    await router.push('/stats?window=7d')
    await router.push('/settings')
    expect(navigation.settingsToggleTo.value).toBe('/stats?window=7d')
  })
  it('does not replace the workspace return address with a full editor opened from settings', async () => {
    const { router, navigation } = await setup('/conversations?q=complete')
    await router.push('/settings')
    await router.push('/sandboxes/1/console')
    await router.push('/agents')
    expect(navigation.settingsChrome.value).toBe(true)
    expect(navigation.settingsToggleTo.value).toBe('/conversations?q=complete')
  })
  it('retains the workspace return address when its navigation is blocked', async () => {
    const { router, navigation } = await setup('/conversations?q=complete')
    await router.push('/settings')
    const stop = router.beforeEach((to) => to.path === '/conversations' ? false : undefined)
    navigation.requestMode(new MouseEvent('click'), navigation.settingsToggleTo.value, 'workspace')
    await router.push(navigation.settingsToggleTo.value)
    expect(router.currentRoute.value.path).toBe('/settings')
    expect(navigation.settingsChrome.value).toBe(true)
    expect(navigation.settingsToggleTo.value).toBe('/conversations?q=complete')
    stop()
    navigation.requestMode(new MouseEvent('click'), navigation.settingsToggleTo.value, 'workspace')
    await router.push(navigation.settingsToggleTo.value)
    expect(router.currentRoute.value.fullPath).toBe('/conversations?q=complete')
    expect(navigation.settingsChrome.value).toBe(false)
  })
  it('keeps /stats in workspace mode on a direct visit, a later jump, and an account switch', async () => {
    const { router, navigation } = await setup('/stats')
    expect(navigation.settingsChrome.value).toBe(false)
    await router.push('/settings')
    expect(navigation.settingsChrome.value).toBe(true)
    await router.push('/stats?window=7d')
    expect(navigation.settingsChrome.value).toBe(false)
    navigation.requestMode(new MouseEvent('click'), '/settings', 'settings')
    await router.push('/settings/audit')
    expect(navigation.settingsChrome.value).toBe(true)
    navigation.requestMode(new MouseEvent('click'), '/stats', 'workspace')
    await router.push('/stats')
    expect(navigation.settingsChrome.value).toBe(false)
    useAuth().setUser({ username: 'stats-user', expiresAt: '2099-01-01T00:00:00Z' })
    await nextTick()
    expect(navigation.settingsChrome.value).toBe(false)
  })
  it('resets navigation context when accounts change', async () => {
    const { router, navigation } = await setup()
    await router.push('/conversations')
    useAuth().setUser({ username: 'another-user', expiresAt: '2099-01-01T00:00:00Z' })
    await nextTick()
    expect(navigation.settingsChrome.value).toBe(false)
  })
  it('clears the remembered workspace address when accounts change in settings', async () => {
    const { router, navigation } = await setup('/conversations?q=complete')
    await router.push('/settings')
    expect(navigation.settingsToggleTo.value).toBe('/conversations?q=complete')
    useAuth().setUser({ username: 'another-user', expiresAt: '2099-01-01T00:00:00Z' })
    await nextTick()
    expect(navigation.settingsChrome.value).toBe(true)
    expect(navigation.settingsToggleTo.value).toBe('/dashboard')
  })
})
