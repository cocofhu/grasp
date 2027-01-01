<script setup lang="ts">
import SessionAvatarIcon from '../contracts/SessionAvatarIcon.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch, watchPostEffect } from 'vue'
import { loadRouteLocation, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import HomeYumeCharacter from '../components/dashboard/HomeYumeCharacter.vue'
import HomeProjectPicker from '../components/dashboard/HomeProjectPicker.vue'
import ProjectIcon from '@plugins/projects/web/contracts/ProjectIcon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import ChatComposer from '../components/chat/ChatComposer.vue'
import ComposerPrimaryAction from '../components/conversation/ComposerPrimaryAction.vue'
import ConversationAgentSelect from '../components/conversation/ConversationAgentSelect.vue'
import ConversationModelSelect from '../components/conversation/ConversationModelSelect.vue'
import ConversationLimitModal from '../components/conversation/ConversationLimitModal.vue'
import LaunchingConversation from '../components/conversation/LaunchingConversation.vue'
import { useChatComposerDraft } from '../lib/chat/useChatComposerDraft'
import { newClientMessageId } from '../contracts/clientMessageId'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
import { useChatImagePreview } from '@/plugins/api/composables/useChatImagePreview'
import { useConversationLauncher } from '../lib/conversation/useConversationLauncher'
import { provisionalTitle, useConversations } from '../contracts/useConversations'
import {
  beginSubmission, detachSubmission, failSubmission, failedHomeSubmissions,
  finishSubmission, homeSubmissions, useSessionDraft, type HomeSubmission,
} from '../contracts/sessionDrafts'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'

const { t } = useI18n()
const router = useRouter()
const route = useRoute()
const { preview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()
const { projects, manager, home, selection, refresh, empty, error: projectError } = useProjects()
const { mainChats, sessions, loaded, error: chatError, refresh: refreshChats } = useConversations()
const launcher = useConversationLauncher({
  isCurrentSubmission: request => mounted && current() && submission.value === request,
})
const {
  agents,
  agentName,
  initialModelId,
  modelChoices,
  serviceTier,
  reasoningEffort,
  error,
  limitOpen,
  loading,
} = launcher
const attentive = ref(false)
const typingTick = ref(0)
const { newRequestPending } = useSidebarNavigation()
// Keep the active draft's original destination while leaving the dashboard.
const targetId = ref('')
watch(
  () => route.fullPath,
  () => {
    if (route.path !== '/dashboard') return
    targetId.value = typeof route.query?.space === 'string' ? route.query.space : ''
    if (route.query?.new === '1') newRequestPending.value = true
  },
  { immediate: true },
)
const target = computed(() =>
  targetId.value ? projects.value.find((p) => p.spaces.some((s) => s.id === targetId.value)) : undefined,
)
const space = computed(() => {
  const project = targetId.value ? target.value : home.value
  return project?.spaces.find((s) => s.kind === 'default' && s.id === (targetId.value || project.defaultSpaceId))
})
const shared = computed(() => (targetId.value ? space.value : undefined))
const workspaceName = computed(() => shared.value?.name)
const workspacePrompt = computed(() =>
  agentName.value ? t('projects.workspacePrompt', { name: agentName.value }) : t('projects.prompt'),
)
const ready = computed(() => !!space.value?.ready && !space.value.removalPending)
watch(
  () => target.value?.id,
  (id) => {
    if (id) selection.value = id
  },
  { immediate: true },
)

async function chooseProject(id: string) {
  selection.value = id
  if (targetId.value) await router.replace('/dashboard')
  newRequestPending.value = true
}
async function chooseWorkspace() {
  if (!home.value) return
  await router.push('/dashboard')
  newRequestPending.value = true
}
const audience = computed(() => !!(targetId.value ? target.value : home.value)?.collaborative)
const scope = computed(() => ({
  projectId: audience.value ? space.value?.projectId : undefined,
  agent: agentName.value,
  repositories: space.value?.repos?.map((repo) => repo.repositoryId) || [],
}))
const draft = useChatComposerDraft()
// A new request and a chat in the primary workspace have different destinations.
const draftKey = computed(() => (space.value ? 'home:' + space.value.projectId + ':' + targetId.value : ''))
const { capture, restore, restored, current, draftShared } = useSessionDraft(draftKey, draft, undefined, audience)
const audienceChanged = computed(() => draftShared.value !== undefined && draftShared.value !== audience.value)
function confirmAudience() {
  draftShared.value = audience.value
  error.value = ''
  const saved = submission.value
  if (saved && !saved.pending) {
    homeSubmissions.set(draftKey.value, {
      ...saved, error: '', snapshot: { ...saved.snapshot, expectedShared: audience.value },
    })
  }
}
const submission = computed(() => homeSubmissions.get(draftKey.value))
const creating = computed(() => !!submission.value?.pending)
const launching = computed(() => submission.value?.pending && submission.value.id === restored.value ? submission.value : undefined)
const occupied = computed(() => !!(draft.input.value || draft.attach.attachments.value.length || draft.mention.refs.value.length))
const failedDrafts = computed(() => [...failedHomeSubmissions.values()]
  .filter(row => row.key === draftKey.value).map(row => row.request))
function recover(request: HomeSubmission) {
  if (creating.value || occupied.value || failedHomeSubmissions.get(request.id)?.key !== draftKey.value) return
  failedHomeSubmissions.delete(request.id)
  homeSubmissions.set(draftKey.value, request)
  restore({ ...request.snapshot, restoredId: request.id })
  launcher.restoreAttempt(request.attempt)
  draft.textarea.value?.focus()
}
// Only the dashboard currently displaying this submission may navigate.
// Returning to the same task remounts the view while the original POST runs.
watch(launching, request => {
  if (!request?.session || !current() || route.path !== '/dashboard') return
  request.navigation = router.push('/conversations/' + request.session.id)
}, { immediate: true })
watch(
  draftKey,
  () => {
    const saved = submission.value
    launcher.restoreAttempt(saved && saved.id === restored.value ? saved.attempt : undefined)
  },
  { immediate: true },
)
// A different mount may own the request. Only clear the original version.
watch(submission, (next, prior) => {
  if (!next && prior && restored.value === prior.id && current()) restore()
})
// The sidebar can be used before the project list and composer have mounted.
watchPostEffect(() => {
  if (!newRequestPending.value) return
  const input = draft.textarea.value
  if ((!input || !ready.value) && !empty.value && !projectError.value) return
  newRequestPending.value = false
  if (empty.value && !route.query?.new) manager.value = { kind: 'project' }
  else if (!targetId.value && launching.value) {
    detachSubmission(draftKey.value)
    restore()
    launcher.restoreAttempt(undefined)
    void nextTick(() => draft.textarea.value?.focus())
  } else input?.focus()
})
const canSubmit = computed(
  () =>
    ready.value &&
    !audienceChanged.value &&
    (!shared.value || loaded.value) &&
    !creating.value &&
    !!(draft.input.value.trim() || draft.attach.attachments.value.length || draft.mention.refs.value.length),
)
const counts = computed(() => {
  const map = new Map<string, number>()
  for (const row of mainChats.value) if (row.projectId) map.set(row.projectId, (map.get(row.projectId) || 0) + 1)
  return map
})
const workspaceChats = computed(() =>
  mainChats.value.filter(
    (row) => shared.value && row.taskId === shared.value.taskId && row.projectId === shared.value.projectId,
  ),
)
let mounted = true
async function submit() {
  if (!canSubmit.value || !space.value || draft.attach.blockSendIfOversized()) return
  const key = draftKey.value
  const request = beginSubmission(key, capture())
  restored.value = request.id
  // Load just the route component alongside creation. Only the real session
  // ID will be used for navigation, which can retry a failed module load.
  const pageReady = loadRouteLocation(router.resolve('/conversations/' + request.id)).catch(() => undefined)
  if (!targetId.value && !request.workspace) {
    // A workspace and its branches can become visible before chat creation
    // succeeds. Keep the draft out of project metadata, even on a retry.
    const requestId = newClientMessageId()
    request.workspace = { name: `${t('projects.newTask')} ${requestId.slice(0, 8)}`, requestId }
  }
  // Reuse the first attempt's placement even if a refresh saw a successful POST before its response.
  const used = shared.value && sessions.value.some(row =>
    row.projectId === shared.value?.projectId && row.spaceId === shared.value?.id && !row.workspaceDeleted,
  )
  const row = await launcher.start(
    space.value,
    request.snapshot,
    '',
    request,
    request.attempt ? request.attempt.body.workspaceMode : used ? 'isolated' : undefined,
  )
  if (!current()) return
  if (!row) {
    failSubmission(key, request, request.error || error.value)
    return
  }
  if (row.workspaceKind === 'isolated') void refresh()
  await pageReady
  await finishSubmission(key, request, row)
}
onMounted(() => {
  void refresh()
  void launcher.load().then(async () => {
    if (!mounted || submission.value?.attempt) return
    const preset = route.query?.agent
    if (typeof preset === 'string' && agents.value.some((a) => a.name === preset)) agentName.value = preset
    else if (targetId.value) {
      const prior = mainChats.value.find((row) => row.spaceId === targetId.value)
      if (prior) await launcher.preselect(prior)
    }
  })
})
onBeforeUnmount(() => {
  mounted = false
})
</script>

<template>
  <LaunchingConversation v-if="launching" :request="launching" @preview="openChatImagePreview" />
  <section v-show="!launching" class="fd-home scroll-area" data-testid="dashboard">
    <div
      class="home-content"
      :class="{ 'in-workspace': shared && home, 'with-chats': shared && workspaceChats.length }"
    >
      <header v-if="shared && home" class="workspace-header">
        <div class="workspace-intro">
          <button
            v-hover-ink
            type="button"
            class="project-back"
            data-testid="home-independent"
            :title="home.name"
            @click="chooseWorkspace()"
          >
            <ProjectIcon :project-id="home.id" :draft="home.icon" :size="16" />
            <span class="truncate">{{ home.name }}</span>
          </button>
          <h1 data-testid="home-workspace-name" :title="workspaceName">{{ workspaceName }}</h1>
        </div>
        <div class="workspace-yume">
          <HomeYumeCharacter :attentive="attentive" :typing-tick="typingTick" />
        </div>
      </header>
      <div v-else class="mascot">
        <HomeYumeCharacter :attentive="attentive" :typing-tick="typingTick" />
        <h1>{{ home ? t('projects.newInProject', { name: home.name }) : t('projects.newTask') }}</h1>
      </div>
      <div v-if="empty" class="flex flex-col items-center gap-4 text-center">
        <p class="text-sm text-txt2">{{ t('projects.firstProject') }}</p>
        <AppButton
          variant="primary"
          icon="plus"
          :glow="false"
          data-testid="home-new-project"
          @click="manager = { kind: 'project' }"
        >
          {{ t('projects.newProject') }}
        </AppButton>
      </div>
      <div
        v-else-if="targetId && !target && projects.length"
        class="flex flex-wrap items-center justify-center gap-3 text-sm"
        role="alert"
      >
        {{ t('projects.missingSpace') }}
        <AppButton variant="ghost" @click="chooseWorkspace()">{{ t('projects.backIndependent') }}</AppButton>
      </div>
      <div
        v-else-if="home"
        class="home-composer relative"
        @focusin="attentive = true"
        @focusout="attentive = false"
        @input="typingTick++"
      >
        <p v-if="audience" class="mb-2 px-2 text-xs text-txt2" data-testid="project-chat-audience">
          {{ t('pages.conversation.projectChat') }}
        </p>
        <div v-if="audienceChanged" role="alert" class="mb-2 px-2 text-[13px] text-txt">
          {{ t('pages.conversation.sharingChanged') }}
          <button
            class="ml-1 underline"
            data-testid="confirm-chat-audience"
            :disabled="creating"
            @click="confirmAudience"
          >
            {{ audience ? t('pages.conversation.confirmShared') : t('pages.conversation.confirmPrivate') }}
          </button>
        </div>
        <ChatComposer
          :draft="draft"
          :picks="[]"
          :scope="scope"
          :placeholder="shared ? workspacePrompt : t('projects.prompt')"
          :disabled="!ready || creating"
          caret-picker
          test-prefix="home"
          pick-test-id="home-pick"
          @send="submit"
          @preview="openChatImagePreview"
        >
          <template #model>
            <ConversationAgentSelect
              v-model="agentName"
              :agents="agents"
              :disabled="creating"
              :loading="loading"
              :invalid="!!error && !agentName"
            />
            <ConversationModelSelect
              :flat="!!shared"
              v-model="initialModelId"
              v-model:reasoning-effort="reasoningEffort"
              v-model:service-tier="serviceTier"
              :models="modelChoices"
              :disabled="creating"
            />
          </template>
          <template #context>
            <HomeProjectPicker v-if="!shared" :disabled="creating" :counts="counts" @select="chooseProject" />
          </template>
          <template #actions>
            <ComposerPrimaryAction
              kind="send"
              :label="t('pages.conversation.chat.send')"
              testid="home-send"
              :disabled="!canSubmit"
              :busy="creating"
              @click="submit"
            />
          </template>
        </ChatComposer>
      </div>
      <div
        v-if="(!loading && !agents.length) || (space && !space.ready)"
        class="mt-2 flex items-center justify-between"
      >
        <RouterLink v-if="!loading && !agents.length" to="/agents" class="text-xs text-accent-2">{{
          t('nav.agents')
        }}</RouterLink>
        <button
          v-if="space && !space.ready"
          class="text-xs text-warn"
          @click="manager = { kind: 'inspect', projectId: space.projectId, spaceId: space.id }"
        >
          {{ t('projects.notReady') }}
        </button>
      </div>
      <p v-if="!audienceChanged && (error || submission?.error || projectError)" role="alert" class="my-2 text-[13px] text-err">
        {{ error || submission?.error || projectError }}
        <button v-if="projectError" @click="refresh()">{{ t('common.buttons.retry') }}</button>
      </p>
      <div v-for="failed in failedDrafts" :key="failed.id" class="mt-2 flex w-full min-w-0 items-center gap-2 text-[13px]" data-testid="home-failed-draft">
        <span class="truncate">{{ provisionalTitle(failed.snapshot) || t('pages.conversation.chat.unsent') }}</span>
        <span class="truncate text-err" role="alert">{{ failed.error }}</span>
        <AppButton size="sm" variant="outline" :disabled="occupied || creating"
          :title="occupied ? t('pages.conversation.chat.recoverWhenEmpty') : undefined"
          @click="recover(failed)">{{ t('pages.conversation.chat.recover') }}</AppButton>
        <AppButton size="sm" variant="ghost" icon="close" :aria-label="t('common.buttons.close')"
          @click="failedHomeSubmissions.delete(failed.id)" />
      </div>
      <div v-if="shared && !loaded && chatError" class="flex items-center gap-2 text-sm text-err" role="alert">
        {{ chatError }}
        <button type="button" @click="refreshChats()">{{ t('common.buttons.retry') }}</button>
      </div>
      <section v-if="shared && workspaceChats.length" class="group-block" data-testid="workspace-conversations">
        <div class="section-title">
          <h2>{{ t('projects.continueChat') }}</h2>
        </div>
        <RouterLink
          v-for="row in workspaceChats" :key="row.id" v-hover-ink
          class="ws-continue existing-chat min-w-0" :to="'/conversations/' + row.id"
        >
          <SessionAvatarIcon v-if="row.avatar" :avatar="row.avatar" />
          <Icon v-else name="chat" :size="16" class="shrink-0 text-txt3" />
          <span class="truncate">{{ row.title || t('pages.conversation.untitled') }}</span>
          <span class="ml-auto max-w-[28%] shrink-0 truncate text-xs text-txt3">{{ row.agentName }}</span>
          <Icon name="chevron-right" :size="14" class="shrink-0 text-txt3" />
        </RouterLink>
      </section>
      <section v-if="projects.length > 1 && !shared" class="group-block">
        <div class="section-title">
          <h2>{{ t('projects.title') }}</h2>
          <button
            class="new-project"
            data-testid="home-create-project"
            :disabled="creating"
            @click="manager = { kind: 'project' }"
          >
            <Icon name="plus" :size="15" />{{ t('projects.newProject') }}
          </button>
          <RouterLink class="more" to="/settings/repositories">
            {{ t('projects.manage') }}<Icon name="chevron-right" :size="13" />
          </RouterLink>
        </div>
        <div class="project-list">
          <button
            v-for="project in projects"
            :key="project.id"
            :aria-pressed="project.id === home?.id"
            :disabled="creating"
            data-testid="home-project-row"
            @click="chooseProject(project.id)"
          >
            <ProjectIcon :project-id="project.id" :draft="project.icon" :size="16" />
            <span class="truncate" :title="project.name">{{ project.name }}</span>
            <Icon v-if="project.id === home?.id" name="check" :size="15" class="shrink-0 text-accent-2" />
            <small>{{ t('projects.count', { count: counts.get(project.id) || 0 }) }}</small>
          </button>
        </div>
      </section>
    </div>
    <ConversationLimitModal :open="limitOpen" @close="limitOpen = false" @freed="limitOpen = false" />
    <ChatImagePreviewModal
      :open="!!preview"
      :src="preview?.src || ''"
      :label="preview?.label || ''"
      @close="closeChatImagePreview"
    />
  </section>
</template>
<style scoped>
.workspace-header,
.project-back,
.inspect,
.existing-chat {
  display: flex;
  align-items: center;
  gap: 9px;
}
.workspace-header {
  margin: clamp(18px, 9vh, 90px) 0 22px;
  min-width: 0;
}
.project-back {
  max-width: 35%;
  color: rgb(var(--c-txt2));
}
.workspace-header h1 {
  font-size: 18px;
  margin: 0;
}
.inspect {
  font-size: 12px;
  color: rgb(var(--c-txt3));
  margin-left: auto;
  flex-shrink: 0;
  gap: 5px;
}
.inspect:hover,
.project-back:hover {
  color: rgb(var(--c-accent-2));
}
.existing-chat {
  border-top: 1px solid rgb(var(--c-line));
  padding: 14px 5px;
  font-size: 14px;
}
.existing-chat:hover {
  color: rgb(var(--c-accent-2));
}

.fd-home {
  overflow-y: auto;
  height: 100%;
  flex: 1;
  width: 100%;
  min-height: 0;
}
.home-content {
  width: min(100% - 48px, 768px);
  margin: 0 auto;
  padding: clamp(8px, calc(19vh - 140px), 90px) 0 42px;
}
.home-composer {
  container: home-composer / inline-size;
}
.home-composer :deep(.chat-input) {
  min-height: min(7.5rem, 18dvh);
}
@container home-composer (max-width: 520px) {
  .home-composer :deep(.chat-input) {
    min-height: min(6.5rem, 14dvh);
  }
  .home-composer :deep(.composer-tools) {
    flex-basis: 100%;
    gap: 5px;
  }
  .home-composer :deep(.composer-tools .conversation-picker__trigger) {
    gap: 4px;
    padding-inline: 6px;
    min-height: 38px;
  }
}
@container home-composer (max-width: 310px) {
  .home-composer :deep(.composer-tools .conversation-agent-avatar),
  .home-composer :deep(.composer-tools .vendor-mark) {
    display: none;
  }
  .home-composer :deep(.composer-tools .conversation-picker__trigger) {
    padding-inline: 4px;
  }
}
.mascot {
  display: flex;
  flex-direction: column;
  align-items: center;
  --yume-w: clamp(180px, 26vh, 240px);
  --yume-h: calc(var(--yume-w) * 5 / 6);
}
.mascot :deep(.home-yume__svg) {
  margin-top: calc(var(--yume-w) * -0.117);
}
h1 {
  max-width: 100%;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-weight: 650;
  font-size: 18px;
  letter-spacing: 0.025em;
  text-align: center;
  margin: 8px 0 25px;
}
.group-block {
  margin-top: 26px;
}
.section-title {
  display: flex;
  align-items: center;
  gap: 9px;
  color: rgb(var(--c-txt3));
  font-size: 12px;
  margin-bottom: 9px;
}
.section-title h2 {
  font-weight: 650;
  letter-spacing: 0.035em;
}
.new-project,
.more {
  display: flex;
  align-items: center;
  gap: 3px;
  min-height: 32px;
}
.new-project {
  margin-left: auto;
  margin-right: 8px;
}
.new-project:hover,
.more:hover {
  color: rgb(var(--c-accent-2));
}
.project-list {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 275px), 1fr));
  column-gap: 32px;
}
.project-list button {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
  padding: 0 8px;
  min-height: 38px;
  border-radius: 6px;
  font-size: 13px;
  text-align: left;
}
.project-list button:hover {
  background: rgb(var(--c-txt) / 0.045);
}
.project-list button[aria-pressed='true'] {
  font-weight: 600;
}
.project-list small {
  flex: none;
  margin-left: auto;
  font-size: 12px;
  font-weight: normal;
  color: rgb(var(--c-txt3));
  font-variant-numeric: tabular-nums;
}
@media (pointer: coarse) {
  .project-list button {
    min-height: 44px;
  }
}
@media (max-height: 760px) {
  .group-block {
    margin-top: 18px;
  }
  h1 {
    margin: 4px 0 17px;
  }
}
@media (max-width: 700px) {
  .home-content {
    width: calc(100% - 30px);
    padding: 6px 0 72px;
  }
  .mascot {
    --yume-w: 165px;
  }
  h1 {
    font-size: 17px;
    margin-bottom: 18px;
  }
  .group-block {
    margin-top: 21px;
  }
}
@media (max-width: 700px) and (max-height: 640px) {
  .mascot {
    --yume-w: 52px;
    flex-direction: row;
    justify-content: center;
    gap: 6px;
    margin-bottom: 14px;
  }
  .group-block {
    margin-top: 6px;
  }
  h1 {
    margin: 0;
    text-align: left;
  }
}
</style>

<style>
/* Only the composer for a conversation inside an existing workspace. */
.fd-home:has(.in-workspace) {
  container: workspace-page / size;
}
.fd-home .home-content.in-workspace {
  --workspace-max: 768px;
  --yume-w: 116px;
  --yume-h: 96px;
  width: min(100% - 64px, var(--workspace-max));
  padding: clamp(24px, calc(42cqh - 130px), 350px) 0 76px;
}
.fd-home .home-content.in-workspace.with-chats {
  padding-top: clamp(22px, calc(30cqh - 106px), 235px);
}
.in-workspace .workspace-header {
  position: relative;
  display: flex;
  justify-content: space-between;
  align-items: flex-end;
  margin: 0;
  gap: 12px;
  padding: 0 6px;
}
.in-workspace .workspace-intro {
  flex: 1;
  min-width: 0;
  padding-bottom: 20px;
}
.in-workspace .workspace-header h1 {
  display: block;
  text-align: left;
  font-size: clamp(23px, 4cqw, 28px);
  font-weight: 400;
  letter-spacing: normal;
  line-height: 1.35;
  margin: 5px 0 0;
  text-overflow: ellipsis;
}
.in-workspace .project-back {
  --hover-ink-color: rgb(var(--c-txt) / 0.05);
  color: light-dark(#666c77, #a3a7b4);
  border-radius: 8px;
  font-weight: 450;
  gap: 6px;
  line-height: 20px;
  min-height: 30px;
  padding: 4px 7px;
}
.in-workspace .project-back {
  margin-left: -7px;
  max-width: 100%;
  font-size: 13px;
}
.in-workspace .project-back:hover {
  color: rgb(var(--c-txt));
}
.in-workspace .workspace-yume {
  height: calc(var(--yume-w) * 0.558);
  margin-right: 18px;
  overflow: clip;
  flex: 0 0 auto;
}
.in-workspace .workspace-yume .home-yume__svg {
  margin-top: calc(var(--yume-w) * -0.13);
}
.in-workspace .workspace-yume .home-yume {
  filter: none;
}
.in-workspace .workspace-yume .c-shadow {
  display: none;
}
.in-workspace .home-composer .chat-composer {
  border: 1px solid light-dark(#dfe1e6, #3d404b);
  border-radius: 20px;
  box-shadow:
    0 2px 5px rgb(17 24 39/0.035),
    0 10px 32px -10px rgb(17 24 39/0.09);
}
.in-workspace .home-composer .chat-composer:focus-within {
  border-color: light-dark(#bdc2ce, #696f80);
  box-shadow:
    0 2px 5px rgb(17 24 39/0.04),
    0 11px 32px -9px rgb(17 24 39/0.12);
}
.in-workspace .home-composer .chat-input {
  font-size: 15px;
  line-height: 1.62;
  min-height: clamp(86px, 14cqh, 108px);
  padding-inline: 2px;
}
.in-workspace .home-composer .chat-input::placeholder {
  color: light-dark(#828793, #999ca8);
}
.in-workspace .home-composer .chat-toolbar {
  gap: 5px;
  padding: 4px 11px 10px;
  flex-wrap: nowrap;
}
.in-workspace .home-composer .composer-tools {
  flex: 1 1 auto;
  gap: 3px;
}
.in-workspace .home-composer .composer-tools .conversation-picker {
  min-width: 0;
}
.in-workspace .home-composer .composer-tools .conversation-picker__trigger {
  gap: 6px;
  font-size: 12.5px;
  font-weight: 500;
  border: 1px solid transparent;
  padding-inline: 6px;
  color: rgb(var(--c-txt2));
  min-height: 34px;
}
.in-workspace .home-composer .composer-tools .conversation-picker__trigger:not(:disabled):hover,
.in-workspace .home-composer .composer-tools .conversation-picker--open .conversation-picker__trigger {
  background: rgb(var(--c-txt) / 0.05);
  color: rgb(var(--c-txt));
}
.in-workspace .home-composer .composer-tools .conversation-picker__trigger--invalid {
  border-color: rgb(var(--c-err) / 0.65);
}
.in-workspace .home-composer .composer-tools .conversation-agent-avatar {
  border-radius: 50%;
  font-size: 11px;
  width: 20px;
  height: 20px;
}
.in-workspace .home-composer .chat-toolbar .chat-action-primary:disabled {
  opacity: 1;
  background: rgb(var(--c-txt) / 0.055);
  border-color: transparent;
  color: rgb(var(--c-txt3));
}
.in-workspace .home-composer .chat-toolbar .chat-action-primary:enabled {
  background: rgb(var(--c-txt));
  color: rgb(var(--c-surface));
  border-color: transparent;
}
.in-workspace .group-block {
  margin: 30px 0 0;
}
.in-workspace .group-block .section-title {
  padding-left: 8px;
  margin-bottom: 6px;
}
.in-workspace .group-block .section-title h2 {
  font-weight: 500;
  letter-spacing: 0;
}
.in-workspace .group-block .existing-chat {
  --hover-ink-color: rgb(var(--c-txt) / 0.045);
  padding: 0 9px;
  min-height: 44px;
  gap: 10px;
  border: 0;
  border-radius: 10px;
  color: rgb(var(--c-txt));
  font-size: 14px;
}
.in-workspace .group-block .existing-chat [data-icon='chevron-right'] {
  opacity: 0;
}
.in-workspace .group-block .existing-chat:is(:hover, :focus-visible) [data-icon='chevron-right'] {
  opacity: 1;
}
@container workspace-page (max-width: 580px) {
  .fd-home .home-content.in-workspace {
    --yume-w: 90px;
    --yume-h: 75px;
    width: calc(100% - 24px);
    padding-top: clamp(18px, calc(37cqh - 112px), 185px);
  }
  .fd-home .home-content.in-workspace.with-chats {
    padding-top: clamp(24px, calc(24cqh - 90px), 106px);
  }
  .in-workspace .workspace-yume {
    margin-right: 0;
  }
  .in-workspace .workspace-header {
    gap: 6px;
  }
  .in-workspace .workspace-header .workspace-intro {
    padding-bottom: 14px;
  }
  .in-workspace .workspace-header h1 {
    font-size: 23px;
    margin-top: 1px;
  }
  .in-workspace .home-composer .chat-composer {
    border-radius: 17px;
  }
  .in-workspace .home-composer .chat-input {
    min-height: clamp(80px, 13cqh, 96px);
    font-size: 16px;
    padding-inline: 0;
  }
  .in-workspace .home-composer .chat-toolbar {
    padding: 2px 7px 7px;
    gap: 3px;
  }
  .in-workspace .home-composer .composer-tools {
    gap: 1px;
  }
  .in-workspace .home-composer .composer-tools .conversation-picker__trigger {
    gap: 4px;
    padding-inline: 4px;
    font-size: 12px;
    min-height: 38px;
  }
  .in-workspace .group-block {
    margin-top: 20px;
  }
}
@container workspace-page (max-height: 530px) {
  .fd-home .home-content.in-workspace,
  .fd-home .home-content.in-workspace.with-chats {
    padding-top: 8px;
  }
  .in-workspace .workspace-yume {
    --yume-w: 64px;
    --yume-h: 53px;
  }
  .in-workspace .workspace-header .workspace-intro {
    padding-bottom: 11px;
  }
  .in-workspace .home-composer .chat-input {
    min-height: clamp(56px, 16cqh, 78px);
  }
}

@container workspace-page (max-width: 355px) {
  .fd-home .home-content.in-workspace {
    width: calc(100% - 6px);
  }
  .in-workspace .home-composer .chat-toolbar {
    padding-inline: 4px;
  }
  .in-workspace .home-composer .composer-tools .conversation-picker__trigger {
    padding-inline: 2px;
    gap: 3px;
  }
  .in-workspace .home-composer .chat-input {
    font-size: 15px;
  }
}
@container home-composer (max-width: 310px) {
  .in-workspace .home-composer .chat-input::placeholder {
    font-size: 14px;
  }
  .in-workspace .home-composer .conversation-picker__trigger .conversation-picker__chev {
    width: 11px;
    height: 11px;
  }
}
.in-workspace .home-composer .chat-toolbar .chat-action-primary:enabled:hover {
  background: rgb(var(--c-txt) / 0.82);
}
.in-workspace .workspace-yume:focus-within {
  border-radius: 8px;
}
</style>
