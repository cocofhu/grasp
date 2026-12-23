// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import { getFeatures } from '@/plugins/api/features'
import Picker from './ReferencePicker.vue'
import type { ScopedReferenceSearch } from '@plugins/conversation/web/contracts/useReferenceSearch'

it.runIf(getFeatures().reference?.sources.some(source => source.lane === 'conversation'))('does not offer the previous query’s next page after page one failed', async () => {
  vi.useFakeTimers()
  const calls: string[] = []
  const search = async (_id: string, params: Parameters<ScopedReferenceSearch>[1]) => {
    if (params.lane !== 'conversation') return { lane: params.lane, items: [] }
    calls.push(params.q + '/' + params.page)
    if (params.q === 'new' && params.page === 1) throw new Error('temporary network failure')
    const items = Array.from({ length: 20 }, (_, n) => ({
      kind: 'conversation', title: params.q + n, target: params.q + n, status: 'running',
    }))
    return { lane: params.lane, items, nextPage: params.q === 'old' ? 2 : undefined }
  }
  const view = mount(Picker, {
    props: { scope: { sessionId: 'demo' }, query: 'old', initialTab: 'conversation', scopedSearch: search as ScopedReferenceSearch, taken: [], full: false },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })], stubs: { teleport: true } },
  })
  try {
    await vi.advanceTimersByTimeAsync(500)
    expect(calls).toEqual(['old/1'])
    expect(view.find('.ref-picker__opt--action').exists()).toBe(true)
    await view.setProps({ query: 'new' })
    await vi.advanceTimersByTimeAsync(500)
    expect(calls).toEqual(['old/1','new/1'])
    const more = view.find('.ref-picker__opt--action')
    if (more.exists()) await more.trigger('click')
    await vi.advanceTimersByTimeAsync(500)
    expect(calls).toEqual(['old/1','new/1'])
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})
