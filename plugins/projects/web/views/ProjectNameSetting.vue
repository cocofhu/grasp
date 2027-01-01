<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { validName } from '../components/projects/validName'
import type { Project } from '../contracts/client'
import { useProjects } from '../contracts/useProjects'

const { project } = defineProps<{ project: Project }>()
const { t } = useI18n()
const { renameProject, refresh, error: refreshError } = useProjects()
const formId = useId()
const open = ref(false)
const draft = ref('')
const saving = ref(false)
const needsRefresh = ref(false)
const error = ref('')
const valid = computed(() => validName(draft.value))
const message = computed(() => {
  if (needsRefresh.value) return t('projects.renameRefreshFailed')
  return valid.value ? error.value : t('projects.invalidName')
})
const canSubmit = computed(() => !saving.value && (needsRefresh.value || (valid.value && draft.value.trim() !== project.name)))
let revision: number

function edit() {
  revision = project.revision
  draft.value = project.name
  needsRefresh.value = false
  error.value = ''
  open.value = true
}

async function checkRevision() {
  await refresh()
  needsRefresh.value = !!refreshError.value
  if (needsRefresh.value) return
  if (project.revision !== revision) {
    revision = project.revision
    error.value = t('projects.renameProjectChanged', { name: project.name })
  } else {
    error.value = t('projects.renameProjectFailed')
  }
}

async function submit() {
  if (!open.value || !canSubmit.value) return
  saving.value = true
  error.value = ''
  try {
    if (needsRefresh.value) {
      await checkRevision()
      return
    }
    await renameProject(project.id, { name: draft.value.trim(), revision })
    open.value = false
  } catch (cause) {
    if ((cause as { status?: number })?.status === 409) {
      await checkRevision()
    } else {
      error.value = t('projects.renameProjectFailed')
    }
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <section class="flex items-center gap-3 p-4 sm:gap-4 sm:p-5">
    <span class="hidden size-10 shrink-0 place-items-center rounded-lg bg-accent/10 text-accent-2 sm:grid">
      <Icon name="edit" :size="20" :interactive="false" />
    </span>
    <div class="min-w-0 flex-1">
      <h2 class="text-[15px] font-semibold">{{ t('projects.projectName') }}</h2>
      <p class="mt-1 truncate text-[13px] leading-relaxed text-[var(--muted)]" :title="project.name">{{ project.name }}</p>
    </div>
    <AppButton class="shrink-0" @click="edit">{{ t('projects.renameAction') }}</AppButton>
    <AppModal :open="open" appearance="action" :width="420" trap-focus :title="t('projects.renameProject')"
      :close-label="t('common.buttons.close')" :close-on-esc="!saving" :close-on-backdrop="!saving" @close="!saving && (open = false)">
      <form :id="formId" @submit.prevent="submit">
        <label class="block text-sm font-medium text-txt">
          {{ t('projects.projectName') }}
          <input v-model="draft" autofocus autocomplete="off" :readonly="saving" :aria-invalid="!valid"
            class="mt-2 block h-10 w-full rounded-[10px] border border-line-strong bg-surface px-3 text-[16px] font-normal text-txt outline-none focus:border-accent focus:ring-[3px] focus:ring-accent/10 sm:text-sm"
            @focus.once="($event.target as HTMLInputElement).select()" @input="error = ''" />
        </label>
        <p v-if="message" role="alert" class="mt-2 text-[13px] leading-5 text-err [overflow-wrap:anywhere]">
          {{ message }}
        </p>
      </form>
      <template #footer>
        <AppButton :disabled="saving" @click="open = false">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton type="submit" :form="formId" variant="primary" :disabled="!canSubmit" :loading="saving">
          {{ needsRefresh ? t('common.buttons.retry') : t('common.buttons.save') }}
        </AppButton>
      </template>
    </AppModal>
  </section>
</template>
