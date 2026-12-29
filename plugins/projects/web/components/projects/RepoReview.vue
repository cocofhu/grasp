<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@plugins/projects/web/contracts/client'
import type { Space, SpaceRepo, Project, MergeReview } from '../../api/projectsClient'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import { spacePath } from '../../contracts/useProjects'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'

const { project, space, repo } = defineProps<{ project: Project; space: Space; repo: SpaceRepo }>()
const { t, te, locale } = useI18n()
const diffId = useId()
const source = computed(() => space.ready && repo.ready && !space.removalPending && space.id !== project.defaultSpaceId)
const targets = computed(() =>
  source.value
    ? project.spaces.flatMap((row) => {
        if (row.id === space.id || !row.ready || row.removalPending) return []
        const match = row.repos.find((r) => r.ready && r.repositoryId === repo.repositoryId)
        return match ? [{ row, branch: match.branch }] : []
      })
    : [],
)
const targetId = ref('')
const target = computed(() => targets.value.find(({ row }) => row.id === targetId.value))
watch(
  [() => space.id, () => repo.repositoryId, targets],
  ([spaceId, repositoryId, rows], [previousSpace, previousRepository]) => {
    if (spaceId === previousSpace && repositoryId === previousRepository && target.value) return
    targetId.value = (rows.find(({ row }) => row.id === (space.sourceSpaceId || project.defaultSpaceId)) || rows[0])?.row.id || ''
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
    !r.targetSparse &&
    !r.pathBlocked &&
    !r.conflict &&
    !r.truncated &&
    r.headSha !== r.targetSha &&
    r.targetId === target.value?.row.id &&
    r.repositoryId === repo.repositoryId
  )
})

const badge = computed(() => {
  const r = review.value
  if (pending.value) return { label: t('projects.mergeChecking'), tone: 'text-txt3' }
  if (mergedBranch.value) return { label: t('projects.mergeDone'), tone: 'text-ok' }
  if (conflict.value || r?.conflict) return { label: t('projects.mergeConflict'), tone: 'text-err' }
  if (!r) return { label: t('projects.mergeFailed'), tone: 'text-err' }
  if (r.dirty || r.targetDirty) return { label: t('projects.mergeDirty'), tone: 'text-warn' }
  if (r.targetSparse) return { label: t('projects.mergeSparse'), tone: 'text-warn' }
  if (r.pathBlocked) return { label: t('projects.mergePathBlocked'), tone: 'text-warn' }
  if (r.truncated) return { label: t('projects.mergePartial'), tone: 'text-warn' }
  if (!r.mergeable || r.headSha === r.targetSha) return { label: t('projects.unchanged'), tone: 'text-txt3' }
  return { label: t('projects.mergeReady'), tone: 'text-ok' }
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
        error.value = t(result.conflict ? 'projects.conflict' : 'projects.gitFailed')
      }
      return
    }
    const pair = { repositoryId: repo.repositoryId, targetId: targetId.value }
    const next = await api.reviewSpace(space, action === 'summary' ? { ...pair, summaryOnly: true } : pair)
    if (current !== generation) return
    if (
      next.targetId !== pair.targetId ||
      next.repositoryId !== pair.repositoryId ||
      !next.headSha ||
      !next.targetSha ||
      next.branch !== repo.branch ||
      !next.targetBranch ||
      (action === 'diff' && next.summaryOnly)
    ) {
      error.value = t('projects.gitFailed')
      return
    }
    review.value = next
    expanded.value = action === 'diff'
  } catch (e) {
    if (current === generation) error.value = conversationErrorText(e, t, te, locale.value) || t('projects.gitFailed')
  } finally {
    if (current === generation) pending.value = undefined
  }
}
watch(
  [() => space.id, () => repo.repositoryId, () => repo.branch, targetId, () => target.value?.branch],
  () => act('summary'),
  { immediate: true },
)
onBeforeUnmount(() => generation++)
</script>

<template>
  <section class="min-w-0 space-y-3 p-4 text-[13px]">
    <div class="checkout-row">
      <span class="checkout-icon"><Icon name="git" :size="20" /></span>
      <div class="min-w-0">
        <div class="truncate text-sm font-semibold" :title="repo.name">{{ repo.name }}</div>
        <div class="checkout-ref">
          <Icon name="branch" :size="13" /><code class="truncate" :title="repo.branch">{{ repo.branch }}</code>
          <code v-if="repo.baseSha" class="text-txt3" :title="repo.baseSha">{{ repo.baseSha.slice(0, 8) }}</code>
        </div>
      </div>
      <span v-if="!source" class="checkout-ready"><Icon name="check-circle" :size="14" />{{ t('projects.repoReady') }}</span>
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
    <p v-if="repo.skippedChanges" class="text-xs text-warn">{{ t('projects.skipped') }}</p>
    <ul
      v-if="repo.skippedFiles?.length"
      class="max-h-24 overflow-auto break-all rounded bg-base p-2 font-mono text-xs text-txt2"
    >
      <li v-for="path in repo.skippedFiles" :key="path">{{ path }}</li>
      <li v-if="repo.skippedTruncated">{{ t('projects.skippedMore') }}</li>
    </ul>
    <div v-if="target" class="flex flex-wrap items-end gap-2">
      <label class="grid min-w-32 flex-1 gap-1 text-xs text-txt3">
        {{ t('projects.target') }}
        <select v-model="targetId" class="input w-full min-w-0 !text-xs" :disabled="pending === 'merge'">
          <option v-for="{ row, branch } in targets" :key="row.id" :value="row.id">
            {{ spacePath(project, row) }} · {{ row.id === targetId && review ? review.targetBranch : branch }}
          </option>
        </select>
      </label>
      <div class="flex items-center gap-1">
        <AppButton
          data-testid="merge-refresh"
          size="sm"
          variant="ghost"
          icon="refresh"
          :title="t('projects.recheck')"
          :aria-label="t('projects.recheck')"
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
          {{ t(expanded ? 'projects.mergeHide' : 'projects.review') }}
        </AppButton>
      </div>
    </div>
    <p v-else-if="source" class="text-xs text-txt3">{{ t('projects.noTarget') }}</p>
    <p v-if="mergedBranch" class="text-xs text-ok">{{ t('projects.merged', { branch: mergedBranch }) }}</p>
    <p v-if="error" class="text-xs text-err" role="alert">{{ error }}</p>
    <div v-if="expanded && review" :id="diffId" class="space-y-2 text-xs">
      <code class="break-all">
        {{ review.branch }} ({{ review.headSha.slice(0, 8) }}) → {{ review.targetBranch }} ({{ review.targetSha.slice(0, 8) }})
      </code>
      <pre v-if="review.diff" class="scroll-area max-h-72 overflow-auto rounded-md bg-base p-3 font-mono">{{ review.diff }}</pre>
      <p v-else class="text-txt3">{{ t('projects.noChanges') }}</p>
      <p v-if="review.targetSparse" class="text-warn">{{ t('projects.mergeSparseHelp') }}</p>
      <p v-if="review.pathBlocked" class="text-warn">{{ t('projects.mergePathHelp') }}</p>
      <p v-if="review.truncated" class="text-warn">{{ t('projects.truncated') }}</p>
      <p v-if="review.dirty || review.targetDirty" class="text-warn">{{ t('projects.mergeBlocked') }}</p>
      <AppButton v-if="canMerge" data-testid="merge-confirm" size="sm" variant="primary" @click="act('merge')">
        {{ t('projects.merge') }}
      </AppButton>
    </div>
  </section>
</template>

<style scoped>
.checkout-row, .checkout-ref, .checkout-ready { display: flex; align-items: center; }
.checkout-row { gap: 12px; }
.checkout-icon {
  display: grid;
  place-items: center;
  width: 38px;
  height: 38px;
  flex: none;
  border-radius: 10px;
  color: rgb(var(--c-txt));
  background: rgb(var(--c-txt) / .05);
}
.checkout-ref { margin-top: 3px; color: rgb(var(--c-txt2)); font-size: 12px; gap: 5px; }
.checkout-ref :deep(svg) { flex: none; }
.checkout-ready { gap: 5px; margin-left: auto; font-size: 12px; flex: none; color: light-dark(#087c5c,#6cdfbc); }
@media (max-width: 480px) {
  .checkout-row { gap: 8px; flex-wrap: wrap; }
  .checkout-row > div { flex: 1; }
  .checkout-icon { width: 32px; height: 32px; }
}
</style>
