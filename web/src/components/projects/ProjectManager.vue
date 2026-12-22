<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@/lib/api/api'
import { newClientMessageId } from '@/lib/chat/clientMessageId'
import { spacePath, useProjects } from '@/lib/conversation/useProjects'
import { conversationErrorText } from '@/lib/conversation/conversationErrors'
import SpaceFields from './SpaceFields.vue'
import SpaceRetry from './SpaceRetry.vue'
import WorkspaceDelete from './WorkspaceDelete.vue'
import WorktreeSetup from './WorktreeSetup.vue'
import RepoReview from './RepoReview.vue'

const { projects, manager, save, refresh, selection, loading } = useProjects()
const { t, te, locale } = useI18n()
const router = useRouter()
const project = computed(() => {
  const target = manager.value
  return target && target.kind !== 'project' ? projects.value.find((row) => row.id === target.projectId) : undefined
})
const space = computed(() => {
  const target = manager.value
  return target && target.kind !== 'project' ? project.value?.spaces.find((s) => s.id === target.spaceId) : undefined
})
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
    : t(project.value ? 'projects.newChild' : 'projects.newProject'),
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
  const key = JSON.stringify(input)
  if (attempt?.key !== key) attempt = { key, id: newClientMessageId() }
  const requestId = attempt.id
  creating.value = true
  error.value = ''
  try {
    if (start.kind === 'project') {
      const before = projects.value.slice()
      const row = await api.createProject({ name: input.name, repos: input.repos, requestId })
      if (start !== manager.value) return
      if (loading.value) await refresh()
      if (start !== manager.value) return
      const current = projects.value.find((p) => p.id === row.id && !before.includes(p))
      if (!current) save(row)
      selection.value = row.id
      const saved = current ?? row
      const root = saved.spaces.find((s) => s.id === saved.defaultSpaceId)
      manager.value = root && !root.ready ? { kind: 'inspect', spaceId: root.id, projectId: row.id } : undefined
      void router.push('/dashboard')
    } else {
      const row = await api.createSpace(start.projectId, { ...input, requestId })
      if (start !== manager.value) return
      if (loading.value) await refresh()
      if (start !== manager.value) return
      // The list may already contain a later retry from another tab.
      if (!project.value?.spaces.some((s) => s.id === row.id)) save(row)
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
        {{ t(inspect ? 'projects.location' : 'projects.parent') }} · {{ spacePath(project, space) }}
      </p>
      <template v-if="inspect && space && project">
        <p v-if="space.removalPending" class="text-warn">{{ t('projects.resumeRemoval') }}</p>
        <template v-else>
          <SpaceRetry
            v-if="!space.ready || space.repos.some((repo) => !repo.ready)"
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
      <AppButton v-if="inspect" variant="primary" :disabled="!space?.ready || busy" @click="startChat">{{
        t('projects.chat')
      }}</AppButton>
      <AppButton
        v-else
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
