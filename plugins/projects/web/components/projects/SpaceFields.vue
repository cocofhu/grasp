<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/projects/web/contracts/client'
import type { Repository } from '@/plugins/api/transport/apiTypes'
import type { Space, SpaceInput } from '../../api/projectsClient'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import ProjectIdentity from './ProjectIdentity.vue'
import ProjectRepositoryBranch from './ProjectRepositoryBranch.vue'
import RepositoryForm from './RepositoryForm.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSkeleton from '@/components/ui/AppSkeleton.vue'
import AppSwitchRow from '@/components/ui/AppSwitchRow.vue'
import Icon from '@/components/ui/Icon.vue'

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
const selected = ref(resume?.repos?.map(r => r.repositoryId) ??
  parent?.repos?.filter((r) => r.ready).map((r) => r.repositoryId) ?? (repositoryId ? [repositoryId] : []))
const bases = ref<Record<string, string>>({})
const branches = ref<Record<string, string>>(Object.fromEntries(resume?.repos?.map(r => [r.repositoryId, r.branch ?? '']) ?? []))
const adding = ref(false)
const query = ref('')
const list = ref<HTMLElement>()
const error = ref('')
const loading = ref(false)
const choices = computed(() => {
  const known = new Map(repositoryNames.value)
  for (const repo of parent?.repos || []) if (!restricted || repo.ready) known.set(repo.repositoryId, repo.name)
  const enabled = new Set(selected.value)
  for (const id of enabled) if (!known.has(id)) known.set(id, savedNames?.get(id) ?? id)
  return [...known].map(([id, label]) => ({ id, label, enabled: enabled.has(id) }))
})
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return term ? choices.value.filter(item => item.label.toLowerCase().includes(term)) : choices.value
})
const allSelected = computed(() => selected.value.length === choices.value.length)
function toggleAll() {
  selected.value = allSelected.value ? [] : choices.value.map(item => item.id)
}
const input = computed<SpaceInput>(() => ({
  name: name.value.trim(),
  ...(parent && branch.value.trim() && { branch: branch.value.trim() }),
  repos: selected.value.map((id) => ({
    repositoryId: id,
    ...(parent && bases.value[id]?.trim() && { baseRef: bases.value[id]!.trim() }),
    ...(branches.value[id]?.trim() && { branch: branches.value[id]!.trim() }),
  })),
}))
const valid = computed(
  () => !adding.value && !!input.value.name && (!!parent || selected.value.every((id) => branches.value[id] !== undefined)),
)
function register(repository: Repository) {
  repositoryNames.value.set(repository.id, repository.name)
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
function selectRepository(id: string, enabled: boolean) {
  const index = selected.value.indexOf(id)
  if (enabled && index < 0) selected.value.push(id)
  if (!enabled && index >= 0) selected.value.splice(index, 1)
}
async function add(repository: Repository) {
  register(repository)
  selectRepository(repository.id, true)
  query.value = ''
  adding.value = false
  await nextTick()
  list.value?.lastElementChild?.scrollIntoView({ block: 'nearest' })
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
        :disabled="!selected.length"
        :placeholder="t('projects.perBranch')"
        data-testid="workspace-branch"
      />
    </label>
    <div :class="{ 'repo-section': !parent }">
      <div class="repo-heading mb-2 flex flex-wrap items-center justify-between gap-1.5">
        <span class="label !mb-0 flex items-center gap-1.5">{{ t('projects.repositories') }}
          <span v-if="!parent" class="quantity" :class="{ chosen: selected.length }">
            {{ selected.length ? t('projects.creation.selected', { count: selected.length }) : t('projects.optional') }}
          </span>
        </span>
        <div v-if="!restricted" class="flex items-center gap-3 text-xs">
          <button v-if="!parent && choices.length > 1 && !query.trim()" type="button" class="bulk text-txt2 hover:text-txt" @click="toggleAll">
            {{ t(allSelected ? 'projects.creation.clear' : 'projects.creation.selectAll') }}
          </button>
          <button v-if="parent || choices.length || error" type="button" class="attach flex items-center gap-1 text-accent-2 hover:underline" @click="adding = true">
            <Icon name="plus" :size="14" />{{ t('projects.attachRepo') }}
          </button>
        </div>
      </div>
      <label v-if="!parent && choices.length > 5" class="relative mb-2 block">
        <Icon name="search" :size="15" class="absolute left-3 top-1/2 -translate-y-1/2 text-txt3" />
        <input v-model="query" type="search" class="input w-full !pl-9" :aria-label="t('pages.repositories.search')"
          :placeholder="t('pages.repositories.search')" @keydown.enter.prevent />
      </label>
      <div v-if="error" role="alert" class="text-err">
        {{ error }} <button type="button" @click="load">{{ t('common.buttons.retry') }}</button>
      </div>
      <div v-if="visible.length" ref="list" class="border border-line [container-type:inline-size]"
        :class="parent ? 'divide-y divide-line overflow-hidden rounded-lg' : 'repo-list scroll-area'">
        <AppSwitchRow
          v-for="item in visible"
          :key="item.id"
          role="group"
          :aria-label="item.label"
          :model-value="item.enabled"
          :label="item.label"
          :test-id="'repository-switch-' + item.id"
          :inline-fields="!parent"
          :class="parent ? '[--row-fields-width:248px]' : 'project-repo'"
          icon="git"
          @update:model-value="selectRepository(item.id, $event)"
        >
          <ProjectRepositoryBranch v-if="!parent" :id="item.id" v-model="branches[item.id]" :enabled="item.enabled" />
          <div v-else class="grid grid-cols-[1.22fr_1fr] gap-2 text-xs text-txt2" :class="{ 'opacity-60': !item.enabled }">
            <label class="grid min-w-0 gap-1">
              <span class="truncate" :title="t('projects.base')">{{ t('projects.base') }}</span>
              <input v-model="bases[item.id]" :disabled="!item.enabled" :data-testid="'repository-base-' + item.id"
                class="input min-w-0 text-ellipsis px-2.5 md:py-1.5 md:text-[13px]"
                :placeholder="t('projects.baseMain')" :title="t('projects.baseMain')" />
            </label>
            <label class="grid min-w-0 gap-1">
              <span>{{ t('projects.branch') }}</span>
              <input
                v-model="branches[item.id]"
                :disabled="!item.enabled"
                :data-testid="'repository-branch-' + item.id"
                spellcheck="false"
                class="input min-w-0 text-ellipsis px-2.5 md:py-1.5 md:text-[13px]"
                :placeholder="branch || t('projects.inherited')"
              />
            </label>
          </div>
        </AppSwitchRow>
      </div>
      <div v-else-if="!parent && loading" role="status" class="loading-repos">
        <span class="sr-only">{{ t('common.loading.inProgress') }}</span>
        <AppSkeleton list :rows="3" />
      </div>
      <button v-else-if="!parent && !choices.length && !error" type="button" class="empty-repos" @click="adding = true">
        <Icon name="plus" :size="16" />{{ t('projects.attachRepo') }}
      </button>
      <p v-else-if="!error" class="text-xs text-txt3">
        {{ t(loading ? 'common.loading.inProgress' : choices.length ? 'pages.repositories.noMatch' : 'projects.noRepo') }}
      </p>
      <p v-if="parent && choices.length" class="mt-2 text-xs leading-relaxed text-txt3">{{ t('projects.clean') }}</p>
    </div>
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
.repo-section .label {
  color: rgb(var(--c-txt));
  font-size: 13px;
  font-weight: 600;
  line-height: 20px;
}
.repo-section .repo-heading { min-height: 26px; }
.quantity {
  font-size: 11px;
  font-weight: 500;
  padding: 0 7px;
  border-radius: 6px;
  color: light-dark(#71717d, #aba9b6);
  background: rgb(var(--c-elevated));
}
.quantity.chosen { color: var(--project-ink); background: rgb(var(--c-accent) / .1); }
.repo-section .repo-heading button { height: 26px; }
.repo-section .attach { font-weight: 500; color: var(--project-ink); }
.bulk { display: flex; align-items: center; gap: 12px; }
.bulk::after { content: ''; height: 12px; width: 1px; background: rgb(var(--c-line-strong)); }
.bulk:hover { color: var(--project-ink); }
.repo-list {
  overflow-y: auto;
  max-height: min(262px, 37dvh);
  border-radius: 13px;
}
.project-repo {
  position: relative;
  min-height: 52px;
  padding-block: 6px;
  gap: 14px;
}
.project-repo + .project-repo::before {
  content: '';
  position: absolute;
  inset: 0 14px auto;
  height: 1px;
  background: rgb(var(--c-line) / .78);
}
@container (max-width: 365px) {
  .project-repo { padding-inline: 11px; gap: 9px; }
}
@container (max-width: 305px) {
  .project-repo :deep([data-icon="git"]) { display: none; }
}
.loading-repos { height: min(158px, 37dvh); overflow: hidden; }
.loading-repos :deep(.app-skeleton__row) { height: 46px; border-radius: 10px; }
.empty-repos {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
  min-height: 60px;
  border: 1px dashed rgb(var(--c-accent) / .35);
  border-radius: 12px;
  color: var(--project-ink);
  font-weight: 500;
}
.empty-repos:hover { background: rgb(var(--c-accent) / .06); }
@media (max-width: 360px) {
  .repo-section .repo-heading > div, .bulk { gap: 7px; }
}
@media (max-height: 590px) {
  .project-repo { min-height: 46px; }
  .creation-fields { gap: 12px; }
  .repo-section .repo-heading { gap: 2px; margin-bottom: 4px; }
}
</style>
