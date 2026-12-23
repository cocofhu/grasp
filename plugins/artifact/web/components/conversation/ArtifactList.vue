<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { fmtTime } from '@/plugins/api/shared/format'
import { sessionSectionTitle } from '../../lib/conversation/artifactGroups'
import {
  artifactFriendlyNameKey,
  artifactTechnicalDisplayName,
} from '../../lib/conversation/reactArtifactPreview'
import { downloadZip } from '@/plugins/api/shared/downloadZip'
import { api } from '../../lib/api/api'
import { useToast } from '@/plugins/api/composables/useToast'
import type { Artifact } from '@/plugins/api/shared/types'
import type { SessionSection } from '../../lib/conversation/artifactGroups'
import { startReferenceDrag } from '@plugins/conversation/web/contracts/artifact-host'

const props = withDefaults(
  defineProps<{
    artifacts: Artifact[]
    sessionSections?: SessionSection[]
    activeId?: string | null
    scope?: 'session' | 'platform'
    serverSearch?: boolean
    search?: string
    groupTotal?: number
    matchTotal?: number
    headerTitle?: string
    headerSubtitle?: string
    emptyText?: string
    hideCount?: boolean
    hideSearch?: boolean
  }>(),
  {
    activeId: null,
    sessionSections: () => [],
    scope: 'session',
    serverSearch: false,
    search: '',
    groupTotal: undefined,
    matchTotal: undefined,
    headerTitle: '',
    headerSubtitle: '',
    emptyText: '',
    hideCount: false,
    hideSearch: false,
  },
)

const emit = defineEmits<{
  (e: 'select', artifact: Artifact): void
  (e: 'update:search', value: string): void
}>()

const { t } = useI18n()
const toast = useToast()

const artFilter = ref('')
const collapsedSessions = ref<Set<string>>(new Set())
const packingSessions = ref<Set<string>>(new Set())
const scrollEl = ref<HTMLElement | null>(null)

/** Rows drag as a reference to the revision they show. */
function onDragStart(a: Artifact, event: DragEvent) {
  startReferenceDrag(event, { kind: 'artifact', target: a.id, title: a.name, revision: a.revision })
}

const kindIcon: Record<string, string> = { markdown: 'doc', json: 'doc', yaml: 'doc', html: 'dashboard' }

function defaultHeaderTitle() {
  return props.scope === 'platform' ? t('pages.artifactList.platform') : t('pages.artifactList.session')
}

function defaultEmptyText() {
  return props.scope === 'platform' ? t('pages.artifactList.emptyPlatform') : t('pages.artifactList.emptySession')
}

function sessionLabel(sec: SessionSection): string {
  return sessionSectionTitle(sec.sessionTitle, sec.sessionId)
}

function effectiveSearch(): string {
  return props.serverSearch ? props.search.trim() : artFilter.value.trim()
}

function artifactFriendlyName(a: Artifact): string {
  const key = artifactFriendlyNameKey(a.name)
  return key ? t(key) : ''
}

function artifactDisplayName(a: Artifact): string {
  return artifactFriendlyName(a) || artifactTechnicalDisplayName(a.name)
}

function matchArt(a: Artifact, label: string): boolean {
  if (props.serverSearch) return true
  const q = artFilter.value.trim().toLowerCase()
  if (!q) return true
  return (
    a.name.toLowerCase().includes(q) ||
    artifactFriendlyName(a).toLowerCase().includes(q) ||
    label.toLowerCase().includes(q)
  )
}

const headerCount = computed(() => {
  if (props.serverSearch && props.groupTotal != null) return props.groupTotal
  return props.artifacts.length
})

const visibleMatchCount = computed(() => {
  if (props.serverSearch) return props.matchTotal ?? props.artifacts.length
  if (props.scope !== 'platform' || !props.sessionSections.length) return props.artifacts.length
  let count = 0
  for (const sec of props.sessionSections) {
    const label = sessionLabel(sec)
    count += sec.items.filter((a) => matchArt(a, label)).length
  }
  return count
})

const matchCountLabel = computed(() => {
  const q = effectiveSearch()
  if (!q) return ''
  if (props.serverSearch) {
    if (props.matchTotal == null || props.groupTotal == null) return ''
    if (props.matchTotal >= props.groupTotal) return ''
    return t('pages.artifactList.matchCount', { n: props.matchTotal })
  }
  if (visibleMatchCount.value === props.artifacts.length) return ''
  return t('pages.artifactList.matchCount', { n: visibleMatchCount.value })
})

const platformListEmpty = computed(() => {
  if (!props.artifacts.length) {
    if (props.serverSearch && effectiveSearch()) {
      return t('pages.artifactList.noMatchingArtifacts')
    }
    return props.emptyText || defaultEmptyText()
  }
  if (!props.serverSearch && artFilter.value.trim() && visibleMatchCount.value === 0) {
    return t('pages.artifactList.noMatchingArtifacts')
  }
  return ''
})

const visibleSessionSections = computed(() => {
  const sections = props.sessionSections
  if (props.serverSearch || props.scope !== 'platform') return sections
  const q = artFilter.value.trim()
  if (!q) return sections
  return sections.filter((sec) => {
    const label = sessionLabel(sec)
    return sec.items.some((a) => matchArt(a, label))
  })
})

function isSessionCollapsed(sessionId: string): boolean {
  return collapsedSessions.value.has(sessionId)
}

function isPacking(sessionId: string): boolean {
  return packingSessions.value.has(sessionId)
}

function toggleSession(sessionId: string) {
  const next = new Set(collapsedSessions.value)
  if (next.has(sessionId)) next.delete(sessionId)
  else next.add(sessionId)
  collapsedSessions.value = next
}

function expandAllSessions() {
  collapsedSessions.value = new Set()
}

function collapseAllSessions() {
  collapsedSessions.value = new Set(props.sessionSections.map((s) => s.sessionId))
}

function sessionCountLabel(sec: SessionSection): string {
  const items = sec.items
  if (props.serverSearch) return String(items.length)
  const label = sessionLabel(sec)
  const q = artFilter.value.trim()
  if (!q) return String(items.length)
  const matched = items.filter((a) => matchArt(a, label)).length
  return `${matched}/${items.length}`
}

async function packSession(sec: SessionSection, event: Event) {
  event.stopPropagation()
  event.preventDefault()
  if (!sec.items.length || isPacking(sec.sessionId)) return
  const next = new Set(packingSessions.value)
  next.add(sec.sessionId)
  packingSessions.value = next
  try {
    const { blob, filename } = await api.packSessionArtifacts(sec.sessionId)
    downloadZip(blob, filename)
  } catch {
    toast.error(t('pages.artifactList.packFailed'))
  } finally {
    const done = new Set(packingSessions.value)
    done.delete(sec.sessionId)
    packingSessions.value = done
  }
}

function onSearchInput(event: Event) {
  const value = (event.target as HTMLInputElement).value
  if (props.serverSearch) {
    emit('update:search', value)
    return
  }
  artFilter.value = value
}

function scrollToTop() {
  if (scrollEl.value) scrollEl.value.scrollTop = 0
}

defineExpose({ scrollToTop })

watch(
  () => props.artifacts,
  () => {
    if (props.serverSearch) {
      collapsedSessions.value = new Set()
      return
    }
    artFilter.value = ''
    collapsedSessions.value = new Set()
  },
)

watch(artFilter, (q) => {
  if (props.serverSearch || props.scope !== 'platform') return
  if (!q.trim()) {
    expandAllSessions()
    return
  }
  const next = new Set(collapsedSessions.value)
  for (const sec of props.sessionSections) {
    const label = sessionLabel(sec)
    if (sec.items.some((a) => matchArt(a, label))) next.delete(sec.sessionId)
  }
  collapsedSessions.value = next
})

watch(
  () => props.search,
  (q) => {
    if (!props.serverSearch || !q.trim()) return
    const next = new Set(collapsedSessions.value)
    for (const sec of props.sessionSections) {
      next.delete(sec.sessionId)
    }
    collapsedSessions.value = next
  },
)
</script>

<template>
  <div class="artifact-directory flex h-full min-h-0 min-w-0 flex-col">
    <div class="artifact-list-header">
      <div class="artifact-list-heading">
        <h2 class="min-w-0 truncate text-xs font-medium text-txt2">{{ headerTitle || defaultHeaderTitle() }}</h2>
        <span v-if="!hideCount" class="artifact-list-count">{{ headerCount }}</span>
        <span v-if="matchCountLabel" class="text-[11px] text-txt3">{{ matchCountLabel }}</span>
        <div v-if="scope === 'platform' && sessionSections.length" class="ml-auto flex shrink-0 items-center gap-1">
          <button type="button" class="artifact-list-fold-action" @click="expandAllSessions">{{ t('pages.artifactList.expandAll') }}</button>
          <button type="button" class="artifact-list-fold-action" @click="collapseAllSessions">{{ t('pages.artifactList.collapseAll') }}</button>
        </div>
      </div>
      <p v-if="headerSubtitle" class="mt-1 text-[11px] leading-5 text-txt3">{{ headerSubtitle }}</p>
      <label v-if="scope === 'platform' && !hideSearch" class="artifact-search">
        <Icon name="search" :size="14" />
        <input :value="serverSearch ? search : artFilter" type="search" :aria-label="t('pages.artifactList.artSearchPlaceholder')" :placeholder="t('pages.artifactList.artSearchPlaceholder')" @input="onSearchInput" />
      </label>
    </div>
    <div ref="scrollEl" class="scroll-area min-h-0 flex-1 overflow-y-auto px-2 pb-3">
      <div v-if="platformListEmpty || (!artifacts.length && scope === 'session')" class="px-2 py-8 text-center text-[12px] text-txt3">
        {{ platformListEmpty || emptyText || defaultEmptyText() }}
      </div>

      <template v-else-if="scope === 'platform' && sessionSections.length">
        <div v-for="sec in visibleSessionSections" :key="sec.sessionId" class="artifact-session-section">
          <div class="artifact-session-heading">
            <button
              type="button"
              class="flex min-h-9 min-w-0 flex-1 items-center gap-1.5 px-1 text-left text-[11px] font-medium text-txt3 transition hover:text-txt2"
              :class="isSessionCollapsed(sec.sessionId) ? 'collapsed' : ''"
              :aria-expanded="!isSessionCollapsed(sec.sessionId)"
              @click="toggleSession(sec.sessionId)"
            >
              <Icon :interactive="false"
                name="chevron-down"
                :size="12"
                class="ui-fold-chevron shrink-0 text-txt3"
                :class="isSessionCollapsed(sec.sessionId) ? '-rotate-90' : ''"
              />
              <span class="min-w-0 flex-1 truncate" :title="sec.sessionTitle?.trim() || sec.sessionId">{{ sessionLabel(sec) }}</span>
              <span class="shrink-0 text-[11px] tabular-nums text-txt3">{{ sessionCountLabel(sec) }}</span>
            </button>
            <button
              type="button"
              class="artifact-session-pack"
              :class="isPacking(sec.sessionId) ? 'opacity-80' : ''"
              data-testid="artifact-session-pack"
              :data-session-id="sec.sessionId"
              :disabled="!sec.items.length || isPacking(sec.sessionId)"
              :title="!sec.items.length ? t('pages.artifactList.packEmptyDisabled') : undefined"
              :aria-label="isPacking(sec.sessionId) ? t('pages.artifactList.packing') : t('pages.artifactList.pack')"
              @click="packSession(sec, $event)"
            >
              <Icon name="download" :size="12" class="shrink-0" />
              <span>{{ isPacking(sec.sessionId) ? t('pages.artifactList.packing') : t('pages.artifactList.pack') }}</span>
            </button>
          </div>
          <div class="ui-fold" :class="{ 'is-open': !isSessionCollapsed(sec.sessionId) }">
            <div class="ui-fold-inner">
            <button
              v-for="a in sec.items"
              v-show="matchArt(a, sessionLabel(sec))"
              :key="a.id"
              type="button"
              class="artifact-file-row"
              data-testid="artifact-list-row"
              :data-artifact-id="a.id"
              :aria-current="activeId === a.id ? 'true' : undefined"
              :class="{ 'is-active': activeId === a.id }"
              draggable="true"
              @click="emit('select', a)"
              @dragstart="onDragStart(a, $event)"
            >
              <div class="artifact-file-icon">
                <Icon :name="kindIcon[a.kind] || 'doc'" :size="16" />
              </div>
              <div class="min-w-0 flex-1">
                <div class="artifact-file-name" :title="a.name">{{ artifactDisplayName(a) }}</div>
                <div class="artifact-file-meta">
                  <span v-if="artifactFriendlyName(a)">{{ artifactTechnicalDisplayName(a.name) }} · </span>{{ fmtTime(a.createdAt).slice(5) }}
                </div>
              </div>
            </button>
            </div>
          </div>
        </div>
      </template>

      <template v-else>
        <button
          v-for="a in artifacts"
          :key="a.id"
          type="button"
              class="artifact-file-row"
              data-testid="artifact-list-row"
              :data-artifact-id="a.id"
              :aria-current="activeId === a.id ? 'true' : undefined"
          :class="{ 'is-active': activeId === a.id }"
          draggable="true"
          @click="emit('select', a)"
          @dragstart="onDragStart(a, $event)"
        >
          <div class="artifact-file-icon">
            <Icon :name="kindIcon[a.kind] || 'doc'" :size="16" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="artifact-file-name" :title="a.name">{{ artifactDisplayName(a) }}</div>
            <div class="artifact-file-meta">
              <span v-if="artifactFriendlyName(a)">{{ artifactTechnicalDisplayName(a.name) }} · </span>
              {{ fmtTime(a.createdAt).slice(5) }}
            </div>
          </div>
        </button>
      </template>
    </div>
  </div>
</template>

<style scoped>
.artifact-list-header { flex: none; border-bottom: 1px solid rgb(var(--c-line) / .7); padding: 12px; }
.artifact-list-heading { display: flex; min-width: 0; align-items: center; gap: 7px; }
.artifact-list-count { flex: none; color: rgb(var(--c-txt3)); font-size: 11px; font-variant-numeric: tabular-nums; }
.artifact-list-fold-action { min-height: 28px; border-radius: 5px; padding: 3px 5px; color: rgb(var(--c-txt3)); font-size: 11px; white-space: nowrap; }
.artifact-list-fold-action:hover { background: rgb(var(--c-txt) / .04); color: rgb(var(--c-txt2)); }
.artifact-search { display: flex; min-width: 0; height: 34px; align-items: center; gap: 7px; margin-top: 10px; border: 1px solid rgb(var(--c-line)); border-radius: 7px; padding: 0 9px; color: rgb(var(--c-txt3)); }
.artifact-search:focus-within { border-color: rgb(var(--c-accent) / .5); }
.artifact-search input { width: 100%; min-width: 0; background: transparent; color: rgb(var(--c-txt)); font-size: 12px; outline: none; }
.artifact-session-section + .artifact-session-section { margin-top: 12px; }
.artifact-session-heading { display: flex; width: 100%; min-height: 38px; align-items: center; gap: 6px; padding: 3px 1px 0; }
.artifact-session-pack { display: inline-flex; min-height: 28px; flex: none; align-items: center; gap: 4px; border-radius: 5px; padding: 3px 6px; color: rgb(var(--c-txt3)); font-size: 11px; line-height: 18px; }
.artifact-session-pack:hover { background: rgb(var(--c-txt) / .04); color: rgb(var(--c-txt)); }
.artifact-session-pack:disabled { cursor: not-allowed; opacity: .45; }
.artifact-file-row { position: relative; display: flex; width: 100%; min-width: 0; min-height: 54px; align-items: center; gap: 10px; border-bottom: 1px solid rgb(var(--c-line) / .5); padding: 9px 10px; text-align: left; transition: background-color var(--dur-ui); }
.artifact-file-row:hover { background: rgb(var(--c-txt) / .025); }
.artifact-file-row.is-active { background: rgb(var(--c-txt) / .05); }
.artifact-file-row.is-active::before { position: absolute; top: 12px; bottom: 12px; left: 0; width: 2px; background: rgb(var(--c-txt2) / .65); content: ''; }
.artifact-file-row:focus-visible { outline: 2px solid rgb(var(--c-accent) / .55); outline-offset: -2px; }
.artifact-file-icon { display: flex; width: 18px; height: 22px; flex: none; align-items: center; justify-content: center; color: rgb(var(--c-txt3)); }
.artifact-file-name { overflow: hidden; color: rgb(var(--c-txt)); font-size: 12px; font-weight: 500; line-height: 19px; text-overflow: ellipsis; white-space: nowrap; }
.artifact-file-meta { overflow: hidden; margin-top: 2px; color: rgb(var(--c-txt3)); font-size: 11px; line-height: 16px; text-overflow: ellipsis; white-space: nowrap; }
@media (prefers-reduced-motion: reduce) {
  .artifact-file-row { transition: none; }
}
</style>
