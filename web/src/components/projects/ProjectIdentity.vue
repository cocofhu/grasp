<script setup lang="ts">
import { ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '@/lib/conversation/useProjects'
import Icon from '@/components/ui/Icon.vue'
import ProjectIcon, { marks, original, type Choice } from '@/components/projects/ProjectIcon.vue'
import ProjectIconPanel from '@/components/projects/ProjectIconPanel.vue'

const name = defineModel<string>({ required: true })
const { t } = useI18n()
const { projects } = useProjects()
const panelId = useId()
const trigger = ref<HTMLButtonElement>()
const expanded = ref(false)
const busy = ref(false)
// Keep the suggested mark stable while the user types, including across a failed creation.
const assigned = new Set(projects.value.map((p) => (p.icon ?? original(p.id)).name))
const sample = original('project-' + projects.value.length)
const initial: Choice = { ...sample, name: marks.find((name) => !assigned.has(name)) ?? sample.name }
const draft = ref<Choice>(initial)
function snapshot() {
  return { ...draft.value }
}
function escape(event: KeyboardEvent) {
  if (!expanded.value) return
  event.stopPropagation()
  event.preventDefault()
  expanded.value = false
  trigger.value?.focus()
}
defineExpose({ busy, snapshot })
</script>

<template>
  <div class="new-identity" @keydown.esc="escape">
    <div class="identity-fields">
      <div>
        <span class="label">{{ t('projects.projectIcon') }}</span>
        <button
          type="button"
          class="input identity-icon"
          data-testid="project-icon-trigger"
          ref="trigger"
          :aria-expanded="expanded"
          :aria-controls="panelId"
          :aria-label="t('projects.chooseIcon')"
          :title="t('projects.chooseIcon')"
          @click="expanded = !expanded"
        >
          <ProjectIcon :draft="draft" :size="22" data-testid="new-project-mark" />
          <Icon name="chevron-down" :size="13" :interactive="false" class="identity-chevron" />
        </button>
      </div>
      <label class="min-w-0">
        <span class="label">{{ t('projects.projectName') }}</span>
        <input
          v-model="name"
          maxlength="80"
          class="input w-full"
          :placeholder="t('projects.projectHint')"
          data-testid="workspace-name"
        />
      </label>
    </div>
    <div v-show="expanded" :id="panelId" class="identity-options">
      <ProjectIconPanel v-model="draft" v-model:busy="busy" :initial="initial" />
    </div>
  </div>
</template>
<style scoped>
.identity-fields {
  display: grid;
  grid-template-columns: 66px minmax(0, 1fr);
  gap: 12px;
  align-items: end;
}
.identity-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: 38px;
  padding: 0 8px;
}
.identity-icon:is(:hover, [aria-expanded='true']) {
  background: rgb(var(--c-txt) / 0.055);
  border-color: rgb(var(--c-txt) / 0.24);
}
.identity-icon:focus:not(:focus-visible) {
  box-shadow: none;
}
.identity-icon[aria-expanded='false']:not(:hover):focus:not(:focus-visible) {
  border-color: rgb(var(--c-line));
}
.identity-icon:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / 0.35);
  outline-offset: 2px;
}
.identity-chevron {
  color: rgb(var(--c-txt3));
}
.identity-icon[aria-expanded='true'] .identity-chevron {
  transform: rotate(180deg);
}
.identity-options {
  margin-top: 15px;
  padding-bottom: 14px;
  border-bottom: 1px solid rgb(var(--c-line));
}
@media (max-width: 767px) {
  .identity-fields {
    grid-template-columns: 62px minmax(0, 1fr);
    gap: 9px;
  }
  .identity-fields .input {
    height: 44px;
  }
  .identity-fields input {
    padding-inline: 9px;
  }
}
</style>
