<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import type { Project, Space, SpaceRepo } from '../../api/projectsClient'
import { useProjects } from '../../contracts/useProjects'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

const { project, space, repo, editing } = defineProps<{
  project: Project; space: Space; repo: SpaceRepo; editing: boolean
}>()
const emit = defineEmits<{ edit: [back: () => void]; done: [] }>()
const { t, te, locale } = useI18n()
const { configureSetup, retrySetup } = useProjects()
const configured = computed(() => project.setupScripts?.[repo.repositoryId] || '')
const draft = ref(configured.value)
const scriptValue = computed(() => draft.value.trim() ? draft.value : '')
const dirty = computed(() => scriptValue.value !== configured.value)
const busy = ref(false)
const error = ref('')
const discard = ref(false)
const trigger = ref<HTMLButtonElement>()
const field = ref<HTMLTextAreaElement>()
const gutter = ref<HTMLElement>()
const keepButton = ref<HTMLButtonElement>()
const lines = computed(() => draft.value.split('\n').length)
const stateKeys = {
  queued: 'projects.setupQueued',
  running: 'projects.setupRunning',
  failed: 'projects.setupFailed',
  succeeded: 'projects.setupSucceeded',
}
watch(configured, (value, old) => {
  if (draft.value === old) draft.value = value
})
watch(() => editing, async open => {
  error.value = ''
  discard.value = false
  draft.value = configured.value
  await nextTick()
  if (open) field.value?.focus()
  else trigger.value?.focus()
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
async function submit(retry: boolean) {
  if (busy.value || (!retry && (!dirty.value || discard.value))) return
  busy.value = true
  error.value = ''
  try {
    if (retry) {
      await retrySetup(space, repo)
    } else {
      const script = await configureSetup(project.id, repo.repositoryId, scriptValue.value)
      if (script === undefined) return
      draft.value = script
      emit('done')
    }
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="setup">
    <div v-show="!editing">
      <div v-if="repo.setup" class="run" role="status">
        <span :class="repo.setup.state === 'failed' ? 'text-warn' : 'text-txt2'">{{ t(stateKeys[repo.setup.state]) }}</span>
        <span v-if="repo.setup.copied">{{ t('projects.setupCopied', { count: repo.setup.copied }) }}</span>
        <AppButton v-if="repo.setup.state === 'failed'" size="sm" :loading="busy" :disabled="dirty"
          data-testid="retry-setup" @click="submit(true)">{{ t('projects.setupRetry') }}</AppButton>
      </div>
      <details v-if="repo.setup?.log" class="px-4 pb-3">
        <summary class="cursor-pointer">{{ t('projects.setupLog') }}</summary>
        <pre class="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words rounded bg-base p-3">{{ repo.setup.log }}</pre>
      </details>
      <button ref="trigger" type="button" class="configure" :disabled="busy" data-testid="edit-setup"
        :aria-label="t('projects.setup') + ' · ' + repo.name" @click="emit('edit', back)">
        <Icon name="terminal" :size="16" /><span>{{ t('projects.setup') }}</span>
        <span class="status" :class="{ enabled: configured }">{{ t(configured ? 'projects.setupOn' : 'projects.setupOff') }}</span>
        <Icon name="chevron-right" :size="15" />
      </button>
    </div>
    <form v-if="editing" @submit.prevent="submit(false)" @keydown.ctrl.s.prevent="submit(false)" @keydown.meta.s.prevent="submit(false)">
      <div class="context">
        <Icon name="git" :size="16" />
        <span class="truncate" :title="project.name">{{ project.name }}</span><span class="slash">/</span>
        <strong class="truncate" :title="repo.name">{{ repo.name }}</strong>
      </div>
      <p class="scope">{{ t('projects.setupScope') }}</p>
      <div class="editor">
        <div class="editor-top">
          <Icon name="terminal" :size="15" /><span>Bash</span>
          <button type="button" :disabled="busy || !draft" @click="clear">{{ t('projects.setupClear') }}</button>
        </div>
        <div class="code">
          <div ref="gutter" class="gutter" aria-hidden="true"><div v-for="n in lines" :key="n">{{ n }}</div></div>
          <textarea ref="field" v-model="draft" rows="6" maxlength="8192" wrap="off"
            autocapitalize="off" autocorrect="off" autocomplete="off" :spellcheck="false" :disabled="busy"
            :aria-label="t('projects.setup') + ' · ' + repo.name"
            placeholder="bash .grasp/setup.sh" @scroll="updateScroll" @input="discard = false" />
        </div>
      </div>
      <div class="note"><Icon name="info" :size="14" /><span>{{ t('projects.setupTrust') }}</span></div>
      <div v-if="discard" class="actions app-modal-footer" role="alert">
        <span>{{ t('projects.setupUnsaved') }}</span>
        <button ref="keepButton" type="button" class="px-3 h-9 text-sm" @click="back">{{ t('projects.keepEditing') }}</button>
        <AppButton type="button" variant="danger" @click="emit('done')">{{ t('projects.discardScript') }}</AppButton>
      </div>
      <div v-else class="actions app-modal-footer">
        <AppButton type="button" variant="ghost" :disabled="busy" @click="back">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton type="submit" :variant="configured && !scriptValue ? 'danger' : 'primary'" :glow="false"
          :disabled="!dirty" :loading="busy" data-testid="save-setup">
          {{ t(configured && !scriptValue ? 'projects.setupDisable' : 'projects.setupSave') }}
        </AppButton>
      </div>
    </form>
    <p v-if="error" role="alert" class="text-err mx-4 my-2">{{ error }}</p>
  </section>
</template>

<style scoped>
.setup { min-width: 0; font-size: 12px; color: rgb(var(--c-txt2)); }
.run, .configure, .context, .editor-top, .note, .actions { display: flex; align-items: center; gap: 8px; }
.run { flex-wrap: wrap; padding: 0 16px 12px; }
.configure {
  border-top: 1px solid rgb(var(--c-line));
  width: 100%;
  padding: 13px 16px;
  font-size: 13px;
  border-radius: 0 0 10px 10px;
  background: rgb(var(--c-txt) / .018);
}
.configure:enabled:hover { background: rgb(var(--c-txt) / .045); }
.configure > span:first-of-type { color: rgb(var(--c-txt)); font-weight: 500; }
.status { margin-left: auto; font-size: 12px; color: rgb(var(--c-txt3)); }
.enabled { color: light-dark(#087c5c,#6cdfbc); }
.context { font-size: 14px; gap: 8px; }
.context strong { color: rgb(var(--c-txt)); font-weight: 600; }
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
.actions { justify-content: flex-end; flex-wrap: wrap; margin-top: 21px; }
.actions > span { margin-right: auto; color: rgb(var(--c-txt2)); }
@media (max-width: 490px) {
  .actions > span { width: 100%; }
  .configure { padding-inline: 12px; }
  .gutter { min-width: 31px; padding-inline: 9px; }
}
</style>
