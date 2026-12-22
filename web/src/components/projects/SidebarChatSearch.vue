<script setup lang="ts">
import SessionAvatarIcon from '@/components/conversation/SessionAvatarIcon.vue'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationStatusDot from '@/components/conversation/ConversationStatusDot.vue'
import { startReferenceDrag } from '@/lib/conversation/referenceDrag'
import { useConversations } from '@/lib/conversation/useConversations'
import { sessionRepoLabel } from '@/lib/conversation/sessionRepos'

const { running } = defineProps<{ running: boolean }>()
defineEmits<{ close: []; navigate: [] }>()
const { t } = useI18n()
const { sessions, loaded } = useConversations()
const input = ref<HTMLInputElement>()
const closeButton = ref<HTMLButtonElement>()
const search = ref('')
const query = computed(() => search.value.trim().toLocaleLowerCase())
import { useProjects } from '@/lib/conversation/useProjects'
const { home } = useProjects()
const projectChats=computed(()=>sessions.value.filter(s=>s.projectId===home.value?.id))
const matches = computed(() => {
  // Empty search exposes history that isn't part of the project tree.
  if (!query.value) {
    if (!running) return projectChats.value
    return projectChats.value.filter(s => s.status === 'starting' || (s.status === 'running' && s.busy))
  }
  return projectChats.value.filter(s =>
    [s.title, s.agentName, ...(s.repos ?? []).map(repo => repo.name)]
      .some(value => value?.toLocaleLowerCase().includes(query.value)),
  )
})

onMounted(() => {
  const target = running ? closeButton : input
  target.value?.focus()
})
</script>

<template>
  <section class="px-1" @keydown.esc.stop.prevent="$emit('close')">
    <div class="mb-2 flex items-center gap-1">
      <input
        ref="input"
        v-model="search"
        class="input min-w-0 flex-1 md:text-[13px]"
        type="search"
        :aria-label="t('projects.search')"
        :placeholder="t('projects.search')"
      />
      <button
        ref="closeButton"
        type="button"
        class="grid size-9 shrink-0 place-items-center rounded-md text-txt2 hover:bg-elevated"
        :aria-label="t('common.buttons.close')"
        @click="$emit('close')"
      >
        <Icon name="close" :size="16" />
      </button>
    </div>
    <h2 v-if="!query && (running || matches.length)" class="px-2 py-1 text-xs font-semibold text-txt3">
      {{ home?.name }} · {{ running ? t('shell.statusMetrics.running') : t('projects.allChats') }}
    </h2>
    <p v-if="loaded && !matches.length && (query || running)" role="status" class="px-2 py-2 text-xs text-txt3">
      {{ t(query ? 'projects.noMatch' : 'pages.conversation.emptyActive') }}
    </p>
    <RouterLink
      v-for="row in matches"
      :key="row.id"
      :to="'/conversations/' + row.id"
      class="flex min-h-11 items-center gap-2 rounded-md px-2 py-1.5 text-[13px] hover:bg-elevated"
      :data-testid="'chat-result-' + row.id"
      @click="$emit('navigate')"
      @dragstart="startReferenceDrag($event, { kind: 'conversation', target: row.id, title: row.title || '' })"
    >
      <ConversationStatusDot :status="row.status" :busy="row.busy" />
      <SessionAvatarIcon v-if="row.avatar" :avatar="row.avatar" />
      <span class="min-w-0 flex-1">
        <span class="block truncate text-txt">{{ row.title || t('pages.conversation.untitled') }}</span>
        <span class="block truncate text-xs text-txt3">{{ [row.agentName, sessionRepoLabel(row)].filter(Boolean).join(' · ') }}</span>
      </span>
      <span v-if="row.workspaceDeleted" class="shrink-0 text-xs text-txt2">{{ t('pages.conversation.closedBar.readOnly') }}</span>
    </RouterLink>
  </section>
</template>
