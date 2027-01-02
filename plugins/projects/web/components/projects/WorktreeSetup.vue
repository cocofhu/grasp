<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import type { Project, SpaceRepo } from '../../api/projectsClient'
import { useProjects } from '../../contracts/useProjects'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

const { project, repo } = defineProps<{ project: Project; repo: SpaceRepo }>()
const emit = defineEmits<{ done: [] }>()
const formId = useId()
const { t, te, locale } = useI18n()
const { configureSetup } = useProjects()
const configured = computed(() => project.setupScripts?.[repo.repositoryId] || '')
const draft = ref(configured.value)
const scriptValue = computed(() => draft.value.trim() ? draft.value : '')
const dirty = computed(() => scriptValue.value !== configured.value)
const busy = ref(false)
const error = ref('')
const discard = ref(false)
const field = ref<HTMLTextAreaElement>()
const gutter = ref<HTMLElement>()
const keepButton = ref<HTMLButtonElement>()
const lines = computed(() => draft.value.split('\n').length)
watch(configured, (value, old) => {
  if (draft.value === old) draft.value = value
})
async function back() {
  if (busy.value) return
  if (!dirty.value) {
    emit('done')
    return
  }
  discard.value = !discard.value
  await nextTick()
  if (discard.value) keepButton.value?.focus()
  else field.value?.focus()
}
function clear() {
  draft.value = ''
  discard.value = false
  field.value?.focus()
}
function updateScroll() {
  if (gutter.value && field.value) gutter.value.scrollTop = field.value.scrollTop
}
async function submit() {
  if (busy.value || !dirty.value || discard.value) return
  busy.value = true
  error.value = ''
  try {
    const saved = await configureSetup(project.id, repo.repositoryId, scriptValue.value)
    if (saved !== undefined) emit('done')
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppModal open appearance="action" :width="540" :title="t('projects.repoSettings')"
    :close-label="t('common.buttons.close')" trap-focus close-on-esc @close="back">
    <form :id="formId" class="setup" @submit.prevent="submit" @keydown.ctrl.s.prevent="submit" @keydown.meta.s.prevent="submit">
      <div class="context">
        <Icon name="git" :size="16" class="shrink-0" />
        <span class="truncate" :title="project.name">{{ project.name }}</span><span class="slash">/</span>
        <strong class="truncate" :title="repo.name">{{ repo.name }}</strong>
      </div>
      <label :for="formId + '-script'">{{ t('projects.setup') }}</label>
      <p class="scope">{{ t('projects.setupScope') }}</p>
      <div class="editor">
        <div class="editor-top">
          <Icon name="terminal" :size="15" /><span>Bash</span>
          <button type="button" :disabled="busy || !draft" @click="clear">{{ t('projects.setupClear') }}</button>
        </div>
        <div class="code">
          <div ref="gutter" class="gutter" aria-hidden="true"><div v-for="n in lines" :key="n">{{ n }}</div></div>
          <textarea :id="formId + '-script'" ref="field" v-model="draft" rows="6" maxlength="8192" wrap="off"
            autocapitalize="off" autocorrect="off" autocomplete="off" :spellcheck="false" :disabled="busy"
            placeholder="bash .grasp/setup.sh" @scroll="updateScroll" @input="discard = false" />
        </div>
      </div>
      <div class="note"><Icon name="info" :size="14" /><span>{{ t('projects.setupTrust') }}</span></div>
      <p v-if="error" role="alert" class="mt-3 text-sm text-err">{{ error }}</p>
    </form>
    <template #footer>
      <div v-if="discard" class="confirm-discard">
        <span role="alert" class="mr-auto text-xs text-txt2">{{ t('projects.setupUnsaved') }}</span>
        <button ref="keepButton" type="button" class="px-3 h-9 text-sm" @click="back">{{ t('projects.keepEditing') }}</button>
        <AppButton variant="danger" @click="emit('done')">{{ t('projects.discardScript') }}</AppButton>
      </div>
      <template v-else>
        <AppButton variant="ghost" :disabled="busy" @click="back">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton type="submit" :form="formId" :variant="configured && !scriptValue ? 'danger' : 'primary'" :glow="false"
          :disabled="!dirty" :loading="busy" data-testid="save-setup">
          {{ t(configured && !scriptValue ? 'projects.setupDisable' : 'projects.setupSave') }}
        </AppButton>
      </template>
    </template>
  </AppModal>
</template>

<style scoped>
.setup { min-width: 0; font-size: 12px; color: rgb(var(--c-txt2)); }
.context, .editor-top, .note { display: flex; align-items: center; gap: 8px; }
.confirm-discard { display: flex; align-items: center; justify-content: flex-end; width: 100%; gap: 8px; flex-wrap: wrap; }
.confirm-discard button { white-space: nowrap; }
.context { font-size: 14px; margin-bottom: 22px; }
label, .context strong { font-size: 14px; font-weight: 600; color: rgb(var(--c-txt)); }
.slash { color: rgb(var(--c-txt3) / .6); }
.scope { margin: 7px 0 16px; font-size: 13px; line-height: 1.6; }
.editor { border: 1px solid rgb(var(--c-line)); border-radius: 10px; overflow: hidden; }
.editor:focus-within { border-color: light-dark(#9ba9b9,#646d7f); box-shadow: 0 0 0 3px rgb(var(--c-txt) / .035); }
.editor-top {
  padding: 0 13px;
  height: 36px;
  font-weight: 500;
  background: rgb(var(--c-txt) / .034);
  border-bottom: 1px solid rgb(var(--c-line));
}
.editor-top button { margin-left: auto; padding: 6px 0 6px 10px; }
.editor-top button:enabled:hover { color: rgb(var(--c-txt)); }
.editor-top button:disabled { opacity: .5; }
.code { display: flex; font: 13px/22px ui-monospace, 'SFMono-Regular', Consolas, monospace; }
.gutter { padding: 12px 13px; min-width: 39px; height: 156px; text-align: right; user-select: none; color: rgb(var(--c-txt3) / .72); overflow: hidden; }
textarea { flex: 1; font: inherit; tab-size: 2; color: rgb(var(--c-txt)); min-width: 0; padding: 12px 12px 12px 2px; height: 156px; outline: none; background: transparent; resize: none; }
textarea::placeholder { color: rgb(var(--c-txt3) / .8); }
.note { align-items: flex-start; font-size: 12px; line-height: 18px; color: rgb(var(--c-txt3)); margin-top: 12px; }
.note :deep(svg) { flex: none; margin-top: 2px; }
@media (max-width: 520px) {
  .confirm-discard span { width: 100%; }
  .gutter { min-width: 31px; padding-inline: 9px; }
}
</style>
