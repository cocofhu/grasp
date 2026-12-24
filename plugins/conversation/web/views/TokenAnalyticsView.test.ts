// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount, flushPromises } from '@vue/test-utils'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import TokenAnalyticsView from './TokenAnalyticsView.vue'
import TokenUsageStructure from '../components/token-analytics/TokenUsageStructure.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import nav from '@/locales/zh-CN/nav.json'
import route from 'virtual:grasp/plugin-messages/zh-CN'
import { TOKEN_PART_COLORS } from '../components/token-analytics/tokenStatsShared'

vi.mock('@plugins/conversation/web/contracts/client', () => ({
  api: {
    getGlobalTokenStats: vi.fn(),
    listTokenUsageEvents: vi.fn(),
    getTokenPricing: vi.fn(),
    updateTokenPricing: vi.fn(),
  },
}))

const pushMock = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: pushMock }),
}))

vi.mock('vue-echarts', () => ({
  default: {
    name: 'VChart',
    template: '<div data-testid="mock-vchart"><canvas /></div>',
    props: ['option'],
  },
}))

vi.mock('../contracts/tokenAnalyticsShared', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../contracts/tokenAnalyticsShared')>()),
  downloadCsv: vi.fn(),
}))

vi.mock('../components/charts/echartsSetup', () => ({
  registerECharts: () => {},
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh-CN',
  messages: { 'zh-CN': { ...common, ...pages, ...nav, ...route } },
})

import { api } from '@plugins/conversation/web/contracts/client'
import { downloadCsv } from '../contracts/tokenAnalyticsShared'

function pagesText(path: string): string {
  return path.split('.').reduce<unknown>((o, k) => (o as Record<string, unknown>)[k], (pages as unknown as { pages: { tokenAnalytics: unknown } }).pages.tokenAnalytics) as string
}
const zh = (pages as unknown as { pages: { tokenAnalytics: Record<string, string> } }).pages.tokenAnalytics

async function openFilterPopover(wrapper: ReturnType<typeof mount>) {
  if (!wrapper.find('[data-testid="token-analytics-filter-pop"]').exists()) {
    await wrapper.get('[data-testid="token-analytics-filter-btn"]').trigger('click')
  }
  return wrapper.get('[data-testid="token-analytics-filter-pop"]')
}

const sampleData = {
  window: 'all',
  bucketWidth: 'day',
  timezone: 'Asia/Shanghai',
  empty: false,
  kpi: {
    total: 5000,
    deltaPct: 12.5,
    inputTokens: 3000,
    outputTokens: 1500,
    cacheReadTokens: 400,
    cacheWriteTokens: 100,
    threadCount: 5,
    modelCount: 2,
  },
  trend: [{ bucket: '2026-07-01', total: 100, conversationTotal: 80, inputTokens: 40, outputTokens: 30, cacheReadTokens: 20, cacheWriteTokens: 10 }],
  prevTrend: [{ bucket: '2026-06-01', total: 80, conversationTotal: 60, inputTokens: 30, outputTokens: 25, cacheReadTokens: 15, cacheWriteTokens: 10 }],
  composition: { inputTokens: 3000, outputTokens: 1500, cacheReadTokens: 400, cacheWriteTokens: 100, total: 5000 },
  modelRanking: [
    { modelKey: 'sonnet', name: 'Sonnet', total: 4000, inputTokens: 2400, outputTokens: 1200, cacheReadTokens: 300, cacheWriteTokens: 100 },
    { modelKey: 'opus', name: 'Opus', total: 1000, inputTokens: 600, outputTokens: 300, cacheReadTokens: 100, cacheWriteTokens: 0 },
  ],
  modelTrends: [{ key: 'sonnet', name: 'Sonnet', trend: [{ bucket: '2026-07-01', total: 100, conversationTotal: 80, inputTokens: 40, outputTokens: 30, cacheReadTokens: 20, cacheWriteTokens: 10 }] }],
  filterOptions: { models: [{ key: 'sonnet', name: 'Sonnet' }] },
}

describe('TokenAnalyticsView', () => {
  it('shows incomplete usage on an empty result', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({
      ...sampleData, empty: true,
      accounting: { incomplete: true, incompleteTurns: 1, pendingReports: 0 },
    })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.get('[data-testid="token-accounting-incomplete"]').text()).toContain('用量缺失')
    wrapper.unmount()
  })
  beforeEach(() => {
    pushMock.mockClear()
    vi.mocked(api.getGlobalTokenStats).mockResolvedValue(sampleData)
  })

  it('loads global stats as a flowing page and three KPI cards', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const root = wrapper.find('[data-testid="token-analytics-page"]')
    expect(root.classes()).toContain('usage-page')
    expect(root.classes()).not.toContain('h-full')
    expect(wrapper.find('.token-analytics-main').classes()).not.toContain('overflow-y-auto')
    expect(wrapper.find('[data-testid="token-analytics-kpis"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="token-analytics-kpi-total"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="token-analytics-kpi-merge"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="token-analytics-kpi-scope"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="token-analytics-kpi-total"], [data-testid="token-analytics-kpi-merge"], [data-testid="token-analytics-kpi-scope"]')).toHaveLength(3)
    wrapper.unmount()
  })

  it('uses plain-language title and hides section navigation', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.text()).toContain('用量统计')
    expect(wrapper.text()).not.toContain('全局 Token 分析台')
    expect(wrapper.text()).not.toContain('较上一窗')
    expect(wrapper.text()).not.toContain('vs previous window')
    expect(wrapper.find('[data-testid="token-analytics-section-nav-mobile"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="token-analytics-section-nav"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('统计导航')
    expect(wrapper.text()).not.toContain('四分量')
    expect(wrapper.text()).not.toContain('多折线')
    wrapper.unmount()
  })

  it('separates page actions from scope controls and keeps detailed analysis reachable', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const header = wrapper.get('[data-testid="token-analytics-header"]')
    expect(header.text()).toContain('用量统计')
    expect(header.text()).not.toContain('Token 用量、模型分布和预估费用')
    expect(header.text()).not.toContain('Analyze token consumption')
    expect(wrapper.get('[data-testid="token-analytics-overview-hint"]').text()).toBe('当前筛选范围内已上报的用量')
    const { readFileSync } = await import('node:fs')
    const { dirname, join } = await import('node:path')
    const { fileURLToPath } = await import('node:url')
    const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'TokenAnalyticsView.vue'), 'utf8')
    expect(src).not.toContain('pages.tokenAnalytics.subtitle')
    expect(src).toContain('pages.tokenAnalytics.sections.overviewHint')
    expect(header.find('[data-testid="token-analytics-pricing"]').exists()).toBe(true)
    expect(header.find('[data-testid="token-analytics-window"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="token-analytics-controls"]').find('[data-testid="token-analytics-window"]').exists()).toBe(true)
    const advanced = wrapper.get('[data-testid="token-analytics-patterns"]')
    // Single continuous page: no collapsible block and no section heading rows.
    expect(advanced.element.tagName).not.toBe('DETAILS')
    expect(advanced.find('summary').exists()).toBe(false)
    expect(wrapper.find('.usage-section-heading').exists()).toBe(false)
    expect(advanced.text()).not.toContain('收起分析')
    expect(advanced.text()).not.toContain('展开分析')
    expect(advanced.find('[data-testid="token-analytics-area"]').exists()).toBe(true)
    expect(advanced.find('[data-testid="token-analytics-node-wf"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="token-analytics-details"]').find('[data-testid="token-analytics-export-models"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('keeps an aliased unknown model separate from the real model with the same name', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({ ...sampleData, modelRanking: [
      { modelKey: 'gpt-5', name: 'gpt-5', total: 100 },
      { modelKey: '__unknown__', name: 'gpt-5', total: 80, unknown: true },
    ] })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const table = wrapper.get('[data-testid="token-analytics-models-table"]')
    expect(table.findAll('tbody tr')).toHaveLength(2)
    expect(table.get('[data-unknown="1"]').text()).toContain('gpt-5')
    expect(table.get('[data-unknown="1"]').attributes('data-model-key')).toBe('__unknown__')
    expect(table.find('[data-testid="unknown-model-badge"]').exists()).toBe(false)
    const option = wrapper.get('[data-testid="token-analytics-model-share"]').findComponent({ name: 'VChart' }).props('option') as any
    expect(option.series[0].data.map((row: any) => row.drill[0].key)).toEqual(['gpt-5', '__unknown__'])
    expect(option.series[0].data[1].itemStyle.color).not.toBe('#71717a')
    wrapper.unmount()
  })

  it('marks an unnamed model without exposing its raw bucket key as the display name', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({ ...sampleData, modelRanking: [
      { modelKey: '__unknown__', name: '', total: 80, unknown: true },
    ] })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const row = wrapper.get('[data-testid="token-analytics-models-table"] [data-unknown="1"]')
    expect(row.text()).toContain('未知模型')
    expect(row.text()).not.toContain('__unknown__')
    expect(row.get('[data-testid="unknown-model-badge"]').text()).toBe('未知')
    const option = wrapper.get('[data-testid="token-analytics-model-share"]').findComponent({ name: 'VChart' }).props('option') as any
    expect(option.series[0].data[0].itemStyle.color).toBe('#71717a')
    wrapper.unmount()
  })

  it('shows input-side total and output whose exact sum matches total (g1.1/g1.2/g2.1)', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const merge = wrapper.find('[data-testid="token-analytics-kpi-merge"]')
    const faceText = Array.from(merge.element.children)
      .filter((el) => el.classList.contains('mt-2.5'))
      .map((el) => el.textContent || '')
      .join('')
    expect(faceText).toContain('输入')
    expect(faceText).toContain('输出')
    expect(faceText).not.toContain('缓存读')
    expect(faceText).not.toContain('缓存写')
    expect(faceText).not.toMatch(/\d[\d,.]*[KMB]?\s*\/\s*\d/)
    const input = wrapper.find('[data-testid="token-analytics-kpi-input"]')
    const output = wrapper.find('[data-testid="token-analytics-kpi-output"]')
    const total = wrapper.find('[data-testid="token-analytics-kpi-total"]')
    expect(input.text()).toBe('3.5K')
    expect(output.text()).toBe('1.5K')
    expect(input.attributes('data-token-count')).toBe('3500')
    expect(output.attributes('data-token-count')).toBe('1500')
    expect(
      Number(input.attributes('data-token-count')) + Number(output.attributes('data-token-count')),
    ).toBe(Number(total.attributes('data-token-count')))
    expect(wrapper.find('[data-testid="token-analytics-kpi-detail"]').classes()).toContain('hidden')
    wrapper.unmount()
  })

  it('keeps four-part exact KPI detail on hover and focus (g1.3/g2.1)', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-analytics-kpi-detail"]').exists()).toBe(true)
    const merge = wrapper.find('[data-testid="token-analytics-kpi-merge"]')
    await merge.trigger('mouseenter')
    const detail = wrapper.find('[data-testid="token-analytics-kpi-detail"]')
    expect(detail.text()).toContain('3,000')
    expect(detail.text()).toContain('1,500')
    expect(detail.text()).toContain('400')
    expect(detail.text()).toContain('100')
    expect(detail.text()).toContain('缓存读')
    expect(detail.text()).toContain('缓存写')
    await merge.trigger('focus')
    expect(detail.text()).toContain('缓存读')
    wrapper.unmount()
  })

  it('uses overflow-visible plot areas so tooltips are not clipped', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-analytics-plot-lines"]').classes()).toContain('overflow-visible')
    expect(wrapper.find('[data-testid="token-analytics-plot-bars"]').classes()).toContain('overflow-visible')
    expect(wrapper.find('[data-testid="token-analytics-plot-area"]').classes()).toContain('overflow-visible')
    expect(wrapper.find('[data-testid="token-analytics-plot-heat"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('pie charts use a right-side name+share legend instead of overlapping outer labels', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const charts = wrapper.findAllComponents({ name: 'VChart' })
    expect(charts.length).toBeGreaterThan(0)
    const pieChart = charts.find((c) => {
      const opt = c.props('option') as { series?: { type?: string }[] }
      return opt?.series?.[0]?.type === 'pie'
    })
    expect(pieChart).toBeTruthy()
    const option = pieChart!.props('option') as {
      legend?: { orient?: string; right?: number; bottom?: number; formatter?: (name: string) => string; textStyle?: { width?: number; overflow?: string } }
      tooltip?: { formatter?: unknown; appendToBody?: boolean }
      series?: { label?: { show?: boolean }; labelLine?: { show?: boolean }; center?: string[]; radius?: string | string[] }[]
    }
    expect(option.legend?.orient).toBe('vertical')
    expect(option.legend?.right).toBe(0)
    expect(option.legend?.bottom).toBeUndefined()
    expect(option.legend?.textStyle?.overflow).toBe('truncate')
    expect(option.legend?.formatter?.('会话')).toMatch(/^会话 {2}\d+\.\d%$/)
    expect(option.series?.[0]?.label?.show).toBe(false)
    expect(option.series?.[0]?.labelLine?.show).toBe(false)
    expect(option.series?.[0]?.center?.[0]).toBe('26%')
    expect(typeof option.tooltip?.formatter).toBe('function')
    expect(option.tooltip?.appendToBody).toBe(true)
    expect((option.tooltip as { borderRadius?: number })?.borderRadius).toBe(12)
    expect(JSON.stringify(option.tooltip)).not.toContain('#1a1d23')
    wrapper.unmount()
  })

  it('axis charts use compact tooltip formatters and append tooltips to body', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const charts = wrapper.findAllComponents({ name: 'VChart' })
    const lineChart = charts.find((c) => {
      const opt = c.props('option') as { series?: { type?: string }[] }
      return opt?.series?.[0]?.type === 'line' && opt?.series?.length === 2
    })
    expect(lineChart).toBeTruthy()
    const option = lineChart!.props('option') as {
      tooltip?: { valueFormatter?: (v: number) => string; appendToBody?: boolean; confine?: boolean }
      yAxis?: { axisLabel?: { formatter?: (v: number) => string } }
    }
    expect(option.tooltip?.appendToBody).toBe(true)
    expect(option.tooltip?.confine).toBe(false)
    expect(option.tooltip?.valueFormatter?.(2_080_982_825)).toBe('2.08B')
    expect(option.yAxis?.axisLabel?.formatter?.(2_500_000_000)).toBe('2.5B')
    wrapper.unmount()
  })

  it('disables non-comparable dimensions and hides bars when none are comparable', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({
      ...sampleData,
      modelRanking: sampleData.modelRanking.slice(0, 1),
    })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-analytics-bars"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not open the drill-down for other bars or bars without a drill key', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n], stubs: { teleport: true } } })
    await flushPromises()
    const barChart = wrapper.findAllComponents({ name: 'VChart' }).find((chart) => {
      const option = chart.props('option') as { series?: { type?: string; stack?: string }[] }
      return option.series?.[0]?.type === 'bar' && option.series?.[0]?.stack === 'total'
    })!
    vi.mocked(api.getGlobalTokenStats).mockClear()
    barChart.vm.$emit('click', { componentType: 'series', name: 'main', data: { other: false } })
    barChart.vm.$emit('click', {
      componentType: 'series',
      name: 'other',
      data: { drill: [{ dim: 'model', key: 'x', name: 'x' }], other: true },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-drill-modal"]').exists()).toBe(false)
    expect(api.getGlobalTokenStats).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('shows cost, cache hit and failed KPI cards', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({
      ...sampleData,
      currency: 'USD',
      kpi: { ...sampleData.kpi, cost: 12.345, costDeltaPct: -5, cacheHitRate: 0.1, failedTotal: 250 },
      unpricedModels: ['opus'],
    })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const cost = wrapper.find('[data-testid="token-analytics-kpi-cost"]')
    expect(cost.text()).toContain('$12.35')
    expect(cost.text()).toContain('▼ 5.0%')
    expect(cost.text()).toContain('1 个模型未定价')
    expect(wrapper.find('[data-testid="token-analytics-kpi-cache"]').text()).toContain('10.0%')
    const failedCard = wrapper.find('[data-testid="token-analytics-kpi-failed"]')
    expect(failedCard.text()).toContain('250')
    expect(failedCard.text()).toContain('5.0%')
    wrapper.unmount()
  })

  it('prompts to configure prices when nothing is priced', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const cost = wrapper.find('[data-testid="token-analytics-kpi-cost"]')
    expect(cost.text()).toContain('未配置单价')
    expect(wrapper.find('[data-testid="token-analytics-cost"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('renders the heatmap and opens a compound drill from the usage structure', async () => {
    const weekHour = Array.from({ length: 7 }, () => Array.from({ length: 24 }, () => 0))
    weekHour[0][9] = 120
    vi.mocked(api.getGlobalTokenStats).mockResolvedValueOnce({
      ...sampleData,
      weekHour,
      tree: [{ key: '_conversation', name: 'Conversation', kind: 'conversation', value: 3000, children: [{ key: 'agent', name: 'agent', kind: 'session', value: 3000 }] }],
    })
    vi.mocked(api.listTokenUsageEvents).mockResolvedValue({ total: 0, page: 1, pageSize: 20, currency: 'USD', items: [] })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n], stubs: { teleport: true } } })
    await flushPromises()
    expect(wrapper.findComponent(TokenUsageStructure).exists()).toBe(true)
    expect(wrapper.find('[data-testid="token-analytics-plot-weekhour"]').findComponent({ name: 'VChart' }).exists()).toBe(true)
    await wrapper.get('[data-testid="token-structure-node"]').trigger('click')
    await flushPromises()
    expect(api.getGlobalTokenStats).toHaveBeenLastCalledWith(expect.objectContaining({ source:'conversation', sessionId:'agent' }), expect.anything())
    expect(wrapper.get('[data-testid="token-drill-breadcrumb"]').text()).toContain('agent')
    wrapper.unmount()
  })

  it('requests a custom date range', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    vi.mocked(api.getGlobalTokenStats).mockClear()
    await wrapper.find('[data-testid="token-analytics-window-custom"]').trigger('click')
    await flushPromises()
    expect(api.getGlobalTokenStats).toHaveBeenLastCalledWith(
      expect.objectContaining({ window: 'custom', from: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/), to: expect.stringMatching(/^\d{4}-\d{2}-\d{2}$/) }),
      expect.anything(),
    )
    const from = wrapper.find('[data-testid="token-analytics-range-from"]')
    ;(from.element as HTMLInputElement).value = '2026-07-01'
    await from.trigger('change')
    const to = wrapper.find('[data-testid="token-analytics-range-to"]')
    ;(to.element as HTMLInputElement).value = '2026-07-03'
    await to.trigger('change')
    wrapper.findComponent<typeof AppSelect>('[data-testid="token-analytics-granularity"]').vm.$emit('update:modelValue', 'hour')
    await flushPromises()
    expect(api.getGlobalTokenStats).toHaveBeenLastCalledWith(
      expect.objectContaining({ window: 'custom', from: '2026-07-01', to: '2026-07-03', granularity: 'hour' }),
      expect.anything(),
    )
    wrapper.unmount()
  })

  it('does not render pie caption text under chart titles', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const text = wrapper.text()
    expect(text).not.toMatch(/agent \d+%/)
    expect(text).not.toMatch(/main \d+%/)
    expect(wrapper.findAll('.text-\\[11px\\].text-txt3').filter((el) => el.text().includes('% · '))).toHaveLength(0)
    wrapper.unmount()
  })

  it('shows empty state when API returns empty', async () => {
    vi.mocked(api.getGlobalTokenStats).mockResolvedValue({ ...sampleData, empty: true, kpi: { ...sampleData.kpi, total: 0 } })
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-analytics-empty"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('defaults to 全部历史 and first request uses window=all (g1.1/g2.2)', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const group = wrapper.find('[data-testid="token-analytics-window"]')
    const labels = group.findAll('button').map((b) => b.text())
    // 自定义 is the last segment of the same control (one segmented style for every range).
    expect(labels).toEqual(['近 24 小时', '近 7 天', '近 30 天', '近 90 天', '全部历史', '自定义'])
    expect(wrapper.find('[data-testid="token-analytics-window-all"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="token-analytics-window-all"]').text()).toBe('全部历史')
    expect(wrapper.find('[data-testid="token-analytics-window-30d"]').attributes('aria-pressed')).toBe('false')
    expect(api.getGlobalTokenStats).toHaveBeenCalledWith(
      expect.objectContaining({ window: 'all' }),
      expect.anything(),
    )
    wrapper.unmount()
  })

  it('keeps model filters defaulting to all (g2.1)', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    expect(wrapper.find('[data-testid="token-analytics-filters"]').exists()).toBe(false)
    await openFilterPopover(wrapper)
    const filters = wrapper.get('[data-testid="token-analytics-filters"]')
    for (const label of ['模型', '状态', '阶段']) expect(filters.text()).toContain(label)
    // Every dimension filter is the shared AppSelect, not a native <select>.
    expect(filters.findAll('select')).toHaveLength(0)
    const selects = filters.findAllComponents(AppSelect)
    expect(selects).toHaveLength(3)
    for (const sel of selects) expect(sel.props('modelValue')).toBe('')
    wrapper.unmount()
  })

  it('puts 近 24 小时 first, still switches windows, and requests window=24h on click (g2.1)', async () => {
    const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
    await flushPromises()
    const group = wrapper.find('[data-testid="token-analytics-window"]')
    const labels = group.findAll('button').map((b) => b.text())
    // 自定义 is the last segment of the same control (one segmented style for every range).
    expect(labels).toEqual(['近 24 小时', '近 7 天', '近 30 天', '近 90 天', '全部历史', '自定义'])
    expect(wrapper.find('[data-testid="token-analytics-window-all"]').attributes('aria-pressed')).toBe('true')

    vi.mocked(api.getGlobalTokenStats).mockClear()
    vi.mocked(api.getGlobalTokenStats).mockResolvedValue({
      ...sampleData,
      window: '24h',
      bucketWidth: 'hour',
      trend: [
        {
          bucket: '2026-07-24T20',
          total: 40,
          conversationTotal: 30,
          inputTokens: 20,
          outputTokens: 10,
          cacheReadTokens: 5,
          cacheWriteTokens: 5,
        },
      ],
    })
    await wrapper.find('[data-testid="token-analytics-window-24h"]').trigger('click')
    await flushPromises()
    expect(api.getGlobalTokenStats).toHaveBeenCalledWith(
      expect.objectContaining({ window: '24h' }),
      expect.anything(),
    )
    expect(wrapper.find('[data-testid="token-analytics-window-24h"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[data-testid="token-analytics-window-all"]').attributes('aria-pressed')).toBe('false')
    const idleWindow = wrapper.get('[data-testid="token-analytics-window-7d"]')
    expect(idleWindow.classes()).toEqual(expect.arrayContaining(['text-txt3', 'hover:text-txt2']))
    expect(idleWindow.classes()).not.toContain('hover:text-txt')
    const chosenWindow = wrapper.get('[data-testid="token-analytics-window-24h"]')
    expect(chosenWindow.classes()).toContain('text-txt')
    expect(chosenWindow.classes()).not.toContain('hover:text-txt')
    expect(chosenWindow.classes()).not.toContain('hover:text-txt2')
    vi.mocked(api.getGlobalTokenStats).mockClear()
    vi.mocked(api.getGlobalTokenStats).mockResolvedValue({ ...sampleData, window: '30d' })
    await wrapper.find('[data-testid="token-analytics-window-30d"]').trigger('click')
    await flushPromises()
    expect(api.getGlobalTokenStats).toHaveBeenCalledWith(
      expect.objectContaining({ window: '30d' }),
      expect.anything(),
    )
    wrapper.unmount()
  })
  describe('redesigned toolbar: 筛选 popover + chips', () => {
    it('keeps the popover closed by default, toggles from the 筛选 button, and closes on outside click', async () => {
      const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] }, attachTo: document.body })
      await flushPromises()
      const btn = wrapper.get('[data-testid="token-analytics-filter-btn"]')
      expect(btn.classes()).toContain('toolbar-control')
      expect(btn.text()).toContain(zh.fxFilter)
      expect(btn.attributes('aria-expanded')).toBe('false')
      expect(wrapper.find('[data-testid="token-analytics-filter-pop"]').exists()).toBe(false)

      await btn.trigger('click')
      expect(btn.attributes('aria-expanded')).toBe('true')
      const pop = wrapper.get('[data-testid="token-analytics-filter-pop"]')
      expect(pop.classes()).toEqual(expect.arrayContaining(['card', 'absolute', 'z-30']))
      // Clicks inside the popover do not close it.
      await pop.trigger('click')
      expect(wrapper.find('[data-testid="token-analytics-filter-pop"]').exists()).toBe(true)

      document.body.click()
      await flushPromises()
      expect(wrapper.find('[data-testid="token-analytics-filter-pop"]').exists()).toBe(false)

      await btn.trigger('click')
      await btn.trigger('click')
      expect(wrapper.find('[data-testid="token-analytics-filter-pop"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('applies a popover selection, shows a removable chip and a count, and clears via the chip', async () => {
      const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
      await flushPromises()
      expect(wrapper.find('[data-testid="token-analytics-filter-chips"]').exists()).toBe(false)
      await openFilterPopover(wrapper)

      vi.mocked(api.getGlobalTokenStats).mockClear()
      wrapper.findComponent<typeof AppSelect>('[data-testid="token-analytics-filter-model"]').vm.$emit('update:modelValue', 'sonnet')
      await flushPromises()
      expect(api.getGlobalTokenStats).toHaveBeenLastCalledWith(expect.objectContaining({ modelKey: 'sonnet' }), expect.anything())
      const chip = wrapper.get('[data-testid="token-analytics-chip-modelKey"]')
      expect(chip.text()).toContain('模型：Sonnet')
      expect(chip.classes()).toEqual(expect.arrayContaining(['chip', 'bg-accent-dim', 'text-accent-2']))
      expect(wrapper.get('[data-testid="token-analytics-filter-btn"]').text()).toContain('1')
      // Each × names the filter it clears.
      expect(wrapper.get('[data-testid="token-analytics-chip-remove-modelKey"]').attributes('aria-label')).toBe('清除筛选：模型：Sonnet')
      // Clamped to the viewport and anchored on the side that keeps it on screen.
      expect(wrapper.get('[data-testid="token-analytics-filter-pop"]').classes()).toEqual(
        expect.arrayContaining(['max-w-[calc(100vw-2rem)]', 'left-0']),
      )

      vi.mocked(api.getGlobalTokenStats).mockClear()
      await wrapper.get('[data-testid="token-analytics-chip-remove-modelKey"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="token-analytics-chip-modelKey"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="token-analytics-filter-chips"]').exists()).toBe(false)
      expect(vi.mocked(api.getGlobalTokenStats).mock.lastCall?.[0]).not.toHaveProperty('modelKey', 'sonnet')
      wrapper.unmount()
    })

    it('anchors the popover right when the button sits at the right edge (one-line toolbar)', async () => {
      const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] }, attachTo: document.body })
      await flushPromises()
      const btn = wrapper.get('[data-testid="token-analytics-filter-btn"]')
      const rect = { left: window.innerWidth - 90, right: window.innerWidth - 10, top: 0, bottom: 32, width: 80, height: 32, x: window.innerWidth - 90, y: 0, toJSON: () => ({}) }
      vi.spyOn(btn.element, 'getBoundingClientRect').mockReturnValue(rect as DOMRect)
      await btn.trigger('click')
      const pop = wrapper.get('[data-testid="token-analytics-filter-pop"]')
      expect(pop.classes()).toContain('right-0')
      expect(pop.classes()).not.toContain('left-0')
      wrapper.unmount()
    })

    it('shows one chip per active dimension and 清除全部 resets every filter', async () => {
      const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
      await flushPromises()
      await openFilterPopover(wrapper)
      wrapper.findComponent<typeof AppSelect>('[data-testid="token-analytics-filter-model"]').vm.$emit('update:modelValue', 'sonnet')
      await flushPromises()
      await openFilterPopover(wrapper)
      wrapper.findComponent<typeof AppSelect>('[data-testid="token-analytics-filter-status"]').vm.$emit('update:modelValue', 'failed')
      await flushPromises()
      const chips = wrapper.get('[data-testid="token-analytics-filter-chips"]')
      expect(chips.find('[data-testid="token-analytics-chip-modelKey"]').text()).toContain('Sonnet')
      expect(chips.find('[data-testid="token-analytics-chip-status"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="token-analytics-filter-btn"]').text()).toContain('2')

      vi.mocked(api.getGlobalTokenStats).mockClear()
      const clearAll = wrapper.get('[data-testid="token-analytics-chips-clear"]')
      expect(clearAll.text()).toBe(zh.fxClearAll)
      await clearAll.trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="token-analytics-filter-chips"]').exists()).toBe(false)
      const last = vi.mocked(api.getGlobalTokenStats).mock.lastCall?.[0] as Record<string, unknown>
      expect(last.modelKey ?? '').toBe('')
      expect(last.status ?? '').toBe('')
      wrapper.unmount()
    })

    it('moves the granularity select into the trend card header', async () => {
      const wrapper = mount(TokenAnalyticsView, { global: { plugins: [i18n] } })
      await flushPromises()
      expect(wrapper.get('[data-testid="token-analytics-controls"]').find('[data-testid="token-analytics-granularity"]').exists()).toBe(false)
      const plot = wrapper.get('[data-testid="token-analytics-plot-lines"]')
      const card = plot.element.closest('section')!
      expect(card.querySelector('[data-testid="token-analytics-granularity"]')).not.toBeNull()
      wrapper.unmount()
    })
  })
})
