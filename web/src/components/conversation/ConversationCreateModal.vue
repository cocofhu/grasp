<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import ConversationAgentSelect from './ConversationAgentSelect.vue'
import ConversationModelSelect from './ConversationModelSelect.vue'
import ConversationLimitModal from './ConversationLimitModal.vue'
import { useConversationLauncher } from '@/lib/conversation/useConversationLauncher'
import { spacePath, useProjects } from '@/lib/conversation/useProjects'
import { useConversations } from '@/lib/conversation/useConversations'

const { presetAgent, spaceId } = defineProps<{ presetAgent?: string; spaceId?: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const router = useRouter()
const launcher = useConversationLauncher()
const { agents, agentName, initialModelId, reasoningEffort, serviceTier, modelChoices, loading, creating, error, limitOpen } = launcher
const { spaces, home, refresh, manager, empty, error: projectError } = useProjects()
const { active } = useConversations()
const title = ref('')
const selected = ref(spaceId || '')
const target = computed(() => spaces.value.find(row => row.space.id === selected.value))
onMounted(async () => {
  await Promise.all([launcher.load(), refresh()])
  if (!selected.value) selected.value = home.value?.defaultSpaceId || ''
  const prior = active.value.find(row => row.spaceId === (target.value?.space.parentId || selected.value))
  if (presetAgent && agents.value.some(a => a.name === presetAgent)) agentName.value = presetAgent
  else if (prior) await launcher.preselect(prior)
})
function createProject() {
  emit('close')
  manager.value = { kind: 'project' }
}
async function submit() {
  if (!target.value?.space.ready) return
  const row = await launcher.start(target.value.space, undefined, title.value)
  if (row) void router.push('/conversations/' + row.id)
}
</script>

<template>
  <AppModal open :title="t('projects.chat')" :width="490" close-on-esc @close="!creating && emit('close')">
    <p v-if="empty" class="text-sm text-txt2">{{ t('projects.firstProject') }}</p>
    <p v-else-if="projectError && !spaces.length" class="text-sm text-err" role="alert">
      {{ t('projects.loadFailed') }}
      <button type="button" @click="refresh()">{{ t('common.buttons.retry') }}</button>
    </p>
    <form v-else-if="spaces.length" id="new-chat" class="space-y-4" data-testid="conversation-create-modal" @submit.prevent="submit">
      <label class="block">
        <span class="label">{{ t('projects.location') }}</span>
        <select v-model="selected" class="input w-full" :disabled="creating">
          <option v-for="row in spaces" :key="row.space.id" :value="row.space.id" :disabled="!row.space.ready">{{ spacePath(row.project, row.space) }}</option>
        </select>
      </label>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div class="min-w-0">
          <span class="label">{{ t('pages.conversation.create.agent') }}</span>
          <ConversationAgentSelect v-model="agentName" class="!max-w-none" :agents="agents" :loading="loading" :invalid="!!error && !agentName" />
        </div>
        <div class="min-w-0">
          <span class="label">{{ t('pages.conversation.modelSelect.label') }}</span>
          <ConversationModelSelect v-model="initialModelId" v-model:reasoning-effort="reasoningEffort" v-model:service-tier="serviceTier" class="!max-w-none" :models="modelChoices" :disabled="creating" />
        </div>
      </div>
      <label class="block">
        <span class="label">{{ t('pages.conversation.create.titleLabel') }}</span>
        <input v-model="title" class="input w-full" maxlength="60" />
      </label>
      <p class="break-words text-xs text-txt3">{{ t('projects.tools') }} · {{ launcher.agent.value?.capabilities?.tools?.join(', ') || t('projects.none') }}</p>
      <p v-if="error" class="text-[13px] text-err" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <AppButton variant="ghost" :disabled="creating" @click="emit('close')">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton v-if="empty" variant="primary" icon="plus" data-testid="chat-new-project" @click="createProject">
        {{ t('projects.newProject') }}
      </AppButton>
      <AppButton v-else-if="spaces.length" variant="primary" :loading="creating" :disabled="!target?.space.ready || !launcher.canStart.value" @click="submit">{{ t('projects.create') }}</AppButton>
    </template>
  </AppModal>
  <ConversationLimitModal :open="limitOpen" @close="limitOpen = false" @freed="limitOpen = false" />
</template>
