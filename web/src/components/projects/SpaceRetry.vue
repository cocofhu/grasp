<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { api } from '@/lib/api/api'
import type { Space } from '@/lib/api/clients/projectsClient'
import { useProjects } from '@/lib/conversation/useProjects'
import { conversationErrorText } from '@/lib/conversation/conversationErrors'

const { space } = defineProps<{ space: Space }>()
const emit = defineEmits<{ ready: [space: Space]; busy: [busy: boolean] }>()
const { t, te, locale } = useI18n()
const { save } = useProjects()
const failed = computed(() => space.repos.filter((repo) => !repo.ready))
const branches = ref<Record<string, string>>({})
const bases = ref<Record<string, string>>({})
const busy = ref(false)
const error = ref('')
watch(
  () => space.id,
  () => {
    for (const repo of failed.value) {
      branches.value[repo.repositoryId] = repo.branch
      bases.value[repo.repositoryId] = repo.baseRef || ''
    }
  },
  { immediate: true },
)
async function retry(exclude?: string) {
  if (busy.value) return
  busy.value = true
  emit('busy', true)
  error.value = ''
  try {
    const next = await api.retrySpace(
      space,
      exclude
        ? undefined
        : failed.value.map(({ repositoryId, branch, baseRef }) => ({
            repositoryId,
            ...(branches.value[repositoryId]?.trim() !== branch && { branch: branches.value[repositoryId]?.trim() }),
            ...(bases.value[repositoryId]?.trim() !== (baseRef || '') && { baseRef: bases.value[repositoryId]?.trim() }),
          })),
      exclude ? [exclude] : undefined,
    )
    save(next)
    if (next.ready) emit('ready', next)
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
    emit('busy', false)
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

      <p class="text-xs text-err">
        {{ t(te('projects.' + repo.error) ? 'projects.' + repo.error : 'projects.gitFailed') }}
      </p>
      <div class="grid gap-2 text-xs sm:grid-cols-2">
        <label class="grid gap-1"
          >{{ t('projects.base') }}<input v-model="bases[repo.repositoryId]" class="input min-w-0 !text-xs"
        /></label>
        <label class="grid gap-1"
          >{{ t('projects.branch') }}<input v-model="branches[repo.repositoryId]" class="input min-w-0 !text-xs"
        /></label>
      </div>
      <AppButton
        v-if="space.repos.length > 1"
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
