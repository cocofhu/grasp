<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppSwitchRow from '@/components/ui/AppSwitchRow.vue'
import Icon from '@/components/ui/Icon.vue'
import { repoShort } from '@plugins/conversation/web/contracts/conversationPrefs'

type Choice = { id: string; label: string; url?: string }
const props = defineProps<{
  choices: Choice[]
  selected: ReadonlySet<string>
  project: boolean
  restricted?: boolean
  loading: boolean
  error: string
}>()
const emit = defineEmits<{ add: []; retry: []; select: [ids: string[], active: boolean] }>()
const { t, locale } = useI18n()
const search = ref<HTMLInputElement>()
const list = ref<HTMLElement>()
const query = ref('')
const selectedOnly = ref(false)
const recentlyAdded = ref<string>()
const term = computed(() => query.value.trim().toLowerCase())
const searchable = computed(() => props.project || props.choices.length > 5)
const initial = new Set(props.selected)
const catalog = computed(() => {
  const names = new Set<string>()
  const duplicates = new Set<string>()
  for (const { label } of props.choices) {
    if (names.has(label)) duplicates.add(label)
    names.add(label)
  }
  const rows = props.choices.map(({ id, label, url }) => {
    const path = url && repoShort(url)
    return {
      id, label, path, duplicate: duplicates.has(label),
      name: label.toLowerCase(), address: [url, path].join(' ').toLowerCase(),
    }
  })
  // Surface the entry repository even if it falls outside the first batch.
  // Keep the order stable as switches change.
  if (rows.length > 5 && initial.size) {
    rows.sort((a, b) => Number(initial.has(b.id)) - Number(initial.has(a.id)))
  }
  const index = rows.findIndex(row => row.id === recentlyAdded.value)
  if (index > 0) rows.unshift(...rows.splice(index, 1))
  return rows
})
const matches = computed(() => catalog.value.filter(row =>
  (!selectedOnly.value || props.selected.has(row.id)) && (row.name.includes(term.value) || row.address.includes(term.value)),
))
const allSelected = computed(() => matches.value.length > 0 && matches.value.every(row => props.selected.has(row.id)))
const bulkLabel = computed(() => {
  if (term.value) return allSelected.value ? 'projects.creation.clearMatches' : 'projects.creation.selectMatches'
  return allSelected.value ? 'projects.creation.clear' : 'projects.creation.selectAll'
})

function toggleMatches() {
  emit('select', matches.value.map(row => row.id), !allSelected.value)
}
function clearSearch() {
  query.value = ''
  search.value?.focus()
}
function escapeSearch(event: KeyboardEvent) {
  if (event.isComposing) {
    event.stopPropagation()
    return
  }
  if (!query.value && !selectedOnly.value) return
  event.preventDefault()
  event.stopPropagation()
  if (query.value) clearSearch()
  else selectedOnly.value = false
}

// Search and bulk actions operate on the full catalog, including unmounted rows.
const pageSize = 24
const limit = ref(pageSize)
const rows = computed(() => matches.value.slice(0, limit.value))
function showMore() {
  limit.value += pageSize
}
function onScroll() {
  const el = list.value
  if (el && limit.value < matches.value.length && el.scrollHeight - el.scrollTop - el.clientHeight < 160) showMore()
}
watch(() => props.selected.size, count => {
  if (!count) selectedOnly.value = false
})
watch([term, selectedOnly, recentlyAdded], () => {
  limit.value = pageSize
  if (list.value) list.value.scrollTop = 0
})
async function revealAdded(id: string) {
  query.value = ''
  selectedOnly.value = false
  recentlyAdded.value = id
  await nextTick()
  list.value?.firstElementChild?.scrollIntoView({ block: 'nearest' })
}
defineExpose({ revealAdded })
</script>

<template>
  <div :class="{ 'repo-section': project }">
    <div class="repo-heading mb-2 flex flex-wrap items-center justify-between gap-1.5" :lang="locale">
      <span class="label !mb-0 flex items-center gap-1.5">{{ t('projects.repositories') }}
        <span v-if="project" class="quantity" :class="{ chosen: selected.size }" aria-live="polite">
          {{ selected.size ? t('projects.creation.selected', { count: selected.size }) : t('projects.optional') }}
        </span>
      </span>
      <div v-if="!restricted" class="actions flex items-center gap-3 text-xs">
        <button v-if="project && choices.length > 1 && matches.length" type="button" class="bulk"
          data-testid="repository-bulk" @click="toggleMatches">{{ t(bulkLabel, { count: matches.length }) }}</button>
        <button v-if="!project || choices.length || error" type="button" class="attach flex items-center gap-1 text-accent-2"
          :aria-label="t('projects.attachRepo')" :title="t('projects.attachRepo')" @click="$emit('add')">
          <Icon name="plus" :size="14" /><span>{{ t('projects.attachRepo') }}</span>
        </button>
      </div>
    </div>
    <div v-if="error" role="alert" class="text-err">
      {{ error }} <button type="button" @click="$emit('retry')">{{ t('common.buttons.retry') }}</button>
    </div>
    <div v-if="choices.length" class="repo-panel border border-line" :class="{ compact: !project }">
      <div v-if="searchable" class="repo-tools">
        <label class="repo-search">
          <Icon name="search" :size="16" :interactive="false" />
          <input ref="search" v-model="query" type="search" data-testid="repository-search"
            :aria-label="t('pages.repositories.search')" :title="t('projects.creation.searchHint')"
            :placeholder="choices.length > 1 ? t('projects.creation.searchCount', { count: choices.length }) : t('pages.repositories.search')"
            autocomplete="off" spellcheck="false" autocapitalize="off"
            @keydown.enter.prevent @keydown.esc="escapeSearch" />
        </label>
        <button v-if="query" type="button" class="clear-search" :aria-label="t('projects.creation.clearSearch')" @click="clearSearch">
          <Icon name="close" :size="14" :interactive="false" />
        </button>
        <button type="button" class="only-selected" data-testid="repository-selected-only" :aria-pressed="selectedOnly"
          :title="t('projects.creation.onlySelected')"
          :disabled="!selected.size" @click="selectedOnly = !selectedOnly">
          <Icon :name="selectedOnly ? 'check' : 'filter'" :size="14" :interactive="false" />
          {{ t('projects.creation.onlySelected') }}
        </button>
        <span class="sr-only" role="status">{{ t('projects.creation.matches', { count: matches.length }) }}</span>
      </div>
      <div ref="list" class="repo-list scroll-area" :class="{ 'divide-y divide-line': !project }"
        :style="{ '--rows': Math.min(choices.length, 5) }" @scroll.passive="onScroll">
        <AppSwitchRow
          v-for="item in rows" :key="item.id"
          role="group" :aria-label="item.label" :model-value="selected.has(item.id)"
          :label="item.label" :description="item.duplicate || !item.name.includes(term) ? item.path : undefined"
          :test-id="'repository-switch-' + item.id"
          :inline-fields="project" :class="project ? 'project-repo' : '[--row-fields-width:248px]'" icon="git"
          @update:model-value="emit('select', [item.id], $event)"
        >
          <slot :id="item.id" :enabled="selected.has(item.id)" />
        </AppSwitchRow>
        <button v-if="rows.length < matches.length" type="button" class="more" @click="showMore">
          {{ t('projects.creation.showMore') }}
        </button>
        <div v-if="!rows.length" class="no-match">
          <Icon name="search" :size="22" :interactive="false" />
          <span>{{ t('pages.repositories.noMatch') }}</span>
          <button v-if="selectedOnly" type="button" @click="selectedOnly = false">{{ t('projects.creation.showAll') }}</button>
          <span v-else class="hint">{{ t('pages.repositories.noMatchHint') }}</span>
        </div>
      </div>
    </div>
    <div v-else-if="project && loading" role="status" class="loading-repos">
      <span class="sr-only">{{ t('common.loading.inProgress') }}</span>
      <AppSkeleton list :rows="3" />
    </div>
    <button v-else-if="project && !error" type="button" class="empty-repos" @click="$emit('add')">
      <Icon name="plus" :size="16" />{{ t('projects.attachRepo') }}
    </button>
    <p v-else-if="!error" class="text-xs text-txt3">{{ t(loading ? 'common.loading.inProgress' : 'projects.noRepo') }}</p>
    <p v-if="!project && choices.length" class="mt-2 text-xs leading-relaxed text-txt3">{{ t('projects.clean') }}</p>
  </div>
</template>

<style scoped>
.repo-section { container-type: inline-size; }
.repo-section .label {
  color: rgb(var(--c-txt));
  font-size: 13px;
  font-weight: 600;
  line-height: 20px;
}
.repo-section .repo-heading { min-height: 26px; }
.actions { margin-left: auto; }
.quantity {
  font-size: 11px;
  font-weight: 500;
  padding: 0 7px;
  border-radius: 6px;
  color: light-dark(#71717d, #aba9b6);
  background: rgb(var(--c-elevated));
}
.quantity.chosen { color: var(--project-ink); background: rgb(var(--c-accent) / .09); }
.repo-heading button { min-height: 26px; }
.repo-section .attach { font-weight: 500; color: var(--project-ink); }
.attach:hover { text-decoration: underline; }
.bulk { display: flex; align-items: center; gap: 12px; color: rgb(var(--c-txt2)); }
.bulk::after { content: ''; height: 12px; width: 1px; background: rgb(var(--c-line-strong)); }
.bulk:hover { color: var(--project-ink); }
.repo-panel {
  --accent: light-dark(#6847dd, #baabff);
  overflow: hidden;
  border-radius: 13px;
}
.repo-panel.compact { border-radius: 9px; }
.repo-tools {
  container-type: inline-size;
  display: flex;
  align-items: center;
  height: 44px;
  padding: 0 10px 0 15px;
  gap: 7px;
  background: light-dark(#fafafd, #24242d);
  border-bottom: 1px solid rgb(var(--c-line));
}
.repo-search {
  display: flex;
  flex: 1;
  align-items: center;
  min-width: 0;
  gap: 9px;
  height: 100%;
  color: rgb(var(--c-txt3));
}
.repo-search input {
  flex: 1;
  min-width: 0;
  height: 100%;
  font-size: 13px;
  color: rgb(var(--c-txt));
  outline: none;
  background: transparent;
  text-overflow: ellipsis;
}
.repo-search input::-webkit-search-cancel-button { appearance: none; }
.repo-search input::placeholder { color: light-dark(#797988, #a7a6b5); }
.repo-search :deep(svg) { flex: none; }
.repo-search:focus-within { color: var(--accent); }
.repo-tools:has(input:focus) {
  background: rgb(var(--c-surface));
  border-color: rgb(var(--c-accent) / .55);
  box-shadow: inset 0 -1px rgb(var(--c-accent) / .08);
}
.clear-search {
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  color: rgb(var(--c-txt3));
}
.clear-search:hover { background: rgb(var(--c-line) / .75); }
.only-selected {
  display: flex;
  align-items: center;
  gap: 5px;
  flex: none;
  padding: 0 8px;
  height: 28px;
  font-weight: 500;
  font-size: 12px;
  color: rgb(var(--c-txt2));
  border-radius: 7px;
}
.only-selected:disabled { color: rgb(var(--c-txt3)); }
.only-selected:enabled:hover, .only-selected[aria-pressed="true"] {
  background: rgb(var(--c-accent) / .1);
  color: var(--accent);
}
.repo-list {
  container-type: inline-size;
  overflow-y: auto;
  overscroll-behavior: contain;
}
.compact:has(.repo-tools) .repo-list { max-height: min(360px, 40dvh); }
.repo-section .repo-list {
  container-type: size;
  --row: 50px;
  --space: max(100px, 86dvh - 384px);
  height: min(calc(var(--rows) * var(--row)), var(--space));
  max-height: round(down, var(--space), var(--row));
}
.project-repo {
  position: relative;
  min-height: var(--row);
  padding-block: 6px;
  gap: 14px;
}
.project-repo :deep([data-icon="git"]) { color: light-dark(#89889b, #9693a9); }
.project-repo:has([aria-checked="true"]) :deep([data-icon="git"]) { color: var(--accent); }
.project-repo :deep([id$="-description"]) {
  margin-top: 1px;
  font-size: 11px;
  color: rgb(var(--c-txt3));
  line-height: 16px;
}
.project-repo + .project-repo::before {
  content: '';
  position: absolute;
  inset: 0 15px auto;
  height: 1px;
  background: rgb(var(--c-line) / .72);
}
.more, .no-match {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  font-size: 12px;
}
.more { width: 100%; padding: 10px; color: var(--accent); }
.no-match { height: 100%; min-height: 50px; flex-direction: column; gap: 5px; color: rgb(var(--c-txt2)); }
.no-match :deep(svg) { color: var(--accent); margin-bottom: 4px; }
.hint { color: rgb(var(--c-txt3)); }
.no-match button { color: var(--accent); }
@container (max-height: 88px) {
  .no-match :deep(svg), .hint { display: none; }
}
@container (max-width: 270px) {
  .only-selected { gap: 0; }
  .only-selected :deep(svg) { display: none; }
}
@container (max-width: 365px) {
  .project-repo { padding-inline: 11px; gap: 9px; }
}
@container (max-width: 380px) {
  .repo-heading:lang(en) .attach {
    justify-content: center;
    width: 26px;
    border-radius: 7px;
    background: rgb(var(--c-accent) / .09);
  }
  .repo-heading:lang(en) .attach span { display: none; }
}
@container (max-width: 280px) {
  .project-repo :deep([data-icon="git"]) { display: none; }
  .repo-heading:lang(en) .quantity { display: none; }
}
.loading-repos { height: min(158px, 37dvh); overflow: hidden; }
.loading-repos :deep(.app-skeleton__row) { height: 46px; border-radius: 10px; }
.empty-repos {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
  min-height: 60px;
  border: 1px dashed rgb(var(--c-accent) / .35);
  border-radius: 12px;
  color: var(--project-ink);
  font-weight: 500;
}
.empty-repos:hover { background: rgb(var(--c-accent) / .06); }
@media (max-width: 430px) {
  .repo-tools { padding-inline: 11px 6px; gap: 4px; }
  .repo-search { gap: 7px; }
  .only-selected { padding-inline: 6px; }
  .repo-section .actions, .bulk { gap: 7px; }
}
@media (max-height: 590px) {
  .repo-section .repo-list { --row: 46px; --space: max(92px, 86dvh - 346px); }
  .repo-section .repo-heading { gap: 2px; margin-bottom: 4px; }
  .repo-heading:has(+ .repo-panel) { row-gap: 0; }
}
@media (prefers-reduced-motion: no-preference) {
  .repo-tools, .only-selected, .quantity { transition: background-color .18s, border-color .18s, color .18s; }
}
</style>
