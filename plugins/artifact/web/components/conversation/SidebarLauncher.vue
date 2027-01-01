<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import SlidingTabs from '@/components/ui/SlidingTabs.vue'
import ArtifactSourcePicker from './ArtifactSourcePicker.vue'

type Tool = { id: string; icon: string; title: string }
const props = defineProps<{ tools: Tool[]; loading: boolean; canOpenUrl: boolean; count: number; hasSources: boolean }>()
const emit = defineEmits<{ open: [id: string]; url: [url: string]; first: [] }>()
const search = defineModel<string>('search', { required: true })
const source = defineModel<string>('source', { required: true })
const list = defineModel<boolean>('list', { required: true })
// The list drawing has wider viewBox margins. Both glyphs occupy about 14px.
const views = [
  { mode: 'list', list: true, icon: 'stage-log', size: 24 },
  { mode: 'cards', list: false, icon: 'stage-resources', size: 18 },
] as const
const { t } = useI18n()
const field = ref<HTMLInputElement>()
const editing = ref(false)
const order = ref<string[]>([])
const hidden = ref<string[]>([])
const storageKey = 'grasp.conversation.shortcuts'
function ids(value: unknown): string[] {
  return Array.isArray(value) ? [...new Set(value.filter(id => typeof id === 'string'))] : []
}
try {
  const saved = JSON.parse(localStorage.getItem(storageKey) || '{}')
  order.value = ids(saved.order)
  hidden.value = ids(saved.hidden)
  list.value = saved.view !== 'cards'
} catch { /* Storage is optional. */ }
watch([order, hidden, list], () => {
  try {
    localStorage.setItem(storageKey, JSON.stringify({ order: order.value, hidden: hidden.value, view: list.value ? 'list' : 'cards' }))
  } catch { /* Keep in-memory preferences. */ }
})
const sorted = computed(() => {
  const all = new Map(props.tools.map(tool => [tool.id, tool]))
  return [...new Set([...order.value, ...all.keys()])].flatMap(id => all.get(id) ?? [])
})
const query = computed(() => search.value.trim().toLowerCase())
const shown = computed(() => sorted.value.filter(tool => editing.value || (query.value
  ? (tool.id + ' ' + tool.title).toLowerCase().includes(query.value)
  : !hidden.value.includes(tool.id))))
const loadingCount = computed(() => {
  if (!props.loading || editing.value || query.value) return 0
  // Either mode can still fill the same slot until the sandbox answers.
  if (hidden.value.includes('browser') && hidden.value.includes('computer')) return 0
  return shown.value.length + 1
})
const url = computed(() => {
  const raw = search.value.trim()
  if (!props.canOpenUrl || !/^https?:\/\/\S+$/i.test(raw)) return ''
  try {
    const parsed = new URL(raw)
    return parsed.username || parsed.password ? '' : parsed.href
  } catch { return '' }
})
function toggle(id: string) {
  hidden.value = hidden.value.includes(id) ? hidden.value.filter(value => value !== id) : [...hidden.value, id]
}
function move(id: string, target: number) {
  const next = sorted.value.map(tool => tool.id)
  const from = next.indexOf(id)
  if (from < 0 || from === target || target < 0 || target >= next.length) return
  next.splice(from, 1)
  next.splice(target, 0, id)
  order.value = [...next, ...order.value.filter(value => !next.includes(value))]
}
function onKey(event: KeyboardEvent, id: string, index: number) {
  if (!editing.value || !['ArrowLeft', 'ArrowUp', 'ArrowRight', 'ArrowDown'].includes(event.key)) return
  event.preventDefault()
  move(id, index + (['ArrowLeft', 'ArrowUp'].includes(event.key) ? -1 : 1))
  const target = event.currentTarget as HTMLElement
  void nextTick(() => target.focus())
}
function submit(event: KeyboardEvent) {
  if (event.isComposing || !query.value || editing.value) return
  if (url.value) emit('url', url.value)
  else if (/^https?:\/\//i.test(query.value)) return
  else if (shown.value.length) emit('open', shown.value[0]!.id)
  else emit('first')
}
defineExpose({ focus: () => field.value?.focus() })
</script>

<template>
  <label class="search">
    <Icon name="search" :size="16" />
    <input ref="field" v-model="search" type="search" data-testid="artifact-grid-search" autocomplete="off"
      class="min-w-0 flex-1 bg-transparent text-[13px] text-txt outline-none"
      :placeholder="t(canOpenUrl ? 'pages.reactArtifactStage.searchUrl' : 'pages.reactArtifactStage.searchAll')"
      :aria-label="t('pages.reactArtifactStage.searchAll')" @keydown.enter.prevent="submit" />
    <kbd class="rounded border border-line px-1.5 text-[11px]">/</kbd>
  </label>
  <button v-if="url" type="button" class="mt-3 flex w-full items-center gap-2 rounded-lg bg-elevated p-3 text-xs text-txt" @click="emit('url', url)">
    <Icon name="globe" :size="15" />{{ t('pages.reactArtifactStage.visit') }}
  </button>
  <section v-if="!query || shown.length">
    <div class="section-title">
      <h3>{{ t(editing ? 'pages.reactArtifactStage.customize' : query ? 'pages.reactArtifactStage.tools' : 'pages.reactArtifactStage.open') }}</h3>
      <button v-if="editing" type="button" class="text-xs text-accent" data-testid="sidebar-done" @click="editing = false">{{ t('pages.reactArtifactStage.done') }}</button>
      <ConversationPickerShell v-else test-id="sidebar-manage" class="manage" :label="t('pages.reactArtifactStage.manage')"
        :panel-width="224" panel-align="end" content-role="group" compact flat>
        <template #trigger><Icon name="more-horizontal" :size="17" /></template>
        <template #label="{ label }"><span class="sr-only">{{ label }}</span></template>
        <template #default="{ close }">
          <div v-for="tool in sorted" :key="tool.id" class="flex items-center">
            <button type="button" class="min-w-0 flex-1" data-picker-opt @click="close(); emit('open', tool.id)">
              <Icon :name="tool.icon" :size="16" />{{ tool.title }}
            </button>
            <button type="button" class="!w-9 justify-center" data-picker-opt :aria-pressed="!hidden.includes(tool.id)"
              :aria-label="t('pages.reactArtifactStage.shortcut', { name: tool.title })" @click="toggle(tool.id)">
              <Icon name="pin" :size="14" :class="hidden.includes(tool.id) ? 'opacity-40' : 'text-accent'" />
            </button>
          </div>
          <button type="button" data-picker-opt data-testid="sidebar-customize" @click="close(false); editing = true">
            <Icon name="grip" :size="16" />{{ t('pages.reactArtifactStage.customize') }}
          </button>
        </template>
      </ConversationPickerShell>
    </div>
    <div v-if="loadingCount" class="tools" :class="{ 'tools-four': loadingCount === 4 }"
      role="status" aria-busy="true" :aria-label="t('common.loading.label')" data-testid="sidebar-tools-loading">
      <div v-for="n in loadingCount" :key="n" class="tool" aria-hidden="true">
        <span class="app-skeleton__block size-4" />
        <span class="app-skeleton__block h-3 w-10" />
      </div>
    </div>
    <div v-else class="tools" :class="{ 'tools-four': shown.length === 4 }">
      <button v-for="(tool, index) in shown" :key="tool.id" type="button" class="tool"
        :data-testid="'react-artifact-card-' + tool.id" :draggable="editing"
        :aria-pressed="editing ? !hidden.includes(tool.id) : undefined"
        @keydown="onKey($event, tool.id, index)" @click="editing ? toggle(tool.id) : emit('open', tool.id)"
        @dragstart="$event.dataTransfer?.setData('application/x-grasp-shortcut', tool.id)"
        @dragover.prevent @drop.prevent="editing && move($event.dataTransfer?.getData('application/x-grasp-shortcut') || '', index)">
        <span class="flex w-full items-center justify-between">
          <Icon :name="editing && !hidden.includes(tool.id) ? 'check' : tool.icon" :size="17" />
          <Icon v-if="editing" name="grip" :size="14" class="text-txt3" />
        </span>
        <span class="max-w-full truncate">{{ tool.title }}</span>
      </button>
    </div>
    <div v-if="editing" class="mt-3 flex items-center justify-between gap-2 text-xs text-txt3">
      {{ t('pages.reactArtifactStage.reorder') }}
      <button class="shrink-0 text-accent" type="button" @click="order = []; hidden = []">{{ t('pages.reactArtifactStage.defaults') }}</button>
    </div>
    <button v-else-if="!loadingCount && !shown.length" type="button" class="text-xs text-txt2" @click="editing = true">{{ t('pages.reactArtifactStage.manage') }}</button>
  </section>
  <div class="section-title flex-wrap">
    <h3 class="whitespace-nowrap">{{ t('pages.reactArtifactStage.libraryTab') }} <span class="ml-1 text-xs font-normal text-txt3">{{ count }}</span></h3>
    <div class="ml-auto flex min-w-0 items-center gap-[5px]">
      <ArtifactSourcePicker v-if="hasSources" v-model="source" />
      <SlidingTabs :value="list" role="group" :aria-label="t('pages.reactArtifactStage.libraryTab')"
        class="view-switch" indicator-class="view-highlight">
        <button v-for="view in views" :key="view.mode" type="button" class="view"
          :aria-pressed="list === view.list" :aria-label="t('pages.reactArtifactStage.' + view.mode)"
          :title="t('pages.reactArtifactStage.' + view.mode)" :data-testid="'sidebar-view-' + view.mode"
          @click="list = view.list">
          <Icon :name="view.icon" :size="view.size" :interactive="false" />
        </button>
      </SlidingTabs>
    </div>
  </div>
</template>

<style scoped>
.search { display: flex; align-items: center; gap: 10px; padding: 0 16px; height: 45px; border: 1px solid rgb(var(--c-line)); color: rgb(var(--c-txt3)); border-radius: 28px; box-shadow: 0 2px 12px var(--ra-shadow); }
.search:focus-within { border-color: rgb(var(--c-accent) / .55); }
.section-title { display: flex; align-items: center; gap: 5px; margin: 26px 0 9px; min-height: 30px; color: rgb(var(--c-txt2)); font-size: 13px; font-weight: 600; }
h3 { margin-right: auto; }
.tools { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 9px; }
.tools-four { grid-template-columns: repeat(2, minmax(0, 1fr)); }
@container (min-width: 400px) { .tools-four { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
@container (min-width: 515px) { .tools { grid-template-columns: repeat(4, minmax(0, 1fr)); } }
@container (max-width: 315px) { .tools { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
.tool { display: flex; flex-direction: column; align-items: flex-start; justify-content: space-between; height: 78px; padding: 14px; border-radius: 14px; background: rgb(var(--c-txt) / .045); color: rgb(var(--c-txt)); font-size: 13px; }
button.tool:hover { background: rgb(var(--c-txt) / .08); }
.tool .app-skeleton__block { background: rgb(var(--c-txt) / .07); border-radius: 4px; }
@media (prefers-reduced-motion: no-preference) {
  button.tool > span { animation: tool-in 140ms ease-out; }
}
@keyframes tool-in { from { opacity: 0; } }
.tool[aria-pressed="false"] { opacity: .55; }
.manage :deep(.conversation-picker__chev) { display: none; }
.manage :deep(.conversation-picker__trigger) { display: grid; place-items: center; width: 28px; height: 28px; border-radius: 7px; color: rgb(var(--c-txt3)); padding: 0; }
.view-switch { display: flex; flex: none; padding: 3px; border-radius: 10px; background: rgb(var(--c-txt) / .055); }
.view-switch :deep(.view-highlight) {
  border-radius: 7px;
  background: light-dark(rgb(var(--c-surface)), rgb(var(--c-txt) / .14));
  box-shadow: 0 0 0 1px rgb(var(--c-txt) / .04), 0 1px 3px var(--ra-shadow-deep);
}
.view {
  display: grid;
  place-items: center;
  width: 32px;
  height: 26px;
  border-radius: 7px;
  color: light-dark(rgb(var(--c-txt3) / .9), rgb(var(--c-txt2)));
}
.view[aria-pressed=true], .view:focus-visible { color: rgb(var(--c-txt)); }
.view:focus-visible { outline: 2px solid rgb(var(--c-accent)); }
@media (hover: hover) {
  .view:hover { color: rgb(var(--c-txt)); }
}
@media (prefers-reduced-motion: no-preference) {
  .view { transition: color var(--dur-ui) ease; }
}
@media (pointer: coarse) {
  .view { width: 40px; height: 40px; }
}
@media (forced-colors: active) {
  .view[aria-pressed=true] { border: 1px solid ButtonText; }
}
</style>
