<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AuditFilterDropdown, { type AuditDdOption } from '@/components/workspace/AuditFilterDropdown.vue'
import Icon from '@/components/ui/Icon.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Pagination from '@/components/ui/Pagination.vue'
import { api } from '@/lib/api/api'
import { formatAuditSummary, prettyAuditPayload } from '@/lib/shared/auditPayload'
import { useBreakpoint } from '@/lib/composables/useBreakpoint'
import { useToast } from '@/lib/composables/useToast'
import { fmtTime } from '@/lib/shared/format'
import type {
  AuditEvent,
  AuditFacetResource,
  AuditFacetSession,
  AuditStats,
} from '@/lib/shared/types'

const props = defineProps<{
  /** Test/demo hook: force the Demo「无权查看」state without a read-only role. */
  forceDenied?: boolean
}>()

const { t } = useI18n()
const toast = useToast()
const detailId = `audit-detail-${useId()}`
const { isMobile } = useBreakpoint()

type Mode = 'session' | 'all'

const loading = ref(false)
const denied = ref(false)
const events = ref<AuditEvent[]>([])
const total = ref(0)
const stats = ref<AuditStats>({ total: 0, mcp: 0, fail: 0 })
const page = ref(1)
const pageSize = ref(10)
const openId = ref<string | null>(null)
const mode = ref<Mode>('session')
const initialized = ref(false)
/** Mobile filter editor: default collapsed (plan g2 / Demo). */
const filtersExpanded = ref(false)

const timeWindow = ref<'24h' | '7d' | '30d'>('24h')
const sessionId = ref('')
const callerKind = ref('')
const resource = ref('')
const search = ref('')

const sessionOptions = ref<AuditFacetSession[]>([])
const resourceOptions = ref<AuditFacetResource[]>([])

const AUDIT_PAGE_SIZE_OPTIONS = [5, 10, 20]

const CALLER_LABEL_KEYS: Record<string, string> = {
  member: 'pages.workspace.audit.callerMember',
  apikey: 'pages.workspace.audit.callerApiKey',
  system: 'pages.workspace.audit.callerSystem',
  external: 'pages.workspace.audit.callerExternal',
}

const sessionDdOptions = computed<AuditDdOption[]>(() =>
  sessionOptions.value.map((r) => ({
    value: r.sessionId,
    label: r.label,
    sub: r.sessionId,
    dot: 'session',
  })),
)

const callerDdOptions = computed<AuditDdOption[]>(() => [
  { value: '', label: t('pages.workspace.audit.filterAll') },
  { value: 'member', label: t('pages.workspace.audit.callerMember'), sub: t('pages.workspace.audit.callerMemberSub') },
  { value: 'apikey', label: t('pages.workspace.audit.callerApiKey'), sub: t('pages.workspace.audit.callerApiKeySub') },
  { value: 'system', label: t('pages.workspace.audit.callerSystem'), sub: t('pages.workspace.audit.callerSystemSub') },
  { value: 'external', label: t('pages.workspace.audit.callerExternal'), sub: t('pages.workspace.audit.callerExternalSub') },
])

const resourceDdOptions = computed<AuditDdOption[]>(() => [
  { value: '', label: t('pages.workspace.audit.filterAll'), dot: '' },
  ...resourceOptions.value.map((r) => {
    const value = r.resource || [r.resourceType, r.resourceId].filter(Boolean).join('/')
    return {
      value,
      label: value,
      sub: r.resourceType || '',
      short: value,
      dot: resDot(value),
    }
  }),
])

const timeDdOptions = computed<AuditDdOption[]>(() => [
  { value: '24h', label: t('pages.workspace.audit.time24h') },
  { value: '7d', label: t('pages.workspace.audit.time7d') },
  { value: '30d', label: t('pages.workspace.audit.time30d') },
])

type Chip = { key: string; label: string; value: string; clearable: boolean }

const chips = computed<Chip[]>(() => {
  const list: Chip[] = []
  if (mode.value === 'all' && callerKind.value) {
    list.push({
      key: 'caller',
      label: t('pages.workspace.audit.colCaller'),
      value: t(CALLER_LABEL_KEYS[callerKind.value] || '') || callerKind.value,
      clearable: true,
    })
  }
  if (resource.value) {
    list.push({
      key: 'resource',
      label: t('pages.workspace.audit.colResource'),
      value: resource.value,
      clearable: true,
    })
  }
  if (search.value.trim()) {
    list.push({
      key: 'search',
      label: t('pages.workspace.audit.filterSearch'),
      value: search.value.trim(),
      clearable: true,
    })
  }
  if (timeWindow.value !== '24h') {
    const lab =
      timeWindow.value === '7d'
        ? t('pages.workspace.audit.time7d')
        : t('pages.workspace.audit.time30d')
    list.push({
      key: 'time',
      label: t('pages.workspace.audit.filterTime'),
      value: lab,
      clearable: true,
    })
  }
  return list
})

const clearableChips = computed(() => chips.value.filter((c) => c.clearable))
const noSessions = computed(() => mode.value === 'session' && initialized.value && sessionOptions.value.length === 0)

const timeWindowLabel = computed(() => {
  if (timeWindow.value === '7d') return t('pages.workspace.audit.time7d')
  if (timeWindow.value === '30d') return t('pages.workspace.audit.time30d')
  return t('pages.workspace.audit.time24h')
})

/** One-line mobile filter summary (plan g2.1/g2.2); not the chips row. */
const filterSummaryText = computed(() => {
  const all = t('pages.workspace.audit.filterAll')
  const resLab = resource.value || all
  const timeLab = timeWindowLabel.value
  if (mode.value === 'session') {
    const sessionLab = sessionId.value
      ? sessionOptions.value.find((r) => r.sessionId === sessionId.value)?.label || shortSession(sessionId.value)
      : t('pages.workspace.audit.noSession')
    return `${t('pages.workspace.audit.colSession')} · ${sessionLab} · ${timeLab} · ${t('pages.workspace.audit.colResource')} ${resLab}`
  }
  const callerLab = callerKind.value
    ? t(CALLER_LABEL_KEYS[callerKind.value] || '') || callerKind.value
    : all
  return `${t('pages.workspace.audit.colCaller')} · ${callerLab} · ${timeLab} · ${t('pages.workspace.audit.colResource')} ${resLab}`
})

function toggleFiltersExpanded() {
  filtersExpanded.value = !filtersExpanded.value
}

function resDot(v: string) {
  if (!v) return ''
  if (v.startsWith('mcp/') || v === 'mcp') return 'mcp'
  if (v.startsWith('session/')) return 'session'
  if (v.startsWith('workspace/') || v === 'workspace') return 'ws'
  if (v.startsWith('audit/')) return 'aud'
  return ''
}

function resGroup(o: AuditDdOption) {
  if (!o.value) return t('pages.workspace.audit.filterAll')
  const i = o.value.indexOf('/')
  return i > 0 ? o.value.slice(0, i) : 'other'
}

function shortSession(id: string) {
  const s = id.trim()
  return s.length > 8 ? s.slice(0, 8) : s
}

function callerLabel(ev: AuditEvent) {
  const kind = ev.callerKind || (ev.unattributable || ev.actor === 'system' ? 'system' : 'member')
  const key = CALLER_LABEL_KEYS[kind]
  return key ? t(key) : kind
}

/** Audit rows often share a minute; seconds keep their order readable. */
function auditTime(iso: string) {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${fmtTime(iso)}:${String(d.getSeconds()).padStart(2, '0')}`
}

/** Demo「类别 / 标识」辅行；缺字段则空，不回退到 action。 */
function resourceAux(ev: AuditEvent) {
  const type = (ev.resourceType || '').trim()
  const id = (ev.resourceId || '').trim()
  if (type && id) return `${type} / ${id}`
  const raw = (ev.resource || '').trim()
  if (!raw || raw === '—') return ''
  const i = raw.indexOf('/')
  if (i > 0 && i < raw.length - 1) {
    return `${raw.slice(0, i)} / ${raw.slice(i + 1)}`
  }
  return ''
}

const statOk = computed(() => Math.max(0, (stats.value.total || 0) - (stats.value.fail || 0)))


function outcomeLabel(ev: AuditEvent) {
  return ev.outcome === 'fail'
    ? t('pages.workspace.audit.outcomeFail')
    : t('pages.workspace.audit.outcomeOk')
}

function resourceText(ev: AuditEvent) {
  return ev.resource || [ev.resourceType, ev.resourceId].filter(Boolean).join('/') || '—'
}

function prettyPayload(payload: Record<string, unknown> | undefined) {
  return prettyAuditPayload(payload)
}

function buildParams() {
  const params: Record<string, string | number | undefined> = {
    time: timeWindow.value,
    resource: resource.value || undefined,
    search: search.value.trim() || undefined,
    page: page.value,
    pageSize: pageSize.value,
  }
  if (mode.value === 'session') {
    params.sessionId = sessionId.value || undefined
  } else {
    params.callerKind = callerKind.value || undefined
  }
  return params
}

async function loadFacets(selectedSession?: string) {
  if (props.forceDenied || denied.value) {
    sessionOptions.value = []
    resourceOptions.value = []
    return
  }
  try {
    const res = await api.listAuditFacets({
      time: timeWindow.value,
      sessionId: selectedSession || (mode.value === 'session' ? sessionId.value || undefined : undefined),
    })
    sessionOptions.value = Array.isArray(res.sessions) ? res.sessions : []
    resourceOptions.value = Array.isArray(res.resources) ? res.resources : []
  } catch (e: any) {
    if (e?.status === 403) {
      denied.value = true
      sessionOptions.value = []
      resourceOptions.value = []
      return
    }
  }
}

async function load(resetPage = false) {
  if (props.forceDenied) {
    denied.value = true
    events.value = []
    total.value = 0
    stats.value = { total: 0, mcp: 0, fail: 0 }
    return
  }
  if (mode.value === 'session' && !sessionId.value) {
    events.value = []
    total.value = 0
    stats.value = { total: 0, mcp: 0, fail: 0 }
    loading.value = false
    return
  }
  if (resetPage) page.value = 1
  loading.value = true
  denied.value = false
  try {
    const result = await api.listAudit(buildParams())
    events.value = result.items
    total.value = result.total
    page.value = result.page
    stats.value = result.stats || {
      total: result.total,
      mcp: events.value.filter((e) => e.action.startsWith('mcp')).length,
      fail: events.value.filter((e) => e.outcome === 'fail').length,
    }
  } catch (e: any) {
    if (e?.status === 403) {
      denied.value = true
      events.value = []
      total.value = 0
      return
    }
    toast.error(e?.message || t('pages.workspace.audit.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function bootstrap() {
  if (props.forceDenied) {
    denied.value = true
    initialized.value = true
    return
  }
  loading.value = true
  await loadFacets()
  if (sessionOptions.value.length > 0) {
    mode.value = 'session'
    sessionId.value = sessionOptions.value[0]!.sessionId
    await loadFacets(sessionId.value)
  } else {
    mode.value = 'session'
    sessionId.value = ''
  }
  initialized.value = true
  await load(true)
}

async function setMode(next: Mode) {
  if (mode.value === next) return
  mode.value = next
  openId.value = null
  page.value = 1
  callerKind.value = ''
  resource.value = ''
  if (next === 'session') {
    await loadFacets()
    if (!sessionId.value && sessionOptions.value.length) {
      sessionId.value = sessionOptions.value[0]!.sessionId
    }
    if (sessionId.value) await loadFacets(sessionId.value)
  } else {
    await loadFacets()
  }
  await load(true)
}

async function onSessionChange(v: string) {
  sessionId.value = v
  resource.value = ''
  openId.value = null
  await loadFacets(v)
  await load(true)
}

function onFilterChange() {
  openId.value = null
  void load(true)
}

let searchTimer: ReturnType<typeof setTimeout> | null = null
function onSearchInput() {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    openId.value = null
    void load(true)
  }, 200)
}

function clearChip(key: string) {
  if (key === 'caller') callerKind.value = ''
  if (key === 'resource') resource.value = ''
  if (key === 'search') search.value = ''
  if (key === 'time') timeWindow.value = '24h'
  void (async () => {
    await loadFacets(mode.value === 'session' ? sessionId.value : undefined)
    await load(true)
  })()
}

function clearOptional() {
  callerKind.value = ''
  resource.value = ''
  search.value = ''
  timeWindow.value = '24h'
  void (async () => {
    await loadFacets(mode.value === 'session' ? sessionId.value : undefined)
    await load(true)
  })()
}

function toggleOpen(id: string) {
  openId.value = openId.value === id ? null : id
}

async function exportAudit() {
  if (denied.value || props.forceDenied) {
    toast.error(t('pages.workspace.audit.exportDenied'))
    return
  }
  try {
    const url = api.exportAuditUrl({
      format: 'json',
      time: timeWindow.value,
      callerKind: mode.value === 'all' ? callerKind.value || undefined : undefined,
      resource: resource.value || undefined,
      sessionId: mode.value === 'session' ? sessionId.value || undefined : undefined,
      search: search.value.trim() || undefined,
    })
    const a = document.createElement('a')
    a.href = url
    a.download = ''
    a.rel = 'noopener'
    document.body.appendChild(a)
    a.click()
    a.remove()
    toast.success(t('pages.workspace.audit.exportStarted', { format: 'JSON' }))
    setTimeout(() => void load(true), 400)
  } catch (e: any) {
    toast.error(e?.message || t('pages.workspace.audit.exportFailed'))
  }
}

function onPageChange(p: number) {
  page.value = p
  openId.value = null
  void load()
}

function onPageSizeChange(size: number) {
  pageSize.value = size || 10
  openId.value = null
  void load(true)
}

async function onTimeChange(v: string) {
  timeWindow.value = v as '24h' | '7d' | '30d'
  openId.value = null
  await loadFacets(mode.value === 'session' ? sessionId.value : undefined)
  if (mode.value === 'session' && sessionId.value && !sessionOptions.value.some((r) => r.sessionId === sessionId.value)) {
    sessionId.value = sessionOptions.value[0]?.sessionId || ''
    if (sessionId.value) await loadFacets(sessionId.value)
  }
  await load(true)
}

watch(
  () => props.forceDenied,
  () => {
    initialized.value = false
    void bootstrap()
  },
)

onMounted(() => {
  void bootstrap()
})

onUnmounted(() => {
})
</script>

<template>
  <div class="audit-panel" data-testid="workspace-audit-panel">
    <div
      v-if="denied || forceDenied"
      class="flex min-h-0 flex-1 flex-col items-center justify-center gap-2 px-6 py-16 text-center"
      data-testid="workspace-audit-denied"
    >
      <div class="text-sm font-semibold text-txt">{{ t('pages.workspace.audit.deniedTitle') }}</div>
      <p class="max-w-md text-[13px] text-txt3">{{ t('pages.workspace.audit.deniedDesc') }}</p>
    </div>

    <template v-else>
      <div class="audit-toolbar">
        <div class="seg" role="group" :aria-label="t('pages.workspace.audit.title')" data-testid="workspace-audit-mode">
          <button type="button" :class="{ on: mode === 'session' }" :aria-pressed="mode === 'session'" data-testid="workspace-audit-mode-session" @click="setMode('session')">
            {{ t('pages.workspace.audit.modeSession') }}
          </button>
          <button type="button" :class="{ on: mode === 'all' }" :aria-pressed="mode === 'all'" data-testid="workspace-audit-mode-all" @click="setMode('all')">
            {{ t('pages.workspace.audit.modeAll') }}
          </button>
        </div>
        <div class="toolbar-end">
          <div class="toolbar-stats" data-testid="workspace-audit-stats">
            <span class="stat-chip" data-testid="workspace-audit-session-count">{{ t('pages.workspace.audit.statTotal') }} <b>{{ stats.total }}</b></span>
            <span class="stat-chip ok">{{ t('pages.workspace.audit.statOk') }} <b>{{ statOk }}</b></span>
            <span class="stat-chip" :class="{ fail: stats.fail }">{{ t('pages.workspace.audit.statFail') }} <b>{{ stats.fail }}</b></span>
            <span class="stat-chip">MCP <b>{{ stats.mcp }}</b></span>
          </div>
          <button type="button" class="btn export-btn" data-testid="workspace-audit-export" @click="exportAudit">
            <Icon name="download" :size="14" />{{ t('pages.workspace.audit.export') }}
          </button>
        </div>
      </div>
      <div class="filters" :class="{ 'filters-mobile': isMobile }" data-testid="workspace-audit-filters">
        <div class="search">
          <Icon name="search" :size="14" />
          <input v-model="search" type="search" :aria-label="t('pages.workspace.audit.filterSearch')" :placeholder="t('pages.workspace.audit.searchPlaceholder')" autocomplete="off" data-testid="workspace-audit-search" @input="onSearchInput" />
        </div>
        <button v-if="isMobile" type="button" class="filter-summary" data-testid="workspace-audit-filter-summary" :aria-expanded="filtersExpanded" @click="toggleFiltersExpanded">
          <Icon name="filter" :size="14" />
          <span class="sum-text">{{ filterSummaryText }}</span>
          <span class="sum-action">{{ filtersExpanded ? t('pages.workspace.audit.filterCollapse') : t('pages.workspace.audit.filterExpand') }}</span>
        </button>
        <div v-show="!isMobile || filtersExpanded" class="filters-editor" :class="{ 'session-filters': mode === 'session' }" data-testid="workspace-audit-filters-editor">
          <AuditFilterDropdown v-if="mode === 'session'" :model-value="sessionId" :label-key="t('pages.workspace.audit.colSession')" :options="sessionDdOptions" searchable :width="320" :block="isMobile" :empty-label="t('pages.workspace.audit.noSession')" test-id="workspace-audit-session" @update:model-value="onSessionChange" />
          <AuditFilterDropdown v-if="mode === 'all'" :model-value="callerKind" :label-key="t('pages.workspace.audit.colCaller')" :options="callerDdOptions" :block="isMobile" :empty-label="t('pages.workspace.audit.filterAll')" test-id="workspace-audit-caller" @update:model-value="(v) => { callerKind = v; onFilterChange() }" />
          <AuditFilterDropdown :model-value="resource" :label-key="t('pages.workspace.audit.colResource')" :options="resourceDdOptions" searchable :width="320" :block="isMobile" :empty-label="t('pages.workspace.audit.filterAll')" :group-by="resGroup" test-id="workspace-audit-resource" @update:model-value="(v) => { resource = v; onFilterChange() }" />
          <AuditFilterDropdown :model-value="timeWindow" :label-key="t('pages.workspace.audit.filterTime')" :options="timeDdOptions" :block="isMobile" test-id="workspace-audit-time" @update:model-value="onTimeChange" />
        </div>
      </div>

      <div v-if="!isMobile && chips.length" class="chips" data-testid="workspace-audit-chips">
        <span v-for="ch in chips" :key="ch.key" class="chip">
          <em>{{ ch.label }}</em>
          <b>{{ ch.value }}</b>
          <button
            v-if="ch.clearable"
            type="button"
            class="x"
            :aria-label="`${t('common.buttons.close')} ${ch.label}`"
            :data-testid="`workspace-audit-chip-clear-${ch.key}`"
            @click="clearChip(ch.key)"
          >
            <Icon name="close" :size="12" />
          </button>
        </span>
        <button
          v-if="clearableChips.length"
          type="button"
          class="linkish"
          data-testid="workspace-audit-clear"
          @click="clearOptional"
        >
          {{ t('pages.workspace.audit.clearFilters') }}
        </button>
      </div>

      <div v-if="loading" class="list-placeholder text-[13px] text-txt2">
        {{ t('pages.workspace.audit.loading') }}
      </div>
      <div
        v-else-if="noSessions"
        class="empty list-placeholder"
        data-testid="workspace-audit-empty-sessions"
      >
        <div class="big">{{ t('pages.workspace.audit.emptySessionsTitle') }}</div>
        <div>
          {{ t('pages.workspace.audit.emptySessionsDesc') }}
          <button type="button" class="linkish" @click="setMode('all')">
            {{ t('pages.workspace.audit.modeAll') }}
          </button>
        </div>
      </div>
      <EmptyState
        v-else-if="!events.length"
        class="list-placeholder"
        data-testid="workspace-audit-empty"
        :title="t('pages.workspace.audit.emptyTitle')"
        :desc="t('pages.workspace.audit.emptyDesc')"
      >
        <button
          v-if="mode === 'session'"
          type="button"
          class="linkish"
          data-testid="workspace-audit-empty-all"
          @click="setMode('all')"
        >
          {{ t('pages.workspace.audit.modeAll') }}
        </button>
      </EmptyState>
      <!-- Mobile event cards (plan g3); shared by session + all modes -->
      <div
        v-else-if="isMobile"
        class="event-cards"
        data-testid="workspace-audit-list"
        data-layout="cards"
      >
        <button
          v-for="ev in events"
          :key="ev.id"
          type="button"
          class="event-card"
          :class="{ open: openId === ev.id, fail: ev.outcome === 'fail' }"
          :data-testid="`workspace-audit-event-${ev.id}`"
          :aria-expanded="openId === ev.id"
          :aria-controls="`${detailId}-${ev.id}`"
          @click="toggleOpen(ev.id)"
        >
          <div class="ec-top">
            <span class="ec-time mono" :title="ev.occurredAt">{{ auditTime(ev.occurredAt) }}</span>
            <span class="outcome" :class="ev.outcome === 'fail' ? 'bad' : 'ok'"><i aria-hidden="true" />{{ outcomeLabel(ev) }}<Icon :interactive="false" name="chevron-down" :size="12" class="event-chevron" :class="{ expanded: openId === ev.id }" /></span>
          </div>
          <div class="ec-sum" :class="{ open: openId === ev.id }">{{ formatAuditSummary(ev) }}</div>
          <div class="ec-row">
            <span class="k">{{ t('pages.workspace.audit.colCaller') }}</span>
            {{ callerLabel(ev) }}
            <span v-if="resourceAux(ev)" class="ec-aux">{{ resourceAux(ev) }}</span>
          </div>
          <div v-if="openId === ev.id" :id="`${detailId}-${ev.id}`" class="ec-detail" @click.stop>
            <div>
              <span class="k">{{ t('pages.workspace.audit.colCaller') }}</span>
              {{ callerLabel(ev) }}
            </div>
            <div>
              <span class="k">{{ t('pages.workspace.audit.colResource') }}</span>
              {{ resourceText(ev) }}
            </div>
            <div v-if="mode === 'all' && ev.sessionId">
              <span class="k">{{ t('pages.workspace.audit.colSession') }}</span>
              <code>{{ ev.sessionId }}</code>
            </div>
            <div>
              <span class="k">action</span>
              <code>{{ ev.action }}</code>
            </div>
            <pre
              class="payload"
              data-testid="workspace-audit-payload"
              v-html="prettyPayload(ev.payload)"
            />
          </div>
          <div v-if="openId === ev.id" class="ec-hint">
            {{
              openId === ev.id
                ? t('pages.workspace.audit.cardCollapseHint')
                : t('pages.workspace.audit.cardExpandHint')
            }}
          </div>
        </button>
      </div>
      <div
        v-else
        class="table-wrap"
        data-testid="workspace-audit-list"
        data-layout="table"
      >
        <table>
          <colgroup><col class="audit-time-col" /><col class="audit-caller-col" /><col /><col class="audit-outcome-col" /></colgroup>
          <thead>
            <tr>
              <th>{{ t('pages.workspace.audit.colTime') }}</th>
              <th>{{ t('pages.workspace.audit.colCaller') }}</th>
              <th>{{ t('pages.workspace.audit.colSummary') }}</th>
              <th>{{ t('pages.workspace.audit.colOutcome') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="ev in events" :key="ev.id">
              <tr
                class="row"
                :class="{ open: openId === ev.id, fail: ev.outcome === 'fail' }"
                :data-testid="`workspace-audit-event-${ev.id}`"
                @click="toggleOpen(ev.id)"
              >
                <td>
                  <div class="time-main mono" :title="ev.occurredAt">{{ auditTime(ev.occurredAt) }}</div>
                </td>
                <td>
                  <span class="caller">{{ callerLabel(ev) }}</span>
                </td>
                <td class="summary">
                  <button type="button" class="summary-main" :title="formatAuditSummary(ev)" :aria-expanded="openId === ev.id" :aria-controls="`${detailId}-${ev.id}`" @click.stop="toggleOpen(ev.id)">{{ formatAuditSummary(ev) }}</button>
                  <div v-if="resourceAux(ev)" class="summary-aux" :title="resourceAux(ev)">{{ resourceAux(ev) }}</div>
                </td>
                <td>
                  <span class="outcome" :class="ev.outcome === 'fail' ? 'bad' : 'ok'"><i aria-hidden="true" />{{ outcomeLabel(ev) }}<Icon :interactive="false" name="chevron-down" :size="12" class="event-chevron" :class="{ expanded: openId === ev.id }" /></span>
                </td>
              </tr>
              <tr v-if="openId === ev.id" :id="`${detailId}-${ev.id}`" class="detail">
                <td colspan="4">
                  <div class="detail-inner" @click.stop>
                    <div class="detail-meta">
                      <span>action <code>{{ ev.action }}</code></span>
                      <span>{{ t('pages.workspace.audit.colResource') }} <code>{{ resourceText(ev) }}</code></span>
                      <span v-if="ev.sessionId">{{ t('pages.workspace.audit.colSession') }} <code>{{ ev.sessionId }}</code></span>
                      <span>{{ t('pages.workspace.audit.colCaller') }} <code>{{ callerLabel(ev) }}</code></span>
                    </div>
                    <pre
                      class="payload"
                      data-testid="workspace-audit-payload"
                      v-html="prettyPayload(ev.payload)"
                    />
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>

      <Pagination
        v-if="!noSessions"
        class="shrink-0"
        :page="page"
        :page-size="pageSize"
        :total="total"
        :loading="loading"
        :page-size-options="AUDIT_PAGE_SIZE_OPTIONS"
        summary-test-id="workspace-audit-pager-info"
        page-size-test-id="workspace-audit-page-size"
        @update:page="onPageChange"
        @update:page-size="onPageSizeChange"
      />
    </template>
  </div>
</template>

<style scoped>
.audit-panel {
  display: flex;
  flex: 1;
  min-width: 0;
  min-height: 0;
  flex-direction: column;
  overflow: hidden;
  container-type: inline-size;
}

.audit-toolbar {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px 24px;
  border-bottom: 1px solid rgb(var(--c-line));
}

.seg {
  display: flex;
  align-self: stretch;
  gap: 24px;
}

.seg button {
  position: relative;
  min-height: 42px;
  padding: 0 0 12px;
  border: 0;
  background: transparent;
  color: rgb(var(--c-txt3));
  font: inherit;
  font-size: 13px;
  cursor: pointer;
}

.seg button:hover:not(.on) {
  color: rgb(var(--c-txt2));
}

.seg button.on {
  color: rgb(var(--c-txt));
  font-weight: 600;
}

.seg button.on::after {
  position: absolute;
  right: 0;
  bottom: -1px;
  left: 0;
  height: 2px;
  border-radius: 2px;
  background: rgb(var(--c-accent));
  content: '';
}

.toolbar-end {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 20px;
  padding-bottom: 10px;
}

.toolbar-stats {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 14px;
}

.stat-chip {
  display: inline-flex;
  align-items: baseline;
  gap: 5px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  white-space: nowrap;
}

.stat-chip b, .stat-chip strong {
  color: rgb(var(--c-txt2));
  font-size: 12px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.stat-chip.ok b, .stat-chip.ok strong {
  color: rgb(var(--c-ok));
}

.stat-chip.fail, .stat-chip.fail b, .stat-chip.fail strong {
  color: rgb(var(--c-err));
}

.btn {
  display: inline-flex;
  min-height: 32px;
  align-items: center;
  justify-content: center;
  gap: 7px;
  padding: 0 10px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  background: rgb(var(--c-surface));
  color: rgb(var(--c-txt2));
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  white-space: nowrap;
}

.btn:hover:not(:disabled) {
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt));
}

.btn:disabled {
  opacity: .4;
  cursor: not-allowed;
}

.filters {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: flex-start;
  gap: 10px;
  padding: 16px 0;
}

.search {
  display: flex;
  min-width: 0;
  max-width: 240px;
  height: 34px;
  flex: 1 1 190px;
  align-items: center;
  gap: 8px;
  padding: 0 10px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 8px;
  background: rgb(var(--c-surface));
}

.search:focus-within {
  border-color: rgb(var(--c-accent) / .65);
  box-shadow: 0 0 0 2px rgb(var(--c-accent) / .1);
}

.search :deep(svg) {
  flex: none;
  color: rgb(var(--c-txt3));
}

.search input {
  width: 100%;
  min-width: 0;
  height: 100%;
  flex: 1;
  padding: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: rgb(var(--c-txt));
  font: inherit;
  font-size: 12px;
}

.search input::placeholder {
  color: rgb(var(--c-txt3));
}

.filters-editor {
  display: flex;
  min-width: 0;
  flex: 4 1 600px;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.filters-editor :deep(.audit-dd) {
  min-width: 0;
  max-width: 100%;
}

.filters-editor :deep(.audit-dd-trig) {
  max-width: 100%;
}

.chips {
  display: flex;
  flex: none;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  padding: 0 0 14px;
}

.chip {
  display: inline-flex;
  max-width: 100%;
  min-height: 26px;
  align-items: center;
  gap: 5px;
  padding: 3px 5px 3px 8px;
  border-radius: 6px;
  background: rgb(var(--c-accent) / .06);
  color: rgb(var(--c-txt2));
  font-size: 11px;
}

.chip em {
  flex: none;
  color: rgb(var(--c-txt3));
  font-style: normal;
}

.chip b {
  min-width: 0;
  overflow: hidden;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.chip .x {
  width: 20px;
  height: 20px;
  flex: none;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: rgb(var(--c-txt3));
  font-size: 14px;
  cursor: pointer;
}

.chip .x:hover {
  background: rgb(var(--c-accent) / .1);
  color: rgb(var(--c-txt));
}

.linkish {
  padding: 3px 5px;
  border: 0;
  background: transparent;
  color: rgb(var(--c-accent));
  font: inherit;
  font-size: 11px;
  cursor: pointer;
}


.table-wrap, .event-cards {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  background: rgb(var(--c-surface));
}

.table-wrap {
  margin-top: 12px;
  border: 1px solid rgb(var(--c-line));
  border-radius: 12px;
}




table {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
  border-spacing: 0;
}

.audit-time-col {
  width: 164px;
}

.audit-caller-col {
  width: 140px;
}

.audit-outcome-col {
  width: 96px;
}

thead:not(.sr-only) th {
  position: sticky;
  top: 0;
  z-index: 2;
  padding: 9px 10px;
  border-bottom: 1px solid rgb(var(--c-line));
  background: rgb(var(--c-surface));
  color: rgb(var(--c-txt3));
  text-align: left;
  font-size: 11px;
  font-weight: 500;
}

thead:not(.sr-only) th:last-child {
  text-align: right;
}

td {
  padding: 9px 10px;
  border-bottom: 1px solid rgb(var(--c-line) / .55);
  vertical-align: middle;
  font-size: 12px;
}

tr.row {
  cursor: pointer;
}

tr.row:hover td {
  background: rgb(var(--c-elevated) / .5);
}

tr.row.open td {
  background: rgb(var(--c-accent) / .045);
}

tr.row.fail td:first-child {
  box-shadow: inset 2px 0 0 rgb(var(--c-err) / .65);
}

.summary {
  min-width: 0;
}

.summary-main {
  display: -webkit-box;
  width: 100%;
  margin: 0;
  padding: 0;
  overflow: hidden;
  border: 0;
  background: transparent;
  color: rgb(var(--c-txt));
  text-align: left;
  font: inherit;
  font-size: 13px;
  line-height: 1.65;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow-wrap: anywhere;
  cursor: pointer;
}

tr.row.open .summary-main {
  -webkit-line-clamp: unset;
}

.summary-aux {
  margin-top: 1px;
  overflow: hidden;
  color: rgb(var(--c-txt3));
  font: 10px/1.6 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono {
  color: rgb(var(--c-txt3));
  font: 11px ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.caller {
  display: -webkit-box;
  overflow: hidden;
  color: rgb(var(--c-txt2));
  font-size: 11px;
  line-height: 1.6;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow-wrap: anywhere;
}

.outcome {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  white-space: nowrap;
  font-size: 11px;
}

.outcome i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: currentColor;
}

.ok {
  color: rgb(var(--c-ok));
}

.bad {
  color: rgb(var(--c-err));
}

.event-chevron {
  color: rgb(var(--c-txt3));
  transition: transform .15s ease;
}

.event-chevron.expanded {
  transform: rotate(180deg);
}

tr.detail td {
  padding: 0;
  border-bottom: 1px solid rgb(var(--c-line));
}

.detail-inner {
  min-width: 0;
  margin: 0 10px 14px 174px;
  padding: 12px 0 0 14px;
  border-left: 2px solid rgb(var(--c-accent) / .3);
}

.detail-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  margin-bottom: 12px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  line-height: 1.8;
  overflow-wrap: anywhere;
}

.detail-meta span {
  min-width: 0;
  max-width: 100%;
}

.detail-meta code, .ec-detail code {
  color: rgb(var(--c-txt2));
  font: 11px ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  overflow-wrap: anywhere;
}

.payload {
  max-width: 100%;
  margin: 0;
  padding: 12px;
  border: 1px solid rgb(var(--c-line) / .6);
  border-radius: 6px;
  background: rgb(var(--c-elevated) / .45);
  color: rgb(var(--c-txt2));
  font: 11px/1.7 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  overflow-x: auto;
}

.list-placeholder {
  display: flex;
  min-height: 150px;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.empty {
  padding: 48px 16px;
  color: rgb(var(--c-txt3));
  text-align: center;
  font-size: 12px;
}

.empty .big {
  color: rgb(var(--c-txt));
  font-size: 14px;
  font-weight: 600;
}

.filter-summary {
  display: flex;
  width: 100%;
  min-height: 44px;
  align-items: center;
  gap: 8px;
  padding: 8px 0;
  border: 0;
  background: transparent;
  color: rgb(var(--c-txt3));
  text-align: left;
  font: inherit;
  cursor: pointer;
}

.sum-text {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sum-action {
  flex: none;
  color: rgb(var(--c-accent));
  font-size: 11px;
}

.filters-mobile {
  flex-direction: column;
  flex-wrap: nowrap;
  align-items: stretch;
  gap: 4px;
}

.filters-mobile .search {
  width: 100%;
  max-width: none;
  height: 44px;
  min-height: 44px;
  flex: none;
}

.filters-mobile .filters-editor {
  display: grid;
  width: 100%;
  flex: none;
  grid-template-columns: repeat(2,minmax(0,1fr));
  align-items: stretch;
  gap: 8px;
  padding: 8px 0;
}

.filters-mobile .filters-editor :deep(.audit-dd:first-child), .filters-mobile .filters-editor.session-filters :deep(.audit-dd:last-child) {
  grid-column: 1 / -1;
}

.event-cards {
  display: flex;
  flex-direction: column;
}

.event-card {
  display: block;
  width: 100%;
  flex: none;
  padding: 14px 2px;
  border: 0;
  border-bottom: 1px solid rgb(var(--c-line) / .65);
  border-radius: 0;
  background: transparent;
  color: rgb(var(--c-txt));
  text-align: left;
  font: inherit;
  cursor: pointer;
}

.event-card:hover {
  background: rgb(var(--c-elevated) / .4);
}

.event-card.open {
  background: rgb(var(--c-accent) / .035);
}

.event-card.fail {
  box-shadow: inset 2px 0 0 rgb(var(--c-err) / .65);
  padding-left: 10px;
}

.ec-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.ec-sum {
  display: -webkit-box;
  margin-top: 7px;
  overflow: hidden;
  color: rgb(var(--c-txt));
  font-size: 13px;
  line-height: 1.75;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow-wrap: anywhere;
}

.ec-sum.open {
  display: block;
  -webkit-line-clamp: unset;
}

.ec-row {
  margin-top: 5px;
  color: rgb(var(--c-txt2));
  font-size: 11px;
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.ec-row .k {
  margin-right: 5px;
  color: rgb(var(--c-txt3));
}

.ec-aux {
  display: block;
  max-width: 100%;
  overflow: hidden;
  color: rgb(var(--c-txt3));
  font: 10px/1.7 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ec-detail {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid rgb(var(--c-line));
  color: rgb(var(--c-txt2));
  font-size: 11px;
  line-height: 1.8;
  overflow-wrap: anywhere;
}

.ec-detail .k {
  margin-right: 6px;
  color: rgb(var(--c-txt3));
}

.ec-detail .payload {
  margin-top: 10px;
  text-align: left;
}

.ec-hint {
  margin-top: 8px;
  color: rgb(var(--c-txt3));
  font-size: 10px;
}

.seg button:focus-visible, .btn:focus-visible, .linkish:focus-visible, .filter-summary:focus-visible, .summary-main:focus-visible, .event-card:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / .6);
  outline-offset: -2px;
  border-radius: 4px;
}

@container (max-width:780px) {
  .filters:not(.filters-mobile) .search {
    max-width: none;
    flex-basis: 100%;
  }
  .filters:not(.filters-mobile) .filters-editor {
    flex-basis: 100%;
  }
  .audit-toolbar {
    gap: 10px;
  }
  .toolbar-end {
    gap: 12px;
  }
  .toolbar-stats {
    gap: 10px;
  }
  .detail-inner {
    margin-left: 10px;
  }
  .audit-time-col {
    width: 150px;
  }
  .audit-caller-col {
    width: 100px;
  }
}

@media (max-width:767px) {
  .audit-toolbar {
    align-items: flex-start;
  }
  .seg {
    gap: 18px;
  }
  .seg button {
    min-height: 44px;
    padding-bottom: 10px;
    font-size: 12px;
  }
  .toolbar-end {
    display: contents;
  }
  .toolbar-stats {
    width: 100%;
    order: 2;
    padding-bottom: 12px;
  }
  .export-btn {
    min-height: 44px;
    margin-top: 2px;
  }
  .filters {
    padding: 12px 0;
  }
  .chip .x {
    min-width: 28px;
    min-height: 28px;
  }
}

@media (prefers-reduced-motion:reduce) {
  .event-chevron {
    transition: none;
  }
}

:deep(.audit-mask) {
  color: rgb(var(--c-warn));
}
</style>
