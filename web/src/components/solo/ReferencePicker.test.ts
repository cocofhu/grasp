// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const search = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api/api', () => ({ api: { searchSoloReferences: search } }))

import ReferencePicker from './ReferencePicker.vue'
import errors from '@/locales/zh-CN/errors.json'
import pages from '@/locales/zh-CN/pages.json'
import { i18n } from '@/lib/shared/i18n'

const sessions = (n: number, more = false) => ({
  lane: 'solo',
  items: Array.from({ length: n }, (_, i) => ({ kind: 'solo', target: `s${i}`, title: `会话 ${i}`, status: 'running', lastActiveAt: '2026-10-30T10:00:00Z' })),
  nextPage: more ? 2 : undefined,
})
const gh = (items: object[], extra: object = {}) => ({ lane: 'github', items, ...extra })
const issue = (n: number, kind = 'github_issue', state = 'open') => ({ kind, target: `acme/web#${n}`, title: `T${n}`, state, url: `https://github.com/acme/web/issues/${n}`, comments: 2, repo: 'acme/web', number: n })

function respond(map: Record<string, (params: any) => object>) {
  search.mockImplementation(async (_id: string, params: any) => {
    const fn = map[params.lane]
    if (!fn && (params.lane === 'discussion' || params.lane === 'artifact' || params.lane === 'credential')) return { lane: params.lane, items: [] }
    if (!fn) throw new Error('boom')
    return fn(params)
  })
}

function mountPicker(props: Partial<{ query: string; taken: string[]; full: boolean; initialTab: any }> = {}) {
  return mount(ReferencePicker, {
    props: { scope: { sessionId: 'me' }, query: '', taken: [], full: false, ...props },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
      stubs: { Icon: true },
    },
  })
}

const badge = (w: ReturnType<typeof mountPicker>, key: string) => w.find(`[data-testid="solo-reference-tab-${key}"] .ref-picker__count`)
const COUNTED = ['solo', 'issue', 'pr']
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

describe('ReferencePicker', () => {
  it('groups both lanes in "all", caps each section and hides taken targets', async () => {
    respond({ solo: () => sessions(7), github: () => gh([issue(1), issue(2, 'github_pr', 'merged')]) })
    const w = mountPicker({ taken: ['s0'] })
    await settle()
    const text = w.text()
    expect(text).toContain('会话 1')
    expect(text).not.toContain('会话 0')
    expect(w.findAll('[role="option"]').length).toBe(5 + 1 + 1 + 1)
    expect(text).toContain('#2 T2')
    expect(search).toHaveBeenCalledWith('me', expect.objectContaining({ lane: 'github', state: 'open', page: 1 }), expect.anything())
  })

  it('has no default highlight; arrows move it and Enter picks', async () => {
    respond({ solo: () => sessions(2), github: () => gh([]) })
    const w = mountPicker()
    await settle()
    const vm = w.vm as unknown as { move: (d: number) => void; confirm: () => boolean; cycleTab: (d: number) => void }
    expect(vm.confirm()).toBe(false)
    vm.move(-1)
    vm.move(1)
    await w.vm.$nextTick()
    expect(w.find('[aria-selected="true"]').text()).toContain('会话 0')
    expect(vm.confirm()).toBe(true)
    expect(w.emitted('pick')![0]![0]).toMatchObject({ kind: 'solo', target: 's0', title: '会话 0' })
  })

  it('switches tabs, lists only the tab lane and pages with load more', async () => {
    respond({ solo: (p) => sessions(2, p.page === 1), github: () => gh([issue(1)]) })
    const w = mountPicker({ initialTab: 'solo' })
    await settle()
    expect(w.find('[data-testid="solo-reference-option-acme/web#1"]').exists()).toBe(false)
    await w.findAll('[role="option"]').at(-1)!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'solo', page: 2 }), expect.anything())
    expect(w.findAll('[role="option"]').length).toBe(4)
    ;(w.vm as any).cycleTab(1)
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'github', kind: 'github_issue' }), expect.anything())
  })

  it('jumps from "more" to the tab and filters by state', async () => {
    respond({ solo: () => sessions(6), github: () => gh([issue(3)], { total: 9, nextPage: 2, counts: { issue: 4, pr: 9 } }) })
    const w = mountPicker()
    await settle()
    const more = w.findAll('[role="option"]').find((o) => o.text().includes('查看更多'))!
    await more.trigger('click')
    await settle()
    expect(w.find('[data-testid="solo-reference-tab-solo"]').classes()).toContain('ref-picker__tab--on')
    await w.find('[data-testid="solo-reference-tab-pr"]').trigger('click')
    await settle()
    expect(w.find('[data-testid="solo-reference-tab-pr"]').text()).toContain('9')
    await w.findAll('[role="radio"]')[1]!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ kind: 'github_pr', state: 'all' }), expect.anything())
  })

  it('shows the real GitHub counts on every tab, whatever tab asked', async () => {
    respond({
      solo: () => sessions(1),
      github: (p) => gh([issue(1), issue(2, 'github_pr')], { counts: p.state === 'all' ? { issue: 16, pr: 15 } : { issue: 6, pr: 5 } }),
    })
    const w = mountPicker({ taken: ['acme/web#1'] })
    await settle()
    for (const key of ['issue', 'pr', 'all', 'solo', 'issue']) {
      await w.find(`[data-testid="solo-reference-tab-${key}"]`).trigger('click')
      await settle()
      expect([badge(w, 'issue').text(), badge(w, 'pr').text()]).toEqual(['6', '5'])
    }
    await w.findAll('[role="radio"]')[1]!.trigger('click')
    await settle()
    expect(search).toHaveBeenLastCalledWith('me', expect.objectContaining({ lane: 'github', q: '', kind: 'github_issue', state: 'all' }), expect.anything())
    expect([badge(w, 'issue').text(), badge(w, 'pr').text()]).toEqual(['16', '15'])
  })

  it('shows Discussion and artifact counts, filters Discussion state and picks artifacts', async () => {
    const artifact = { kind: 'artifact', target: 'art-report', title: 'report.md', source: 'Release review', fileKind: 'markdown' }
    const discussion = { ...issue(10, 'github_discussion'), url: 'https://github.com/acme/web/discussions/10' }
    respond({
      solo: () => sessions(0),
      github: () => gh([]),
      discussion: (p) => ({ lane: 'discussion', items: p.state === 'all' ? [discussion] : [], total: p.state === 'all' ? 1 : 0 }),
      artifact: () => ({ lane: 'artifact', items: [artifact], total: 1 }),
    })
    const w = mountPicker()
    await settle()
    expect(badge(w, 'discussion').text()).toBe('0')
    expect(badge(w, 'artifact').text()).toBe('1')
    await w.get('[data-testid="solo-reference-tab-discussion"]').trigger('click')
    await w.findAll('[role="radio"]')[1]!.trigger('click')
    await settle()
    await w.get('[data-testid="solo-reference-option-acme/web#10"]').trigger('click')
    expect(w.emitted('pick')?.[0]?.[0]).toMatchObject({ kind: 'github_discussion', url: discussion.url })
    await w.get('[data-testid="solo-reference-tab-artifact"]').trigger('click')
    expect(w.find('[role="radiogroup"]').exists()).toBe(false)
    const option = w.get('[data-testid="solo-reference-option-art-report"]')
    expect(option.text()).toContain('Release review')
    await option.trigger('click')
    expect(w.emitted('pick')?.[1]?.[0]).toMatchObject({ kind: 'artifact', target: 'art-report' })
  })

  it('counts and picks Agent credentials without a GitHub state filter', async () => {
    const credential = { kind: 'credential', target: 'cred-abc', title: 'Staging admin', credentialKind: 'login', scope: 'personal', note: 'staging only' }
    respond({
      solo: () => sessions(0),
      github: () => gh([]),
      credential: (p) => ({ lane: 'credential', items: p.q === 'zzz' ? [] : [credential], total: p.q === 'zzz' ? 0 : 1 }),
    })
    const w = mountPicker()
    await settle()
    expect(badge(w, 'credential').text()).toBe('1')
    await w.get('[data-testid="solo-reference-tab-credential"]').trigger('click')
    expect(w.find('[role="radiogroup"]').exists()).toBe(false)
    const option = w.get('[data-testid="solo-reference-option-cred-abc"]')
    expect(option.text()).toContain('Staging admin')
    expect(option.text()).toContain('账号密码')
    expect(option.text()).toContain('仅自己')
    await option.trigger('click')
    expect(w.emitted('pick')?.[0]?.[0]).toEqual({ kind: 'credential', target: 'cred-abc', title: 'Staging admin', state: 'login' })
    await w.setProps({ taken: ['cred-abc'] })
    expect(w.find('[data-testid="solo-reference-option-cred-abc"]').exists()).toBe(false)
  })

  it('drops the credential tab on a narrow picker but still lists and cycles past credentials', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(320)
    try {
      const credential = { kind: 'credential', target: 'cred-abc', title: 'Staging admin', credentialKind: 'api_key', scope: 'workspace' }
      respond({ solo: () => sessions(0), github: () => gh([]), credential: () => ({ lane: 'credential', items: [credential], total: 1 }) })
      const w = mountPicker({ initialTab: 'credential' })
      await settle()
      expect(w.find('[data-testid="solo-reference-tab-credential"]').exists()).toBe(false)
      expect(w.get('[data-testid="solo-reference-option-cred-abc"]').text()).toContain('API Key')
      w.vm.cycleTab(1)
      await settle()
      expect(w.get('[data-testid="solo-reference-tab-all"]').attributes('aria-pressed')).toBe('true')
      expect(w.find('[data-testid="solo-reference-option-cred-abc"]').exists()).toBe(true)
      w.unmount()
    } finally {
      width.mockRestore()
    }
  })

  it('keeps the highlighted compact result when the same scope is rendered again', async () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(320)
    try {
      respond({ solo: () => sessions(1), github: () => gh([]) })
      const w = mountPicker({ initialTab: 'solo' })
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

  it('keeps a count slot on every tab but "all"', async () => {
    respond({ solo: () => sessions(3), github: () => gh([], { counts: { issue: 4, pr: 2 } }) })
    const w = mountPicker()
    await settle()
    for (const key of ['all', 'solo', 'issue', 'pr', 'all']) {
      await w.find(`[data-testid="solo-reference-tab-${key}"]`).trigger('click')
      await settle()
      expect(badge(w, 'all').exists()).toBe(false)
      expect(counts(w)).toEqual(['3', '4', '2'])
    }
  })

  it('on the sessions tab asks GitHub like "all" does, counts it and lists no GitHub rows', async () => {
    respond({ solo: () => sessions(2), github: () => gh([issue(1), issue(2, 'github_pr')], { counts: { issue: 6, pr: 5 } }) })
    const w = mountPicker({ initialTab: 'solo' })
    await settle()
    const ghCall = search.mock.calls.find((c) => c[1].lane === 'github')!
    expect(ghCall[1]).toMatchObject({ q: '', state: 'open' })
    expect(ghCall[1].kind).toBeUndefined()
    expect(counts(w)).toEqual(['2', '6', '5'])
    expect(w.text()).not.toContain('#1 T1')
    expect(w.text()).not.toContain('#2 T2')
    const calls = search.mock.calls.length
    await w.find('[data-testid="solo-reference-tab-all"]').trigger('click')
    await settle()
    expect(search.mock.calls.length).toBe(calls)
  })

  it('on the Issue tab asks for sessions, counts them and lists no session rows', async () => {
    respond({ solo: () => sessions(3, true), github: () => gh([issue(1)], { counts: { issue: 1, pr: 0 } }) })
    const w = mountPicker({ initialTab: 'issue' })
    await settle()
    expect(search.mock.calls.some((c) => c[1].lane === 'solo')).toBe(true)
    expect(counts(w)).toEqual(['3+', '1', '0'])
    expect(w.find('[data-testid="solo-reference-option-s0"]').exists()).toBe(false)
    expect(w.text()).toContain('#1 T1')
  })

  it('spins until the first counts land, then keeps the old numbers while refreshing', async () => {
    const held: (() => void)[] = []
    const release = () => held.splice(0).forEach((r) => r())
    search.mockImplementation(async (_id: string, p: any) => {
      if (p.lane !== 'solo' && p.lane !== 'github') return { lane: p.lane, items: [] }
      await new Promise<void>((r) => held.push(r))
      return p.lane === 'solo' ? sessions(2) : gh([], { counts: { issue: 7, pr: 8 } })
    })
    const w = mountPicker()
    await vi.advanceTimersByTimeAsync(300)
    expect(states(w)).toEqual(['loading', 'loading', 'loading'])
    expect(badge(w, 'solo').attributes('aria-label')).toBe(pages.pages.solo.reference.countLoading)
    release()
    await flushPromises()
    expect(states(w)).toEqual(['value', 'value', 'value'])
    expect(counts(w)).toEqual(['2', '7', '8'])

    await w.setProps({ query: 'next' })
    await vi.advanceTimersByTimeAsync(300)
    expect(held.length).toBe(2)
    expect(states(w)).toEqual(['value', 'value', 'value'])
    expect(counts(w)).toEqual(['2', '7', '8'])
    release()
    await flushPromises()
  })

  it('shows a dash when a count cannot be known', async () => {
    respond({ solo: () => sessions(1), github: () => gh([], { error: { code: 'github_rate_limited', message: 'GitHub search is rate limited for 3s', params: { seconds: 3 }, reason: 'rate_limited' } }) })
    const w = mountPicker()
    await settle()
    expect(states(w)).toEqual(['value', 'na', 'na'])
    expect(counts(w)).toEqual(['1', '—', '—'])
    expect(badge(w, 'issue').attributes('aria-label')).toBe(pages.pages.solo.reference.countUnavailable)

    respond({ solo: () => sessions(1), github: () => gh([issue(1)], { nextPage: 2 }) })
    await w.setProps({ query: 'no-counts' })
    await settle()
    expect(states(w)).toEqual(['value', 'na', 'na'])

    respond({ solo: () => sessions(1), github: () => gh([issue(5)], { counts: { issue: 1, pr: 0 } }) })
    await w.setProps({ query: '#5' })
    await settle()
    expect(states(w)).toEqual(['na', 'value', 'value'])
  })

  it('caps counts at 99+', async () => {
    let n = 99
    respond({ solo: () => sessions(1), github: () => gh([], { counts: { issue: n, pr: n } }) })
    const w = mountPicker()
    await settle()
    expect(counts(w).slice(1)).toEqual(['99', '99'])
    for (const [q, next] of [['a', 100], ['b', 1234]] as const) {
      n = next
      await w.setProps({ query: q })
      await settle()
      expect(counts(w).slice(1)).toEqual(['99+', '99+'])
    }
  })

  it('shows lane errors and hints without failing the other lane', async () => {
    i18n.global.setLocaleMessage('zh-CN', { ...i18n.global.getLocaleMessage('zh-CN'), ...errors })
    i18n.global.locale.value = 'zh-CN'
    respond({ solo: () => sessions(0), github: () => gh([], { error: { code: 'github_rate_limited', message: 'GitHub search is rate limited for 3s', params: { seconds: 3 }, reason: 'rate_limited' } }) })
    const w = mountPicker()
    await settle()
    expect(w.text()).toContain('GitHub 搜索已限流，3s 后恢复')
    respond({ solo: () => sessions(0), github: () => gh([], { hint: 'query_too_short' }) })
    await w.setProps({ query: 'x' })
    await settle()
    expect(w.text()).toContain(pages.pages.solo.reference.hint.query_too_short)
    respond({ github: () => gh([]) })
    await w.setProps({ query: 'xy' })
    await settle()
    expect(w.text()).toContain('boom')
  })

  it('searches GitHub only for #n and says when full', async () => {
    respond({ solo: () => sessions(1), github: () => gh([issue(5)]) })
    const w = mountPicker({ query: '#5' })
    await settle()
    expect(search.mock.calls.some((c) => c[1].lane === 'solo')).toBe(false)
    await w.setProps({ full: true })
    expect(w.text()).toContain('最多引用 5 个')
  })

  it('serves a repeated query from cache and drops stale replies', async () => {
    let resolveSlow: (v: object) => void = () => {}
    search.mockImplementation((_id: string, p: any) => {
      if (p.lane !== 'solo') return Promise.resolve({ lane: p.lane, items: [] })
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
    expect(search.mock.calls.length).toBe(calls + 5)
  })

  it('shows a skeleton only on the first load and keeps old rows while a new query loads', async () => {
    let release: () => void = () => {}
    respond({ solo: () => sessions(2), github: () => gh([]) })
    const w = mountPicker({ initialTab: 'solo' })
    await vi.advanceTimersByTimeAsync(0)
    expect(w.find('.ref-picker__skeleton').exists()).toBe(true)
    expect(w.text()).not.toContain('没有匹配')
    await settle()
    expect(w.find('.ref-picker__skeleton').exists()).toBe(false)

    search.mockImplementation((_id: string, p: any) => p.lane !== 'solo' ? Promise.resolve({ lane: p.lane, items: [] }) : new Promise((r) => { release = () => r(sessions(0)) }))
    await w.setProps({ query: 'zz' })
    await vi.advanceTimersByTimeAsync(300)
    expect(w.find('.ref-picker__skeleton').exists()).toBe(false)
    expect(w.find('[data-testid="solo-reference-option-s0"]').exists()).toBe(true)
    expect(w.find('.ref-picker__list--stale').exists()).toBe(true)
    release()
    await flushPromises()
    expect(w.find('[data-testid="solo-reference-option-s0"]').exists()).toBe(false)
    expect(w.find('.ref-picker__list--stale').exists()).toBe(false)
    expect(w.text()).toContain(pages.pages.solo.reference.noMatch)
  })

  it('on a phone keeps the picker above the composer when innerHeight stops at the keyboard', async () => {
    respond({ solo: () => sessions(2), github: () => gh([]) })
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
      const w = mount(ReferencePicker, {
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
