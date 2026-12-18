<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { api } from '@/lib/api/api'
import type { Space } from '@/lib/api/clients/foldersClient'
import { useFolders } from '@/lib/solo/useFolders'
import { soloErrorText } from '@/lib/solo/soloErrors'

const { space } = defineProps<{ space: Space }>()
const emit = defineEmits<{ ready: [space: Space]; busy: [busy: boolean] }>()
const { t, te, locale } = useI18n()
const { save } = useFolders()
const failed = computed(() => space.repos.filter((repo) => !repo.ready))
const branches = ref<Record<string, string>>({})
const bases = ref<Record<string, string>>({})
const busy = ref(false)
const error = ref('')
watch(
  () => space.id,
  () => {
    for (const repo of failed.value) {
      branches.value[repo.projectId] = repo.branch
      bases.value[repo.projectId] = repo.baseRef || ''
    }
  },
  { immediate: true },
)
async function retry() {
  if (busy.value) return
  busy.value = true
  emit('busy', true)
  error.value = ''
  try {
    const next = await api.retrySpace(
      space,
      failed.value.map(({ projectId }) => ({
        projectId,
        branch: branches.value[projectId]?.trim(),
        baseRef: bases.value[projectId]?.trim(),
      })),
    )
    save(next)
    if (next.ready) emit('ready', next)
  } catch (e) {
    error.value = soloErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
    emit('busy', false)
  }
}
</script>

<template>
  <section class="space-y-3 text-[13px]" data-testid="space-retry">
    <p class="text-warn" role="status">{{ t('folders.retryNotice') }}</p>
    <div v-for="repo in space.repos" :key="repo.projectId" class="space-y-2 rounded-lg border border-line p-3">
      <div class="flex items-center gap-2">
        <Icon :name="repo.ready ? 'check' : 'alert'" :size="15" :class="repo.ready ? 'text-ok' : 'text-warn'" />
        <strong class="truncate">{{ repo.name }}</strong>
        <code v-if="repo.ready" class="truncate text-xs text-txt3">{{ repo.branch }}</code>
      </div>
      <template v-if="!repo.ready">
        <p class="text-xs text-err">
          {{ t(te('folders.' + repo.error) ? 'folders.' + repo.error : 'folders.gitFailed') }}
        </p>
        <div class="grid gap-2 text-xs sm:grid-cols-2">
          <label class="grid gap-1"
            >{{ t('folders.base') }}<input v-model="bases[repo.projectId]" class="input min-w-0 !text-xs"
          /></label>
          <label class="grid gap-1"
            >{{ t('folders.branch') }}<input v-model="branches[repo.projectId]" class="input min-w-0 !text-xs"
          /></label>
        </div>
      </template>
    </div>
    <p v-if="error" role="alert" class="text-err">{{ error }}</p>
    <AppButton size="sm" icon="refresh" :loading="busy" @click="retry">{{ t('folders.retry') }}</AppButton>
  </section>
</template>
