<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useProjects } from './useProjects'

const { session } = defineProps<{ session: Conversation }>()
const emit = defineEmits<{ dismiss: []; close: []; remove: [] }>()
const { t } = useI18n()
const { projects, manager, refresh } = useProjects()
const project = computed(() => projects.value.find((row) => row.id === session.projectId))
const current = computed(() => project.value?.spaces.find((row) => row.id === session.spaceId))
const closed = computed(() => session.status === 'closed' || session.status === 'error')

onMounted(() => {
  // A direct link on mobile can open a chat before the project sidebar mounts.
  if (!session.workspaceDeleted && session.projectId && session.spaceId && !current.value) void refresh()
})

function inspectWorkspace() {
  if (!current.value) return
  emit('dismiss')
  manager.value = { kind: 'inspect', projectId: current.value.projectId, spaceId: current.value.id, chatId: session.id }
}
</script>

<template>
  <div class="conversation-actions">
    <button v-if="current && !session.workspaceDeleted" type="button" data-testid="conversation-inspect" @click="inspectWorkspace">
      <Icon name="git" :size="14" />{{ t('projects.inspect') }}
    </button>
    <button
      v-if="!closed"
      type="button"
      data-picker-opt
      data-testid="conversation-close"
      class="conversation-end"
      @click="emit('dismiss'); emit('close')"
    >
      <Icon name="history" :size="14" />{{ t('pages.conversation.close.title') }}
    </button>
    <button
      type="button"
      data-picker-opt
      data-testid="conversation-delete"
      class="conversation-end"
      @click="emit('dismiss'); emit('remove')"
    >
      <Icon name="trash" :size="14" />{{ t('pages.conversation.delete.title') }}
    </button>
  </div>
</template>

<style scoped>
.conversation-actions button {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 6px;
  min-height: 32px;
  border-radius: 6px;
  font-size: 12.5px;
  font-weight: 500;
  color: rgb(var(--c-txt2));
}
.conversation-actions > button { width: 100%; }
.conversation-actions button:is(:hover, :focus-visible) {
  background: rgb(var(--c-elevated));
  color: rgb(var(--c-txt));
}
.conversation-actions .conversation-end:is(:hover, :focus-visible) { color: rgb(var(--c-err)); }
@media (max-width: 639px) {
  .conversation-actions button { min-height: 40px; }
}
</style>
