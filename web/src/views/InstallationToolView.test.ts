// @vitest-environment happy-dom
import { defineComponent, h } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import nav from '@/locales/zh-CN/nav.json'
const mocks = vi.hoisted(() => {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const { ref } = require('vue') as typeof import('vue')
  return { installation: ref<any>({ name: 'Studio' }) }
})
vi.mock('@/lib/composables/useInstallationContext', () => ({ useInstallationContext: () => ({ installation: mocks.installation }) }))
import InstallationToolView from './InstallationToolView.vue'
const panel = (name: string) => defineComponent({ name, props: ['installation'], setup(props) {
  return () => h('div', { 'data-panel': name, 'data-installation-name': props.installation?.name })
} })
async function setup(path: string) {
  const specs = [['/settings/credentials', 'credentials'], ['/settings/audit', 'audit']] as const
  const router = createRouter({ history: createMemoryHistory(), routes: specs.map(([route, tool]) => ({ path: route, component: InstallationToolView, meta: { installationTool: tool, installationTitle: `nav.${tool}` } })) })
  await router.push(path)
  const stubs: Record<string, any> = { InstallationPage: { template: '<section class="h-full min-h-0 flex flex-col"><slot name="actions"/><slot/></section>' } }
  for (const name of ['InstallationCredentialsPanel', 'InstallationAuditPanel']) stubs[name] = panel(name)
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': nav } })
  const wrapper = mount({ render: () => h(RouterView) }, { global: { plugins: [router, i18n], directives: { 'hover-ink': {} }, stubs } })
  await flushPromises()
  return { wrapper, router }
}
beforeEach(() => { mocks.installation.value = { name: 'Studio' } })
describe('every installation tool page', () => {
  it.each([
    ['/settings/credentials', 'InstallationCredentialsPanel'],
    ['/settings/audit', 'InstallationAuditPanel'],
  ])('%s mounts only %s without installation props', async (path, component) => {
    const { wrapper } = await setup(path)
    expect(wrapper.findAll('[data-panel]').map((node) => node.attributes('data-panel'))).toEqual([component])
    expect(wrapper.get(`[data-panel="${component}"]`).attributes('data-installation-name')).toBeUndefined()
    expect(wrapper.get('[data-testid^="installation-tool-"]').classes()).toEqual(expect.arrayContaining(['min-h-0', 'flex-1']))
    wrapper.unmount()
  })
  it('renders nothing until the installation is loaded', async () => {
    mocks.installation.value = null
    const { wrapper } = await setup('/settings/credentials')
    expect(wrapper.find('[data-testid^="installation-tool-"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
