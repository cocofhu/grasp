<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/lib/api/api'
import type { Space, SpaceRepo, Folder, MergeReview } from '@/lib/api/clients/foldersClient'
import { soloErrorText } from '@/lib/solo/soloErrors'
import { spacePath } from '@/lib/solo/useFolders'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'

const { folder, space, repo } = defineProps<{ folder: Folder; space: Space; repo: SpaceRepo }>()
const { t, te, locale } = useI18n()
const source = computed(() => space.ready && space.id !== folder.defaultSpaceId)
const targets = computed(() =>
  folder.spaces.filter((s) => s.id !== space.id && s.ready && s.repos.some((r) => r.projectId === repo.projectId)),
)
const targetId = ref(targets.value.find((s) => s.id === space.parentId)?.id || targets.value[0]?.id || '')
const review = ref<MergeReview>()
const busy = ref(false)
const result = ref('')
const error = ref('')
watch(targetId, () => {
  review.value = undefined
  result.value = error.value = ''
})
async function act(confirm: boolean) {
  if (busy.value || !targetId.value) return
  const snapshot = review.value
  if (confirm && (!snapshot || snapshot.targetId !== targetId.value || snapshot.projectId !== repo.projectId)) return
  busy.value = true
  error.value = result.value = ''
  review.value = undefined
  try {
    if (confirm && snapshot) {
      const status = await api.mergeSpace(space, snapshot)
      if (status.merged) result.value = t('folders.merged', { branch: snapshot.targetBranch })
      else error.value = t(status.conflict ? 'folders.conflict' : 'folders.gitFailed')
    } else {
      review.value = await api.reviewSpace(space, { projectId: repo.projectId, targetId: targetId.value })
    }
  } catch (e) {
    error.value = soloErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="min-w-0 space-y-3 rounded-lg border border-line p-3 text-[13px]">
    <div class="flex items-center gap-2">
      <Icon name="git" :size="15" class="shrink-0 text-accent" />
      <strong class="truncate">{{ repo.name }}</strong>
      <code class="truncate text-xs text-txt2">{{ repo.branch }}</code>
      <code v-if="repo.baseSha" class="ml-auto text-xs text-txt3" :title="repo.baseSha">{{
        repo.baseSha.slice(0, 8)
      }}</code>
    </div>
    <p v-if="repo.skippedChanges" class="text-xs text-warn">{{ t('folders.skipped') }}</p>
    <ul
      v-if="repo.skippedFiles?.length"
      class="max-h-24 overflow-auto break-all rounded bg-base p-2 font-mono text-xs text-txt2"
    >
      <li v-for="path in repo.skippedFiles" :key="path">{{ path }}</li>
      <li v-if="repo.skippedTruncated">{{ t('folders.skippedMore') }}</li>
    </ul>
    <div v-if="source && targets.length" class="flex flex-wrap items-end gap-2">
      <label class="grid min-w-0 flex-1 gap-1 text-xs text-txt3"
        >{{ t('folders.target') }}
        <select v-model="targetId" class="input w-full min-w-0 !text-xs" :disabled="busy">
          <option v-for="row in targets" :key="row.id" :value="row.id">
            {{ spacePath(folder, row) }} · {{ row.repos.find((r) => r.projectId === repo.projectId)?.branch }}
          </option>
        </select>
      </label>
      <AppButton size="sm" variant="outline" :loading="busy" @click="act(false)">{{ t('folders.review') }}</AppButton>
    </div>
    <p v-else-if="source" class="text-xs text-txt3">{{ t('folders.noTarget') }}</p>
    <p v-if="result" class="text-xs text-ok" role="status">{{ result }}</p>
    <p v-if="error" class="text-xs text-err" role="alert">{{ error }}</p>
    <div v-if="review" class="space-y-2 text-xs">
      <code class="break-all"
        >{{ review.branch }} ({{ review.headSha.slice(0, 8) }}) → {{ review.targetBranch }} ({{
          review.targetSha.slice(0, 8)
        }})</code
      >
      <pre v-if="review.diff" class="scroll-area max-h-72 overflow-auto rounded-md bg-base p-3 font-mono">{{
        review.diff
      }}</pre>
      <p v-else class="text-txt3">{{ t('folders.noChanges') }}</p>
      <p v-if="review.truncated" class="text-warn">{{ t('folders.truncated') }}</p>
      <p v-if="review.dirty || review.targetDirty" class="text-warn">{{ t('folders.mergeBlocked') }}</p>
      <AppButton
        v-else-if="review.headSha !== review.targetSha && !review.truncated"
        size="sm"
        variant="primary"
        @click="act(true)"
        >{{ t('folders.merge') }}</AppButton
      >
    </div>
  </section>
</template>
