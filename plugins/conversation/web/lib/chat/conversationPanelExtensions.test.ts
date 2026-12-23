// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { featureHttp } from '@/plugins/api/http'
import type { ConversationPanelProps } from '@/plugins/api/web'
import ReviewShell from '../../components/conversation/ReviewShell.vue'

const visits = vi.hoisted(() => [] as ConversationPanelProps[])
vi.mock('@/plugins/api/features', async () => {
  const { createFeatureRegistry } = await import('@/plugins/api/registry')
  const { defineComponent, h } = await import('vue')
  const registry = createFeatureRegistry()
  registry.add('conversation', { provides: ['conversation.panel'] })
  for (const [id, order] of [['later', 50], ['before', 20]] as const) {
    registry.add(id, { panels: [{
      id, order, titleKey: id, target: 'conversation.panel',
      component: defineComponent({
        props: ['sessionId', 'signal', 'request'],
        setup(props) {
          visits.push({ sessionId: props.sessionId, signal: props.signal, request: props.request })
          return () => h('div', { 'data-testid': 'plugin-view' }, id + '-' + props.sessionId)
        },
      }),
    }] })
  }
  const features = registry.features()
  return { getFeatures: () => features }
})

afterEach(() => vi.restoreAllMocks())

describe('conversation panel extensions', () => {
  it('orders contributions around resources and cancels each inactive session', async () => {
    const wrapper = mount(ReviewShell, {
      props: { sessionId: 's1', scopeKey: 'first', splitDrawer: true },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })] },
      slots: { stage: '<input data-testid="stage" />' },
    })
    const initialStage = wrapper.get('[data-testid="stage"]').element
    const controls = wrapper.findAll('button[data-testid]').map(b => b.attributes('data-testid'))
    expect(controls).toEqual(['conversation-panel-before', 'conversation-resource-toggle', 'conversation-panel-later'])
    expect(visits).toEqual([])
    await wrapper.get('[data-testid="conversation-panel-before"]').trigger('click')
    expect(wrapper.get('[data-testid="plugin-view"]').text()).toBe('before-s1')
    expect(visits[0].signal.aborted).toBe(false)
    const request = vi.spyOn(featureHttp, 'request').mockResolvedValue({})
    await visits[0].request('/conversations/s1', { method: 'GET' })
    expect(request).toHaveBeenCalledWith('/conversations/s1', { method: 'GET', signal: visits[0].signal })
    await wrapper.get('[data-testid="conversation-panel-later"]').trigger('click')
    expect(visits[0].signal.aborted).toBe(true)
    await wrapper.setProps({ sessionId: 's2' })
    expect(visits[1].signal.aborted).toBe(true)
    expect(wrapper.get('[data-testid="plugin-view"]').text()).toBe('later-s2')
    await wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
    expect(visits[2].signal.aborted).toBe(true)
    expect(wrapper.get('[data-testid="stage"]').element).toBe(initialStage)
    await wrapper.get('[data-testid="conversation-panel-later"]').trigger('click')
    await wrapper.get('[data-testid="conversation-panel-later"]').trigger('click')
    expect(visits[3].signal.aborted).toBe(true)
    await wrapper.get('[data-testid="conversation-panel-before"]').trigger('click')
    wrapper.unmount()
    expect(visits[4].signal.aborted).toBe(true)
  })
})
