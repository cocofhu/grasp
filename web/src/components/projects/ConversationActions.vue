<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import type { SoloSession } from '@/lib/api/apiTypes'
import { useProjects } from '@/lib/solo/useProjects'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import OptionsMenu from './OptionsMenu.vue'

const { session } = defineProps<{ session: SoloSession }>()
const emit = defineEmits<{ close: []; remove: [] }>()
const { t } = useI18n()
const router = useRouter()
const { projects, manager } = useProjects()
const { sessions } = useSoloSessions()
const project = computed(() => projects.value.find((row) => row.id === session.projectId))
const current = computed(() => project.value?.spaces.find((row) => row.id === session.spaceId))
const targets = computed(() => sessions.value.filter((row) => row.sourceSessionId === session.id))
const latest = computed(() => targets.value[0])
const closed = computed(() => session.status === 'closed' || session.status === 'error')

function workspace(kind: 'inspect' | 'child') {
  if (current.value) manager.value = { kind, projectId: current.value.projectId, spaceId: current.value.id }
}
</script>

<template>
  <button
    v-if="latest"
    type="button"
    class="flex min-w-0 max-w-48 items-center gap-1 rounded-lg bg-accent/10 px-2 py-1 text-xs font-medium text-accent-2"
    data-testid="handoff-target"
    :title="t('projects.started', { agent: latest.agentName })"
    @click="router.push('/solo/' + latest.id)"
  >
    <Icon name="users" :size="14" />
    <span class="truncate">{{ latest.agentName }} · {{ t('projects.openTarget') }}</span>
  </button>
  <OptionsMenu v-slot="{ close }" test-id="conversation-options" :label="t('projects.more')">
    <button
      v-for="target in targets"
      :key="target.id"
      data-picker-opt
      data-testid="handoff-conversation"
      @click="close(false); router.push('/solo/' + target.id)"
    >
      <Icon name="users" :size="16" />
      <span class="truncate">{{ target.title || target.agentName }}</span>
    </button>
    <template v-if="current && !session.workspaceDeleted">
      <button
        data-picker-opt
        @click="close(false); workspace('child')"
      >
        <Icon name="plus" :size="16" />{{ t('projects.newChild') }}
      </button>
      <button
        data-picker-opt
        @click="close(false); workspace('inspect')"
      >
        <Icon name="git" :size="16" />{{ t('projects.inspect') }}
      </button>
    </template>
    <button
      v-if="closed"
      data-picker-opt
      @click="close(false); emit('remove')"
    >
      <Icon name="trash" :size="16" />{{ t('pages.solo.delete.title') }}
    </button>
    <button
      v-else
      data-picker-opt
      @click="close(false); emit('close')"
    >
      <Icon name="history" :size="16" />{{ t('pages.solo.close.title') }}
    </button>
  </OptionsMenu>
</template>
