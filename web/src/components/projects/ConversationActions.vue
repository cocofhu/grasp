<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import type { Conversation } from '@/lib/api/apiTypes'
import { useProjects } from '@/lib/conversation/useProjects'
import { useConversations } from '@/lib/conversation/useConversations'

const { session } = defineProps<{ session: Conversation }>()
const emit = defineEmits<{ dismiss: []; close: []; remove: [] }>()
const { t } = useI18n()
const router = useRouter()
const { projects, manager, refresh } = useProjects()
const { sessions } = useConversations()
const project = computed(() => projects.value.find((row) => row.id === session.projectId))
const current = computed(() => project.value?.spaces.find((row) => row.id === session.spaceId))
const targets = computed(() => sessions.value.filter((row) => row.sourceSessionId === session.id))
const closed = computed(() => session.status === 'closed' || session.status === 'error')

onMounted(() => {
  // A direct link on mobile can open a chat before the project sidebar mounts.
  if (!session.workspaceDeleted && session.projectId && session.spaceId && !current.value) void refresh()
})

function workspace(kind: 'inspect' | 'child') {
  if (!current.value) return
  emit('dismiss')
  manager.value = { kind, projectId: current.value.projectId, spaceId: current.value.id }
}
</script>

<template>
  <div class="conversation-actions">
    <div v-if="current && !session.workspaceDeleted" class="workspace-actions">
      <button type="button" data-testid="conversation-inspect" @click="workspace('inspect')">
        <Icon name="git" :size="14" />{{ t('projects.inspect') }}
      </button>
      <button type="button" data-testid="conversation-child" @click="workspace('child')">
        <Icon name="plus" :size="14" />{{ t('projects.newChild') }}
      </button>
    </div>
    <button
      v-for="target in targets"
      :key="target.id"
      type="button"
      data-picker-opt
      data-testid="handoff-conversation"
      :title="target.title || target.agentName"
      @click="emit('dismiss'); router.push('/conversations/' + target.id)"
    >
      <Icon name="users" :size="14" />
      <span class="shrink-0">{{ t('projects.handoffChat') }}</span>
      <span class="ml-auto truncate text-txt">{{ target.title || target.agentName }}</span>
      <Icon name="chevron-right" :size="13" class="text-txt3" />
    </button>
    <button
      v-if="closed"
      type="button"
      data-picker-opt
      data-testid="conversation-delete"
      class="conversation-end"
      @click="emit('dismiss'); emit('remove')"
    >
      <Icon name="trash" :size="14" />{{ t('pages.conversation.delete.title') }}
    </button>
    <button
      v-else
      type="button"
      data-picker-opt
      data-testid="conversation-close"
      class="conversation-end"
      @click="emit('dismiss'); emit('close')"
    >
      <Icon name="history" :size="14" />{{ t('pages.conversation.close.title') }}
    </button>
  </div>
</template>

<style scoped>
.workspace-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
}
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
