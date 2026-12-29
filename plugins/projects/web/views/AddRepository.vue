<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import { api, type Project } from '../contracts/client'
import { useProjects } from '../contracts/useProjects'

const props = defineProps<{ project: Project }>()
const { t } = useI18n()
const { refresh, manager } = useProjects()
const root = computed(() => props.project.spaces.find(s => s.id === props.project.defaultSpaceId))
const open = ref(false)
const busy = ref(false)
const pending = ref(false)
const failed = ref('')
const id = ref('')
const branch = ref('')
const options = ref<Awaited<ReturnType<typeof api.listRepositories>>>([])
const repo = computed(() => options.value.find(r => r.id === id.value))
let version = 0
let snapshot: { revision: number; spaceRevision: number }
onBeforeUnmount(() => { version++ })
async function show() {
  if (!root.value) return
  const request = ++version
  snapshot = { revision: props.project.revision, spaceRevision: root.value.revision }
  id.value = branch.value = ''
  options.value = []
  failed.value = ''
  open.value = pending.value = true
  try {
    const rows = await api.listRepositories()
    if (request === version) options.value = rows.filter(row => !root.value?.repos.some(r => r.repositoryId === row.id))
  } catch {
    if (request === version) failed.value = t('projects.appendRepo.failed')
  } finally {
    if (request === version) pending.value = false
  }
}
async function add() {
  if (!repo.value || busy.value || failed.value) return
  const request = ++version
  busy.value = true
  const projectId = props.project.id
  try {
    const result = await api.addRepository(projectId, { repositoryId: id.value, branch: branch.value.trim(), ...snapshot })
    if (request !== version) return
    open.value = false
    if (!result.spaces.find(s => s.id === result.defaultSpaceId)?.ready) {
      manager.value = { kind: 'inspect', projectId, spaceId: result.defaultSpaceId }
    }
  } catch (error) {
    if (request === version) {
      failed.value = (error as { status?: number })?.status === 409
        ? t('projects.appendRepo.conflict') : t('projects.appendRepo.failed')
    }
  } finally {
    if (request === version) {
      await refresh()
      if (request === version) busy.value = false
    }
  }
}
</script>
<template>
  <AppButton class="compact-button" icon="plus" :disabled="!root?.ready" @click="show">{{ t('projects.appendRepo.title') }}</AppButton>
  <AppModal :open="open" :title="t('projects.appendRepo.title')" :width="470" trap-focus close-on-esc
    :close-label="t('projects.members.cancel')" @close="!busy && (open = false)">
    <AppSkeleton v-if="pending" />
    <div v-else-if="failed" role="alert">{{ failed }} <AppButton @click="show">{{ t('projects.hub.retry') }}</AppButton></div>
    <div v-else-if="options.length" class="grid gap-3">
      <AppSelect v-model="id" :options="options.map(r => ({ value: r.id, label: r.name }))" searchable
        :placeholder="t('projects.appendRepo.select')" :aria-label="t('projects.appendRepo.select')" @update:model-value="branch = ''" />
      <code v-if="repo" class="break-all">{{ repo.repoDirName || repo.name }} · {{ repo.defaultBranch || 'HEAD' }}</code>
      <input class="input" v-model="branch" :aria-label="t('projects.hub.branch')" :placeholder="t('projects.appendRepo.branch')" />
      <p class="text-sm text-txt3">{{ t('projects.appendRepo.note') }}</p>
    </div>
    <RouterLink v-else to="/settings/repositories">{{ t('projects.appendRepo.none') }}</RouterLink>
    <template #footer>
      <AppButton variant="ghost" :disabled="busy" @click="open = false">{{ t('projects.members.cancel') }}</AppButton>
      <AppButton variant="primary" :loading="busy" :disabled="!!failed || pending || !repo || busy" @click="add">{{ t('projects.appendRepo.title') }}</AppButton>
    </template>
  </AppModal>
</template>
