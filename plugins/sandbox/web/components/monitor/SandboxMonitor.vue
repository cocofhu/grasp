<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import { DataZoomComponent, GridComponent, TooltipComponent } from 'echarts/components'
import { renderedTheme } from '@/plugins/api/shared/theme'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import type { components } from '@/plugins/api/schemas'
import { req } from '@/plugins/api/transport/httpCore'

use([CanvasRenderer, LineChart, DataZoomComponent, GridComponent, TooltipComponent])
type WindowData = components['schemas']['ProjectMetricsWindow']
const props = defineProps<{ projectId: string; compact?: boolean }>()
const emit = defineEmits<{ navigate: [key: string] }>()
const { t } = useI18n()
const labels = (key: string) => t('pages.sandboxMonitor.' + key)
const range = ref(15)
const interval = ref<[number, number]>()
const metric = ref('cpu')
const metrics = ['cpu', 'memory', 'disk', 'rx', 'tx']
const palette = ['#0b9b87', '#6783dc', '#d69244', '#6a8fbc', '#c16b96']
const data = ref<WindowData>()
const loading = ref(true)
const error = ref('')
const custom = ref(false)
function localTime(ms: number) {
  return new Date(ms - new Date(ms).getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
const start = ref(localTime(Date.now() - 3600000))
const end = ref(localTime(Date.now()))
// During a rolling upgrade older servers may still include a previous
// instance's last value in the summary. Match the newest sample time.
const latestAt = computed(() => Math.max(data.value?.points.at(-1)?.at ?? 0,
  ...Object.values(data.value?.summary ?? {}).map(stat => stat.lastAt)))
function current(name: string) {
  const stat = data.value?.summary[name]
  return stat && stat.lastAt >= latestAt.value ? stat : undefined
}
function isStale(name: string) {
  const stat = current(name)
  return stat && Date.now() - stat.lastAt > 45000
}
const stats = computed(() => {
  const window = data.value
  const name = metric.value
  if (!window || window.summary[name]) return window?.summary[name]
  // A missing current value does not erase the measured part of the range.
  const history = window.points.flatMap(point => point.values[name] ?? [])
  if (!history.length) return
  const peak = history.reduce((a, b) => b.peak > a.peak ? b : a)
  const duration = history.reduce((n, p) => n + p.duration, 0)
  const total = history.reduce((n, p) => n + p.avg * p.duration, 0)
  return { avg: duration ? total / duration : history[0].avg, duration, peak: peak.peak, peakAt: peak.peakAt }
})
const color = computed(() => palette[metrics.indexOf(metric.value)])
const fmt = (v?: number, key = metric.value) => {
  if (v == null) return '—'
  if (key === 'rx' || key === 'tx') return v >= 1048576 ? (v / 1048576).toFixed(1) + ' MiB/s' : (v / 1024).toFixed(1) + ' KiB/s'
  return v.toFixed(1) + '%'
}
const duration = (n: number) => {
  const [key, divisor] = n < 60 ? ['minutes', 1] as const : n < 1440 ? ['hours', 60] as const : ['days', 1440] as const
  return t('pages.sandboxMonitor.' + key, { n: n / divisor })
}

let timer: number | undefined
let controller: AbortController | undefined
async function load(silent = false) {
  clearTimeout(timer)
  controller?.abort()
  const current = controller = new AbortController()
  const now = Date.now()
  const [from, to] = interval.value ?? [now - range.value * 60000, now]
  error.value = ''
  if (!silent) {
    loading.value = true
    data.value = undefined
  }
  try {
    const suffix = props.compact ? '/summary' : '?from=' + from + '&to=' + to
    const result = await req<WindowData>('/projects/' + encodeURIComponent(props.projectId) + '/sandbox/metrics' + suffix, { signal: current.signal })
    if (current.signal.aborted) return
    data.value = result
    if (!interval.value) timer = window.setTimeout(() => load(true), 10000)
  } catch {
    if (!current.signal.aborted) error.value = labels('error')
  } finally {
    if (!current.signal.aborted) loading.value = false
  }
}
onMounted(() => load())
onBeforeUnmount(() => { clearTimeout(timer); controller?.abort() })
function choose(n: number) {
  custom.value = false
  interval.value = undefined
  range.value = n
  void load()
}
function apply(from: number, to: number) {
  if (!(from < to && from >= Date.now() - 30 * 86400000 && to <= Date.now() + 60000)) {
    error.value = labels('range')
    return
  }
  range.value = 0
  custom.value = true
  start.value = localTime(from)
  end.value = localTime(to)
  interval.value = [from, to]
  void load()
}
function zoom(payload: unknown) {
  const event = payload as { start?: number; end?: number; batch?: { start: number; end: number }[] }
  const d = data.value
  const { start, end } = event.batch?.[0] ?? event
  if (!d || start == null || end == null || end - start >= 99.9) return
  const at = (p: number) => Math.round(d.from + (d.to - d.from) * p / 100)
  if (at(end) - at(start) >= 60000) apply(at(start), at(end))
}
const chart = computed(() => {
  const dark = renderedTheme.value === 'dark'
  const d = data.value
  const points: [number, number | null][] = []
  for (const p of d?.points ?? []) {
    const prev = points.at(-1)
    if (prev && d && p.at - prev[0] > 2 * d.step) points.push([prev[0] + d.step, null])
    points.push([p.at, p.values[metric.value]?.avg ?? null])
  }
  const text = dark ? '#abb1ba' : '#707784'
  const lines = dark ? '#353640' : '#ebeef1'
  return {
    animation: false, color: [color.value],
    grid: { left: 10, top: 20, bottom: 62, right: 20, containLabel: true },
    tooltip: { trigger: 'axis', valueFormatter: (v: number) => fmt(v) },
    dataZoom: [{ type: 'slider', bottom: 9, height: 23, realtime: false, borderColor: lines, textStyle: { color: text } }],
    xAxis: { type: 'time', min: d?.from, max: d?.to, axisLine: { show: false }, axisLabel: { color: text, hideOverlap: true } },
    yAxis: { type: 'value', min: 0, axisLabel: { color: text, formatter: (v: number) => fmt(v) }, splitLine: { lineStyle: { color: lines, type: 'dashed' } } },
    series: [{ type: 'line', data: points, name: labels(metric.value), connectNulls: false, showSymbol: points.length < 3, areaStyle: { opacity: .09 } }],
  }
})
</script>
<template>
  <section class="monitor" :aria-busy="loading">
    <div v-if="!compact" class="section-heading">
      <h2>{{ labels('title') }}</h2>
      <div class="ranges">
        <button v-for="n in [15,60,360,1440,10080]" :key="n" :aria-pressed="range === n" @click="choose(n)">{{ duration(n) }}</button>
        <button :aria-pressed="custom" @click="custom = !custom">{{ labels('custom') }}</button>
      </div>
    </div>
    <form v-if="custom" class="range-form" @submit.prevent="apply(Date.parse(start), Date.parse(end))">
      <input type="datetime-local" v-model="start" :aria-label="labels('fromTime')" />
      <input type="datetime-local" v-model="end" :aria-label="labels('toTime')" />
      <AppButton type="submit">{{ labels('apply') }}</AppButton>
      <AppButton type="button" @click="choose(15)">{{ labels('reset') }}</AppButton>
    </form>
    <div class="panel">
      <div class="numbers">
        <button v-for="(name, i) in (compact ? metrics.slice(0,3) : metrics)" :key="name"
          :style="{ '--color': palette[i] }" :aria-pressed="!compact && name === metric"
          @click="compact ? emit('navigate', 'sandbox.monitor') : metric = name">
          <span>{{ labels(name) }}</span>
          <strong v-if="loading" class="app-skeleton__block h-6 w-14" />
          <strong v-else>{{ fmt(current(name)?.last, name) }}</strong>
          <small v-if="!interval && isStale(name)">{{ labels('stale') }}</small>
        </button>
        <button v-if="compact" :aria-label="labels('title')" @click="emit('navigate', 'sandbox.monitor')"><Icon name="chevron-right" :size="16" /></button>
      </div>
      <div v-if="error" class="empty-row" role="alert">{{ error }} <AppButton @click="load()">{{ t('projects.hub.retry') }}</AppButton></div>
      <template v-if="!compact">
        <div v-if="loading" class="chart app-skeleton__block" />
        <div v-else-if="!stats || !data" class="chart empty-row">{{ labels('empty') }}</div>
        <template v-else>
          <div class="stats">
            <span>{{ labels('avg') }} <b>{{ fmt(stats.avg) }}</b></span>
            <span>{{ labels('peak') }} <b>{{ fmt(stats.peak) }}</b> · {{ new Date(stats.peakAt).toLocaleString() }}</span>
            <span>{{ labels('coverage') }} <b>{{ Math.min(100, Math.round(100*stats.duration/(data.to-data.from))) }}%</b></span>
            <span>{{ labels('step') }} <b>{{ data.step / 1000 }}s</b></span>
          </div>
          <VChart class="chart" :option="chart" autoresize @datazoom="zoom" />
        </template>
      </template>
    </div>
    <p v-if="!compact">{{ labels('scope') }}</p>
  </section>
</template>
<style scoped>
.monitor { container-type:inline-size; min-width:0 }
.section-heading,.ranges,.range-form,.stats,.numbers { display:flex; flex-wrap:wrap; align-items:center; gap:10px }
.ranges { gap:3px; padding:3px; background:var(--soft); border-radius:9px }
button { font-size:13px; color:var(--muted); transition:background-color .15s }
.ranges button,.range-form input { padding:6px 10px; border-radius:7px }
.range-form { margin-bottom:12px }
.range-form input { min-width:0; max-width:100%; color:inherit; background:var(--soft); border:1px solid var(--line) }
.ranges button[aria-pressed=true] { background:light-dark(white,#34353b); box-shadow:0 1px 3px #0001; color:inherit }
.numbers { gap:0; align-items:stretch }
.numbers button { flex:1; display:grid; align-content:center; text-align:left; gap:6px; min-width:0; padding:17px var(--pad); border-bottom:2px solid transparent }
.numbers button:hover { background:var(--soft) }
.numbers button[aria-pressed=true] { border-color:var(--color); background:color-mix(in srgb,var(--color) 6%, transparent) }
.numbers button:last-child:has(svg) { flex:none; padding-inline:10px }
.numbers span::before { content:''; display:inline-block; border-radius:50%; background:var(--color); width:7px; height:7px; margin-right:7px }
.numbers strong { font-size:clamp(15px,2cqi,22px); font-variant-numeric:tabular-nums; color:rgb(var(--c-txt)) }
.stats { padding:14px var(--pad); border-top:1px solid var(--line); justify-content:space-between }
.stats,p { font-size:12px; color:var(--muted) }
p { margin-top:12px }
.stats b { color:rgb(var(--c-txt)); margin-left:5px }
.chart { width:100%; height:clamp(245px,36vh,440px) }
@container (max-width:680px) {
 .numbers button { padding:12px 8px; font-size:11px; overflow-wrap:anywhere }
 .numbers button:nth-last-child(n+5),.numbers button:nth-last-child(n+5) ~ button { flex-basis:33% }
}
</style>
