<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import {
  fileBadge, FileTypeIcon, referenceIcon, referenceTone, referenceTargetKey, useReferenceSearch,
  type ReferenceExtensionId, type ArtifactReferenceCandidate, type FileBadge, type GitHubReferenceCandidate, type GitHubStateFilter,
  type MessageReference, type ReferenceScope, type ReferenceSearchLane, type ReferenceSource, type ReferenceTab,
  type ScopedReferenceSearch, type ConversationReferenceCandidate,
} from './lib/reference-ui'
import { referenceSourceByTab, visibleReferenceSources } from './lib/reference-ui'

const props = defineProps<{
  /** A session or the new conversation's selected repositories. */
  scope: ReferenceScope
  scopedSearch?: ScopedReferenceSearch
  query: string
  /** Targets already picked in this message; hidden from the list. */
  taken: string[]
  full: boolean
  initialTab?: ReferenceTab
  /** Opens above the composer by default; the home composer opens below. */
  placement?: 'up' | 'down'
}>()
const emit = defineEmits<{ (e: 'pick', ref: MessageReference): void }>()
const { t, locale } = useI18n()

const tab = ref<ReferenceTab>(props.initialTab || 'all')
const ghState = ref<GitHubStateFilter>('open')
/** -1 until the user moves: Enter without a highlight sends the text as typed. */
const sel = ref(-1)
const list = ref<HTMLElement | null>(null)
const content = ref<HTMLElement | null>(null)
const anchor = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const frame = ref<HTMLElement | null>(null)
const tabbar = ref<HTMLElement | null>(null)
const compact = ref(false)
const phone = ref(false)
const search = useReferenceSearch(computed(() => props.scope), props.scopedSearch)
const TABS: ReferenceTab[] = ['all', ...visibleReferenceSources().map((source) => source.tab)]
const ALL_LIMIT = 5
/** Tallest the list grows before it scrolls. */
const MAX_LIST = 270
/** Rows that enter together fade in one after another, capped so a long list does not lag. */
const STAGGER_MS = 22
const STAGGER_MAX = 7

/** Under reduced motion nothing slides, fades or staggers. */
const still = typeof window !== 'undefined' && !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

type Option =
  | { type: 'item'; key: string; ref: MessageReference; icon: string; tone: string; file?: FileBadge; title: string; subtitle: string }
  | { type: 'action'; key: string; label: string; run: () => void }
type Section = { key: Exclude<ReferenceTab, 'all'>; title: string; options: Option[]; loading: boolean; first: boolean; note: string; error: boolean }
/** One keyed row of the list. Keys stay stable across replies so rows are reused, not rebuilt. */
type Row =
  | { type: 'heading'; key: string; kind: Exclude<ReferenceTab, 'all'>; title: string; loading: boolean }
  | { type: 'option'; key: string; option: Option; index: number }
  | { type: 'skeleton'; key: string }
  | { type: 'note'; key: string; text: string; error: boolean }

function conversationOption(item: ConversationReferenceCandidate): Option {
  const when = item.lastActiveAt ? new Date(item.lastActiveAt).toLocaleString() : ''
  const ref: MessageReference = { kind: 'conversation', target: item.target, title: item.title }
  return {
    type: 'item', key: `conversation:${item.target}`, icon: referenceIcon(ref), tone: referenceTone(ref), ref,
    title: item.title || t('pages.conversation.untitled'),
    subtitle: [t(`pages.conversation.reference.sessionStatus.${item.status}`, item.status), when].filter(Boolean).join(' · '),
  }
}

function githubOption(item: GitHubReferenceCandidate): Option {
  const ref: MessageReference = { kind: item.kind, target: item.target, title: item.title, state: item.state, url: item.url }
  return {
    type: 'item', key: `gh:${referenceTargetKey(item)}`, ref, icon: referenceIcon(ref), tone: referenceTone(ref),
    title: `#${item.number} ${item.title}`,
    subtitle: t('pages.conversation.reference.githubSubtitle', {
      repo: item.repo, state: t(`pages.conversation.reference.state.${item.state}`, item.state), n: item.comments,
    }),
  }
}

function artifactOption(item: ArtifactReferenceCandidate): Option {
  const ref: MessageReference = { kind: item.kind, target: item.target, title: item.title }
  const file = fileBadge({ name: item.title, kind: item.fileKind })
  return {
    type: 'item', key: `artifact:${item.target}`, ref, icon: referenceIcon(ref), tone: referenceTone(ref), file,
    title: item.title,
    subtitle: compact.value && item.source ? item.source : [item.source, file.label].filter(Boolean).join(' · '),
  }
}

function laneNote(lane: { loading: boolean; settled: boolean; error: string; incomplete: boolean; hint: string }, count: number) {
  if (lane.error) return lane.error
  if (lane.incomplete) return t('pages.conversation.reference.incomplete')
  if (lane.hint && !count) return t(`pages.conversation.reference.hint.${lane.hint}`)
  if (lane.settled && !count) return t('pages.conversation.reference.noMatch')
  return ''
}

function tabLabel(tab: ReferenceTab) {
  return referenceSourceByTab(tab)?.tabLabel?.(locale.value) || t(`pages.conversation.reference.tabs.${tab}`)
}

const pickerLabel = computed(() =>
  [t('pages.conversation.reference.pickerLabel'), ...TABS.slice(1).map(tabLabel)].join(t('common.listSeparator')),
)

function extensionOptions(source: ReferenceSource, taken: Set<string>): Option[] {
  return search[source.lane as ReferenceExtensionId].items
    .filter(item => item.kind === source.kind && !taken.has(referenceTargetKey(item)))
    .map(({ kind, target, title, subtitle }) => {
      const ref = { kind, target, title }
      return {
        type: 'item', key: referenceTargetKey(ref), icon: referenceIcon(ref), tone: referenceTone(ref),
        ref, title, subtitle: subtitle || '',
      }
    })
}

const optionsFor: Partial<Record<ReferenceSearchLane, (source: ReferenceSource, taken: Set<string>) => Option[]>> = {
  conversation: (_source, taken) => search.conversation.items.filter((item) => !taken.has(item.target)).map(conversationOption),
  github: (source, taken) => search.github.items
    .filter((item) => item.kind === source.kind && !taken.has(referenceTargetKey(item))).map(githubOption),
  discussion: (_source, taken) => search.discussion.items.filter((item) => !taken.has(referenceTargetKey(item))).map(githubOption),
  artifact: (_source, taken) => search.artifact.items.filter((item) => !taken.has(item.target)).map(artifactOption),
}

const sections = computed<Section[]>(() => {
  if (props.full) return []
  const taken = new Set(props.taken)
  const out: Section[] = []
  const add = (key: Exclude<ReferenceTab, 'all'>, name: ReferenceSearchLane, options: Option[], more: boolean) => {
    if (tab.value !== 'all' && tab.value !== key) return
    const lane = search[name]
    if (lane.skipped) return
    const title = tabLabel(key)
    const rows = tab.value === 'all' ? options.slice(0, ALL_LIMIT) : options.slice()
    const failed = !!lane.error || lane.incomplete
    const duplicate = tab.value === 'all' && key === 'pr' && out.some(section => section.key === 'issue' && section.error)
    if (failed && !duplicate && !lane.loading && !lane.paging && !lane.waiting) {
      rows.push({ type: 'action', key: `retry:${key}`, label: t('pages.conversation.reference.retrySearch'),
        run: () => search.retry(name, props.query, tab.value, ghState.value) })
    }
    if (tab.value === 'all' && (options.length > ALL_LIMIT || more)) {
      rows.push({ type: 'action', key: `more:${key}`, label: t('pages.conversation.reference.more', { kind: title }), run: () => setTab(key) })
    } else if (tab.value !== 'all' && more && !lane.error) {
      rows.push({ type: 'action', key: `load:${key}`, label: lane.paging ? t('pages.conversation.reference.loading') : t('pages.conversation.reference.loadMore'),
        run: () => search.loadMore(name, props.query, tab.value, ghState.value) })
    }
    const first = lane.loading && !lane.settled
    if (tab.value === 'all' && !rows.length && !first && !failed && (!lane.hint || key === 'discussion')) return
    out.push({ key, title, options: rows, loading: lane.loading, first, note: laneNote(lane, options.length), error: failed })
  }
  const showGitHub = tab.value !== 'all' || search.github.errorCode !== 'not_found' || !search.discussion.items.length
  for (const source of visibleReferenceSources()) {
    if (source.lane === 'github' && !showGitHub) continue
    const more = !!search[source.lane].nextPage && (source.lane !== 'github' || tab.value === source.tab)
    add(source.tab, source.lane, (optionsFor[source.lane] ?? extensionOptions)(source, taken), more)
  }
  // In "all", one GitHub error or hint is enough; do not repeat it under PR.
  if (tab.value === 'all') {
    const issue = out.find((s) => s.key === 'issue')
    const pr = out.find((s) => s.key === 'pr')
    if (issue && pr && !pr.options.length && pr.note === issue.note) out.splice(out.indexOf(pr), 1)
  }
  return out
})

const options = computed(() => sections.value.flatMap((s) => s.options))
const refreshing = computed(() => sections.value.some((s) => s.loading && !s.first))

const rows = computed<Row[]>(() => {
  if (props.full) return [{ type: 'note', key: 'full', text: t('pages.conversation.reference.full', { n: 5 }), error: false }]
  if (!sections.value.length) return [{ type: 'note', key: 'empty', text: t('pages.conversation.reference.noMatch'), error: false }]
  const out: Row[] = []
  let index = 0
  for (const section of sections.value) {
    if (!compact.value || tab.value === 'all') {
      out.push({ type: 'heading', key: `h:${section.key}`, kind: section.key, title: section.title, loading: section.loading })
    }
    for (const option of section.options) out.push({ type: 'option', key: `o:${option.key}`, option, index: index++ })
    if (section.first && !section.options.length) out.push({ type: 'skeleton', key: `s:${section.key}` })
    else if (section.note && !section.options.length) out.push({ type: 'note', key: `n:${section.key}`, text: section.note, error: section.error })
    else if (section.error) out.push({ type: 'note', key: `e:${section.key}`, text: section.note, error: true })
  }
  return out
})

function refresh() {
  sel.value = -1
  search.search(props.query, tab.value, ghState.value)
}
// Stale rows stay up while a reply loads; when it lands the highlight follows
// its row (or clears), so Enter never picks a row the user did not choose.
watch(options, (next, prev) => {
  if (sel.value < 0 || !prev) return
  const key = prev[sel.value]?.key
  sel.value = key ? next.findIndex((o) => o.key === key) : -1
})
watch([() => props.query, () => JSON.stringify(props.scope)], refresh, { immediate: true })
watch([tab, ghState], refresh)

function setTab(next: ReferenceTab) {
  if (tab.value !== next) void nextTick(() => list.value?.scrollTo?.({ top: 0, behavior: still || compact.value ? 'auto' : 'smooth' }))
  tab.value = next
}

function revealTab() {
  if (compact.value) return
  const bar = tabbar.value
  const active = bar?.querySelector<HTMLElement>('[data-tab-on="true"]')
  if (!bar || !active) return
  const left = active.offsetLeft
  const right = left + active.offsetWidth
  const behavior = still ? 'auto' : 'smooth'
  if (left < bar.scrollLeft) bar.scrollTo?.({ left, behavior })
  else if (right > bar.scrollLeft + bar.clientWidth) bar.scrollTo?.({ left: right - bar.clientWidth, behavior })
}

function optionEl(index: number) {
  return content.value?.querySelector<HTMLElement>(`[data-ref-index="${index}"]`) ?? null
}

/** Top of an option inside the list content; each row wrapper is its own offset parent. */
function topInContent(el: HTMLElement) {
  let top = 0
  for (let n: HTMLElement | null = el; n && n !== content.value; n = n.offsetParent as HTMLElement | null) top += n.offsetTop
  return top
}

/** Keyboard moves keep the highlighted row inside the scroll box. */
function ensureVisible() {
  void nextTick(() => {
    const box = list.value
    const el = optionEl(sel.value)
    if (!box || !el) return
    const pad = 6
    const top = topInContent(el)
    const bottom = top + el.offsetHeight
    const behavior = still ? 'auto' : 'smooth'
    if (top < box.scrollTop + pad) box.scrollTo?.({ top: Math.max(0, top - pad), behavior })
    else if (bottom > box.scrollTop + box.clientHeight - pad) box.scrollTo?.({ top: bottom - box.clientHeight + pad, behavior })
  })
}

/** Arrow keys move the highlight; the first move selects the first or last row. */
function move(delta: number) {
  const n = options.value.length
  if (!n) return
  sel.value = sel.value < 0 ? (delta > 0 ? 0 : n - 1) : (sel.value + delta + n) % n
  ensureVisible()
}

function choose(index: number) {
  const option = options.value[index]
  if (!option) return
  if (option.type === 'action') {
    option.run()
    return
  }
  emit('pick', option.ref)
}

/** Enter: picks only when a row is highlighted; otherwise the caller sends. */
function confirm(): boolean {
  if (sel.value < 0 || !options.value[sel.value]) return false
  choose(sel.value)
  return true
}

function cycleTab(delta: number) {
  const i = TABS.indexOf(tab.value)
  setTab(TABS[(i + delta + TABS.length) % TABS.length]!)
}

type TabCount = { state: 'value' | 'loading' | 'na'; text: string }

/** Never wider than three characters, so the tab keeps its width. */
function countText(n: number, more = false) {
  return n > 99 ? '99+' : String(n) + (more ? '+' : '')
}

/**
 * Each source has a count: the number once known (an
 * older number stays while a new one loads), a spinner until the first one
 * lands, and a dash when it cannot be known.
 */
function tabCount(key: ReferenceTab): TabCount | null {
  if (key === 'all') return null
  const loading: TabCount = { state: 'loading', text: '' }
  const na: TabCount = { state: 'na', text: '—' }
  if (key === 'conversation') {
    const lane = search.conversation
    if (lane.skipped) return na
    if (lane.error || lane.incomplete) return lane.loading ? loading : na
    if (!lane.settled) return loading
    const taken = new Set(props.taken)
    return { state: 'value', text: countText(lane.items.filter((i) => !taken.has(i.target)).length, !!lane.nextPage) }
  }
  if (key !== 'issue' && key !== 'pr') {
    const lane = search[key]
    if (!lane.error && !lane.incomplete && typeof lane.total === 'number') return { state: 'value', text: countText(lane.total) }
    return lane.loading ? loading : na
  }
  // GitHub counts are the same on every tab; loaded rows are never a stand-in.
  const gh = search.github
  if (gh.error || gh.incomplete) return gh.loading ? loading : na
  const total = gh.counts?.[key]
  if (typeof total === 'number') return { state: 'value', text: countText(total) }
  return gh.loading ? loading : na
}

const tabCounts = computed(() => Object.fromEntries(TABS.map((key) => [key, tabCount(key)])) as Record<ReferenceTab, TabCount | null>)
const showsGitHubState = computed(() => visibleReferenceSources().some(source => source.githubSegment && (tab.value === 'all' || tab.value === source.tab)))
const summaryCount = computed(() => {
  if (tab.value === 'all') {
    const shown = options.value.filter(option => option.type === 'item').length
    return shown ? t('pages.conversation.reference.shownCount', { n: shown }) : ''
  }
  const count = tabCounts.value[tab.value]
  return count?.state === 'value'
    ? t('pages.conversation.reference.resultCount', { n: count.text }, count.text === '1' ? 1 : 2)
    : ''
})

function countLabel(count: TabCount) {
  if (count.state === 'loading') return t('pages.conversation.reference.countLoading')
  if (count.state === 'na') return t('pages.conversation.reference.countUnavailable')
  return undefined
}

// Sliding pieces: the highlight block and the tab ink move by transform, and
// jump without a transition the first time they appear.
const highlight = ref({ on: false, jump: true, y: 0, h: 0 })
const ink = ref({ jump: true, x: 0, w: 0 })
const listHeight = ref<{ px: number; jump: boolean } | null>(null)

function placeHighlight() {
  const el = sel.value >= 0 ? optionEl(sel.value) : null
  if (!el) {
    highlight.value = { ...highlight.value, on: false, jump: true }
    return
  }
  highlight.value = { on: true, jump: !highlight.value.on, y: topInContent(el), h: el.offsetHeight }
}

function placeInk() {
  if (compact.value) return
  const el = tabbar.value?.querySelector<HTMLElement>('[data-tab-on="true"]')
  if (!el) return
  ink.value = { jump: !ink.value.w, x: el.offsetLeft, w: el.offsetWidth }
}

function measureList() {
  const el = content.value
  if (!el) return
  listHeight.value = { px: Math.min(el.offsetHeight + 8, MAX_LIST), jump: !listHeight.value }
}

watch([sel, rows], () => void nextTick(placeHighlight), { flush: 'post' })
watch([tab, compact], () => void nextTick(() => {
  placeInk()
  revealTab()
}), { flush: 'post' })

let resize: ResizeObserver | null = null
let tabResize: ResizeObserver | null = null
// On a phone the picker spans the visible screen. Its anchor stays with the
// composer, including the home composer's caret-relative placement.
// Fixed offsets are measured against `frame`, not window.innerHeight: iOS
// Safari shrinks innerHeight to the area above the keyboard while fixed boxes
// stay laid out against the full layout viewport.
function placePhone() {
  if (!phone.value || !anchor.value || !panel.value) return
  const viewport = window.visualViewport
  const top = viewport?.offsetTop ?? 0
  const bottom = top + (viewport?.height ?? window.innerHeight)
  const left = viewport?.offsetLeft ?? 0
  const right = left + (viewport?.width ?? window.innerWidth)
  const box = frame.value?.getBoundingClientRect() ?? { top: 0, left: 0, bottom: window.innerHeight, right: window.innerWidth }
  const y = Math.max(top, Math.min(bottom, anchor.value.getBoundingClientRect().top))
  const down = props.placement === 'down'
  const style = panel.value.style
  style.setProperty('--ref-anchor', `${down ? y - box.top : box.bottom - y}px`)
  style.setProperty('--ref-space', `${Math.max(0, (down ? bottom - y : y - top) - 8)}px`)
  style.setProperty('--ref-left', `${left - box.left}px`)
  style.setProperty('--ref-right', `${box.right - right}px`)
}

function measureTabs() {
  const width = anchor.value?.clientWidth ?? 0
  phone.value = width > 0 && window.innerWidth <= 600
  compact.value = phone.value || (width > 0 && width <= 500)
  placePhone()
  placeInk()
}
onUpdated(placePhone)
onMounted(() => {
  measureTabs()
  window.addEventListener('resize', measureTabs)
  window.addEventListener('scroll', placePhone, true)
  window.visualViewport?.addEventListener('resize', placePhone)
  window.visualViewport?.addEventListener('scroll', placePhone)
  revealTab()
  measureList()
  if (typeof ResizeObserver === 'undefined') return
  if (content.value) {
    resize = new ResizeObserver(() => {
      measureList()
      placeHighlight()
    })
    resize.observe(content.value)
  }
  // A tab can change width while it stays selected (a font landing, the
  // locale changing); the ink follows it.
  tabResize = new ResizeObserver(measureTabs)
  if (anchor.value) {
    tabResize.observe(anchor.value)
    if (anchor.value.offsetParent) tabResize.observe(anchor.value.offsetParent)
  }
  tabbar.value?.querySelectorAll('button').forEach((el) => tabResize!.observe(el))
})
onBeforeUnmount(() => {
  resize?.disconnect()
  tabResize?.disconnect()
  window.removeEventListener('resize', measureTabs)
  window.removeEventListener('scroll', placePhone, true)
  window.visualViewport?.removeEventListener('resize', placePhone)
  window.visualViewport?.removeEventListener('scroll', placePhone)
})

/** New rows fade in a beat after each other. */
let staggered = 0
let staggerReset = 0
function onBeforeEnter(el: Element) {
  const node = el as HTMLElement
  node.style.transitionDelay = `${Math.min(staggered++, STAGGER_MAX) * STAGGER_MS}ms`
  clearTimeout(staggerReset)
  staggerReset = window.setTimeout(() => (staggered = 0))
}
function onAfterEnter(el: Element) {
  ;(el as HTMLElement).style.transitionDelay = ''
}

defineExpose({ move, confirm, cycleTab, setTab })
</script>

<template>
  <div ref="anchor" class="ref-picker-anchor" :class="{ 'ref-picker-anchor--down': placement === 'down', 'ref-picker-anchor--phone': phone }">
    <Teleport to="body" :disabled="!phone">
      <div
        ref="panel"
        class="ref-picker"
        :class="{ 'ref-picker--down': placement === 'down', 'ref-picker--still': still, 'ref-picker--compact': compact, 'ref-picker--phone': phone }"
        data-testid="conversation-reference-picker"
        @mousedown.prevent
      >
        <div class="ref-picker__tabs">
          <div ref="tabbar" class="ref-picker__tabbar" role="group" :aria-label="t('pages.conversation.reference.typeLabel')">
            <span
              class="ref-picker__ink"
              :class="{ 'ref-picker__ink--jump': ink.jump }"
              :style="{ width: `${ink.w}px`, transform: `translateX(${ink.x}px)` }"
              aria-hidden="true"
            />
            <button
              v-for="key in TABS"
              :key="key"
              type="button"
              class="ref-picker__tab"
              :class="{ 'ref-picker__tab--on': tab === key }"
              :aria-pressed="tab === key"
              :data-tab-on="tab === key"
              :data-testid="`conversation-reference-tab-${key}`"
              @click="setTab(key)"
            >
              <span>{{ compact && key === 'conversation' ? t('pages.conversation.reference.chatTab') : tabLabel(key) }}</span>
              <span
                v-if="!compact && tabCounts[key]"
                class="ref-picker__count"
                :class="`ref-picker__count--${tabCounts[key]!.state}`"
                :data-state="tabCounts[key]!.state"
                :aria-label="countLabel(tabCounts[key]!)"
                :title="countLabel(tabCounts[key]!)"
              >
                <Icon v-if="tabCounts[key]!.state === 'loading'" name="spinner" :size="9" />
                <template v-else>{{ tabCounts[key]!.text }}</template>
              </span>
            </button>
          </div>
          <div v-if="!compact && showsGitHubState" class="ref-picker__seg" role="radiogroup" :aria-label="t('pages.conversation.reference.stateLabel')">
            <button
              v-for="s in (['open', 'all'] as const)"
              :key="s"
              type="button"
              role="radio"
              :aria-checked="ghState === s"
              :class="{ 'ref-picker__seg--on': ghState === s }"
              @click="ghState = s"
            >{{ t(`pages.conversation.reference.state.${s}`) }}</button>
          </div>
        </div>
        <div
          ref="list"
          class="ref-picker__list scroll-area"
          role="listbox"
          :aria-label="pickerLabel"
          :class="{ 'ref-picker__list--stale': refreshing, 'ref-picker__list--jump': listHeight?.jump }"
          :style="listHeight ? { height: `${listHeight.px}px` } : undefined"
          :aria-busy="sections.some((s) => s.loading)"
        >
          <div ref="content" class="ref-picker__content">
            <div
              class="ref-picker__hl"
              :class="{ 'ref-picker__hl--on': highlight.on, 'ref-picker__hl--jump': highlight.jump }"
              :style="{ height: `${highlight.h}px`, transform: `translateY(${highlight.y}px)` }"
              aria-hidden="true"
              data-testid="conversation-reference-highlight"
            />
            <TransitionGroup name="ref-row" :css="!still" @before-enter="onBeforeEnter" @after-enter="onAfterEnter">
              <div v-for="row in rows" :key="row.key" class="ref-picker__row" :data-row="row.key">
                <h5 v-if="row.type === 'heading'" class="ref-picker__heading">
                  {{ row.title }}
                  <span v-if="compact && tabCounts[row.kind]?.state === 'value'" class="ref-picker__heading-count">{{ tabCounts[row.kind]?.text }}</span>
                  <span class="ref-picker__spin" :class="{ 'ref-picker__spin--on': row.loading }"><Icon name="spinner" :size="11" /></span>
                </h5>
                <div
                  v-else-if="row.type === 'option' && row.option.type === 'item'"
                  class="ref-picker__opt"
                  role="option"
                  :aria-selected="row.index === sel"
                  :data-ref-index="row.index"
                  :data-testid="`conversation-reference-option-${row.option.ref.target}`"
                  @mousemove="sel = row.index"
                  @click="choose(row.index)"
                >
                  <span class="ref-picker__icon" :class="row.option.tone" :data-icon="row.option.icon">
                    <FileTypeIcon v-if="compact && row.option.file" v-bind="row.option.file" />
                    <Icon v-else :name="row.option.icon" :size="compact ? 18 : 15" />
                  </span>
                  <span class="min-w-0 flex-1">
                    <span class="ref-picker__title block truncate text-[12.5px] text-txt">{{ row.option.title }}</span>
                    <span class="ref-picker__subtitle block truncate text-[11px] text-txt3">{{ row.option.subtitle }}</span>
                  </span>
                </div>
                <div
                  v-else-if="row.type === 'option' && row.option.type === 'action'"
                  class="ref-picker__opt ref-picker__opt--action"
                  :data-ref-action="row.option.key"
                  role="option"
                  :aria-selected="row.index === sel"
                  :data-ref-index="row.index"
                  @mousemove="sel = row.index"
                  @click="choose(row.index)"
                >
                  <span class="ref-picker__icon"><Icon :name="row.option.key.startsWith('load:') ? 'chevron-down' : 'arrow-right'" :size="14" /></span>
                  <span class="text-[12px] text-accent">{{ row.option.label }}</span>
                </div>
                <div v-else-if="row.type === 'skeleton'" class="ref-picker__skeleton" aria-hidden="true"><i /><i /></div>
                <p v-else-if="row.type === 'note'" class="ref-picker__note" :class="{ 'text-err': row.error }">{{ row.text }}</p>
              </div>
            </TransitionGroup>
          </div>
        </div>
        <div v-if="compact && !full && (summaryCount || showsGitHubState)" class="ref-picker__meta">
          <span>{{ summaryCount }}</span>
          <button
            v-if="showsGitHubState"
            type="button"
            role="checkbox"
            :aria-checked="ghState === 'all'"
            :aria-label="t('pages.conversation.reference.includeClosedGitHub')"
            class="ref-picker__closed"
            @click="ghState = ghState === 'open' ? 'all' : 'open'"
          >
            <span class="ref-picker__check" aria-hidden="true"><Icon v-if="ghState === 'all'" name="check" :size="11" /></span>
            {{ t(tab === 'all' ? 'pages.conversation.reference.includeClosedGitHub' : 'pages.conversation.reference.includeClosed') }}
          </button>
        </div>
      </div>
      <div v-if="phone" ref="frame" class="ref-picker-frame" aria-hidden="true" />
    </Teleport>
  </div>
</template>

<style scoped>
.ref-picker-anchor {
  position: absolute;
  inset-inline: 0;
  bottom: calc(100% + 8px);
  height: 0;
  z-index: 40;
}
.ref-picker-anchor--down {
  top: calc(100% + 8px);
  bottom: auto;
}
.ref-picker-anchor--phone.ref-pop-leave-active {
  transition: none;
}
.ref-picker {
  container-type: inline-size;
  --ease-out: cubic-bezier(0.16, 1, 0.3, 1);
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  z-index: 40;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid rgb(var(--c-line-strong));
  border-radius: 12px;
  background: rgb(var(--c-elevated));
  box-shadow: 0 12px 32px rgb(0 0 0 / 0.18);
  transform-origin: bottom center;
  animation: ref-picker-in 200ms var(--ease-out);
  --ref-picker-from: 4px;
}
.ref-picker--down {
  top: 0;
  bottom: auto;
  transform-origin: top center;
  --ref-picker-from: -4px;
}
@keyframes ref-picker-in {
  from {
    opacity: 0;
    transform: translateY(var(--ref-picker-from)) scale(0.985);
  }
}
/* Parents wrap the picker in <Transition name="ref-pop"> for the closing fade. */
.ref-pop-leave-active {
  pointer-events: none;
  transition: opacity 140ms ease, transform 180ms cubic-bezier(0.2, 0.8, 0.2, 1);
}
.ref-pop-leave-to {
  opacity: 0;
  transform: translateY(var(--ref-picker-from)) scale(0.985);
}
.ref-picker__tabs {
  display: flex;
  align-items: center;
  gap: 8px;
  border-bottom: 1px solid rgb(var(--c-line));
  padding: 6px 8px;
  flex-wrap: wrap;
}
.ref-picker__tabbar {
  position: relative;
  display: flex;
  min-width: 0;
  flex: 1 1 max-content;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  scrollbar-width: none;
}
.ref-picker__tabbar::-webkit-scrollbar {
  display: none;
}
.ref-picker__ink {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  border-radius: 7px;
  background: rgb(var(--c-accent-dim));
  box-shadow: inset 0 0 0 1px rgb(var(--c-accent) / 0.4);
  transition: transform 240ms var(--ease-out), width 240ms var(--ease-out);
}
.ref-picker__tab {
  position: relative;
  z-index: 1;
  display: inline-flex;
  height: 24px;
  align-items: center;
  gap: 4px;
  border-radius: 7px;
  padding: 0 9px;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  white-space: nowrap;
  transition: color 180ms ease;
}
.ref-picker__tab:hover {
  color: rgb(var(--c-txt));
}
.ref-picker__tab--on {
  color: rgb(var(--c-txt));
  font-weight: 600;
}
.ref-picker__count {
  display: inline-flex;
  width: 3ch;
  flex: none;
  align-items: center;
  justify-content: center;
  color: rgb(var(--c-txt3));
  font-size: 10.5px;
  font-variant-numeric: tabular-nums;
  font-weight: 400;
}
.ref-picker__count--na {
  opacity: 0.6;
}
.ref-picker__count--loading :deep(svg) {
  animation: ref-picker-spin 0.9s linear infinite;
}
.ref-picker__seg {
  display: inline-flex;
  margin-inline-start: auto;
  border-radius: 7px;
  background: rgb(var(--c-base));
  box-shadow: inset 0 0 0 1px rgb(var(--c-line));
  padding: 2px;
}
.ref-picker__seg button {
  height: 20px;
  border-radius: 5px;
  padding: 0 9px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  white-space: nowrap;
}
.ref-picker__seg .ref-picker__seg--on {
  background: rgb(var(--c-overlay));
  color: rgb(var(--c-txt));
}
/* Phone suggestions share one surface with a tab for each reference type. */
.ref-picker--compact {
  border-color: rgb(var(--c-line));
  border-radius: 14px;
  background: rgb(var(--c-surface));
  box-shadow: 0 6px 22px rgb(0 0 0 / .12), 0 1px 4px rgb(0 0 0 / .06);
}
.ref-picker--phone {
  position: fixed;
  z-index: 60;
  left: calc(var(--ref-left, 0px) + max(8px, env(safe-area-inset-left)));
  right: calc(var(--ref-right, 0px) + max(8px, env(safe-area-inset-right)));
  bottom: var(--ref-anchor);
  max-height: var(--ref-space);
}
.ref-picker-frame {
  position: fixed;
  inset: 0;
  visibility: hidden;
  pointer-events: none;
}
.ref-picker--phone.ref-picker--down {
  top: var(--ref-anchor);
  bottom: auto;
}
.ref-picker--compact .ref-picker__tabs {
  display: block;
  flex: none;
  padding: 0 6px;
}
.ref-picker--compact .ref-picker__tabbar {
  flex-wrap: wrap;
  gap: 0;
  overflow: visible;
}
.ref-picker--compact .ref-picker__tab {
  flex: 1 0 auto;
  justify-content: center;
  min-width: 42px;
  height: 44px;
  padding: 0 3px;
  color: rgb(var(--c-txt2));
  font-size: 13px;
  border-radius: 0;
}
.ref-picker--compact .ref-picker__ink {
  display: none;
}
.ref-picker--compact .ref-picker__tab--on {
  color: rgb(var(--c-accent-2));
}
.ref-picker--compact .ref-picker__tab--on::after {
  position: absolute;
  inset-inline: 6px;
  bottom: 0;
  height: 2px;
  border-radius: 2px;
  background: currentColor;
  content: '';
}
.ref-picker--compact .ref-picker__opt {
  min-height: 52px;
  gap: 10px;
  padding: 7px 10px;
}
.ref-picker--compact .ref-picker__icon {
  width: 26px;
  height: 30px;
  background: transparent;
}
.ref-picker__icon :deep(.file-type-icon) {
  width: 23px;
  height: 28px;
}
.ref-picker--compact .ref-picker__title {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  white-space: normal;
  overflow-wrap: anywhere;
  font-size: 14px;
  line-height: 19px;
}
.ref-picker--compact .ref-picker__subtitle {
  margin-top: 2px;
  font-size: 12px;
  line-height: 16px;
}
.ref-picker--compact .ref-picker__heading {
  padding-inline: 10px;
  font-size: 12px;
}
.ref-picker__heading-count {
  font-weight: 400;
  font-variant-numeric: tabular-nums;
}
.ref-picker__meta {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: space-between;
  min-height: 36px;
  padding-inline: 14px;
  border-top: 1px solid rgb(var(--c-line));
  color: rgb(var(--c-txt3));
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
.ref-picker__closed {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 40px;
  color: rgb(var(--c-txt2));
}
.ref-picker__check {
  display: grid;
  width: 14px;
  height: 14px;
  place-items: center;
  border: 1px solid rgb(var(--c-txt3));
  border-radius: 4px;
}
.ref-picker__closed[aria-checked="true"] .ref-picker__check {
  border-color: rgb(var(--c-accent-2));
  background: rgb(var(--c-accent-2));
  color: rgb(var(--c-surface));
}
.ref-picker--compact button:focus-visible {
  outline: 2px solid rgb(var(--c-accent));
  outline-offset: -3px;
}
@container (max-width: 320px) {
  .ref-picker--compact .ref-picker__tabs { padding-inline: 3px; }
  .ref-picker--compact .ref-picker__tab { min-width: 38px; padding-inline: 2px; font-size: 12px; }
}
.ref-picker__list {
  max-height: 278px;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 2px 6px 6px;
  transition: height 240ms var(--ease-out);
}
.ref-picker__content {
  position: relative;
  transition: opacity 160ms ease;
}
/* Delay the dim so replies that land quickly never flicker. */
.ref-picker__list--stale .ref-picker__content {
  opacity: 0.6;
  transition-delay: 180ms;
}
.ref-picker__row {
  position: relative;
  z-index: 1;
}
.ref-row-move {
  transition: transform 240ms var(--ease-out);
}
.ref-row-enter-active {
  transition: opacity 240ms var(--ease-out), transform 240ms var(--ease-out);
}
.ref-row-enter-from {
  opacity: 0;
  transform: translateY(3px);
}
/* Leaving rows go at once: fading them out would overlap the rows that move or fade in where they stood. */
.ref-row-leave-active {
  display: none;
}
.ref-picker__hl {
  position: absolute;
  z-index: 0;
  top: 0;
  left: 0;
  right: 0;
  border-radius: 8px;
  background: rgb(var(--c-accent) / 0.08);
  opacity: 0;
  pointer-events: none;
  transition: transform 160ms var(--ease-out), height 160ms var(--ease-out), opacity 120ms ease;
}
.ref-picker__hl--on {
  opacity: 1;
}
.ref-picker__hl--jump,
.ref-picker__ink--jump,
.ref-picker__list--jump {
  transition-property: opacity;
}
.ref-picker__spin {
  display: inline-flex;
  margin-left: auto;
  opacity: 0;
  transition: opacity 160ms ease;
}
.ref-picker__spin :deep(svg) {
  animation: ref-picker-spin 0.9s linear infinite;
}
.ref-picker__spin--on {
  opacity: 1;
  transition-delay: 180ms;
}
@keyframes ref-picker-spin {
  to {
    transform: rotate(360deg);
  }
}
.ref-picker__skeleton {
  animation: ref-picker-fade 160ms ease 180ms backwards;
}
@keyframes ref-picker-fade {
  from {
    opacity: 0;
  }
}
.ref-picker__heading {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  padding: 8px 6px 3px;
  color: rgb(var(--c-txt3));
  font-size: 11px;
  font-weight: 600;
}
.ref-picker__opt {
  display: flex;
  cursor: pointer;
  align-items: center;
  gap: 9px;
  border-radius: 8px;
  padding: 6px 7px;
}
.ref-picker__opt--action {
  padding-block: 4px;
}
.ref-picker__icon {
  display: grid;
  width: 26px;
  height: 26px;
  flex: none;
  place-items: center;
  border-radius: 7px;
  background: rgb(var(--c-overlay));
  color: rgb(var(--c-txt2));
}
.ref-picker__icon.ref-tone--open {
  color: rgb(var(--c-ok));
}
.ref-picker__icon.ref-tone--merged {
  color: rgb(var(--c-accent));
}
.ref-picker__icon.ref-tone--closed {
  color: rgb(var(--c-txt3));
}
.ref-picker__opt--action .ref-picker__icon {
  background: none;
  color: rgb(var(--c-accent));
}
.ref-picker__note {
  margin: 0;
  padding: 6px 8px;
  color: rgb(var(--c-txt3));
  font-size: 11.5px;
}
.ref-picker__skeleton {
  display: grid;
  gap: 6px;
  padding: 4px 7px 6px;
}
.ref-picker__skeleton i {
  display: block;
  height: 22px;
  border-radius: 6px;
  background: linear-gradient(90deg, rgb(var(--c-overlay)) 0%, rgb(var(--c-overlay) / 0.45) 50%, rgb(var(--c-overlay)) 100%) 0 0 / 200% 100%;
  animation: ref-picker-shimmer 1.2s linear infinite;
}
.ref-picker__skeleton i:last-child {
  width: 70%;
}
@keyframes ref-picker-shimmer {
  to {
    background-position: -200% 0;
  }
}
.ref-picker--still,
.ref-picker--still * {
  animation: none !important;
  transition: none !important;
}
@media (prefers-reduced-motion: reduce) {
  .ref-picker,
  .ref-picker * {
    animation: none !important;
    transition: none !important;
  }
}
</style>
