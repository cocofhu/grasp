<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import Icon from '@/components/ui/Icon.vue'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
import { newClientMessageId } from '@plugins/conversation/web/contracts/clientMessageId'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'
import { api } from '../../contracts/client'
import { useProjects, type ProjectCreation } from '../../contracts/useProjects'
import ProjectIcon from '../../contracts/ProjectIcon.vue'
import SpaceFields from './SpaceFields.vue'
import ProjectIntro from './ProjectIntro.vue'
import ProjectCreationProgress from './ProjectCreationProgress.vue'

const { t, te, locale } = useI18n()
const router = useRouter()
const { newRequestPending } = useSidebarNavigation()
const { projects, manager, creation, creations, loading, refresh, save, selection, home } = useProjects()
const modal = ref<InstanceType<typeof AppModal>>()
const fields = ref<InstanceType<typeof SpaceFields>>()
const background = ref<InstanceType<typeof AppButton>>()
const cards = ref<HTMLElement[]>([])
const isPending = (task: ProjectCreation) => !task.resultId && task.error === undefined
const pending = computed(() => !!creation.value && isPending(creation.value))
const finishing = ref(false)
const closing = ref(false)
const showProgress = computed(() => pending.value || finishing.value)
function resultOf(task: ProjectCreation) {
  const project = task.resultId ? projects.value.find(row => row.id === task.resultId) : undefined
  return { project, root: project?.spaces.find(space => space.id === project.defaultSpaceId) }
}
const resume = computed(() => creation.value?.error !== undefined ? creation.value : undefined)
const notices = computed(() => {
  const items = []
  for (const task of creations.values()) {
    const { project, root } = resultOf(task)
    if (task.resultId && !project) continue
    const running = isPending(task)
    const label = running ? 'projects.creation.view' : task.error !== undefined ? 'projects.creation.edit'
      : root?.ready ? 'projects.creation.open' : 'projects.creation.fix'
    items.push({ task, label, ready: root?.ready, running })
  }
  return items.reverse()
})

watch(pending, (active) => {
  if (active) background.value?.$el.focus()
  else if (resume.value) fields.value?.identity?.focus()
}, { flush: 'post' })

const reducedMotion = () => window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
watch(showProgress, async (visible) => {
  if (manager.value?.kind !== 'project') return
  const area = modal.value?.scrollAreaEl
  const dialog = area?.closest<HTMLElement>('[role="dialog"]')
  if (!area || !dialog) return
  const height = dialog.offsetHeight
  await nextTick()
  if (!dialog.isConnected) return
  if (visible) area.scrollTop = 0
  if (height !== dialog.offsetHeight && !reducedMotion()) {
    dialog.animate([{ height: height + 'px' }, { height: dialog.offsetHeight + 'px' }], {
      duration: 280, easing: 'cubic-bezier(.22, 1, .36, 1)',
    })
  }
})

// The user may have minimized and reopened the dialog while the POST was running.
// Only the currently visible dialog should play the success animation and navigate.
watch(() => creation.value?.resultId, (id, _, onCleanup) => {
  const task = creation.value
  if (!id || !task || manager.value?.kind !== 'project') return
  if (!resultOf(task).root?.ready || Date.now() - task.startedAt < 500 || document.hidden || reducedMotion()) {
    void openResult(task)
    return
  }
  finishing.value = true
  const timer = window.setTimeout(() => {
    closing.value = true
  }, 680)
  onCleanup(() => {
    window.clearTimeout(timer)
    finishing.value = false
    closing.value = false
  })
})

const dialogElement = () => modal.value?.scrollAreaEl?.closest<HTMLElement>('[role="dialog"]')

// AppModal keeps its leaving layer inert until the fade ends. Measure the
// actual notice so the movement also follows its mobile, bottom-right position.
async function toggleProgress(task: ProjectCreation, minimize: boolean) {
  const { requestId } = task.request
  const card = () => cards.value.find(el => el.dataset.requestId === requestId)
  const leaving = minimize ? dialogElement() : card()
  manager.value = minimize ? undefined : { kind: 'project', requestId }
  if (!isPending(task)) return
  const origin = leaving?.isConnected && !reducedMotion() ? leaving.getBoundingClientRect() : undefined
  await nextTick()
  const dialog = minimize ? leaving : dialogElement()
  const destination = minimize ? card() : dialog
  if (minimize) destination?.scrollIntoView({ block: 'nearest' })
  if (!origin || !dialog?.isConnected || !destination) return
  const target = destination.getBoundingClientRect()
  const large = minimize ? origin : target
  const small = minimize ? target : origin
  const x = small.left + small.width / 2 - large.left - large.width / 2
  const y = small.top + small.height / 2 - large.top - large.height / 2
  const frames = [
    { transform: 'translate(0, 0) scale(1)', opacity: 1 },
    { transform: `translate(${x}px, ${y}px) scale(.15)`, opacity: .35 },
  ]
  dialog.animate(minimize ? frames : frames.reverse(), {
    duration: 300, fill: minimize ? 'forwards' : 'none',
    easing: minimize ? 'cubic-bezier(.36, .06, .4, 1)' : 'cubic-bezier(.18, .8, .24, 1)',
  })
}

function dismiss() {
  const task = creation.value
  if (task && isPending(task)) return toggleProgress(task, true)
  if (task) creations.delete(task.request.requestId)
  manager.value = undefined
}

async function openResult(task = creation.value) {
  if (!task) return
  const { project: row, root: space } = resultOf(task)
  if (!row) return
  selection.value = row.id
  creations.delete(task.request.requestId)
  manager.value = space && !space.ready ? { kind: 'inspect', spaceId: space.id, projectId: row.id } : undefined
  await router.push('/dashboard')
  if (space?.ready && selection.value === row.id && !manager.value) newRequestPending.value = true
}

// Reordering switches doesn't change the selection. A replay must still send
// the original order, since the server compares the entire request body.
function sameInput(previous: ProjectCreation['request'], input: Omit<ProjectCreation['request'], 'requestId'>) {
  if (previous.name !== input.name || previous.icon?.type !== input.icon?.type ||
    previous.icon?.name !== input.icon?.name || previous.icon?.color !== input.icon?.color) return false
  const original = previous.repos ?? []
  const branches = new Map(input.repos?.map(repo => [repo.repositoryId, repo.branch ?? '']))
  return original.length === branches.size && original.every(repo => branches.get(repo.repositoryId) === (repo.branch ?? ''))
}

async function create() {
  if (pending.value || !fields.value?.valid || manager.value?.kind !== 'project') return
  const { name, repos } = fields.value.input
  const input = { name, repos, icon: fields.value.identity?.snapshot() }
  const previous = resume.value?.request
  const request = previous && sameInput(previous, input) ? previous : { ...input, requestId: newClientMessageId() }
  const { requestId } = request
  const names = fields.value.repositoryNames
  const task: ProjectCreation = {
    request,
    names: new Map(request.repos?.map(({ repositoryId: id }) => [id, names.get(id) ?? resume.value?.names.get(id) ?? id])),
    startedAt: Date.now(),
    progress: shallowRef(),
  }
  if (previous && previous.requestId !== requestId) creations.delete(previous.requestId)
  creations.set(requestId, task)
  manager.value = { kind: 'project', requestId }
  try {
    const row = await api.createProject(request)
    if (creations.get(requestId) !== task) return
    if (loading.value) await refresh()
    if (creations.get(requestId) !== task) return
    // A list response can see the reservation or even a newer retry.
    // Only advance the baseline, keeping other workspaces and their revisions.
    if (!projects.value.some(project => project.id === row.id)) save(row)
    else {
      const baseline = row.spaces.find(space => space.id === row.defaultSpaceId)
      if (baseline) save(baseline)
    }
    if (!home.value) selection.value = row.id
    creations.set(requestId, { ...task, resultId: row.id })
  } catch (cause) {
    if (creations.get(requestId) === task) {
      creations.set(requestId, { ...task, error: conversationErrorText(cause, t, te, locale.value) })
    }
  }
}

function submitOnEnter(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || !(event.target instanceof HTMLInputElement)) return
  event.preventDefault()
  void create()
}
</script>

<template>
  <AppModal ref="modal" :open="manager?.kind === 'project' && !closing" trap-focus close-on-esc appearance="action" :width="512"
    :close-label="t(pending ? 'projects.creation.hideProgress' : 'common.buttons.close')" @close="dismiss" @after-leave="closing && openResult()">
    <template #header>
      <span v-if="showProgress" class="creation-caption sr-only" :class="{ pending }">{{ t(finishing ? 'projects.creation.created' : 'projects.creation.creating') }}</span>
      <ProjectIntro v-else :name="fields?.input.name ?? ''" :count="fields?.input.repos?.length ?? 0" />
    </template>
    <ProjectCreationProgress v-if="showProgress && creation" :key="creation.request.requestId" :task="creation" :complete="finishing" />
    <div v-else-if="manager?.kind === 'project'" @keydown.enter="submitOnEnter">
      <SpaceFields ref="fields" :repository-id="manager.repositoryId" :resume="resume?.request" :saved-names="resume?.names" />
      <p v-if="creation?.error" role="alert" class="mt-3 break-words text-sm text-err">{{ creation.error }}</p>
    </div>
    <template #footer>
      <template v-if="showProgress">
        <p class="creation-hint">
          <Icon :name="finishing ? 'check-circle' : 'bell'" :size="16" class="shrink-0" :interactive="false" />
          {{ t(finishing ? 'projects.creation.opening' : 'projects.creation.hint') }}
        </p>
        <AppButton ref="background" autofocus data-testid="project-background" class="background-action" variant="ghost"
          @click="finishing ? openResult() : dismiss()">
          <Icon v-if="finishing" name="arrow-right" :size="16" />
          <svg v-else width="16" height="16" viewBox="0 0 20 20" class="minimize" aria-hidden="true"
            fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <path d="M17 3l-5.4 5.4m0-5.2v5.2h5.2" />
            <path d="M3 17l5.4-5.4m0 5.2v-5.2H3.2" />
          </svg>
          {{ t(finishing ? 'projects.creation.open' : 'projects.creation.background') }}
        </AppButton>
      </template>
      <template v-else>
        <AppButton variant="ghost" @click="dismiss">{{ t('common.buttons.cancel') }}</AppButton>
        <AppButton variant="primary" class="create-action" :glow="false" :disabled="!fields?.valid" data-testid="workspace-create" @click="create">
          {{ t(resume ? 'common.buttons.retry' : 'projects.creation.submit') }}
          <Icon name="arrow-right" :size="17" :interactive="false" />
        </AppButton>
      </template>
    </template>
  </AppModal>
  <div v-if="!manager && notices.length" class="creation-notices">
    <div v-for="{ task, label, ready, running } in notices" :key="task.request.requestId" ref="cards"
      :data-request-id="task.request.requestId" class="creation-notice" role="status" :class="{ pending: running }">
      <button type="button" class="flex min-w-0 items-center gap-2.5 p-3" data-testid="project-creation-notice"
        @click="task.resultId ? openResult(task) : toggleProgress(task, false)">
        <span v-if="running" class="notice-icon">
          <ProjectIcon :draft="task.request.icon" :size="17" />
        </span>
        <Icon v-else-if="!ready" name="alert" :size="17" class="shrink-0 text-warn" />
        <Icon v-else name="check-circle" :size="17" class="shrink-0 text-ok" />
        <span class="min-w-0 truncate font-medium">{{ task.request.name }}</span>
        <span class="notice-label">{{ t(label) }}<Icon :name="running ? 'expand' : 'arrow-right'" :size="14" /></span>
      </button>
      <button v-if="!running" type="button" class="mr-1.5 p-1.5 text-txt3 hover:text-txt" :aria-label="t('common.buttons.close')"
        @click="creations.delete(task.request.requestId)">
        <Icon name="close" :size="15" />
      </button>
    </div>
  </div>
</template>

<style scoped>
:global(.action-modal .modal-heading:has(.project-intro)) {
  position: relative;
  padding: 0;
  gap: 0;
}
:global(.action-modal .modal-heading:has(.project-intro) > button),
:global(.action-modal .modal-heading:has(.creation-caption)) {
  position: absolute;
  z-index: 1;
  top: 12px;
  right: 12px;
  padding: 0;
}
.create-action, .background-action {
  flex-shrink: 0;
  font-weight: 550;
  padding-inline: 17px;
}
.app-modal-footer button.create-action {
  color: #fff;
  --hover-ink-color: rgb(255 255 255 / .12) !important;
  background: linear-gradient(135deg, #7859f3, #6342df);
  box-shadow: inset 0 1px 0 #ffffff36, 0 2px 4px #4821b81f, 0 4px 12px #6847e820;
}
.app-modal-footer button.create-action:disabled { box-shadow: none; }
.create-action:focus-visible { outline: 2px solid #9985f4; outline-offset: 3px; }
.create-action :deep(svg) { margin-left: 3px; }
.background-action {
  color: light-dark(#6344d8, #c8b9ff);
  background: light-dark(#f0edff, #332b51);
  font-size: 13px;
  padding-inline: 14px;
}
.background-action:enabled:hover {
  background: light-dark(#e9e3ff, #41366b);
  color: light-dark(#5333cc, #ded4ff);
}
.creation-hint {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-right: auto;
  text-wrap: balance;
  font-size: 12px;
  line-height: 1.6;
  color: light-dark(rgb(var(--c-txt3)), rgb(var(--c-txt2)));
}
.creation-hint :deep(svg) { color: light-dark(#7562bd, #baacfc); }
.creation-notices {
  position: fixed;
  top: calc(env(safe-area-inset-top) + 40px);
  right: 0;
  z-index: 35;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
  max-width: min(392px, 100vw);
  max-height: 50dvh;
  padding: 16px;
  overflow-y: auto;
  pointer-events: none;
}
.creation-notice {
  pointer-events: auto;
  max-width: 100%;
  flex: none;
  display: flex;
  align-items: center;
  background: rgb(var(--c-surface));
  border: 1px solid rgb(var(--c-line));
  border-radius: 12px;
  box-shadow: 0 6px 24px rgb(15 17 34 / .12);
  color: rgb(var(--c-txt));
  font-size: 13px;
}
.notice-icon {
  position: relative;
  display: grid;
  flex: none;
  place-items: center;
  width: 30px;
  height: 30px;
}
.notice-icon::before {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: 50%;
  border: 2px solid rgb(var(--c-accent) / .17);
  border-top-color: rgb(var(--c-accent));
}
.notice-label {
  display: flex;
  flex: none;
  align-items: center;
  gap: 5px;
  margin-left: 8px;
  font-size: 12px;
  color: light-dark(#6344d8, #bfadff);
}
.creation-notice:hover { border-color: rgb(var(--c-accent) / .42); }
@media (prefers-reduced-motion: no-preference) {
  :global(.action-modal:has(.creation-caption.pending).modal-leave-active) {
    --dur-overlay: 300ms;
    transition-timing-function: cubic-bezier(.65, 0, .9, .45);
  }
  .minimize path, .create-action :deep(svg) { transition: transform .24s var(--ease-out-expo); }
  .background-action:hover .minimize path:first-child { transform: translate(-1.5px, 1.5px); }
  .background-action:hover .minimize path:last-child { transform: translate(1.5px, -1.5px); }
  .create-action:enabled:hover :deep(svg) { transform: translateX(3px); }
  .notice-icon::before { animation: rotate 1.1s linear infinite; }
  .creation-notice { animation: reveal .35s var(--ease-out-expo) both; }
  .creation-notice.pending { animation-delay: .17s; }
}
@keyframes rotate { to { transform: rotate(1turn); } }
@keyframes reveal {
  from { opacity: 0; transform: scale(.8); }
}
@media (max-width: 380px) {
  .creation-hint :deep(svg) { display: none; }
  .background-action { padding-inline: 10px; }
}
@media (max-width: 600px) {
  .action-modal .app-modal-footer button:is(.create-action, .background-action) { height: 42px; }
  .creation-notices {
    top: auto;
    bottom: calc(env(safe-area-inset-bottom) + 2px);
    max-width: calc(100vw - 62px);
  }
}
</style>
