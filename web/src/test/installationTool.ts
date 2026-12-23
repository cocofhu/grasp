import { defineComponent, h, type Component, type Ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it } from 'vitest'
import nav from '@/locales/zh-CN/nav.json'

function panel(name: string) {
  return defineComponent({
    name,
    props: ['installation'],
    setup(props) {
      return () => h('div', { 'data-panel': name, 'data-installation-name': props.installation?.name })
    },
  })
}

export function testInstallationTool(
  path: string,
  component: Component,
  expectedPanel: string,
  installation: Ref<{ name: string } | null>,
) {
  async function setup() {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path, component }] })
    await router.push(path)
    const stubs = {
      InstallationPage: { template: '<section class="h-full min-h-0 flex flex-col"><slot name="actions"/><slot/></section>' },
      InstallationCredentialsPanel: panel('InstallationCredentialsPanel'),
      InstallationAuditPanel: panel('InstallationAuditPanel'),
    }
    const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': nav } })
    const wrapper = mount({ render: () => h(RouterView) }, {
      global: { plugins: [router, i18n], directives: { 'hover-ink': {} }, stubs },
    })
    await flushPromises()
    return wrapper
  }

  describe(path, () => {
    beforeEach(() => { installation.value = { name: 'Studio' } })
    it(`mounts only ${expectedPanel} without installation props`, async () => {
      const wrapper = await setup()
      expect(wrapper.findAll('[data-panel]').map((node) => node.attributes('data-panel'))).toEqual([expectedPanel])
      expect(wrapper.get(`[data-panel="${expectedPanel}"]`).attributes('data-installation-name')).toBeUndefined()
      expect(wrapper.get('[data-testid^="installation-tool-"]').classes()).toEqual(expect.arrayContaining(['min-h-0', 'flex-1']))
      wrapper.unmount()
    })
    it('renders nothing until the installation is loaded', async () => {
      installation.value = null
      const wrapper = await setup()
      expect(wrapper.find('[data-testid^="installation-tool-"]').exists()).toBe(false)
      wrapper.unmount()
    })
  })
}
