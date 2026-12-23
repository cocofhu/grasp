// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, onUnmounted } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import ConversationWorkspace from '../../components/chat/ConversationWorkspace.vue'
import { artifactPanel } from './conversationPanelRegistry'
import pages from '@/locales/zh-CN/pages.json'

describe('conversation panel registrations', () => {
  it('disposes the shared stage and shell subscriptions on unmount only', async () => {
    const disconnect = vi.fn()
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect = disconnect
    })
    const stageUnmounted = vi.fn()
    const Stage = defineComponent({
      setup() {
        onUnmounted(stageUnmounted)
        return () => h('input', { 'data-testid': 'registry-stage' })
      },
    })
    localStorage.removeItem('grasp.conversation.panelWidth')
    const wrapper = mount(ConversationWorkspace, {
      props: { scopeKey: 'registry-contract', splitModes: true },
      slots: { panel: () => h(Stage) },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })] },
    })
    try {
      const stage = wrapper.get('[data-testid="registry-stage"]').element
      await wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
      const artifacts = wrapper.find('[data-testid="conversation-panel-toggle"]')
      expect(artifacts.exists()).toBe(!!artifactPanel)
      if (artifactPanel) {
        await artifacts.trigger('click')
        await artifacts.trigger('click')
      } else {
        await wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
      }
      await flushPromises()
      expect(wrapper.get('[data-testid="registry-stage"]').element).toBe(stage)
      expect(stageUnmounted).not.toHaveBeenCalled()
      expect(disconnect).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }

    expect(stageUnmounted).toHaveBeenCalledOnce()
    expect(disconnect).toHaveBeenCalledOnce()
  })
})
