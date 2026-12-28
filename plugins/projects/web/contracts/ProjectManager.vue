<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@plugins/projects/web/contracts/client'
import { newClientMessageId } from '@plugins/conversation/web/contracts/clientMessageId'
import { spacePath, useProjects } from './useProjects'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import SpaceNameEditor from '../components/projects/SpaceNameEditor.vue'
import SpaceFields from '../components/projects/SpaceFields.vue'
import SpaceRetry from '../components/projects/SpaceRetry.vue'
import WorkspaceDelete from '../components/projects/WorkspaceDelete.vue'
import WorktreeSetup from '../components/projects/WorktreeSetup.vue'
import RepoReview from '../components/projects/RepoReview.vue'

const { projects, manager, save, refresh, selection, loading } = useProjects()
const { t, te, locale } = useI18n()
const router = useRouter()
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
const copies = computed(
  () => project.value?.spaces.filter((s) => s.kind === 'isolated' && s.taskId === space.value?.taskId) ?? [],
)
const editingSpace = ref(false)
// A refreshed name also invalidates a draft based on the old workspace.
watch([manager, () => space.value?.name], () => { editingSpace.value = false })
const inspect = computed(() => manager.value?.kind === 'inspect')
const readyRepos = computed(() => space.value?.repos.filter((repo) => repo.ready) ?? [])
watch(
  () =>
    inspect.value && readyRepos.value.some((repo) => repo.setup?.state === 'queued' || repo.setup?.state === 'running'),
  (active, _old, onCleanup) => {
    if (!active) return
    const timer = window.setInterval(() => {
      if (!document.hidden) void refresh()
    }, 2500)
    onCleanup(() => window.clearInterval(timer))
  },
  { immediate: true },
)
const title = computed(() =>
  inspect.value
    ? space.value?.name || t('projects.inspect')
    : t(project.value ? 'projects.newWorkspace' : 'projects.newProject'),
)
const fields = ref<InstanceType<typeof SpaceFields>>()
const retry = ref<InstanceType<typeof SpaceRetry>>()
const creating = ref(false)
const busy = computed(() => creating.value || !!retry.value?.busy)
const error = ref('')
let attempt: { key: string; id: string } | undefined
function dismiss() {
  if (!busy.value) manager.value = undefined
}
async function create() {
  if (busy.value || !fields.value?.valid || !manager.value) return
  const start = manager.value
  const input = fields.value.input
  const icon = fields.value.identity?.snapshot()
  const key = JSON.stringify([start, input, icon])
  if (attempt?.key !== key) attempt = { key, id: newClientMessageId() }
  const requestId = attempt.id
  creating.value = true
  error.value = ''
  try {
    if (start.kind === 'project') {
      const row = await api.createProject({ name: input.name, repos: input.repos, icon, requestId })
      if (start !== manager.value) return
      if (loading.value) await refresh()
      if (start !== manager.value) return
      const current = projects.value.find((p) => p.id === row.id)
      // A list response can observe the project between reservation and checkout.
      // Preserve other tasks and only advance the baseline's own revision.
      if (!current) save(row)
      else {
        const baseline = row.spaces.find((s) => s.id === row.defaultSpaceId)
        if (baseline) save(baseline)
      }
      selection.value = row.id
      const saved = current ?? row
      const root = saved.spaces.find((s) => s.id === saved.defaultSpaceId)
      manager.value = root && !root.ready ? { kind: 'inspect', spaceId: root.id, projectId: row.id } : undefined
      void router.push('/dashboard')
    } else if (start.kind === 'workspace') {
      const row = await api.createSpace(start.projectId, { ...input, requestId })
      if (start !== manager.value) return
      if (loading.value) await refresh()
      if (start !== manager.value) return
      // The list may already contain a later retry from another tab.
      save(row)
      manager.value = { kind: 'inspect', spaceId: row.id, projectId: row.projectId }
    }
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    creating.value = false
  }
}
function startChat() {
  if (!space.value?.ready) return
  void router.push({ path: '/dashboard', query: { new: '1', space: space.value.id } })
  dismiss()
}
</script>

<template>
  <WorkspaceDelete
    v-if="manager?.kind === 'delete' && project && space"
    :key="space.id"
    :project="project"
    :space="space"
  />
  <AppModal
    v-else-if="manager && (manager.kind === 'project' || space)"
    open
    :width="inspect ? 680 : 546"
    :title="title"
    :close-label="t('common.buttons.close')"
    trap-focus
    close-on-esc
    @close="dismiss"
  >
    <div class="space-y-4">
      <p v-if="project && space" class="break-words text-xs text-txt3">
        {{ t(inspect ? 'projects.location' : 'projects.title') }} · {{ spacePath(project, space) }}
      </p>
      <template v-if="inspect && space && project">
        <p v-if="space.removalPending" class="text-warn">{{ t('projects.resumeRemoval') }}</p>
        <template v-else>
          <SpaceNameEditor v-if="editingSpace" :key="'rename-' + space.id" :space="space" @close="editingSpace = false" />
          <AppButton v-else variant="ghost" :data-testid="'rename-space-' + space.id" @click="editingSpace = true">
            {{ t('projects.renameSpace') }}
          </AppButton>
          <section v-if="space.kind === 'default' && copies.length" class="space-y-1">
            <strong>{{ t('projects.copies') }}</strong>
            <div v-for="copy in copies" :key="copy.id" class="flex items-center justify-between gap-3">
              <button
                type="button"
                class="truncate"
                @click="manager = { kind: 'inspect', projectId: copy.projectId, spaceId: copy.id }"
              >
                {{ copy.name }}
              </button>
              <button
                type="button"
                class="shrink-0 text-err"
                :data-testid="'delete-space-' + copy.id"
                @click="manager = { kind: 'delete', projectId: copy.projectId, spaceId: copy.id }"
              >
                {{ t('projects.deleteSpace') }}
              </button>
            </div>
          </section>
          <SpaceRetry
            v-if="!space.ready || space.repos.some((repo) => !repo.ready)"
            :baseline="space.id === project.defaultSpaceId"
            ref="retry"
            :key="space.id"
            :space="space"
          />
          <p v-if="space.ready && !space.repos.length" class="text-sm text-txt2">{{ t('projects.noRepo') }}</p>
          <p v-if="space.ready && readyRepos.length && space.id !== project.defaultSpaceId" class="text-xs text-txt3">
            {{ t('projects.reviewNeeded') }}
          </p>
          <div v-for="repo in readyRepos" :key="space.id + ':' + repo.repositoryId" class="space-y-2">
            <RepoReview :project="project" :space="space" :repo="repo" />
            <WorktreeSetup :project="project" :space="space" :repo="repo" />
          </div>
        </template>
      </template>
      <SpaceFields
        v-else
        ref="fields"
        :parent="space"
        :repository-id="manager.kind === 'project' ? manager.repositoryId : undefined"
      />
      <p v-if="error" role="alert" class="text-sm text-err">{{ error }}</p>
    </div>
    <template #footer>
      <AppButton variant="ghost" :disabled="busy" @click="dismiss">{{
        t(inspect ? 'common.buttons.close' : 'common.buttons.cancel')
      }}</AppButton>
      <AppButton
        v-if="inspect && project && space?.id === project.defaultSpaceId"
        variant="primary"
        :disabled="busy || !space.ready"
        data-testid="project-new-workspace"
        @click="manager = { kind: 'workspace', projectId: project.id }"
        >{{ t('projects.newWorkspace') }}</AppButton
      >
      <AppButton
        v-else-if="inspect && space?.kind === 'default' && space.id !== project?.defaultSpaceId"
        variant="primary"
        :disabled="!space?.ready || busy"
        @click="startChat"
        >{{ t('projects.chat') }}</AppButton
      >
      <AppButton
        v-else-if="!inspect"
        variant="primary"
        :disabled="!fields?.valid"
        :loading="busy"
        data-testid="workspace-create"
        @click="create"
        >{{ t('projects.create') }}</AppButton
      >
    </template>
  </AppModal>
</template>
