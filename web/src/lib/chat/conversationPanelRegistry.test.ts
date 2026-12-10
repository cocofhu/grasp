// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h, onUnmounted } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import ConversationWorkspace from '@/components/chat/ConversationWorkspace.vue'
import pages from '@/locales/zh-CN/pages.json'
import * as artifactUnread from './artifactUnread'

describe('conversation panel registrations', () => {
  it('disposes the shared stage and shell subscriptions on unmount only', async () => {
    const disconnect = vi.fn()
    vi.stubGlobal('ResizeObserver', class {
      observe() {}
      disconnect = disconnect
    })
    const unsubscribe = vi.fn()
    const subscription = vi.spyOn(artifactUnread, 'onRunArtifactEdit').mockReturnValue(unsubscribe)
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
      const artifacts = wrapper.get('[data-testid="conversation-panel-toggle"]')
      await artifacts.trigger('click')
      await artifacts.trigger('click')
      await flushPromises()
      expect(subscription).toHaveBeenCalledOnce()
      expect(wrapper.get('[data-testid="registry-stage"]').element).toBe(stage)
      expect(stageUnmounted).not.toHaveBeenCalled()
      expect(unsubscribe).not.toHaveBeenCalled()
      expect(disconnect).not.toHaveBeenCalled()
    } finally {
      wrapper.unmount()
      subscription.mockRestore()
      vi.unstubAllGlobals()
    }

    expect(stageUnmounted).toHaveBeenCalledOnce()
    expect(unsubscribe).toHaveBeenCalledOnce()
    expect(disconnect).toHaveBeenCalledOnce()
  })
})
