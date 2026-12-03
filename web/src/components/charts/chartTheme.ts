/** Shared ECharts chart chrome aligned with Token Analytics (用量统计). */
import { TOKEN_PART_COLORS } from '@/components/token-analytics/tokenStatsShared'
import { analytics, fontSize, radius } from '@/styles/designTokens.json'
import { theme } from '@/lib/shared/theme'
import { fmtCompactTokenCount } from '@/lib/run/tokenUsage'

const CHART_AXIS = {
  axisLine: { show: false },
  axisTick: { show: false },
  axisLabel: { color: '#9aa1ad', fontSize: fontSize.micro },
  splitLine: { lineStyle: { color: '#eef0f3' } },
}

export const CHART_GRID = {
  left: 42,
  right: 12,
  top: 12,
  bottom: 28,
  containLabel: false,
}

/** Axis-chart plot padding used by 用量统计 (room for top-left legend). */
export const STATS_CHART_GRID = {
  left: 56,
  right: 16,
  top: 40,
  bottom: 52,
  containLabel: true,
}

const ECHARTS_TOOLTIP_CLASS = 'token-stats-echarts-tooltip'

type ChartTone = {
  axisLabel: string
  splitLine: string
  legend: string
  pieLabel: string
  heatLow: string
  heatHigh: string
  tooltipBg: string
  tooltipBorder: string
  tooltipText: string
}

/** Light/dark tones for axis, legend, pie labels, heatmap, and tooltip. */
export function chartTone(): ChartTone {
  const dark = theme.value === 'dark'
  return {
    axisLabel: dark ? '#a1a1aa' : analytics.unassigned,
    splitLine: dark ? 'rgba(255,255,255,0.08)' : '#eef0f3',
    legend: dark ? '#a1a1aa' : '#8b8b96',
    pieLabel: dark ? '#d4d4d8' : '#52525b',
    heatLow: dark ? '#1f1f36' : '#efeaff',
    heatHigh: analytics.intensity,
    tooltipBg: dark ? '#27272a' : '#ffffff',
    tooltipBorder: dark ? '#3f3f46' : '#e4e4e7',
    tooltipText: dark ? '#e4e4e7' : '#27272a',
  }
}

export function statsAxis() {
  const tone = chartTone()
  return {
    ...CHART_AXIS,
    axisLabel: { ...CHART_AXIS.axisLabel, color: tone.axisLabel, hideOverlap: true },
    splitLine: { lineStyle: { color: tone.splitLine } },
  }
}

/** Axis-chart legend: top-left squares, matching 用量统计. */
export function statsLegend() {
  return {
    top: 0,
    left: 0,
    itemWidth: 12,
    itemHeight: 8,
    itemStyle: { borderRadius: radius['4'] },
    textStyle: { fontSize: fontSize.caption, color: chartTone().legend },
  }
}

/** Pie/donut legend: vertical, flush right. */
function pieLegend() {
  return {
    show: true,
    orient: 'vertical' as const,
    right: 0,
    top: 'middle' as const,
    type: 'scroll' as const,
    itemWidth: 10,
    itemHeight: 8,
    itemStyle: { borderRadius: radius['4'] },
    textStyle: { fontSize: fontSize.micro, color: chartTone().legend },
  }
}

export function statsTooltip<T extends Record<string, unknown> = Record<string, never>>(extra?: T) {
  const tone = chartTone()
  return {
    borderRadius: radius.card,
    backgroundColor: tone.tooltipBg,
    borderColor: tone.tooltipBorder,
    textStyle: { color: tone.tooltipText, fontSize: fontSize.control },
    confine: false,
    appendToBody: true,
    extraCssText: 'z-index: 1000; border-radius: var(--radius-card);',
    className: ECHARTS_TOOLTIP_CLASS,
    ...(extra ?? ({} as T)),
  }
}

export function axisTooltip<T extends Record<string, unknown> = Record<string, never>>(extra?: T) {
  return statsTooltip({
    trigger: 'axis',
    valueFormatter: (v: number) => fmtCompactTokenCount(v),
    ...(extra ?? ({} as T)),
  })
}

export function pieTooltipFormatter(params: unknown): string {
  const p = params as { name?: string; value?: number; percent?: number }
  const name = p.name ?? ''
  const value = fmtCompactTokenCount(p.value ?? 0)
  const pct = p.percent != null ? p.percent.toFixed(1) : '0'
  return `${name}: ${value} (${pct}%)`
}

export type PieSlice = { name: string; value: number; key?: string; color?: string }

/** Shared pie/donut option: right legend + visible name+percent labels. */
export function pieChartOption(slices: PieSlice[], donut = false) {
  if (!slices.length) return null
  const tone = chartTone()
  const fallbackColors = [TOKEN_PART_COLORS.input, TOKEN_PART_COLORS.output, TOKEN_PART_COLORS.cacheRead, analytics.seriesFallback]
  const colors = slices.map((s, i) => s.color || fallbackColors[i % fallbackColors.length])
  return {
    tooltip: statsTooltip({ trigger: 'item', formatter: pieTooltipFormatter }),
    legend: {
      ...pieLegend(),
      // Name + share live in the legend; outer labels used to overlap it.
      formatter: (name: string) => {
        const total = slices.reduce((a, x) => a + (x.value || 0), 0) || 1
        const v = slices.find((x) => x.name === name)?.value || 0
        return `${name}  ${((v / total) * 100).toFixed(1)}%`
      },
      textStyle: { fontSize: fontSize.caption, color: tone.legend, width: 132, overflow: 'truncate' as const },
    },
    series: [
      {
        type: 'pie' as const,
        radius: donut ? (['44%', '66%'] as [string, string]) : '66%',
        center: ['26%', '50%'],
        data: slices.map((s) => ({
          name: s.name,
          value: s.value,
          key: s.key,
          itemStyle: s.color ? { color: s.color } : undefined,
        })),
        itemStyle: { borderWidth: 0 },
        color: colors,
        label: { show: false },
        labelLine: { show: false },
      },
    ],
  }
}

export function fmtCompactAxis(n: number): string {
  if (n >= 1_000_000_000) return `${(n / 1_000_000_000).toFixed(1)}B`
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`
  return String(n)
}
