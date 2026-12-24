// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const search = vi.hoisted(() => vi.fn())
vi.mock('@plugins/reference/web/contracts/client', () => ({ client: { session: search } }))

import ReferencePickerHost from './ReferencePickerHost.vue'
import errors from 'virtual:grasp/error-messages/zh-CN'
import pages from '@/locales/zh-CN/pages.json'
import { i18n } from '@/plugins/api/shared/i18n'
import { referenceSource, visibleReferenceSources } from '../../contracts/referenceSources'
import { withoutReference } from '@/test/plugins'

// Plugin page keys are added to the host JSON by Vite.
const labels = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } }).global
function referenceLabel(name: string) {
  const key = `pages.conversation.reference.${name}`
  expect(labels.te(key)).toBe(true)
  return labels.t(key)
}

const sessions = (n: number, more = false) => ({
  lane: 'conversation',
  items: Array.from({ length: n }, (_, i) => ({ kind: 'conversation', target: `s${i}`, title: `会话 ${i}`, status: 'running', lastActiveAt: '2026-10-30T10:00:00Z' })),
  nextPage: more ? 2 : undefined,
})
const gh = (items: object[], extra: object = {}) => ({ lane: 'github', items, ...extra })
const issue = (n: number, kind = 'github_issue', state = 'open') => ({ kind, target: `acme/web#${n}`, title: `T${n}`, state, url: `https://github.com/acme/web/issues/${n}`, comments: 2, repo: 'acme/web', number: n })

function respond(map: Record<string, (params: any) => object>) {
  search.mockImplementation(async (_id: string, params: any) => {
    const fn = map[params.lane]
    if (!fn && (params.lane === 'discussion' || params.lane === 'artifact')) return { lane: params.lane, items: [] }
    if (!fn) throw new Error('boom')
    return fn(params)
  })
}

function mountPicker(props: Partial<{ query: string; taken: string[]; full: boolean; initialTab: any }> = {}) {
  return mount(ReferencePickerHost, {
    props: { scope: { sessionId: 'me' }, query: '', taken: [], full: false, ...props },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
      stubs: { Icon: true },
    },
  })
}

const badge = (w: ReturnType<typeof mountPicker>, key: string) => w.find(`[data-testid="conversation-reference-tab-${key}"] .ref-picker__count`)
const github = !!referenceSource('github_issue')
const hasArtifact = !!referenceSource('artifact')
const COUNTED = github ? ['conversation', 'issue', 'pr'] : ['conversation']
const expectedCounts = (conversation: string, issue: string, pr: string) => github ? [conversation, issue, pr] : [conversation]
const counts = (w: ReturnType<typeof mountPicker>) => COUNTED.map((key) => badge(w, key).text())
const states = (w: ReturnType<typeof mountPicker>) => COUNTED.map((key) => badge(w, key).attributes('data-state'))

async function settle() {
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
}

beforeEach(() => {
  vi.useFakeTimers()
  search.mockReset()
  Element.prototype.scrollIntoView = vi.fn()
})
afterEach(() => vi.useRealTimers())

describe('ReferencePickerHost', () => {
  it.skipIf(withoutReference)('groups both lanes in "all", caps each section and hides taken targets', async () => {
    respond({ conversation: () => sessions(7), github: () => gh([issue(1), issue(2, 'github_pr', 'merged')]) })
    const w = mountPicker({ taken: ['s0'] })
    await settle()
    const text = w.text()
    expect(text).toContain('会话 1')
    expect(text).not.toContain('会话 0')
    expect(w.findAll('[role="option"]').length).toBe(github ? 8 : 6)
    if (!github) {
      expect(text).not.toContain('#2 T2')
      expect(search.mock.calls.some(([, p]) => p.lane === 'github')).toBe(false)
      return
    }
    expect(text).toContain('#2 T2')
    expect(search).toHaveBeenCalledWith('me', expect.objectContaining({ lane: 'github', state: 'open', page: 1 }), expect.anything())
  })

  it.skipIf(withoutReference)('has no default highlight; arrows move it and Enter picks', async () => {
    respond({ conversation: () => sessions(2), github: () => gh([]) })
    const w = mountPicker()
    await settle()
    const vm = w.vm as unknown as { move: (d: number) => void; confirm: () => boolean; cycleTab: (d: number) => void }
    expect(vm.confirm()).toBe(false)
    vm.move(-1)
    vm.move(1)
    await w.vm.$nextTick()
    expect(w.find('[aria-selected="true"]').text()).toContain('会话 0')
    expect(vm.confirm()).toBe(true)
    expect(w.emitted('pick')![0]![0]).toMatchObject({ kind: 'conversation', target: 's0', title: '会话 0' })
  })

  it.skipIf(withoutReference)('switches tabs, lists only the tab lane and pages with load more', async () => {
    respond({ conversation: (p) => sessions(2, p.page === 1), github: () => gh([issue(1)]) })
    const w = mountPicker({ initialTab: 'conversation' })
    await settle()
    expect(w.find('[data-testid="conversation-reference-option-acme/web#1"]').exists()).toBe(false)
    await w.findAll('[role="option"]').at(-1)!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'conversation', page: 2 }), expect.anything())
    expect(w.findAll('[role="option"]').length).toBe(4)
    ;(w.vm as any).cycleTab(1)
    await settle()
    if (github) {
      expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'github', kind: 'github_issue' }), expect.anything())
    } else {
      const next = hasArtifact ? 'artifact' : 'all'
      expect(w.get(`[data-testid="conversation-reference-tab-${next}"]`).classes()).toContain('ref-picker__tab--on')
    }
  })

  it.skipIf(withoutReference)('jumps from "more" to the tab and filters by state', async () => {
    respond({ conversation: () => sessions(6), github: () => gh([issue(3)], { total: 9, nextPage: 2, counts: { issue: 4, pr: 9 } }) })
    const w = mountPicker()
    await settle()
    const more = w.findAll('[role="option"]').find((o) => o.text().includes('查看更多'))!
    await more.trigger('click')
    await settle()
    expect(w.find('[data-testid="conversation-reference-tab-conversation"]').classes()).toContain('ref-picker__tab--on')
    if (!github) {
      expect(w.find('[data-testid="conversation-reference-tab-pr"]').exists()).toBe(false)
      expect(w.find('[role="radio"]').exists()).toBe(false)
      return
    }
    await w.find('[data-testid="conversation-reference-tab-pr"]').trigger('click')
    await settle()
    expect(w.find('[data-testid="conversation-reference-tab-pr"]').text()).toContain('9')
    await w.findAll('[role="radio"]')[1]!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ kind: 'github_pr', state: 'all' }), expect.anything())
  })

  it.skipIf(withoutReference)('shows the real GitHub counts on every tab, whatever tab asked', async () => {
    respond({
      conversation: () => sessions(1),
      github: (p) => gh([issue(1), issue(2, 'github_pr')], { counts: p.state === 'all' ? { issue: 16, pr: 15 } : { issue: 6, pr: 5 } }),
    })
    const w = mountPicker({ taken: ['acme/web#1'] })
    await settle()
    if (!github) {
      for (const key of ['issue', 'pr', 'discussion']) expect(badge(w, key).exists()).toBe(false)
      expect(badge(w, 'conversation').text()).toBe('1')
      return
    }
    for (const key of ['issue', 'pr', 'all', 'conversation', 'issue']) {
      await w.find(`[data-testid="conversation-reference-tab-${key}"]`).trigger('click')
      await settle()
      expect([badge(w, 'issue').text(), badge(w, 'pr').text()]).toEqual(['6', '5'])
    }
    await w.findAll('[role="radio"]')[1]!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'github', q: '', kind: 'github_issue', state: 'all' }), expect.anything())
    expect([badge(w, 'issue').text(), badge(w, 'pr').text()]).toEqual(['16', '15'])
  })

  it.skipIf(withoutReference)('shows Discussion and artifact counts, filters Discussion state and picks artifacts', async () => {
    const artifact = { kind: 'artifact', target: 'art-report', title: 'report.md', source: 'Release review', fileKind: 'markdown' }
    const discussion = { ...issue(10, 'github_discussion'), url: 'https://github.com/acme/web/discussions/10' }
    respond({
      conversation: () => sessions(0),
      github: () => gh([]),
      discussion: (p) => ({ lane: 'discussion', items: p.state === 'all' ? [discussion] : [], total: p.state === 'all' ? 1 : 0 }),
      artifact: () => ({ lane: 'artifact', items: [artifact], total: 1 }),
    })
    const w = mountPicker()
    await settle()
    expect(badge(w, 'discussion').exists()).toBe(github)
    expect(badge(w, 'artifact').exists()).toBe(hasArtifact)
    if (github) {
      expect(badge(w, 'discussion').text()).toBe('0')
      await w.get('[data-testid="conversation-reference-tab-discussion"]').trigger('click')
      await w.findAll('[role="radio"]')[1]!.trigger('click')
      await settle()
      await w.get('[data-testid="conversation-reference-option-acme/web#10"]').trigger('click')
      expect(w.emitted('pick')?.[0]?.[0]).toMatchObject({ kind: 'github_discussion', url: discussion.url })
    }
    if (!hasArtifact) return
    expect(badge(w, 'artifact').text()).toBe('1')
    await w.get('[data-testid="conversation-reference-tab-artifact"]').trigger('click')
    expect(w.find('[role="radiogroup"]').exists()).toBe(false)
    const option = w.get('[data-testid="conversation-reference-option-art-report"]')
    expect(option.text()).toContain('Release review')
    await option.trigger('click')
    expect(w.emitted('pick')?.at(-1)?.[0]).toMatchObject({ kind: 'artifact', target: 'art-report' })
  })

  it.skipIf(withoutReference)('keeps the highlighted compact result when the same scope is rendered again', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(320)
    try {
      respond({ conversation: () => sessions(1), github: () => gh([]) })
      const w = mountPicker({ initialTab: 'conversation' })
      await settle()
      expect(w.get('.ref-picker__meta').text()).toContain('1 个结果')
      w.vm.move(1)
      await w.setProps({ scope: { sessionId: 'me' } })
      expect(w.get('[aria-selected="true"]').text()).toContain('会话 0')
      await w.setProps({ query: 'new' })
      expect(w.find('[aria-selected="true"]').exists()).toBe(false)
      w.unmount()
    } finally {
      width.mockRestore()
    }
  })

  it.skipIf(withoutReference)('keeps a count slot on every tab but "all"', async () => {
    respond({ conversation: () => sessions(3), github: () => gh([], { counts: { issue: 4, pr: 2 } }) })
    const w = mountPicker()
    await settle()
    for (const key of ['all', ...visibleReferenceSources().map(source => source.tab), 'all']) {
      await w.find(`[data-testid="conversation-reference-tab-${key}"]`).trigger('click')
      await settle()
      expect(badge(w, 'all').exists()).toBe(false)
      if (key !== 'all') expect(badge(w, key).exists()).toBe(true)
      expect(counts(w)).toEqual(expectedCounts('3', '4', '2'))
    }
  })

  it.skipIf(withoutReference)('on the sessions tab asks GitHub like "all" does, counts it and lists no GitHub rows', async () => {
    respond({ conversation: () => sessions(2), github: () => gh([issue(1), issue(2, 'github_pr')], { counts: { issue: 6, pr: 5 } }) })
    const w = mountPicker({ initialTab: 'conversation' })
    await settle()
    const ghCall = search.mock.calls.find((c) => c[1].lane === 'github')
    if (github) {
      expect(ghCall?.[1]).toMatchObject({ q: '', state: 'open' })
      expect(ghCall?.[1].kind).toBeUndefined()
    } else expect(ghCall).toBeUndefined()
    expect(counts(w)).toEqual(expectedCounts('2', '6', '5'))
    expect(w.text()).not.toContain('#1 T1')
    expect(w.text()).not.toContain('#2 T2')
    const calls = search.mock.calls.length
    await w.find('[data-testid="conversation-reference-tab-all"]').trigger('click')
    await settle()
    expect(search.mock.calls.length).toBe(calls)
  })

  it.skipIf(withoutReference)('on the Issue tab asks for sessions, counts them and lists no session rows', async () => {
    respond({ conversation: () => sessions(3, true), github: () => gh([issue(1)], { counts: { issue: 1, pr: 0 } }) })
    const w = mountPicker({ initialTab: github ? 'issue' : 'artifact' })
    await settle()
    expect(search.mock.calls.some((c) => c[1].lane === 'conversation')).toBe(true)
    expect(counts(w)).toEqual(expectedCounts('3+', '1', '0'))
    expect(w.find('[data-testid="conversation-reference-option-s0"]').exists()).toBe(false)
    expect(w.text().includes('#1 T1')).toBe(github)
  })

  it.skipIf(withoutReference)('spins until the first counts land, then keeps the old numbers while refreshing', async () => {
    const held: (() => void)[] = []
    const release = () => held.splice(0).forEach((r) => r())
    search.mockImplementation(async (_id: string, p: any) => {
      if (p.lane !== 'conversation' && p.lane !== 'github') return { lane: p.lane, items: [] }
      await new Promise<void>((r) => held.push(r))
      return p.lane === 'conversation' ? sessions(2) : gh([], { counts: { issue: 7, pr: 8 } })
    })
    const w = mountPicker()
    await vi.advanceTimersByTimeAsync(300)
    expect(states(w)).toEqual(COUNTED.map(() => 'loading'))
    expect(badge(w, 'conversation').attributes('aria-label')).toBe(referenceLabel('countLoading'))
    release()
    await flushPromises()
    expect(states(w)).toEqual(COUNTED.map(() => 'value'))
    expect(counts(w)).toEqual(expectedCounts('2', '7', '8'))

    await w.setProps({ query: 'next' })
    await vi.advanceTimersByTimeAsync(300)
    expect(held.length).toBe(github ? 2 : 1)
    expect(states(w)).toEqual(COUNTED.map(() => 'value'))
    expect(counts(w)).toEqual(expectedCounts('2', '7', '8'))
    release()
    await flushPromises()
  })

  it.skipIf(withoutReference)('shows a dash when a count cannot be known', async () => {
    respond({ conversation: () => sessions(1), github: () => gh([], { error: { code: 'github_rate_limited', message: 'GitHub search is rate limited for 3s', params: { seconds: 3 }, reason: 'rate_limited' } }) })
    const w = mountPicker()
    await settle()
    if (!github) {
      respond({ conversation: () => { throw new Error('Unavailable') } })
      await w.setProps({ query: 'unavailable' })
      await settle()
      expect(counts(w)).toEqual(['—'])
      expect(badge(w, 'conversation').attributes('aria-label')).toBe(referenceLabel('countUnavailable'))
      return
    }
    expect(states(w)).toEqual(['value', 'na', 'na'])
    expect(counts(w)).toEqual(['1', '—', '—'])
    expect(badge(w, 'issue').attributes('aria-label')).toBe(referenceLabel('countUnavailable'))

    respond({ conversation: () => sessions(1), github: () => gh([issue(1)], { nextPage: 2 }) })
    await w.setProps({ query: 'no-counts' })
    await settle()
    expect(states(w)).toEqual(['value', 'na', 'na'])

    respond({ conversation: () => sessions(1), github: () => gh([issue(5)], { counts: { issue: 1, pr: 0 } }) })
    await w.setProps({ query: '#5' })
    await settle()
    expect(states(w)).toEqual(['na', 'value', 'value'])
  })

  it.skipIf(withoutReference)('caps counts at 99+', async () => {
    let n = 99
    respond({ conversation: () => sessions(github ? 1 : Math.min(n, 100)), github: () => gh([], { counts: { issue: n, pr: n } }) })
    const w = mountPicker()
    await settle()
    expect(counts(w)).toEqual(github ? ['1', '99', '99'] : ['99'])
    for (const [q, next] of [['a', 100], ['b', 1234]] as const) {
      n = next
      await w.setProps({ query: q })
      await settle()
      expect(counts(w)).toEqual(github ? ['1', '99+', '99+'] : ['99+'])
    }
  })

  it.skipIf(withoutReference)('shows lane errors and hints without failing the other lane', async () => {
    i18n.global.setLocaleMessage('zh-CN', { ...i18n.global.getLocaleMessage('zh-CN'), ...errors })
    i18n.global.locale.value = 'zh-CN'
    respond({ conversation: () => sessions(0), github: () => gh([], { error: { code: 'github_rate_limited', message: 'GitHub search is rate limited for 3s', params: { seconds: 3 }, reason: 'rate_limited' } }) })
    const w = mountPicker()
    await settle()
    expect(w.text().includes('GitHub 搜索已限流，3s 后恢复')).toBe(github)
    respond({ conversation: () => sessions(0), github: () => gh([], { hint: 'query_too_short' }) })
    await w.setProps({ query: 'x' })
    await settle()
    expect(w.text().includes(referenceLabel('hint.query_too_short'))).toBe(github)
    respond({ github: () => gh([]) })
    await w.setProps({ query: 'xy' })
    await settle()
    expect(w.text()).toContain('boom')
  })

  it.skipIf(withoutReference)('reserves #n only for installed GitHub sources and says when full', async () => {
    respond({ conversation: () => sessions(1), github: () => gh([issue(5)]) })
    const w = mountPicker({ query: '#5' })
    await settle()
    expect(search.mock.calls.some((c) => c[1].lane === 'conversation')).toBe(!github)
    expect(search.mock.calls.some((c) => c[1].lane === 'github')).toBe(github)
    await w.setProps({ full: true })
    expect(w.text()).toContain('最多引用 5 个')
  })

  it.skipIf(!hasArtifact)('finds hash-prefixed filenames on the artifact tab', async () => {
    const file = { kind: 'artifact', target: 'art-daily', title: '#daily.md', fileKind: 'markdown' }
    respond({ conversation: () => sessions(0), artifact: () => ({ lane: 'artifact', items: [file] }), github: () => gh([]) })
    const w = mountPicker({ initialTab: 'artifact', query: '#daily' })
    await settle()
    expect(search).toHaveBeenCalledWith('me', expect.objectContaining({ lane: 'artifact', q: '#daily' }), expect.anything())
    expect(w.text()).toContain(file.title)
  })

  it.skipIf(withoutReference)('serves a repeated query from cache and drops stale replies', async () => {
    let resolveSlow: (v: object) => void = () => {}
    search.mockImplementation((_id: string, p: any) => {
      if (p.lane !== 'conversation') return Promise.resolve({ lane: p.lane, items: [] })
      if (p.q === 'slow') return new Promise((r) => (resolveSlow = r))
      return Promise.resolve(sessions(1))
    })
    const w = mountPicker({ query: 'slow' })
    await vi.advanceTimersByTimeAsync(130)
    await w.setProps({ query: 'fast' })
    await settle()
    resolveSlow(sessions(3))
    await flushPromises()
    expect(w.findAll('[role="option"]').length).toBe(1)
    const calls = search.mock.calls.length
    await w.setProps({ query: 'other' })
    await settle()
    await w.setProps({ query: 'fast' })
    await settle()
    expect(search.mock.calls.length).toBe(calls + new Set(visibleReferenceSources().map(source => source.lane)).size)
  })

  it.skipIf(withoutReference)('shows a skeleton only on the first load and keeps old rows while a new query loads', async () => {
    let release: () => void = () => {}
    respond({ conversation: () => sessions(2), github: () => gh([]) })
    const w = mountPicker({ initialTab: 'conversation' })
    await vi.advanceTimersByTimeAsync(0)
    expect(w.find('.ref-picker__skeleton').exists()).toBe(true)
    expect(w.text()).not.toContain('没有匹配')
    await settle()
    expect(w.find('.ref-picker__skeleton').exists()).toBe(false)

    search.mockImplementation((_id: string, p: any) => p.lane !== 'conversation' ? Promise.resolve({ lane: p.lane, items: [] }) : new Promise((r) => { release = () => r(sessions(0)) }))
    await w.setProps({ query: 'zz' })
    await vi.advanceTimersByTimeAsync(300)
    expect(w.find('.ref-picker__skeleton').exists()).toBe(false)
    expect(w.find('[data-testid="conversation-reference-option-s0"]').exists()).toBe(true)
    expect(w.find('.ref-picker__list--stale').exists()).toBe(true)
    release()
    await flushPromises()
    expect(w.find('[data-testid="conversation-reference-option-s0"]').exists()).toBe(false)
    expect(w.find('.ref-picker__list--stale').exists()).toBe(false)
    expect(w.text()).toContain(referenceLabel('noMatch'))
  })

  it.skipIf(withoutReference)('on a phone keeps the picker above the composer when innerHeight stops at the keyboard', async () => {
    respond({ conversation: () => sessions(2), github: () => gh([]) })
    const rect = (top: number, bottom: number) => ({ top, bottom, left: 0, right: 390, width: 390, height: bottom - top, x: 0, y: top, toJSON: () => ({}) }) as DOMRect
    // iOS Safari: the layout viewport for fixed boxes is 750px tall, innerHeight only the 400px above the keyboard.
    vi.stubGlobal('innerWidth', 390)
    vi.stubGlobal('innerHeight', 400)
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(390)
    const box = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      if (this.classList.contains('ref-picker-frame')) return rect(0, 750)
      if (this.classList.contains('ref-picker-anchor')) return rect(225, 225)
      return rect(0, 0)
    })
    try {
      const w = mount(ReferencePickerHost, {
        attachTo: document.body,
        props: { scope: { sessionId: 'me' }, query: '', taken: [], full: false },
        global: {
          plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
          stubs: { Icon: true },
        },
      })
      await settle()
      const panel = document.querySelector<HTMLElement>('.ref-picker--phone')!
      expect(panel.style.getPropertyValue('--ref-anchor')).toBe('525px')
      expect(panel.style.getPropertyValue('--ref-space')).toBe('217px')
      w.unmount()
    } finally {
      width.mockRestore()
      box.mockRestore()
      vi.unstubAllGlobals()
    }
  })
})
