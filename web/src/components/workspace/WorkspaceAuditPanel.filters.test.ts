// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { AuditEvent } from '@/lib/shared/types'
import WorkspaceAuditPanel from './WorkspaceAuditPanel.vue'

const apiMocks = vi.hoisted(() => ({
  listAudit: vi.fn(),
  listAuditFacets: vi.fn(),
  exportAuditUrl: vi.fn(),
}))

vi.mock('@/lib/api/api', async () => {
  const actual = await vi.importActual<typeof import('@/lib/api/api')>('@/lib/api/api')
  return {
    ...actual,
    api: {
      ...actual.api,
      listAudit: apiMocks.listAudit,
      listAuditFacets: apiMocks.listAuditFacets,
      exportAuditUrl: apiMocks.exportAuditUrl,
    },
  }
})

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warn: vi.fn(), info: vi.fn() }))
vi.mock('@/lib/composables/useToast', () => ({ useToast: () => toast }))

const breakpoint = vi.hoisted(() => {
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const vue = require('vue') as typeof import('vue')
  return { isMobile: vue.ref(false) }
})
vi.mock('@/lib/composables/useBreakpoint', () => ({
  useBreakpoint: () => ({ isMobile: breakpoint.isMobile }),
}))

function ev(over: Partial<AuditEvent> = {}): AuditEvent {
  return {
    id: 'e1',
    occurredAt: '2026-01-01T00:00:00Z',
    actor: 'alice',
    unattributable: false,
    callerKind: 'member',
    action: 'mcp.call',
    resourceType: 'mcp',
    resourceId: 'tool',
    resource: 'mcp/tool',
    sessionId: 'run-1',
    outcome: 'ok',
    summary: 'called tool',
    payload: { foo: 'bar' },
    ...over,
  }
}

function paged(items: AuditEvent[], over: Record<string, unknown> = {}) {
  return {
    items,
    total: items.length,
    page: 1,
    pageSize: 100,
    hasMore: false,
    stats: {
      total: items.length,
      mcp: items.filter((e) => e.action.startsWith('mcp')).length,
      fail: items.filter((e) => e.outcome === 'fail').length,
    },
    ...over,
  }
}

function mountPanel(props: Record<string, unknown> = {}) {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
  return mount(WorkspaceAuditPanel, {
    props,
    global: {
      plugins: [i18n],
      stubs: {
        EmptyState: { props: ['title'], template: '<div data-testid="audit-empty">{{ title }}</div>' },
        Pagination: { template: '<div data-testid="audit-pagination" />' },
      },
    },
  })
}

describe('WorkspaceAuditPanel filters and grouping', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.useFakeTimers({ shouldAdvanceTime: true })
    breakpoint.isMobile.value = false
    apiMocks.exportAuditUrl.mockReturnValue('http://example.test/export')
    apiMocks.listAuditFacets.mockResolvedValue({
      sessions: [
        { sessionId: 'run-1', label: 'Run 1', failed: false, mcp: false },
        { sessionId: 'run-2', label: 'Run 2', failed: true, mcp: true },
      ],
      resources: [
        { resourceType: 'mcp', resourceId: 'tool', resource: 'mcp/tool' },
        { resourceType: 'gate', resourceId: 'g1', resource: 'gate/g1' },
      ],
    })
    apiMocks.listAudit.mockResolvedValue(paged([ev()]))
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('auto-selects the first run and derives chips from active filters', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    expect(vm.mode).toBe('session')
    expect(vm.sessionId).toBe('run-1')
    expect(vm.chips).toEqual([])

    vm.resource = 'mcp/tool'
    vm.search = '  tool  '
    vm.timeWindow = '7d'
    await flushPromises()
    expect(vm.chips.map((c: any) => c.key)).toEqual(['resource', 'search', 'time'])
    expect(vm.chips.find((c: any) => c.key === 'search').value).toBe('tool')
    expect(vm.clearableChips).toHaveLength(3)

    vm.timeWindow = '30d'
    await flushPromises()
    expect(vm.chips.find((c: any) => c.key === 'time').value).toBeTruthy()
    w.unmount()
  })

  it('adds a caller chip in all mode', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    await vm.setMode('all')
    await flushPromises()
    expect(vm.mode).toBe('all')

    vm.callerKind = 'apikey'
    await flushPromises()
    expect(vm.chips.map((c: any) => c.key)).toEqual(['caller'])

    // An unknown caller kind falls back to the raw value.
    vm.callerKind = 'mystery'
    await flushPromises()
    expect(vm.chips[0].value).toBe('mystery')

    // Re-entering the same mode is a no-op.
    const calls = apiMocks.listAudit.mock.calls.length
    await vm.setMode('all')
    expect(apiMocks.listAudit).toHaveBeenCalledTimes(calls)
    w.unmount()
  })

  it('maps resource prefixes to dot classes and groups', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    expect(vm.resDot('')).toBe('')
    expect(vm.resDot('mcp')).toBe('mcp')
    expect(vm.resDot('mcp/tool')).toBe('mcp')
    expect(vm.resDot('session/1')).toBe('session')
    expect(vm.resDot('workspace/default')).toBe('ws')
    expect(vm.resDot('audit/1')).toBe('aud')
    expect(vm.resDot('other/1')).toBe('')

    expect(vm.resGroup({ value: '' })).toBeTruthy()
    expect(vm.resGroup({ value: 'mcp/tool' })).toBe('mcp')
    expect(vm.resGroup({ value: 'plain' })).toBe('other')
    w.unmount()
  })

  it('formats run ids, caller labels, node labels and resource aux lines', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    expect(vm.shortSession('abcdefghij')).toBe('abcdefgh')
    expect(vm.shortSession('abc')).toBe('abc')

    expect(vm.callerLabel(ev({ callerKind: 'apikey' }))).toBeTruthy()
    expect(vm.callerLabel(ev({ callerKind: '', unattributable: true }))).toBeTruthy()
    expect(vm.callerLabel(ev({ callerKind: '', unattributable: false, actor: 'system' }))).toBeTruthy()
    expect(vm.callerLabel(ev({ callerKind: 'weird' }))).toBe('weird')


    expect(vm.resourceAux(ev())).toBe('mcp / tool')
    expect(vm.resourceAux(ev({ resourceType: '', resourceId: '', resource: 'gate/g1' }))).toBe('gate / g1')
    expect(vm.resourceAux(ev({ resourceType: '', resourceId: '', resource: '' }))).toBe('')
    expect(vm.resourceAux(ev({ resourceType: '', resourceId: '', resource: '—' }))).toBe('')
    expect(vm.resourceAux(ev({ resourceType: '', resourceId: '', resource: 'plain' }))).toBe('')

    expect(vm.resourceText(ev())).toBe('mcp/tool')
    expect(vm.resourceText(ev({ resource: '', resourceType: 'a', resourceId: 'b' }))).toBe('a/b')
    expect(vm.resourceText(ev({ resource: '', resourceType: '', resourceId: '' }))).toBe('—')

    expect(vm.outcomeLabel(ev({ outcome: 'fail' }))).not.toBe(vm.outcomeLabel(ev({ outcome: 'ok' })))
    expect(vm.prettyPayload({ a: 1 })).toBeTruthy()
    w.unmount()
  })

  it('paginates within the selected session instead of silently capping results', async () => {
    apiMocks.listAudit.mockResolvedValue(paged([ev({ id: 'p1' })], { total: 900, hasMore: true }))
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    expect(vm.total).toBe(900)
    expect(apiMocks.listAudit).toHaveBeenCalledTimes(1)
    vm.onPageChange(2)
    await flushPromises()
    expect(apiMocks.listAudit).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2, sessionId: 'run-1' }))
    w.unmount()
  })

  it('clears the list when run mode has no selected run', async () => {
    apiMocks.listAuditFacets.mockResolvedValue({ sessions: [], resources: [] })
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    expect(vm.sessionId).toBe('')
    expect(vm.events).toEqual([])
    expect(vm.noSessions).toBe(true)
    expect(vm.loading).toBe(false)
    expect(apiMocks.listAudit).not.toHaveBeenCalled()
    w.unmount()
  })

  it('picks the first run when switching back into run mode', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    await vm.setMode('all')
    await flushPromises()
    vm.sessionId = ''
    await vm.setMode('session')
    await flushPromises()
    expect(vm.sessionId).toBe('run-1')
    w.unmount()
  })

  it('reloads facets and events when the run selection changes', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    vm.resource = 'mcp/tool'
    vm.openId = 'e1'

    await vm.onSessionChange('run-2')
    await flushPromises()
    expect(vm.sessionId).toBe('run-2')
    expect(vm.resource).toBe('')
    expect(vm.openId).toBeNull()
    w.unmount()
  })

  it('falls back to another run when the time window drops the current one', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    expect(vm.sessionId).toBe('run-1')

    apiMocks.listAuditFacets.mockResolvedValue({
      sessions: [{ sessionId: 'run-9', label: 'Run 9' }],
      resources: [],
    })
    await vm.onTimeChange('7d')
    await flushPromises()
    expect(vm.timeWindow).toBe('7d')
    expect(vm.sessionId).toBe('run-9')

    // When the window empties entirely the selection is dropped.
    apiMocks.listAuditFacets.mockResolvedValue({ sessions: [], resources: [] })
    await vm.onTimeChange('30d')
    await flushPromises()
    expect(vm.sessionId).toBe('')
    w.unmount()
  })

  it('debounces the search box and clears individual chips', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    const before = apiMocks.listAudit.mock.calls.length

    vm.search = 'to'
    vm.onSearchInput()
    vm.search = 'tool'
    vm.onSearchInput()
    expect(apiMocks.listAudit).toHaveBeenCalledTimes(before)

    await vi.advanceTimersByTimeAsync(250)
    await flushPromises()
    expect(apiMocks.listAudit.mock.calls.length).toBeGreaterThan(before)

    await flushPromises()

    vm.callerKind = 'member'
    vm.clearChip('caller')
    expect(vm.callerKind).toBe('')

    vm.resource = 'mcp/tool'
    vm.clearChip('resource')
    expect(vm.resource).toBe('')

    vm.clearChip('search')
    expect(vm.search).toBe('')

    vm.timeWindow = '7d'
    vm.clearChip('time')
    await flushPromises()
    expect(vm.timeWindow).toBe('24h')
    w.unmount()
  })

  it('clears every optional filter at once', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    vm.callerKind = 'member'
    vm.resource = 'mcp/tool'
    vm.search = 'x'
    vm.timeWindow = '30d'
    vm.clearOptional()
    await flushPromises()

    expect(vm.chips).toEqual([])
    expect(vm.sessionId).toBe('run-1')
    w.unmount()
  })

  it('toggles a single expanded row at a time', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    vm.toggleOpen('e1')
    expect(vm.openId).toBe('e1')
    vm.toggleOpen('e1')
    expect(vm.openId).toBeNull()
    vm.toggleOpen('e2')
    expect(vm.openId).toBe('e2')

    vm.onFilterChange()
    await flushPromises()
    expect(vm.openId).toBeNull()
    w.unmount()
  })

  it('drives pagination and page-size changes in all mode', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    await vm.setMode('all')
    await flushPromises()

    apiMocks.listAudit.mockResolvedValue(paged([ev()], { page: 3 }))
    vm.onPageChange(3)
    await flushPromises()
    expect(vm.page).toBe(3)

    vm.onPageSizeChange(20)
    await flushPromises()
    expect(vm.pageSize).toBe(20)

    // A falsy size falls back to the default.
    vm.onPageSizeChange(0)
    await flushPromises()
    expect(vm.pageSize).toBe(10)
    w.unmount()
  })

  it('reports a load failure through a toast', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    apiMocks.listAudit.mockRejectedValueOnce(new Error('boom'))
    await vm.load(true)
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('boom')
    expect(vm.loading).toBe(false)
    w.unmount()
  })

  it('marks denied when the event list returns 403', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    apiMocks.listAudit.mockRejectedValueOnce(Object.assign(new Error('no'), { status: 403 }))
    await vm.load(true)
    await flushPromises()
    expect(vm.denied).toBe(true)
    expect(vm.events).toEqual([])
    expect(w.find('[data-testid="workspace-audit-denied"]').exists()).toBe(true)
    w.unmount()
  })

  it('swallows non-403 facet failures and keeps the panel usable', async () => {
    apiMocks.listAuditFacets.mockRejectedValue(new Error('flaky'))
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    expect(vm.denied).toBe(false)
    expect(vm.sessionOptions).toEqual([])
    w.unmount()
  })

  it('skips the facet call entirely once denied', async () => {
    const w = mountPanel({ forceDenied: true })
    await flushPromises()
    const vm = w.vm as any

    apiMocks.listAuditFacets.mockClear()
    await vm.loadFacets()
    expect(apiMocks.listAuditFacets).not.toHaveBeenCalled()
    expect(vm.sessionOptions).toEqual([])

    // Export is refused rather than producing a download link.
    await vm.exportAudit()
    expect(toast.error).toHaveBeenCalled()
    expect(apiMocks.exportAuditUrl).not.toHaveBeenCalled()
    w.unmount()
  })

  it('builds an export link with the active run filters', async () => {
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any
    vm.resource = 'mcp/tool'
    vm.search = ' tool '

    await vm.exportAudit()
    await flushPromises()
    expect(apiMocks.exportAuditUrl).toHaveBeenCalledWith({
      format: 'json',
      time: '24h',
      callerKind: undefined,
      resource: 'mcp/tool',
      sessionId: 'run-1',
      search: 'tool',
    })
    expect(toast.success).toHaveBeenCalled()

    // The deferred refresh fires after the download settles.
    const before = apiMocks.listAudit.mock.calls.length
    await vi.advanceTimersByTimeAsync(500)
    await flushPromises()
    expect(apiMocks.listAudit.mock.calls.length).toBeGreaterThan(before)
    w.unmount()
  })

  it('reports an export failure through a toast', async () => {
    const w = mountPanel()
    await flushPromises()
    apiMocks.exportAuditUrl.mockImplementationOnce(() => {
      throw new Error('no url')
    })
    await (w.vm as any).exportAudit()
    expect(toast.error).toHaveBeenCalledWith('no url')
    w.unmount()
  })

  it('renders the mobile filter summary and toggles the editor', async () => {
    breakpoint.isMobile.value = true
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    expect(w.find('[data-testid="workspace-audit-filter-summary"]').exists()).toBe(true)
    expect(vm.filtersExpanded).toBe(false)

    await w.get('[data-testid="workspace-audit-filter-summary"]').trigger('click')
    expect(vm.filtersExpanded).toBe(true)

    // All mode summarises the caller instead of the run.
    await vm.setMode('all')
    await flushPromises()

    vm.callerKind = 'apikey'
    await flushPromises()
    expect(vm.filterSummaryText).toBeTruthy()
    w.unmount()
  })

  it('falls back to a shortened run id in the mobile summary', async () => {
    breakpoint.isMobile.value = true
    const w = mountPanel()
    await flushPromises()
    const vm = w.vm as any

    vm.sessionId = 'unknown-long-id'
    await flushPromises()
    expect(vm.filterSummaryText).toContain('unknown-')
    w.unmount()
  })
})
