<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '@/lib/api/api'
import type { Space } from '@/lib/api/clients/projectsClient'
import { useProjects } from '@/lib/conversation/useProjects'

const { space } = defineProps<{ space: Space }>()
const emit = defineEmits<{ done: [] }>()
const { t } = useI18n()
const { save } = useProjects()
const busy = ref(false)
const failed = ref(false)
async function toggle() {
  if (busy.value) return
  busy.value = true
  failed.value = false
  try {
    const updated = await api.setSpaceVisibility(space, !space.hidden)
    save(updated)
    emit('done')
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <button
    type="button"
    :disabled="busy"
    :data-testid="(space.hidden ? 'restore-space-' : 'hide-space-') + space.id"
    @click="toggle"
  >
    {{ t(space.hidden ? 'projects.restore' : 'projects.hide') }}
    <span v-if="failed" role="alert" class="text-xs text-err">{{ t('projects.requestFailed') }}</span>
  </button>
</template>
