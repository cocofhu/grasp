<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import SoloAgentSelect from './SoloAgentSelect.vue'
import SoloModelSelect from './SoloModelSelect.vue'
import SoloLimitModal from './SoloLimitModal.vue'
import { useSoloLauncher } from '@/lib/solo/useSoloLauncher'
import { spacePath, useProjects } from '@/lib/solo/useProjects'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'

const { presetAgent, spaceId } = defineProps<{ presetAgent?: string; spaceId?: string }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const router = useRouter()
const launcher = useSoloLauncher()
const { agents, agentName, initialModelId, reasoningEffort, serviceTier, modelChoices, loading, creating, error, limitOpen } = launcher
const { spaces, home, refresh, manager, empty, error: projectError } = useProjects()
const { active } = useSoloSessions()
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
  if (row) void router.push('/solo/' + row.id)
}
</script>

<template>
  <AppModal open :title="t('projects.chat')" :width="490" close-on-esc @close="!creating && emit('close')">
    <p v-if="empty" class="text-sm text-txt2">{{ t('projects.firstProject') }}</p>
    <p v-else-if="projectError && !spaces.length" class="text-sm text-err" role="alert">
      {{ t('projects.loadFailed') }}
      <button type="button" @click="refresh()">{{ t('common.buttons.retry') }}</button>
    </p>
    <form v-else-if="spaces.length" id="new-chat" class="space-y-4" data-testid="solo-create-modal" @submit.prevent="submit">
      <label class="block">
        <span class="label">{{ t('projects.location') }}</span>
        <select v-model="selected" class="input w-full" :disabled="creating">
          <option v-for="row in spaces" :key="row.space.id" :value="row.space.id" :disabled="!row.space.ready">{{ spacePath(row.project, row.space) }}</option>
        </select>
      </label>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div class="min-w-0">
          <span class="label">{{ t('pages.solo.create.agent') }}</span>
          <SoloAgentSelect v-model="agentName" class="!max-w-none" :agents="agents" :loading="loading" :invalid="!!error && !agentName" />
        </div>
        <div class="min-w-0">
          <span class="label">{{ t('pages.solo.modelSelect.label') }}</span>
          <SoloModelSelect v-model="initialModelId" v-model:reasoning-effort="reasoningEffort" v-model:service-tier="serviceTier" class="!max-w-none" :models="modelChoices" :disabled="creating" />
        </div>
      </div>
      <label class="block">
        <span class="label">{{ t('pages.solo.create.titleLabel') }}</span>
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
  <SoloLimitModal :open="limitOpen" @close="limitOpen = false" @freed="limitOpen = false" />
</template>
