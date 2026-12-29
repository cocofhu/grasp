<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/projects/web/contracts/client'
import type { Repository } from '@/plugins/api/transport/apiTypes'
import type { Space, SpaceInput } from '../../api/projectsClient'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import ProjectIdentity from './ProjectIdentity.vue'
import RepositoryDrawer from './RepositoryDrawer.vue'
import Icon from '@/components/ui/Icon.vue'

const { parent, repositoryId, restricted } = defineProps<{ parent?: Space; repositoryId?: string; restricted?: boolean }>()
const { t, te, locale } = useI18n()
const identity = ref<InstanceType<typeof ProjectIdentity>>()
const name = ref('')
const branch = ref('')
const repositoryNames = ref(new Map<string, string>())
const selected = ref(parent?.repos?.filter((r) => r.ready).map((r) => r.repositoryId) ?? (repositoryId ? [repositoryId] : []))
const bases = ref<Record<string, string>>({})
const branches = ref<Record<string, string>>({})
const drawer = ref(false)
const error = ref('')
const loading = ref(false)
const choices = computed(() => {
  const known = new Map(repositoryNames.value)
  for (const repo of parent?.repos || []) if (!restricted || repo.ready) known.set(repo.repositoryId, repo.name)
  for (const id of selected.value) if (!known.has(id)) known.set(id, id)
  return [...known].map(([id, label]) => ({ id, label }))
})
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
  () => !identity.value?.busy && !!input.value.name && (!!parent || selected.value.every((id) => branches.value[id] !== undefined)),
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
function add(repository: Repository) {
  register(repository)
  if (!selected.value.includes(repository.id)) selected.value.push(repository.id)
  drawer.value = false
}
onMounted(() => { if (!restricted) void load() })
defineExpose({ input, valid, identity })
</script>

<template>
  <div class="space-y-4 text-[13px] text-txt2">
    <ProjectIdentity v-if="!parent" ref="identity" v-model="name" />
    <label v-else class="block">
      <span class="label">{{ t(parent ? 'projects.spaceName' : 'projects.projectName') }}</span>
      <input
        v-model="name"
        maxlength="80"
        class="input w-full"
        :placeholder="t(parent ? 'projects.spaceHint' : 'projects.projectHint')"
        data-testid="workspace-name"
      />
    </label>
    <label v-if="parent && selected.length" class="block">
      <span class="label">{{ t('projects.branch') }}</span>
      <input
        v-model="branch"
        class="input w-full"
        :placeholder="t('projects.perBranch')"
        data-testid="workspace-branch"
      />
    </label>
    <div>
      <div class="mb-2 flex items-center justify-between">
        <span class="label !mb-0">{{ t('projects.repositories') }}</span>
        <button v-if="!restricted" type="button" class="flex items-center gap-1 text-xs text-accent-2" @click="drawer = true">
          <Icon name="plus" :size="14" />{{ t('projects.attachRepo') }}
        </button>
      </div>
      <div v-if="error" role="alert" class="text-err">
        {{ error }} <button type="button" @click="load">{{ t('common.buttons.retry') }}</button>
      </div>
      <div v-if="choices.length" class="divide-y divide-line rounded-lg border border-line bg-base/50">
        <div v-for="item in choices" :key="item.id" class="px-3 py-2.5">
          <label class="flex items-center gap-2 font-medium text-txt">
            <input v-model="selected" type="checkbox" :value="item.id" class="accent-accent" />
            <span class="truncate">{{ item.label }}</span>
          </label>
          <div v-if="selected.includes(item.id)" class="mt-2 grid gap-2" :class="{ 'sm:grid-cols-2': parent }">
            <label v-if="parent" class="grid min-w-0 gap-1 text-xs text-txt3"
              >{{ t('projects.base') }}
              <input v-model="bases[item.id]" class="input !text-xs" :placeholder="t('projects.baseMain')" />
            </label>
            <label class="grid min-w-0 gap-1 text-xs text-txt3"
              >{{ t(parent ? 'projects.branch' : 'projects.projectBranch') }}
              <input
                v-model="branches[item.id]"
                class="input !text-xs"
                :placeholder="parent ? branch || t('projects.inherited') : t('projects.baseDefault')"
              />
            </label>
          </div>
        </div>
      </div>
      <p v-else class="rounded-lg bg-base p-3 text-xs text-txt3">
        {{ t(loading ? 'common.loading.inProgress' : 'projects.noRepo') }}
      </p>
      <p v-if="parent && selected.length" class="mt-2 text-xs leading-relaxed text-txt3">{{ t('projects.clean') }}</p>
    </div>
    <RepositoryDrawer v-if="drawer" :open="drawer" @saved="add" @close="drawer = false" />
  </div>
</template>
