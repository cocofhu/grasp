<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Space } from '../../api/projectsClient'
import { useProjects } from '../../contracts/useProjects'
import AppButton from '@/components/ui/AppButton.vue'

const { space, inline } = defineProps<{ space: Space; inline?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const { renameSpace } = useProjects()
const input = ref<HTMLInputElement>()
const value = ref(space.name)
const revision = space.revision
const saving = ref(false)
const error = ref('')
let closed = false

onMounted(() => {
  input.value?.focus()
  input.value?.select()
})

function close() {
  if (saving.value || closed) return
  closed = true
  emit('close')
}

async function commit() {
  if (saving.value || closed) return
  const name = value.value.trim()
  if (!name || Array.from(name).length > 160 || /[\r\n]/.test(value.value) || value.value.includes('\0')) {
    error.value = t('projects.invalidSpaceName')
    return
  }
  if (name !== space.name) {
    error.value = ''
    saving.value = true
    try {
      await renameSpace(space, { name, revision })
    } catch {
      error.value = t('projects.renameSpaceFailed')
      return
    } finally {
      saving.value = false
    }
  }
  close()
}
</script>

<template>
  <form class="min-w-0 flex-1" @submit.prevent="commit" @keydown.esc.stop.prevent="close">
    <div class="flex items-center gap-2">
      <input
        ref="input"
        v-model="value"
        :data-testid="'space-name-' + space.id"
        :aria-label="t('projects.renameSpace')"
        :aria-invalid="!!error"
        :readonly="saving"
        class="input min-w-0 flex-1 !py-1 !text-sm"
        @input="error = ''"
        @blur="inline && commit()"
      />
      <template v-if="!inline">
        <AppButton type="submit" :disabled="saving">{{ t('common.buttons.save') }}</AppButton>
        <AppButton type="button" variant="ghost" :disabled="saving" @click="close">{{ t('common.buttons.cancel') }}</AppButton>
      </template>
    </div>
    <span v-if="error" class="text-xs text-err" role="alert">{{ error }}</span>
  </form>
</template>
