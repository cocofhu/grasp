// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { loadLocaleMessages } from './api/shared/loadLocaleMessages'
import { expect, it, vi } from 'vitest'
import type { ScopedReferenceSearch } from './api/reference'
import { GRANTABLE_TOOLS } from '@plugins/agent/web/contracts/agentCapabilities'
import { featurePlugins } from './registry.generated'

it('only requests lanes supplied by the selected reference parts', async () => {
  vi.useFakeTimers()
  const requests: string[] = []
  const search: ScopedReferenceSearch = async (_id, params) => {
    requests.push(params.lane)
    return { lane: params.lane, items: [] }
  }
  const feature = featurePlugins.reference
  const view = feature && mount(feature.picker, {
    props: { scope: { sessionId: 'profile' }, query: 'report', scopedSearch: search, taken: [], full: false },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })],
      stubs: { teleport: true },
    },
  })
  try {
    await vi.advanceTimersByTimeAsync(500)
    const lanes = new Set(featurePlugins.reference?.sources.map(s => s.lane))
    expect(requests.sort()).toEqual([...lanes].sort())
    expect((GRANTABLE_TOOLS as readonly string[]).includes('read_reference')).toBe(!!featurePlugins.reference)
    expect(GRANTABLE_TOOLS).toContain('get_history')
  } finally {
    view?.unmount()
    vi.useRealTimers()
  }
})

it('announces only the reference sources available in this product', async () => {
  const feature = featurePlugins.reference
  if (!feature) return
  const messages = await loadLocaleMessages('en')
  const view = mount(feature.picker, {
    props: {
      scope: { sessionId: 'profile' }, query: '', taken: [], full: true,
      scopedSearch: async (_id: string, params: { lane: string }) => ({ lane: params.lane, items: [] }),
    },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: messages } })],
      stubs: { teleport: true },
    },
  })
  try {
    const label = view.get('[role="listbox"]').attributes('aria-label')
    const tabs = view.findAll('.ref-picker__tab').slice(1).map(tab => tab.get('span').text())
    expect(tabs).toHaveLength(feature.sources.length)
    expect(label).toBe(['Choose a reference', ...tabs].join(', '))
  } finally {
    view.unmount()
  }
})
