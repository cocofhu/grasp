<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/projects/web/contracts/client'
import type { Repository } from '@/plugins/api/transport/apiTypes'
import type { Space, SpaceInput } from '../../api/projectsClient'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import ProjectIdentity from './ProjectIdentity.vue'
import ProjectRepositoryBranch from './ProjectRepositoryBranch.vue'
import RepositoryForm from './RepositoryForm.vue'
import AppModal from '@/components/ui/AppModal.vue'
import RepositoryPicker from './RepositoryPicker.vue'

const { parent, repositoryId, restricted, resume, savedNames } = defineProps<{
  parent?: Space
  repositoryId?: string
  restricted?: boolean
  resume?: Parameters<typeof api.createProject>[0]
  savedNames?: Map<string, string>
}>()
const { t, te, locale } = useI18n()
const identity = ref<InstanceType<typeof ProjectIdentity>>()
const name = ref(resume?.name ?? '')
const branch = ref('')
const repositoryNames = ref(new Map<string, string>())
const selected = ref(new Set(resume?.repos?.map(r => r.repositoryId) ??
  parent?.repos?.filter((r) => r.ready).map((r) => r.repositoryId) ?? (repositoryId ? [repositoryId] : [])))
const bases = ref<Record<string, string>>({})
const branches = ref<Record<string, string>>(Object.fromEntries(resume?.repos?.map(r => [r.repositoryId, r.branch ?? '']) ?? []))
const adding = ref(false)
const urls = ref(new Map<string, string>())
const picker = ref<InstanceType<typeof RepositoryPicker>>()
const error = ref('')
const loading = ref(false)
const choices = computed(() => {
  const known = new Map(repositoryNames.value)
  for (const repo of parent?.repos || []) if (!restricted || repo.ready) known.set(repo.repositoryId, repo.name)
  for (const id of selected.value) if (!known.has(id)) known.set(id, savedNames?.get(id) ?? id)
  return [...known].map(([id, label]) => ({ id, label, url: urls.value.get(id) }))
})
function select(ids: string[], active: boolean) {
  for (const id of ids) {
    if (active) selected.value.add(id)
    else selected.value.delete(id)
  }
}
const repos = computed(() => Array.from(selected.value, id => ({
  repositoryId: id,
  ...(parent && bases.value[id]?.trim() && { baseRef: bases.value[id]!.trim() }),
  ...(branches.value[id]?.trim() && { branch: branches.value[id]!.trim() }),
})))
const input = computed<SpaceInput>(() => ({
  name: name.value.trim(),
  ...(parent && branch.value.trim() && { branch: branch.value.trim() }),
  repos: repos.value,
}))
const valid = computed(
  () => !adding.value && !!input.value.name && (!!parent || repos.value.every(repo => branches.value[repo.repositoryId] !== undefined)),
)
function register(repository: Repository) {
  repositoryNames.value.set(repository.id, repository.name)
  urls.value.set(repository.id, repository.repoUrl)
  // An explicit empty field follows remote HEAD, even if the list arrives after an edit.
  if (!parent) branches.value[repository.id] ??= repository.defaultBranch?.trim() ?? ''
}
async function load() {
  error.value = ''
  loading.value = true
  try {
    for (const repository of await api.listRepositories()) register(repository)
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    loading.value = false
  }
}
function add(repository: Repository) {
  register(repository)
  selected.value.add(repository.id)
  adding.value = false
  void picker.value?.revealAdded(repository.id)
}
onMounted(() => { if (!restricted) void load() })
defineExpose({ input, valid, identity, repositoryNames })
</script>

<template>
  <div class="text-[13px] text-txt2" :class="parent ? 'space-y-4' : 'creation-fields'">
    <ProjectIdentity v-if="!parent" ref="identity" v-model="name" :saved="resume?.icon" />
    <label v-else class="block">
      <span class="label">{{ t('projects.spaceName') }}</span>
      <input
        v-model="name"
        maxlength="80"
        class="input w-full"
        :placeholder="t('projects.spaceHint')"
        data-testid="workspace-name"
      />
    </label>
    <label v-if="parent && choices.length" class="block">
      <span class="label">{{ t('projects.branch') }}</span>
      <input
        v-model="branch"
        class="input w-full disabled:opacity-60"
        :disabled="!selected.size"
        :placeholder="t('projects.perBranch')"
        data-testid="workspace-branch"
      />
    </label>
    <RepositoryPicker ref="picker" :selected="selected" @select="select" :choices="choices" :project="!parent" :restricted="restricted"
      :error="error" :loading="loading" @add="adding = true" @retry="load" v-slot="{ id, enabled }">
      <ProjectRepositoryBranch v-if="!parent" :id="id" v-model="branches[id]" :enabled="enabled" />
      <div v-else class="grid grid-cols-[1.22fr_1fr] gap-2 text-xs text-txt2" :class="{ 'opacity-60': !enabled }">
        <label class="grid min-w-0 gap-1">
          <span class="truncate" :title="t('projects.base')">{{ t('projects.base') }}</span>
          <input v-model="bases[id]" :disabled="!enabled" :data-testid="'repository-base-' + id"
            class="input min-w-0 text-ellipsis px-2.5 md:py-1.5 md:text-[13px]"
            :placeholder="t('projects.baseMain')" :title="t('projects.baseMain')" />
        </label>
        <label class="grid min-w-0 gap-1">
          <span>{{ t('projects.branch') }}</span>
          <input
            v-model="branches[id]"
            :disabled="!enabled"
            :data-testid="'repository-branch-' + id"
            spellcheck="false"
            class="input min-w-0 text-ellipsis px-2.5 md:py-1.5 md:text-[13px]"
            :placeholder="branch || t('projects.inherited')"
          />
        </label>
      </div>
    </RepositoryPicker>
    <AppModal v-if="adding" open trap-focus close-on-esc :width="520" :title="t('pages.repositories.new')"
      :close-label="t('common.buttons.close')" @close="adding = false">
      <RepositoryForm @saved="add" @cancel="adding = false" />
    </AppModal>
  </div>
</template>

<style scoped>
.creation-fields {
  --project-ink: light-dark(#6847dd, #baabff);
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 19px;
}
@media (max-height: 590px) {
  .creation-fields { gap: 12px; }
}
</style>
