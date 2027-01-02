<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import type { Space, SpaceRepo } from '../../api/projectsClient'
import { useProjects } from '../../contracts/useProjects'

const { space, repo } = defineProps<{ space: Space; repo: SpaceRepo }>()
const { t, te, locale } = useI18n()
const { retrySetup } = useProjects()
const busy = ref(false)
const error = ref('')
const failed = computed(() => repo.setup?.state === 'failed')
const skipped = computed(() => repo.skippedChanges || !!repo.skippedFiles?.length)
async function retry() {
  if (busy.value || !failed.value) return
  busy.value = true
  error.value = ''
  try {
    await retrySetup(space, repo)
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="skipped || (repo.setup && repo.setup.state !== 'succeeded')" class="status"
    :class="{ warning: failed || skipped }">
    <div class="run" role="status">
      <Icon :name="failed || skipped ? 'alert' : 'spinner'" :size="15" class="shrink-0" />
      <strong class="truncate" :title="repo.name">{{ repo.name }}</strong>
      <span v-if="failed">{{ t('projects.setupFailed') }}</span>
      <span v-else-if="repo.setup?.state === 'queued'">{{ t('projects.setupQueued') }}</span>
      <span v-else-if="repo.setup?.state === 'running'">{{ t('projects.setupRunning') }}</span>
      <AppButton v-if="failed" size="sm" class="ml-auto shrink-0" :loading="busy"
        data-testid="retry-setup" @click="retry">{{ t('projects.setupRetry') }}</AppButton>
    </div>
    <details v-if="failed && repo.setup?.log">
      <summary class="cursor-pointer">{{ t('projects.setupLog') }}</summary>
      <pre class="mt-2 max-h-40 overflow-auto whitespace-pre-wrap break-words rounded bg-surface p-3">{{ repo.setup.log }}</pre>
    </details>
    <p v-if="skipped">{{ t('projects.skipped') }}</p>
    <ul v-if="repo.skippedFiles?.length" class="max-h-24 overflow-auto break-all font-mono">
      <li v-for="file in repo.skippedFiles" :key="file">{{ file }}</li>
      <li v-if="repo.skippedTruncated">{{ t('projects.skippedMore') }}</li>
    </ul>
    <p v-if="error" role="alert" class="text-err">{{ error }}</p>
  </div>
</template>

<style scoped>
.status {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 7px;
  margin: 0 8px 12px;
  border-radius: 10px;
  padding: 10px 12px;
  background: rgb(var(--c-txt) / .035);
  color: rgb(var(--c-txt2));
  font-size: 12px;
}
.run { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.run strong { max-width: 100%; }
.warning { background: rgb(var(--c-warn) / .08); }
.warning .run :deep(svg) { color: rgb(var(--c-warn)); }
</style>
