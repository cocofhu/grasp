<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@plugins/projects/web/contracts/client'
import { newClientMessageId } from '@plugins/conversation/web/contracts/clientMessageId'
import { spacePath, useProjects } from './useProjects'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import ProjectCreate from '../components/projects/ProjectCreate.vue'
import SpaceFields from '../components/projects/SpaceFields.vue'
import WorkspaceDelete from '../components/projects/WorkspaceDelete.vue'
import WorkspaceInspector from '../components/projects/WorkspaceInspector.vue'

const { projects, manager, save, refresh, loading, creations } = useProjects()
const { t, te, locale } = useI18n()
const project = computed(() => {
  const target = manager.value
  return target && target.kind !== 'project' ? projects.value.find((row) => row.id === target.projectId) : undefined
})
const space = computed(() => {
  const target = manager.value
  if (!target || target.kind === 'project' || !project.value) return
  const id = target.kind === 'workspace' ? project.value.defaultSpaceId : target.spaceId
  return project.value.spaces.find((s) => s.id === id)
})
const fields = ref<InstanceType<typeof SpaceFields>>()
const creating = ref(false)
const error = ref('')
let attempt: { key: string; id: string } | undefined
function dismiss() {
  if (!creating.value) manager.value = undefined
}
async function create() {
  if (creating.value || !fields.value?.valid || manager.value?.kind !== 'workspace') return
  const start = manager.value
  const input = fields.value.input
  const key = JSON.stringify([start, input])
  if (attempt?.key !== key) attempt = { key, id: newClientMessageId() }
  const requestId = attempt.id
  creating.value = true
  error.value = ''
  try {
    const row = await api.createSpace(start.projectId, { ...input, requestId })
    if (start !== manager.value) return
    if (loading.value) await refresh()
    if (start !== manager.value) return
    // The list may already contain a later retry from another tab.
    save(row)
    manager.value = { kind: 'inspect', spaceId: row.id, projectId: row.projectId }
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <ProjectCreate v-if="manager?.kind === 'project' || (!manager && creations.size)" />
  <WorkspaceDelete
    v-else-if="manager?.kind === 'delete' && project && !project.shared && space"
    :key="space.id"
    :project="project"
    :space="space"
  />
  <WorkspaceInspector
    v-else-if="manager?.kind === 'inspect' && project && space"
    :key="space.id + ':' + (manager.chatId ?? '')"
    :project="project"
    :space="space"
    :chat-id="manager.chatId"
  />
  <AppModal
    v-else-if="manager?.kind === 'workspace' && space"
    open
    :width="512"
    appearance="action"
    :title="t('projects.newWorkspace')"
    :close-label="t('common.buttons.close')"
    trap-focus
    close-on-esc
    @close="dismiss"
  >
    <div class="space-y-4">
      <p v-if="project && space" class="break-words text-xs text-txt3">
        {{ t('projects.title') }} · {{ spacePath(project, space) }}
      </p>
      <SpaceFields
        ref="fields"
        :parent="space"
        :restricted="project?.shared"
      />
      <p v-if="error" role="alert" class="text-sm text-err">{{ error }}</p>
    </div>
    <template #footer>
      <AppButton variant="outline" :disabled="creating" @click="dismiss">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="primary" :disabled="!fields?.valid" :loading="creating"
        data-testid="workspace-create" @click="create">{{ t('projects.create') }}</AppButton>
    </template>
  </AppModal>
</template>
