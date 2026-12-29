// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { expect, it, vi } from 'vitest'
import { getFeatures } from '@/plugins/api/features'
import Picker from './ReferencePicker.vue'
import type { ScopedReferenceSearch } from '@/plugins/api/reference'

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
    expect(view.find('[data-ref-action="load:conversation"]').exists()).toBe(false)
    await view.get('[data-ref-action="retry:conversation"]').trigger('click')
    await vi.advanceTimersByTimeAsync(500)
    expect(calls).toEqual(['old/1', 'new/1', 'new/1'])
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})

const hasGitHub = getFeatures().reference?.sources.some(source => source.tab === 'issue')

function mountIssues(search: ScopedReferenceSearch) {
  return mount(Picker, {
    props: { scope: { sessionId: 'demo' }, query: 'term', initialTab: 'issue', scopedSearch: search, taken: [], full: false },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })], stubs: { teleport: true } },
  })
}

it.runIf(hasGitHub).each(['error', 'incomplete', 'success'])('only caches a complete page after %s', async (mode) => {
  vi.useFakeTimers()
  let attempts = 0
  const search = async (_id: string, params: Parameters<ScopedReferenceSearch>[1]) => {
    const empty = { lane: params.lane, items: [] }
    if (params.lane !== 'github' || params.q !== 'term') return empty
    attempts++
    if (attempts === 1 && mode === 'error') return { ...empty, error: { reason: 'upstream', code: 'github_failed', message: 'temporarily unavailable' } }
    if (attempts === 1 && mode === 'incomplete') return { ...empty, incomplete: true }
    return { ...empty, items: [{ kind: 'github_issue', target: 'org/repo#5', title: 'available' }] }
  }
  const view = mountIssues(search as ScopedReferenceSearch)
  try {
    await vi.advanceTimersByTimeAsync(500)
    expect(attempts).toBe(1)
    if (mode === 'incomplete') {
      expect(view.text()).toContain('reference.incomplete')
      expect(view.text()).not.toContain('reference.noMatch')
    }
    await view.setProps({ query: 'other' })
    await vi.advanceTimersByTimeAsync(500)
    await view.setProps({ query: 'term' })
    await vi.advanceTimersByTimeAsync(500)
    expect(attempts).toBe(mode === 'success' ? 1 : 2)
    expect(view.text()).toContain('available')
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})

it.runIf(hasGitHub)('waits for retryAfterMs and replaces the partial page on retry', async () => {
  vi.useFakeTimers()
  let attempts = 0
  const search = async (_id: string, params: Parameters<ScopedReferenceSearch>[1]) => {
    if (params.lane !== 'github') return { lane: params.lane, items: [] }
    attempts++
    return {
      lane: params.lane,
      items: [{ kind: 'github_issue', target: 'org/repo#5', title: 'result' }],
      error: attempts > 1 ? undefined : { reason: 'rate_limited', code: 'github_rate_limited', message: 'wait', retryAfterMs: 1000 },
    }
  }
  const view = mountIssues(search as ScopedReferenceSearch)
  try {
    await vi.advanceTimersByTimeAsync(500)
    expect(view.text()).toContain('result')
    const retry = '[data-ref-action="retry:issue"]'
    expect(view.find(retry).exists()).toBe(false)
    await vi.advanceTimersByTimeAsync(1000)
    await view.get(retry).trigger('click')
    await vi.advanceTimersByTimeAsync(100)
    expect(attempts).toBe(2)
    expect(view.findAll('[data-testid="conversation-reference-option-org/repo#5"]')).toHaveLength(1)
    expect(view.find(retry).exists()).toBe(false)
  } finally {
    view.unmount()
    vi.useRealTimers()
  }
})

it.runIf(getFeatures().reference?.sources.some(source => source.lane === 'conversation'))('clears project mentions when switching projects with identical repositories', async () => {
  vi.useFakeTimers()
  const client = getFeatures().reference!.client
  const calls: string[] = []
  const search = vi.spyOn(client, 'launch').mockImplementation(async ({ lane, projectId }) => {
    if (lane !== 'conversation') return { lane, items: [] }
    calls.push(projectId ?? '')
    return { lane, items: [{ kind: 'conversation', target: projectId, title: 'Design ' + projectId, status: 'running' }] }
  })
  const scope = { agent: 'coder', repositories: ['web'], projectId: 'shop' }
  const view = mount(Picker, {
    props: { scope, query: 'Design', initialTab: 'conversation', taken: [], full: false },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })], stubs: { teleport: true } },
  })
  try {
    await vi.advanceTimersByTimeAsync(500)
    expect(view.text()).toContain('Design shop')
    await view.setProps({ scope: { ...scope, projectId: 'notes' } })
    expect(view.text()).not.toContain('Design shop')
    await vi.advanceTimersByTimeAsync(500)
    expect(view.text()).toContain('Design notes')
    expect(calls).toEqual(['shop', 'notes'])
  } finally {
    view.unmount()
    search.mockRestore()
    vi.useRealTimers()
  }
})
