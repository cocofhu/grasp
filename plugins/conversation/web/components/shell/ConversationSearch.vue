<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { relTime } from '@/plugins/api/shared/format'
import ConversationStatusDot from '../../contracts/ConversationStatusDot.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import ConversationSearchPreview from './ConversationSearchPreview.vue'
import { useConversationSearch } from './useConversationSearch'

const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const router = useRouter()
const {
  text, query, pattern, groups, rows, projectId, loading, unavailable, refresh,
  messageError, searching, cursor, loadMessages,
} = useConversationSearch()
const input = ref<HTMLInputElement>()
const results = ref<HTMLElement>()
const selected = ref('')
const active = computed(() => loading.value ? undefined : rows.value.find(r => r.session.id === selected.value) ?? rows.value[0])
const media = window.matchMedia('(max-width: 529px)')
const compact = ref(media.matches)
const showPreview = ref(false)
function resize() { compact.value = media.matches }
media.addEventListener('change', resize)
onBeforeUnmount(() => media.removeEventListener('change', resize))

watch([query, projectId], () => {
  selected.value = ''
  showPreview.value = false
  if (results.value) results.value.scrollTop = 0
})

// Background sidebar refreshes can reorder chats while the user is reading.
watch(active, row => {
  if (row) selected.value = row.session.id
}, { immediate: true })

function parts(value: string) {
  return pattern.value ? value.split(pattern.value) : [value]
}
function choose(id: string) {
  selected.value = id
  if (compact.value) {
    showPreview.value = true
    input.value?.blur()
  } else input.value?.focus({ preventScroll: true })
}
function back() {
  showPreview.value = false
  nextTick(() => input.value?.focus({ preventScroll: true }))
}
function clear() {
  text.value = ''
  back()
}
function openChat() {
  if (!active.value) return
  const id = active.value.session.id
  emit('close')
  void router.push('/conversations/' + encodeURIComponent(id))
}
function onKeydown(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) {
    event.stopPropagation()
    return
  }
  if (event.key === 'Escape' && compact.value && showPreview.value) {
    event.preventDefault()
    event.stopPropagation()
    back()
    return
  }
  if (event.target !== input.value || !active.value) return
  if (event.key === 'Enter') {
    event.preventDefault()
    if (compact.value && !showPreview.value) choose(active.value.session.id)
    else openChat()
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const at = rows.value.indexOf(active.value)
    const count = rows.value.length
    selected.value = rows.value[(at + (event.key === 'ArrowDown' ? 1 : -1) + count) % count].session.id
    nextTick(() => results.value?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' }))
  }
}
</script>

<template>
  <AppModal open :width="1050" flush-body body-overflow="hidden" trap-focus close-on-esc
    :close-label="t('common.buttons.close')" @close="emit('close')">
    <template #header>
      <span class="sr-only">{{ t('nav.findChat') }}</span>
      <Icon :name="loading ? 'spinner' : 'search'" :interactive="false" :size="20" class="shrink-0 text-txt3" />
      <input
        ref="input" v-model="text" autofocus type="text" maxlength="128" autocomplete="off" spellcheck="false"
        class="min-w-0 flex-1 bg-transparent px-3 py-3 text-base text-txt outline-none placeholder:text-txt3"
        :aria-label="t('nav.findChat')" :placeholder="t('shell.chatSearch.placeholder')"
        role="combobox" aria-autocomplete="list" aria-controls="chat-search-results" :aria-expanded="!compact || !showPreview"
        :aria-activedescendant="active && (!compact || !showPreview) ? 'chat-hit-' + active.session.id : undefined"
        data-testid="chat-search-input" @keydown="onKeydown"
      />
      <button v-if="text" v-hover-ink type="button" class="grid size-8 shrink-0 place-items-center rounded-lg text-txt3"
        :aria-label="t('shell.chatSearch.clear')" @click="clear"><Icon name="close" :size="14" /></button>
    </template>
    <template #close>
      <span v-if="compact" class="whitespace-nowrap text-[13px]">{{ t('common.buttons.cancel') }}</span>
      <kbd v-else aria-hidden="true" class="rounded border border-line px-1 text-xs text-txt3">Esc</kbd>
    </template>
    <div class="chat-search" :class="{ compact }" data-testid="chat-search">
      <section v-show="!compact || !showPreview" class="flex min-h-0 min-w-0 flex-col border-line min-[530px]:border-r">
        <div ref="results" class="scroll-area min-h-0 flex-1 overflow-y-auto overscroll-contain p-2.5">
          <div id="chat-search-results" role="listbox" :aria-label="t('nav.findChat')" :aria-busy="loading">
            <div v-if="loading" class="app-skeleton" aria-hidden="true" data-testid="chat-results-loading">
              <div v-for="width in [71,57,82,64,47,76,59,69]" :key="width" class="placeholder-row">
                <i class="app-skeleton__block" />
                <div>
                  <div class="app-skeleton__block h-3" :style="{ width: width + '%' }" />
                  <div class="app-skeleton__block mt-2 h-2" :style="{ width: (width / 2) + '%' }" />
                </div>
                <i class="app-skeleton__block h-2" />
              </div>
            </div>
            <template v-else-if="!unavailable && rows.length">
              <div v-for="group in groups" :key="group.label" role="group" :aria-label="group.label">
                <div class="px-2.5 py-1.5 text-xs text-txt3" aria-hidden="true">
                  {{ group.label }}<template v-if="query"> · {{ group.items.length }}</template>
                </div>
                <button
                  v-for="row in group.items" :id="'chat-hit-' + row.session.id" :key="row.session.id"
                  v-hover-ink type="button" role="option" tabindex="-1" class="search-result relative"
                  :aria-selected="active?.session.id === row.session.id"
                  @click="choose(row.session.id)" @dblclick="openChat"
                >
                  <span class="relative grid size-[17px] place-items-center">
                    <Icon v-if="group.messages" name="chat" :size="16" class="text-txt3" />
                    <template v-else>
                      <SessionAvatarIcon v-if="row.session.avatar" :avatar="row.session.avatar" :size="16" />
                      <span :class="{ 'status-pin': row.session.avatar }" v-if="!row.session.avatar || row.session.busy || row.session.status === 'starting'">
                        <ConversationStatusDot :status="row.session.status" :busy="row.session.busy" />
                      </span>
                    </template>
                  </span>
                  <span class="min-w-0">
                    <span class="block truncate text-sm text-txt">
                      <template v-for="(part, i) in parts(row.title)" :key="i"><mark v-if="i % 2">{{ part }}</mark><template v-else>{{ part }}</template></template>
                    </span>
                    <span class="mt-0.5 block truncate text-xs text-txt3">
                      <template v-for="(part, i) in parts(row.detail)" :key="i"><mark v-if="i % 2">{{ part }}</mark><template v-else>{{ part }}</template></template>
                    </span>
                  </span>
                  <span class="self-start pt-0.5 text-[11px] text-txt3">{{ relTime(row.session.updatedAt) }}</span>
                </button>
              </div>
            </template>
          </div>
          <div v-if="unavailable || messageError" role="alert" class="feedback">
            {{ unavailable ? t('common.loading.failed') : messageError }}
            <button type="button" class="text-txt" @click="unavailable ? refresh() : loadMessages()">{{ t('common.loading.retry') }}</button>
          </div>
          <div v-else-if="!loading && !rows.length" role="status" class="feedback">
            {{ t(cursor ? 'shell.chatSearch.noneYet' : query ? 'shell.chatSearch.none' : 'shell.chatSearch.empty') }}
            <button v-if="query" type="button" class="text-txt" @click="clear">{{ t('shell.chatSearch.clear') }}</button>
          </div>
          <button v-if="cursor && !messageError" v-hover-ink type="button" class="flex h-10 w-full items-center justify-center gap-2 rounded-lg text-xs text-txt2"
            :disabled="searching" @click="loadMessages">
            <Icon v-if="searching" name="spinner" :size="14" /> {{ t('shell.chatSearch.more') }}
          </button>
        </div>
        <footer class="flex h-[50px] shrink-0 items-center gap-1 border-t border-line px-4 text-xs text-txt3">
          <template v-if="!compact"><kbd>↑</kbd><kbd>↓</kbd>{{ t('shell.chatSearch.switch') }}</template>
          <span class="ml-auto">{{ t('shell.chatSearch.scope') }}</span>
        </footer>
      </section>
      <ConversationSearchPreview
        v-if="!compact || showPreview" :result="active" :loading="loading" :pattern="pattern" :compact="compact"
        @open="openChat" @back="back"
      />
    </div>
  </AppModal>
</template>

<style scoped>
.chat-search {
  display: grid;
  grid-template-columns: 42% minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  height: min(576px, calc(88dvh - 58px));
}
.chat-search.compact { grid-template-columns: minmax(0, 1fr); }
.search-result, .placeholder-row {
  display: grid;
  grid-template-columns: 17px minmax(0, 1fr) auto;
  align-items: center;
  gap: 10px;
  width: 100%;
  min-height: 58px;
  padding: 9px 11px;
  border-radius: 10px;
  text-align: left;
  --hover-ink-color: rgb(var(--c-txt) / .045);
}
.search-result[aria-selected="true"] { background: light-dark(#eef1f5, rgb(var(--c-txt) / .08)); }
.search-result[aria-selected="true"]::before {
  content: ''; position: absolute; left: 0; top: calc(50% - 9px); width: 3px; height: 18px;
  border-radius: 4px; background: rgb(var(--c-txt2));
}
.status-pin {
  position: absolute; right: -2px; bottom: -2px; display: flex;
  border-radius: 50%; box-shadow: 0 0 0 1.5px rgb(var(--c-surface));
}
mark { background: #ffd56880; color: rgb(var(--c-txt)); border-radius: 3px; }
.feedback { display: grid; gap: 12px; padding: 40px 6px 16px; text-align: center; font-size: 13px; color: rgb(var(--c-txt2)); }
footer kbd { border: 1px solid rgb(var(--c-line)); border-radius: 5px; padding: 1px 4px; font-size: 10px; }
.placeholder-row { grid-template-columns: 17px minmax(0, 1fr) 28px; }
.placeholder-row > i:first-child { width: 16px; height: 16px; border-radius: 50%; }
</style>
