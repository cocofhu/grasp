// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import { expect, it, vi } from 'vitest'
import { useReferenceSearch, type ScopedReferenceSearch } from '@plugins/conversation/web/contracts/useReferenceSearch'
import { GRANTABLE_TOOLS } from '@plugins/agent/web/contracts/agentCapabilities'
import { featurePlugins } from './registry.generated'

it('only requests lanes supplied by the selected reference parts', async () => {
  vi.useFakeTimers()
  const requests: string[] = []
  const search: ScopedReferenceSearch = async (_id, params) => {
    requests.push(params.lane)
    return { lane: params.lane, items: [] }
  }
  const view = mount(defineComponent({
    setup() {
      const picker = useReferenceSearch(ref({ sessionId: 'profile' }), search)
      picker.search('report', 'all', 'open')
      return () => null
    },
  }))
  try {
    await vi.runAllTimersAsync()
    const lanes = new Set(featurePlugins.reference?.sources.map(s => s.lane))
    expect(requests.sort()).toEqual([...lanes].sort())
    expect((GRANTABLE_TOOLS as readonly string[]).includes('read_reference')).toBe(!!featurePlugins.reference)
    expect(GRANTABLE_TOOLS).toContain('get_history')
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})
