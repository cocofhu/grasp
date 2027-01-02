<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import type { Project, Space } from '../../api/projectsClient'
import ProjectIcon from '../../contracts/ProjectIcon.vue'
import { useProjects, mainChatsBySpace } from '../../contracts/useProjects'
import SpaceNameEditor from './SpaceNameEditor.vue'
import WorkspaceRow from './WorkspaceRow.vue'

const { project, space, chatId } = defineProps<{ project: Project; space: Space; chatId?: string }>()
const { manager, refresh } = useProjects()
const { sessions } = useConversations()
const { t } = useI18n()
const router = useRouter()
const baseline = computed(() => space.id === project.defaultSpaceId)
const heading = computed(() => chatId
  ? project.spaces.find(s => s.kind === 'default' && s.taskId === space.taskId)?.name ?? space.name
  : space.name)
const entries = computed(() => {
  if (baseline.value) return [{ row: space, chat: undefined }]
  if (chatId) {
    const chat = sessions.value.find(s => s.id === chatId && s.projectId === project.id && s.spaceId === space.id && !s.workspaceDeleted)
    return [{ row: space, chat }]
  }
  const main = mainChatsBySpace(project.id, sessions.value)
  const others = space.kind === 'default'
    ? project.spaces.filter(s => s.kind === 'isolated' && s.taskId === space.taskId) : []
  return [space, ...others].map(row => ({ row, chat: main.get(row.id) }))
})
const editingSpace = ref(false)
watch(() => space.name, () => { editingSpace.value = false })
const rows = ref<InstanceType<typeof WorkspaceRow>[]>([])
const busy = computed(() => rows.value.some(row => row.busy))
watch(
  () => !project.shared && entries.value.some(({ row }) =>
    row.repos.some(repo => repo.setup?.state === 'queued' || repo.setup?.state === 'running')),
  (pending, _old, onCleanup) => {
    if (!pending) return
    const timer = window.setInterval(() => {
      if (!document.hidden) void refresh()
    }, 2500)
    onCleanup(() => window.clearInterval(timer))
  },
  { immediate: true },
)
function dismiss() {
  if (!busy.value) manager.value = undefined
}
function startChat() {
  void router.push({ path: '/dashboard', query: { new: '1', space: space.id } })
  dismiss()
}
</script>

<template>
  <AppModal open appearance="action" :width="556" :title="heading"
    :close-label="t('common.buttons.close')" trap-focus close-on-esc @close="dismiss">
    <template #header>
      <div class="workspace-heading">
        <ProjectIcon :project-id="project.id" :draft="project.icon" :size="21" />
        <SpaceNameEditor v-if="editingSpace" :space="space" @close="editingSpace = false" />
        <template v-else>
          <template v-if="!baseline">
            <span class="parent truncate" :title="project.name">{{ project.name }}</span>
            <Icon name="chevron-right" :size="14" class="parent-arrow text-txt3" />
          </template>
          <span class="truncate" :title="heading">{{ heading }}</span>
          <button v-if="!chatId && !project.shared && !space.removalPending" type="button" class="rename"
            :data-testid="'rename-space-' + space.id" :aria-label="t('projects.renameSpace')"
            :title="t('projects.renameSpace')" @click="editingSpace = true"><Icon name="edit" :size="15" /></button>
          <AppButton v-if="baseline" data-testid="project-new-workspace" class="create" size="sm" variant="primary"
            :disabled="busy || !space.ready" icon="plus" :glow="false"
            @click="manager = { kind: 'workspace', projectId: project.id }">{{ t('projects.newWorkspace') }}</AppButton>
          <AppButton v-else-if="!chatId && space.kind === 'default'" class="create" size="sm" variant="primary"
            :disabled="busy || !space.ready || space.removalPending" icon="plus" :glow="false" @click="startChat">{{ t('projects.chat') }}</AppButton>
        </template>
      </div>
    </template>
    <div class="workspace-list">
      <h3>{{ t(baseline ? 'projects.baselineSpace' : 'projects.copies') }}
        <span v-if="!baseline" class="count">{{ entries.length }}</span>
      </h3>
      <WorkspaceRow v-for="{ row, chat } in entries" :key="row.id" ref="rows"
        :project="project" :space="row" :chat="chat" :disabled="busy" @navigate="dismiss" />
    </div>
  </AppModal>
</template>

<style scoped>
.workspace-heading, h3 { display: flex; align-items: center; gap: 8px; }
.workspace-heading { min-width: 0; flex: 1; font-size: 16px; letter-spacing: normal; }
.workspace-heading :deep(svg) { flex: none; }
.parent { max-width: 34%; font-size: 14px; font-weight: 500; color: rgb(var(--c-txt2)); }
.rename {
  display: grid;
  place-items: center;
  flex: none;
  width: 30px;
  height: 30px;
  border-radius: 8px;
  color: rgb(var(--c-txt3));
}
.rename:focus-visible { outline: 2px solid rgb(var(--c-accent) / .35); outline-offset: -1px; }
.rename:hover { background: rgb(var(--c-txt) / .055); color: rgb(var(--c-txt)); }
.workspace-heading .create { flex: none; margin-left: auto; height: 32px; font-size: 13px; border-radius: 9px; padding-inline: 13px; }
.workspace-list { margin-inline: -8px; padding-bottom: 12px; }
h3 { padding: 6px 8px 10px; font-size: 13px; font-weight: 500; color: rgb(var(--c-txt2)); }
.count {
  padding: 1px 6px;
  border-radius: 6px;
  min-width: 20px;
  font-size: 12px;
  line-height: 17px;
  text-align: center;
  background: rgb(var(--c-txt) / .06);
}
@media (max-width: 500px) {
  .workspace-heading { gap: 6px; font-size: 15px; }
  .parent, .parent-arrow { display: none; }
  .workspace-heading .create { padding-inline: 9px; font-size: 12px; }
}
</style>
