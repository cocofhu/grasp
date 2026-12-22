<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '@/lib/conversation/useProjects'
import ProjectIcon, { original, type Choice } from '@/components/projects/ProjectIcon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import { conversationErrorText } from '@/lib/conversation/conversationErrors'
import ProjectIconPanel from '@/components/projects/ProjectIconPanel.vue'

const { t, te, locale } = useI18n()
const { editingIcon: editing, setProjectIcon } = useProjects()
const initial = ref<Choice>(original(''))
const draft = ref<Choice>(initial.value)
const busy = ref(false)
const saving = ref(false)
const error = ref('')
watch(
  editing,
  (project) => {
    error.value = ''
    if (!project) return
    busy.value = false
    initial.value = original(project.id)
    draft.value = { ...(project.icon ?? initial.value) }
  },
  { immediate: true },
)

async function apply() {
  const project = editing.value
  if (!project || busy.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    await setProjectIcon(project.id, draft.value)
    if (project === editing.value) editing.value = undefined
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <AppModal
    :open="!!editing"
    :width="438"
    :title="t('projects.projectIcon')"
    :close-label="t('common.buttons.close')"
    close-on-esc
    trap-focus
    @close="!saving && (editing = undefined)"
  >
    <div v-if="editing" class="mark-editor">
      <div class="mark-sample">
        <ProjectIcon :draft="draft" :size="54" data-testid="mark-preview" />
        <strong :title="editing.name">{{ editing.name }}</strong>
      </div>
      <p v-if="error" role="alert" class="text-err">{{ error }}</p>
      <ProjectIconPanel v-model="draft" v-model:busy="busy" :initial="initial" />
    </div>
    <template #footer>
      <AppButton variant="ghost" :disabled="saving" @click="editing = undefined">{{
        t('common.buttons.cancel')
      }}</AppButton>
      <AppButton variant="primary" :glow="false" :disabled="busy || saving" :loading="saving" @click="apply">{{
        t('projects.marks.apply')
      }}</AppButton>
    </template>
  </AppModal>
</template>
<style scoped>
.mark-sample {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 11px;
  margin: 4px auto 21px;
  color: rgb(var(--c-txt));
}
.mark-sample strong {
  font-size: 16px;
  letter-spacing: -0.02em;
  font-weight: 600;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-height: 650px) {
  .mark-sample {
    flex-direction: row;
    gap: 12px;
    justify-content: center;
    margin: 0 0 14px;
  }
  .mark-sample :deep(.project-icon) {
    width: 32px;
    height: 32px !important;
  }
}
</style>
