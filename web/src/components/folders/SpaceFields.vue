<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/lib/api/api'
import type { Project } from '@/lib/api/apiTypes'
import type { Space, SpaceInput } from '@/lib/api/clients/foldersClient'
import { soloErrorText } from '@/lib/solo/soloErrors'
import ProjectDrawer from '@/components/solo/ProjectDrawer.vue'
import Icon from '@/components/ui/Icon.vue'

const { parent, initial, projectId } = defineProps<{ parent?: Space; initial?: SpaceInput; projectId?: string }>()
const { t, te, locale } = useI18n()
const name = ref(initial?.name || '')
const branch = ref(initial?.branch || '')
const projects = ref<Project[]>([])
const selected = ref(
  initial?.repos?.map((r) => r.projectId) ?? parent?.repos?.map((r) => r.projectId) ?? (projectId ? [projectId] : []),
)
const bases = ref<Record<string, string>>({})
const overrides = ref<Record<string, string>>({})
for (const repo of initial?.repos || []) {
  if (repo.baseRef) bases.value[repo.projectId] = repo.baseRef
  if (repo.branch) overrides.value[repo.projectId] = repo.branch
}
const drawer = ref(false)
const error = ref('')
const loading = ref(false)
const choices = computed(() => {
  const known = new Map(projects.value.map((row) => [row.id, row.name]))
  for (const repo of parent?.repos || []) known.set(repo.projectId, repo.name)
  for (const id of selected.value) if (!known.has(id)) known.set(id, id)
  return [...known].map(([id, label]) => ({ id, label }))
})
const input = computed<SpaceInput>(() => ({
  name: name.value.trim(),
  parentId: parent?.id || '',
  ...(parent && branch.value.trim() && { branch: branch.value.trim() }),
  repos: selected.value.map((id) => ({
    projectId: id,
    ...(parent && bases.value[id]?.trim() && { baseRef: bases.value[id]!.trim() }),
    ...(overrides.value[id]?.trim() && { branch: overrides.value[id]!.trim() }),
  })),
}))
const valid = computed(
  () => !!input.value.name && (!parent || !input.value.repos?.some((r) => !r.branch && !input.value.branch)),
)
async function load() {
  error.value = ''
  loading.value = true
  try {
    projects.value = await api.listProjects()
  } catch (e) {
    error.value = soloErrorText(e, t, te, locale.value)
  } finally {
    loading.value = false
  }
}
function add(project: Project) {
  projects.value = [...projects.value, project]
  selected.value.push(project.id)
  drawer.value = false
}
onMounted(load)
defineExpose({ input, valid })
</script>

<template>
  <div class="space-y-4 text-[13px] text-txt2">
    <label class="block">
      <span class="label">{{ t(parent ? 'folders.spaceName' : 'folders.folderName') }}</span>
      <input
        v-model="name"
        maxlength="80"
        class="input w-full"
        :placeholder="t(parent ? 'folders.spaceHint' : 'folders.folderHint')"
        data-testid="workspace-name"
      />
    </label>
    <label v-if="parent && selected.length" class="block">
      <span class="label">{{ t('folders.branch') }}</span>
      <input
        v-model="branch"
        class="input w-full"
        :placeholder="t('folders.perBranch')"
        data-testid="workspace-branch"
      />
    </label>
    <div>
      <div class="mb-2 flex items-center justify-between">
        <span class="label !mb-0">{{ t('folders.repositories') }}</span>
        <button type="button" class="flex items-center gap-1 text-xs text-accent-2" @click="drawer = true">
          <Icon name="plus" :size="14" />{{ t('folders.attachRepo') }}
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
              >{{ t('folders.base') }}
              <input
                v-model="bases[item.id]"
                class="input !text-xs"
                :placeholder="
                  t(parent.repos.some((r) => r.projectId === item.id) ? 'folders.baseCurrent' : 'folders.baseDefault')
                "
              />
            </label>
            <label class="grid min-w-0 gap-1 text-xs text-txt3"
              >{{ t(parent ? 'folders.branch' : 'folders.folderBranch') }}
              <input
                v-model="overrides[item.id]"
                class="input !text-xs"
                :placeholder="parent ? branch || t('folders.inherited') : t('folders.baseDefault')"
              />
            </label>
          </div>
        </div>
      </div>
      <p v-else class="rounded-lg bg-base p-3 text-xs text-txt3">
        {{ t(loading ? 'common.loading.inProgress' : 'folders.noRepo') }}
      </p>
      <p v-if="parent && selected.length" class="mt-2 text-xs leading-relaxed text-txt3">{{ t('folders.clean') }}</p>
    </div>
    <ProjectDrawer v-if="drawer" :open="drawer" @saved="add" @close="drawer = false" />
  </div>
</template>
