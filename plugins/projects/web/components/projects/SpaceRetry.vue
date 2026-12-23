<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import type { Space, SpaceRepo } from '../../api/projectsClient'
import { useProjects } from '../../contracts/useProjects'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

const { space, baseline } = defineProps<{ space: Space; baseline?: boolean }>()
const { t, te, locale } = useI18n()
const { retrySpace } = useProjects()
const isolated = computed(() => space.kind === 'isolated')
const fields = computed(() => (!baseline ? (['baseRef', 'branch'] as const) : (['branch'] as const)))
const failed = computed(() => space.repos.filter((repo) => !repo.ready))
type Edit = Partial<Pick<SpaceRepo, 'branch' | 'baseRef'>>
const edits = ref(new Map<string, Edit>())
const busy = ref(false)
const error = ref('')
defineExpose({ busy })

function edit(repo: SpaceRepo, field: keyof Edit, value: string) {
  const patch = edits.value.get(repo.repositoryId) ?? {}
  if (value === (repo[field] ?? '')) delete patch[field]
  else patch[field] = value
  if (Object.keys(patch).length) edits.value.set(repo.repositoryId, patch)
  else edits.value.delete(repo.repositoryId)
}

watch([() => space.projectId, () => space.id], () => {
  edits.value.clear()
  error.value = ''
})
// Keep only edits the server has not yet reflected in the refreshed workspace.
watch(
  failed,
  (repos) => {
    const current = new Map(repos.map((repo) => [repo.repositoryId, repo]))
    for (const [id, patch] of edits.value) {
      const repo = current.get(id)
      if (!repo) edits.value.delete(id)
      else for (const key of fields.value) {
        if (patch[key] === (repo[key] ?? '')) delete patch[key]
      }
    }
  },
  { deep: true },
)

function correction(repo: SpaceRepo) {
  const changes: Edit = {}
  const patch = edits.value.get(repo.repositoryId)
  for (const field of fields.value) {
    const value = patch?.[field]?.trim()
    if (value !== undefined && value !== (repo[field] ?? '')) changes[field] = value
  }
  return { repositoryId: repo.repositoryId, ...changes }
}

async function retry(exclude?: string) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await retrySpace(
      space,
      exclude || isolated.value ? undefined : failed.value.map(correction),
      exclude ? [exclude] : undefined,
    )
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="space-y-3 text-[13px]" data-testid="space-retry">
    <p class="text-warn" role="status">
      {{ t(!failed.length ? 'projects.notReady' : space.ready ? 'projects.optionalNotice' : 'projects.retryNotice') }}
    </p>
    <div v-for="repo in failed" :key="repo.repositoryId" class="space-y-2 rounded-lg border border-line p-3">
      <div class="flex items-center gap-2">
        <Icon name="alert" :size="15" class="text-warn" />
        <strong class="truncate">{{ repo.name }}</strong>
        <span v-if="repo.required === false" class="text-xs text-txt3">{{ t('projects.optional') }}</span>
      </div>

      <p v-if="repo.error === 'nestedRepository'" class="break-all text-xs text-err">
        {{ t('errors.workspace_nested_repository', { path: repo.errorPath }) }}
      </p>
      <p v-else class="text-xs text-err">
        {{ t(te('projects.' + repo.error) ? 'projects.' + repo.error : 'projects.gitFailed') }}
      </p>
      <div v-if="!isolated" class="grid gap-2 text-xs" :class="{ 'sm:grid-cols-2': !baseline }">
        <label v-for="field in fields" :key="field" class="grid gap-1">
          {{ t(field === 'baseRef' ? 'projects.base' : !baseline ? 'projects.branch' : 'projects.projectBranch') }}
          <input
            class="input min-w-0 !text-xs"
            :value="edits.get(repo.repositoryId)?.[field] ?? repo[field] ?? ''"
            :placeholder="baseline ? t('projects.baseDefault') : undefined"
            :disabled="busy"
            @input="edit(repo, field, ($event.target as HTMLInputElement).value)"
          />
        </label>
      </div>
      <AppButton
        v-if="!isolated && (baseline || space.repos.length > 1)"
        variant="ghost"
        size="sm"
        :disabled="busy"
        :data-testid="'exclude-' + repo.repositoryId"
        @click="retry(repo.repositoryId)"
        >{{ t('projects.exclude') }}</AppButton
      >
    </div>
    <p v-if="error" role="alert" class="text-err">{{ error }}</p>
    <AppButton size="sm" icon="refresh" :loading="busy" data-testid="retry-checkouts" @click="retry()">{{
      t(failed.length ? 'projects.retry' : 'common.buttons.retry')
    }}</AppButton>
  </section>
</template>
