<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import { api } from '@/lib/api/api'
import type { Project, Space, SpaceRepo } from '@/lib/api/clients/projectsClient'
import { useProjects } from '@/lib/conversation/useProjects'
import { conversationErrorText } from '@/lib/conversation/conversationErrors'

const { project, space, repo } = defineProps<{ project: Project; space: Space; repo: SpaceRepo }>()
const { t, te, locale } = useI18n()
const { save } = useProjects()
const configured = computed(() => project.setupScripts?.[repo.repositoryId] || '')
const draft = ref(configured.value)
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const stateKeys = {
  queued: 'projects.setupQueued',
  running: 'projects.setupRunning',
  failed: 'projects.setupFailed',
  succeeded: 'projects.setupSucceeded',
}
watch(configured, (value, old) => {
  if (draft.value === old) draft.value = value
})
async function submit(retry: boolean) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  saved.value = false
  try {
    if (retry) {
      save(await api.retrySetup(space, repo.repositoryId))
    } else {
      const result = await api.configureSetup(project.id, { repositoryId: repo.repositoryId, script: draft.value })
      save(result)
      draft.value = result.setupScripts?.[repo.repositoryId] || ''
      saved.value = true
    }
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="space-y-2 text-xs text-txt2">
    <div v-if="repo.setup" class="flex flex-wrap items-center gap-2" role="status">
      <span :class="repo.setup.state === 'failed' ? 'text-warn' : 'text-txt2'">{{
        t(stateKeys[repo.setup.state])
      }}</span>
      <span v-if="repo.setup.copied">{{ t('projects.setupCopied', { count: repo.setup.copied }) }}</span>
      <AppButton
        v-if="repo.setup.state === 'failed'"
        size="sm"
        :loading="busy"
        :disabled="draft !== configured"
        data-testid="retry-setup"
        @click="submit(true)"
        >{{ t('projects.setupRetry') }}</AppButton
      >
    </div>
    <details v-if="repo.setup?.log">
      <summary class="cursor-pointer">{{ t('projects.setupLog') }}</summary>
      <pre class="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded bg-base p-3">{{
        repo.setup.log
      }}</pre>
    </details>
    <details>
      <summary class="cursor-pointer text-txt3">{{ t('projects.setup') }} · {{ repo.name }}</summary>
      <p class="my-2 leading-relaxed">{{ t('projects.setupHint') }}</p>
      <textarea
        v-model="draft"
        rows="3"
        maxlength="8192"
        class="input w-full font-mono !text-xs"
        :disabled="busy"
        :aria-label="t('projects.setup') + ' · ' + repo.name"
        placeholder="bash .grasp/setup.sh"
        @input="saved = false"
      />
      <div class="mt-2 flex items-center gap-2">
        <AppButton
          size="sm"
          :disabled="draft === configured"
          :loading="busy"
          data-testid="save-setup"
          @click="submit(false)"
        >
          {{ t('projects.setupSave') }}
        </AppButton>
        <span v-if="saved" role="status">{{ t('projects.setupSaved') }}</span>
      </div>
    </details>
    <p v-if="error" role="alert" class="text-err">{{ error }}</p>
  </div>
</template>
