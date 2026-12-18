<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/lib/api/api'
import type { Space, SpaceRepo, Folder, MergeReview } from '@/lib/api/clients/foldersClient'
import { soloErrorText } from '@/lib/solo/soloErrors'
import { spacePath } from '@/lib/solo/useFolders'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'

const { folder, space, repo } = defineProps<{ folder: Folder; space: Space; repo: SpaceRepo }>()
const { t, te, locale } = useI18n()
const diffId = useId()
const source = computed(() => space.ready && repo.ready && !space.removalPending && space.id !== folder.defaultSpaceId)
const targets = computed(() =>
  source.value
    ? folder.spaces.flatMap((row) => {
        if (row.id === space.id || !row.ready || row.removalPending || row.hidden) return []
        const match = row.repos.find((r) => r.ready && r.projectId === repo.projectId)
        return match ? [{ row, branch: match.branch }] : []
      })
    : [],
)
const targetId = ref('')
const target = computed(() => targets.value.find(({ row }) => row.id === targetId.value))
watch(
  [() => space.id, () => repo.projectId, targets],
  ([spaceId, projectId, rows], [previousSpace, previousProject]) => {
    if (spaceId === previousSpace && projectId === previousProject && target.value) return
    targetId.value = (rows.find(({ row }) => row.id === space.parentId) || rows[0])?.row.id || ''
  },
  { immediate: true },
)

type Action = 'summary' | 'diff' | 'merge'
const pending = ref<Action>()
const review = ref<MergeReview>()
const expanded = ref(false)
const mergedBranch = ref('')
const conflict = ref(false)
const error = ref('')
const canMerge = computed(() => {
  const r = review.value
  return !!(
    expanded.value &&
    !pending.value &&
    r?.mergeable &&
    !r.summaryOnly &&
    !r.dirty &&
    !r.targetDirty &&
    !r.conflict &&
    !r.truncated &&
    r.headSha !== r.targetSha &&
    r.targetId === target.value?.row.id &&
    r.projectId === repo.projectId
  )
})

const badge = computed(() => {
  const r = review.value
  if (pending.value) return { label: t('folders.mergeChecking'), tone: 'text-txt3' }
  if (mergedBranch.value) return { label: t('folders.mergeDone'), tone: 'text-ok' }
  if (conflict.value || r?.conflict) return { label: t('folders.mergeConflict'), tone: 'text-err' }
  if (!r) return { label: t('folders.mergeFailed'), tone: 'text-err' }
  if (r.dirty || r.targetDirty) return { label: t('folders.mergeDirty'), tone: 'text-warn' }
  if (r.truncated) return { label: t('folders.mergePartial'), tone: 'text-warn' }
  if (!r.mergeable || r.headSha === r.targetSha) return { label: t('folders.unchanged'), tone: 'text-txt3' }
  return { label: t('folders.mergeReady'), tone: 'text-ok' }
})

// A target can change while the previous sandbox check is in flight. A new
// check also invalidates any diff the user had opened for the previous heads.
let generation = 0
async function act(action: Action) {
  const snapshot = review.value
  if (action === 'merge' && (!canMerge.value || !snapshot)) return
  const current = ++generation
  review.value = undefined
  expanded.value = conflict.value = false
  error.value = mergedBranch.value = ''
  pending.value = undefined
  if (!target.value) return
  pending.value = action
  try {
    if (action === 'merge' && snapshot) {
      const result = await api.mergeSpace(space, snapshot)
      if (current !== generation) return
      if (result.merged) mergedBranch.value = snapshot.targetBranch
      else {
        conflict.value = result.conflict
        error.value = t(result.conflict ? 'folders.conflict' : 'folders.gitFailed')
      }
      return
    }
    const pair = { projectId: repo.projectId, targetId: targetId.value }
    const next = await api.reviewSpace(space, action === 'summary' ? { ...pair, summaryOnly: true } : pair)
    if (current !== generation) return
    if (
      next.targetId !== pair.targetId ||
      next.projectId !== pair.projectId ||
      !next.headSha ||
      !next.targetSha ||
      next.branch !== repo.branch ||
      !next.targetBranch ||
      (action === 'diff' && next.summaryOnly)
    ) {
      error.value = t('folders.gitFailed')
      return
    }
    review.value = next
    expanded.value = action === 'diff'
  } catch (e) {
    if (current === generation) error.value = soloErrorText(e, t, te, locale.value) || t('folders.gitFailed')
  } finally {
    if (current === generation) pending.value = undefined
  }
}
watch(
  [() => space.id, () => repo.projectId, () => repo.branch, targetId, () => target.value?.branch],
  () => act('summary'),
  { immediate: true },
)
onBeforeUnmount(() => generation++)
</script>

<template>
  <section class="min-w-0 space-y-3 rounded-lg border border-line p-3 text-[13px]">
    <div class="flex flex-wrap items-center gap-2">
      <Icon name="git" :size="15" class="shrink-0 text-accent" />
      <strong class="truncate" :title="repo.name">{{ repo.name }}</strong>
      <code class="truncate text-xs text-txt2" :title="repo.branch">{{ repo.branch }}</code>
      <code v-if="repo.baseSha" class="text-xs text-txt3" :title="repo.baseSha">{{ repo.baseSha.slice(0, 8) }}</code>
      <span
        v-if="target"
        data-testid="merge-status"
        role="status"
        class="ml-auto inline-flex items-center gap-1.5 text-xs font-medium"
        :class="badge.tone"
      >
        <Icon v-if="pending" name="spinner" :size="12" />
        <span v-else aria-hidden="true" class="size-1.5 rounded-full bg-current" />
        {{ badge.label }}
      </span>
    </div>
    <p v-if="repo.skippedChanges" class="text-xs text-warn">{{ t('folders.skipped') }}</p>
    <ul
      v-if="repo.skippedFiles?.length"
      class="max-h-24 overflow-auto break-all rounded bg-base p-2 font-mono text-xs text-txt2"
    >
      <li v-for="path in repo.skippedFiles" :key="path">{{ path }}</li>
      <li v-if="repo.skippedTruncated">{{ t('folders.skippedMore') }}</li>
    </ul>
    <div v-if="target" class="flex flex-wrap items-end gap-2">
      <label class="grid min-w-32 flex-1 gap-1 text-xs text-txt3">
        {{ t('folders.target') }}
        <select v-model="targetId" class="input w-full min-w-0 !text-xs" :disabled="pending === 'merge'">
          <option v-for="{ row, branch } in targets" :key="row.id" :value="row.id">
            {{ spacePath(folder, row) }} · {{ row.id === targetId && review ? review.targetBranch : branch }}
          </option>
        </select>
      </label>
      <div class="flex items-center gap-1">
        <AppButton
          data-testid="merge-refresh"
          size="sm"
          variant="ghost"
          icon="refresh"
          :title="t('folders.recheck')"
          :aria-label="t('folders.recheck')"
          :disabled="!!pending"
          @click="act('summary')"
        />
        <AppButton
          v-if="review || pending === 'diff'"
          data-testid="merge-review"
          size="sm"
          variant="outline"
          :loading="pending === 'diff'"
          :aria-expanded="expanded"
          :aria-controls="expanded ? diffId : undefined"
          @click="expanded ? (expanded = false) : act('diff')"
        >
          {{ t(expanded ? 'folders.mergeHide' : 'folders.review') }}
        </AppButton>
      </div>
    </div>
    <p v-else-if="source" class="text-xs text-txt3">{{ t('folders.noTarget') }}</p>
    <p v-if="mergedBranch" class="text-xs text-ok">{{ t('folders.merged', { branch: mergedBranch }) }}</p>
    <p v-if="error" class="text-xs text-err" role="alert">{{ error }}</p>
    <div v-if="expanded && review" :id="diffId" class="space-y-2 text-xs">
      <code class="break-all">
        {{ review.branch }} ({{ review.headSha.slice(0, 8) }}) → {{ review.targetBranch }} ({{ review.targetSha.slice(0, 8) }})
      </code>
      <pre v-if="review.diff" class="scroll-area max-h-72 overflow-auto rounded-md bg-base p-3 font-mono">{{ review.diff }}</pre>
      <p v-else class="text-txt3">{{ t('folders.noChanges') }}</p>
      <p v-if="review.truncated" class="text-warn">{{ t('folders.truncated') }}</p>
      <p v-if="review.dirty || review.targetDirty" class="text-warn">{{ t('folders.mergeBlocked') }}</p>
      <AppButton v-if="canMerge" data-testid="merge-confirm" size="sm" variant="primary" @click="act('merge')">
        {{ t('folders.merge') }}
      </AppButton>
    </div>
  </section>
</template>
