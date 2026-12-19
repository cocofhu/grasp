<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch, watchPostEffect } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import HomeYumeCharacter from '@/components/dashboard/HomeYumeCharacter.vue'
import HomeProjectPicker from '@/components/dashboard/HomeProjectPicker.vue'
import ProjectIcon from '@/components/projects/ProjectIcon.vue'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import ChatComposer from '@/components/chat/ChatComposer.vue'
import ComposerPrimaryAction from '@/components/conversation/ComposerPrimaryAction.vue'
import SoloAgentSelect from '@/components/solo/SoloAgentSelect.vue'
import SoloModelSelect from '@/components/solo/SoloModelSelect.vue'
import SoloStatusDot from '@/components/solo/SoloStatusDot.vue'
import SoloLimitModal from '@/components/solo/SoloLimitModal.vue'
import { useChatComposerDraft } from '@/lib/chat/useChatComposerDraft'
import { newClientMessageId } from '@/lib/chat/clientMessageId'
import { useBrandSettings } from '@/lib/composables/useBrandSettings'
import { useSidebarNavigation } from '@/lib/composables/useSidebarNavigation'
import { useChatImagePreview } from '@/lib/composables/useChatImagePreview'
import { useSoloLauncher } from '@/lib/solo/useSoloLauncher'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { useSessionDraft, drafts, homeSubmissions, type HomeSubmission } from '@/lib/solo/sessionDrafts'
import { spacePath, useProjects } from '@/lib/solo/useProjects'
import { relTime } from '@/lib/shared/format'

const { t } = useI18n()
const router = useRouter()
const { preview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()
const { projects, manager, home, selection, spaces, refresh, empty, error: projectError } = useProjects()
const { active, usedSandboxes, maxSandboxes } = useSoloSessions()
const launcher = useSoloLauncher()
const {
  agents,
  agentName,
  initialModelId,
  modelChoices,
  serviceTier,
  reasoningEffort,
  error,
  creating,
  limitOpen,
  loading,
} = launcher
const { homeSubtitle } = useBrandSettings()
const attentive = ref(false)
const typingTick = ref(0)
const cheerTick = ref(0)
const space = computed(() => home.value?.spaces.find((s) => s.id === home.value?.defaultSpaceId))
const scope = computed(() => ({
  agent: agentName.value,
  repositories: space.value?.repos?.map((repo) => repo.repositoryId) || [],
}))
const draft = useChatComposerDraft()
const draftKey = computed(() => (space.value ? 'home:' + space.value.projectId + ':' + space.value.id : ''))
const { capture, restore, restored, current } = useSessionDraft(draftKey, draft)
const submission = computed(() => homeSubmissions.get(draftKey.value))
// A different mount may own the request. Only clear the original version.
watch(submission, (next, prior) => {
  if (!next && prior && restored.value === prior.id && current()) restore()
})
const { newRequestPending } = useSidebarNavigation()
// The sidebar can be used before the project list and composer have mounted.
watchPostEffect(() => {
  if (!newRequestPending.value) return
  const input = draft.textarea.value
  if (!input && !empty.value && !projectError.value) return
  newRequestPending.value = false
  if (empty.value) manager.value = { kind: 'project' }
  else input?.focus()
})
const canSubmit = computed(
  () =>
    !!space.value?.ready &&
    !creating.value &&
    !submission.value?.pending &&
    !!(draft.input.value.trim() || draft.attach.attachments.value.length || draft.mention.refs.value.length),
)
const recent = computed(() =>
  [...active.value]
    .sort((a, b) => Date.parse(b.lastActiveAt || b.createdAt) - Date.parse(a.lastActiveAt || a.createdAt))
    .slice(0, 3),
)
const paths = computed(() => new Map(spaces.value.map(({ project, space }) => [space.id, spacePath(project, space)])))
const counts = computed(() => {
  const map = new Map<string, number>()
  for (const row of active.value) if (row.projectId) map.set(row.projectId, (map.get(row.projectId) || 0) + 1)
  return map
})
let mounted = true
async function submit() {
  if (!canSubmit.value || !space.value || draft.attach.blockSendIfOversized()) return
  const key = draftKey.value
  const previous = submission.value
  const request: HomeSubmission = previous && previous.id === restored.value
    ? { ...previous, pending: true, error: '' }
    : { id: newClientMessageId(), snapshot: JSON.parse(JSON.stringify(capture())), pending: true }
  restored.value = request.id
  homeSubmissions.set(key, request)
  cheerTick.value++
  const row = await launcher.start(space.value, request.snapshot, '', request)
  if (!current() || homeSubmissions.get(key) !== request) return
  if (!row) {
    homeSubmissions.set(key, { ...request, pending: false, error: error.value })
    return
  }
  if (drafts.get(key)?.restoredId === request.id) drafts.delete(key)
  homeSubmissions.delete(key)
  if (mounted && key === draftKey.value && restored.value === request.id) {
    restore()
    void router.push('/solo/' + row.id)
  }
}
onMounted(() => {
  void refresh()
  void launcher.load()
})
onBeforeUnmount(() => {
  mounted = false
})
</script>

<template>
  <section class="fd-home scroll-area" data-testid="dashboard">
    <div class="home-content">
      <div class="mascot">
        <HomeYumeCharacter :attentive="attentive" :typing-tick="typingTick" :cheer-tick="cheerTick" />
        <h1>{{ homeSubtitle || t('pages.dashboard.heroSubtitle') }}</h1>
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
      <div v-else-if="home" class="home-composer relative" @focusin="attentive = true" @focusout="attentive = false" @input="typingTick++">
        <ChatComposer
          :draft="draft"
          :picks="[]"
          :scope="scope"
          :placeholder="t('projects.prompt')"
          :disabled="!space?.ready || creating"
          caret-picker
          test-prefix="home"
          pick-test-id="home-pick"
          @send="submit"
          @preview="openChatImagePreview"
        >
          <template #model>
            <SoloAgentSelect
              v-model="agentName"
              :agents="agents"
              :disabled="creating"
              :loading="loading"
              :invalid="!!error && !agentName"
            />
            <SoloModelSelect
              v-model="initialModelId"
              v-model:reasoning-effort="reasoningEffort"
              v-model:service-tier="serviceTier"
              :models="modelChoices"
              :disabled="creating"
            />
          </template>
          <template #context>
            <HomeProjectPicker :disabled="creating" :counts="counts" />
          </template>
          <template #actions>
            <ComposerPrimaryAction
              kind="send"
              :label="t('pages.solo.chat.send')"
              testid="home-send"
              :disabled="!canSubmit"
              :busy="creating || !!submission?.pending"
              @click="submit"
            />
          </template>
        </ChatComposer>
      </div>
      <div v-if="(!loading && !agents.length) || (space && !space.ready)" class="mt-2 flex items-center justify-between">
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
      <p v-if="error || submission?.error || projectError" role="alert" class="my-2 text-[13px] text-err">
        {{ error || submission?.error || projectError }}
        <button v-if="projectError" @click="refresh()">{{ t('common.buttons.retry') }}</button>
      </p>
      <section v-if="recent.length" class="group-block">
        <div class="section-title">
          <h2>{{ t('pages.solo.home.recent') }}</h2>
          <span class="usage">{{ t('pages.solo.capacity', { n: usedSandboxes, max: maxSandboxes }) }}</span>
          <RouterLink to="/solo" class="more"
            >{{ t('projects.showAll') }}<Icon name="chevron-right" :size="13"
          /></RouterLink>
        </div>
        <div class="recent">
          <button v-for="row in recent" :key="row.id" @click="router.push('/solo/' + row.id)">
            <SoloStatusDot :status="row.status" :busy="row.busy" />
            <span class="min-w-0 flex-1 truncate">{{ row.title || t('pages.solo.untitled') }}</span>
            <span class="metadata truncate">{{ row.agentName }} · {{ paths.get(row.spaceId || '') }}</span>
            <time>{{ relTime(row.lastActiveAt || row.createdAt) }}</time>
          </button>
        </div>
      </section>
      <section v-if="projects.length" class="group-block">
        <div class="section-title">
          <h2>{{ t('projects.title') }}</h2>
          <RouterLink class="more" to="/settings/repositories"
            >{{ t('projects.manage') }}<Icon name="chevron-right" :size="13"
          /></RouterLink>
        </div>
        <div class="project-cards">
          <button
            v-for="project in projects"
            :key="project.id"
            :aria-pressed="project.id === home?.id"
            :disabled="creating"
            data-testid="project-card"
            @click="selection = project.id"
          >
            <span class="flex min-w-0 items-center gap-2">
              <ProjectIcon />
              <b class="truncate">{{ project.name }}</b>
              <Icon v-if="project.id === home?.id" name="check" :size="14" class="ml-auto shrink-0 text-accent" />
            </span>
            <small>{{ t('projects.count', { count: counts.get(project.id) || 0 }) }}</small>
          </button>
          <button class="create" :disabled="creating" @click="manager = { kind: 'project' }">
            <Icon name="plus" :size="16" />{{ t('projects.newProject') }}
          </button>
        </div>
      </section>
    </div>
    <SoloLimitModal :open="limitOpen" @close="limitOpen = false" @freed="limitOpen = false" />
    <ChatImagePreviewModal
      :open="!!preview"
      :src="preview?.src || ''"
      :label="preview?.label || ''"
      @close="closeChatImagePreview"
    />
  </section>
</template>
<style scoped>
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
@container home-composer (max-width: 520px) {
  .home-composer :deep(.composer-tools) {
    flex-basis: 100%;
    gap: 5px;
  }
  .home-composer :deep(.composer-tools .solo-picker__trigger) {
    gap: 4px;
    padding-inline: 6px;
    min-height: 38px;
  }
}
@container home-composer (max-width: 310px) {
  .home-composer :deep(.composer-tools .solo-agent-avatar),
  .home-composer :deep(.composer-tools .vendor-mark) {
    display: none;
  }
  .home-composer :deep(.composer-tools .solo-picker__trigger) {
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
.usage {
  padding: 1px 7px;
  font-size: 11px;
  border-radius: 10px;
  background: rgb(var(--c-elevated));
}
.more {
  display: flex;
  align-items: center;
  gap: 2px;
  margin-left: auto;
}
.section-title button:hover {
  color: rgb(var(--c-accent-2));
}
.recent {
  border: 1px solid rgb(var(--c-line));
  border-radius: 12px;
  overflow: hidden;
  font-size: 13px;
}
.recent button {
  display: flex;
  width: 100%;
  align-items: center;
  text-align: left;
  gap: 11px;
  padding: 12px 14px;
}
.recent button:hover {
  background: rgb(var(--c-accent) / 0.045);
}
.recent button + button {
  border-top: 1px solid rgb(var(--c-line) / 0.65);
}
.metadata,
time {
  font-size: 11.5px;
  color: rgb(var(--c-txt3));
}
.metadata {
  max-width: 39%;
}
time {
  flex: none;
  min-width: 58px;
  text-align: right;
}
.project-cards {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.project-cards button {
  min-width: 0;
  padding: 11px 13px;
  display: grid;
  gap: 6px;
  text-align: left;
  border: 1px solid rgb(var(--c-line));
  border-radius: 12px;
  font-size: 12px;
  color: rgb(var(--c-txt3));
  transition:
    background 0.15s,
    border-color 0.15s;
}
.project-cards button:hover {
  border-color: rgb(var(--c-accent) / 0.45);
  background: rgb(var(--c-accent) / 0.025);
}
.project-cards button[aria-pressed='true'] {
  border-color: rgb(var(--c-accent) / 0.55);
  background: rgb(var(--c-accent) / 0.065);
}
.project-cards b {
  color: rgb(var(--c-txt));
  font-weight: 550;
  font-size: 13px;
}
.project-cards small {
  font-size: 11px;
  display: flex;
  gap: 7px;
  align-items: center;
}
.project-cards button.create {
  display: flex;
  align-items: center;
  justify-content: center;
  border-style: dashed;
  font-size: 13px;
}
@media (max-width: 1020px) {
  .project-cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-height: 760px) {
  .group-block {
    margin-top: 18px;
  }
  h1 {
    margin: 4px 0 17px;
  }
  .recent button {
    padding-block: 9px;
  }
}
@media (max-width: 700px) {
  .home-content {
    width: calc(100% - 30px);
    padding: 6px 0 36px;
  }
  .mascot {
    --yume-w: 165px;
  }
  h1 {
    font-size: 17px;
    margin-bottom: 18px;
  }
  .metadata {
    display: none;
  }
  .group-block {
    margin-top: 21px;
  }
  .recent button {
    gap: 8px;
    padding: 11px 10px;
  }
  .project-cards button {
    padding: 10px;
    gap: 5px;
  }
  .usage {
    font-size: 10px;
  }
}
</style>
