<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useProjects } from '../../contracts/useProjects'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import ProjectIcon, { colors, marks, original, type Choice } from '../../contracts/ProjectIcon.vue'
import ProjectIconPanel from './ProjectIconPanel.vue'

const { saved } = defineProps<{ saved?: Choice }>()
const name = defineModel<string>({ required: true })
const { t } = useI18n()
const { projects } = useProjects()
const input = ref<HTMLInputElement>()
const busy = ref(false)
// Keep the suggested mark stable while the user types, including across a failed creation.
const assigned = new Set(projects.value.map((p) => (p.icon ?? original(p.id)).name))
const sample = original('project-' + projects.value.length)
const initial: Choice = assigned.has('petals')
  ? { ...sample, name: marks.find((name) => !assigned.has(name)) ?? sample.name }
  : { type: 'preset', name: 'petals', color: 0 }
const icon = ref<Choice>(saved ?? initial)
const draft = ref<Choice>()
function snapshot() {
  return { ...icon.value }
}
function edit() {
  busy.value = false
  draft.value = snapshot()
}
defineExpose({ snapshot, focus: () => input.value?.focus() })
</script>

<template>
  <div>
    <label class="identity-label" for="new-project-name">{{ t('projects.projectName') }}</label>
    <div class="identity-field">
      <button
        type="button"
        class="identity-icon"
        :style="{ '--mark-color': colors[icon.color] }"
        data-testid="project-icon-trigger"
        aria-haspopup="dialog"
        :aria-label="t('projects.chooseIcon')"
        :title="t('projects.chooseIcon')"
        @click="edit"
      >
        <ProjectIcon :key="icon.name + icon.color" :draft="icon" :size="27" data-testid="new-project-mark" class="mark" />
        <span class="edit-mark"><Icon name="edit" :size="11" :interactive="false" /></span>
      </button>
      <input
        id="new-project-name"
        ref="input"
        v-model="name"
        autofocus
        maxlength="80"
        class="identity-name"
        :placeholder="t('projects.projectHint')"
        data-testid="workspace-name"
      />
    </div>
    <AppModal
      v-if="draft" open trap-focus close-on-esc appearance="action" :width="448"
      :title="t('projects.chooseIcon')" :close-label="t('common.buttons.close')" @close="draft = undefined"
    >
      <div class="mb-4 flex items-center gap-2.5">
        <ProjectIcon :draft="draft" :size="28" />
        <strong class="truncate text-sm text-txt">{{ name.trim() || t('projects.newProject') }}</strong>
      </div>
      <ProjectIconPanel v-model="draft" v-model:busy="busy" :initial="initial" />
      <template #footer>
        <AppButton type="button" @click="draft = undefined">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton type="button" variant="primary" :glow="false" :disabled="busy" @click="icon = draft; draft = undefined">
          {{ t('projects.marks.apply') }}
        </AppButton>
      </template>
    </AppModal>
  </div>
</template>
<style scoped>
.identity-label {
  display: block;
  margin-bottom: 8px;
  color: rgb(var(--c-txt));
  font-weight: 600;
  line-height: 20px;
}
.identity-field {
  display: grid;
  grid-template-columns: 46px minmax(0, 1fr);
  gap: 13px;
}
.identity-name {
  height: 46px;
  width: 100%;
  padding: 0 14px;
  border: 1px solid light-dark(#dfdfe9, #3a3943);
  border-radius: 12px;
  background: rgb(var(--c-surface));
  box-shadow: 0 1px 3px rgb(41 34 94 / .045);
  color: rgb(var(--c-txt));
  font-size: 15px;
  font-weight: 500;
  outline: none;
}
.identity-name:focus {
  border-color: light-dark(#a08bf9, #a290ff);
  box-shadow: 0 0 0 3px rgb(var(--c-accent) / .1);
}
.identity-name::placeholder { color: light-dark(#858592, #9695a3); font-weight: 400; }
.identity-icon {
  position: relative;
  display: grid;
  place-items: center;
  border-radius: 13px;
  background: linear-gradient(150deg, color-mix(in srgb, var(--mark-color) 7%, transparent),
    color-mix(in srgb, var(--mark-color) 17%, transparent));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--mark-color) 15%, transparent);
}
.edit-mark {
  position: absolute;
  right: -4px;
  bottom: -3px;
  display: grid;
  place-items: center;
  width: 19px;
  height: 19px;
  color: rgb(var(--c-txt2));
  background: rgb(var(--c-surface));
  border-radius: 50%;
  box-shadow: 0 1px 4px rgb(35 25 67 / .15), 0 0 0 1px rgb(var(--c-line) / .75);
}
.identity-icon:hover .edit-mark { color: var(--mark-color); }
.identity-icon:focus-visible {
  outline: 2px solid rgb(var(--c-accent) / 0.35);
  outline-offset: 2px;
}
@media (pointer: coarse) {
  .identity-name { font-size: 16px; }
}
@media (prefers-reduced-motion: no-preference) {
  .identity-name { transition: box-shadow .2s, border-color .2s; }
  .mark { animation: appear .32s var(--ease-out-expo); transition: transform .22s var(--ease-out-expo); }
  .identity-icon:hover .mark { transform: rotate(-8deg) scale(1.07); }
  .edit-mark { transition: color .16s, transform .22s var(--ease-out-expo); }
  .identity-icon:hover .edit-mark { transform: translate(1px, 1px); }
}
@keyframes appear {
  from { transform: scale(.6) rotate(-12deg); }
}
</style>
