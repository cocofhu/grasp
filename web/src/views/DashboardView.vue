<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import HomeYumeCharacter from '@/components/dashboard/HomeYumeCharacter.vue'
import FolderMark from '@/components/folders/FolderMark.vue'
import Icon from '@/components/ui/Icon.vue'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import ChatComposer from '@/components/chat/ChatComposer.vue'
import ComposerPrimaryAction from '@/components/run/ComposerPrimaryAction.vue'
import SoloPickerShell from '@/components/solo/SoloPickerShell.vue'
import SoloAgentSelect from '@/components/solo/SoloAgentSelect.vue'
import SoloModelSelect from '@/components/solo/SoloModelSelect.vue'
import SoloStatusDot from '@/components/solo/SoloStatusDot.vue'
import SoloLimitModal from '@/components/solo/SoloLimitModal.vue'
import { useChatComposerDraft } from '@/lib/chat/useChatComposerDraft'
import { useBrandSettings } from '@/lib/composables/useBrandSettings'
import { useChatImagePreview } from '@/lib/composables/useChatImagePreview'
import { useSoloLauncher } from '@/lib/solo/useSoloLauncher'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import { useSessionDraft, drafts } from '@/lib/solo/sessionDrafts'
import { spacePath, useFolders } from '@/lib/solo/useFolders'
import { relTime } from '@/lib/shared/format'

const { t } = useI18n()
const router = useRouter()
const { preview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()
const { folders, manager, home, selection, spaces, refresh, error: folderError } = useFolders()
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
  projects: space.value?.repos?.map((repo) => repo.projectId) || [],
}))
const draft = useChatComposerDraft()
const draftKey = computed(() => (space.value ? 'home:' + space.value.id : ''))
const { capture, restore } = useSessionDraft(draftKey, draft)
const canSubmit = computed(
  () =>
    !!space.value?.ready &&
    !creating.value &&
    !!(draft.input.value.trim() || draft.attach.attachments.value.length || draft.mention.refs.value.length),
)
const recent = computed(() =>
  [...active.value]
    .sort((a, b) => Date.parse(b.lastActiveAt || b.createdAt) - Date.parse(a.lastActiveAt || a.createdAt))
    .slice(0, 3),
)
const paths = computed(() => new Map(spaces.value.map(({ folder, space }) => [space.id, spacePath(folder, space)])))
const counts = computed(() => {
  const map = new Map<string, number>()
  for (const row of active.value) if (row.folderId) map.set(row.folderId, (map.get(row.folderId) || 0) + 1)
  return map
})
let mounted = true
async function submit() {
  if (!canSubmit.value || !space.value || draft.attach.blockSendIfOversized()) return
  const key = draftKey.value
  const snapshot = capture()
  cheerTick.value++
  const row = await launcher.start(space.value, snapshot)
  if (!row) return
  drafts.delete(key)
  if (!mounted || key !== draftKey.value) return
  restore()
  void router.push('/solo/' + row.id)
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
      <div class="relative" @focusin="attentive = true" @focusout="attentive = false" @input="typingTick++">
        <ChatComposer
          :draft="draft"
          :picks="[]"
          :scope="scope"
          :placeholder="t('folders.prompt')"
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
          <template #actions>
            <ComposerPrimaryAction
              kind="send"
              :label="t('pages.solo.chat.send')"
              testid="home-send"
              :disabled="!canSubmit"
              :busy="creating"
              @click="submit"
            />
          </template>
        </ChatComposer>
      </div>
      <div class="mt-2 flex items-center justify-between">
        <SoloPickerShell
          test-id="home-folder"
          :label="home?.personal ? t('folders.personal') : home?.name || t('folders.pick')"
          :disabled="creating"
          :search-placeholder="t('folders.pick')"
          flat
        >
          <template #trigger><FolderMark v-if="home" :folder="home" :size="19" /></template>
          <template #default="{ close, query }">
            <button
              v-for="folder in folders.filter((f) =>
                (f.personal ? t('folders.personal') : f.name).toLowerCase().includes(query),
              )"
              :key="folder.id"
              class="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-sm hover:bg-elevated"
              role="option"
              data-picker-opt
              :aria-selected="home?.id === folder.id"
              @click="selection = folder.id; close()"
            >
              <FolderMark :folder="folder" :size="19" />{{ folder.personal ? t('folders.personal') : folder.name }}
              <Icon v-if="home?.id === folder.id" name="check" :size="14" class="ml-auto text-accent" />
            </button>
          </template>
          <template #footer="{ close }">
            <button
              class="flex w-full items-center gap-2 rounded-lg p-2 text-sm hover:bg-elevated"
              @click="close(false); manager = { kind: 'folder' }"
            >
              <Icon name="plus" :size="14" />{{ t('folders.newFolder') }}
            </button>
          </template>
        </SoloPickerShell>
        <RouterLink v-if="!loading && !agents.length" to="/agents" class="text-xs text-accent-2">{{
          t('nav.agents')
        }}</RouterLink>
        <button
          v-if="space && !space.ready"
          class="text-xs text-warn"
          @click="manager = { kind: 'inspect', folderId: space.folderId, spaceId: space.id }"
        >
          {{ t('folders.notReady') }}
        </button>
      </div>
      <p v-if="error || folderError" role="alert" class="my-2 text-[13px] text-err">
        {{ error || folderError }}
        <button v-if="folderError" @click="refresh()">{{ t('common.buttons.retry') }}</button>
      </p>
      <section v-if="recent.length" class="group-block">
        <div class="section-title">
          <h2>{{ t('pages.solo.home.recent') }}</h2>
          <span class="usage">{{ t('pages.solo.capacity', { n: usedSandboxes, max: maxSandboxes }) }}</span>
          <RouterLink to="/solo" class="more"
            >{{ t('folders.showAll') }}<Icon name="chevron-right" :size="13"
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
      <section class="group-block">
        <div class="section-title">
          <h2>{{ t('folders.title') }}</h2>
          <RouterLink class="more" to="/settings/projects"
            >{{ t('folders.manage') }}<Icon name="chevron-right" :size="13"
          /></RouterLink>
        </div>
        <div class="folder-cards">
          <button
            v-for="folder in folders"
            :key="folder.id"
            :aria-pressed="folder.id === home?.id"
            :disabled="creating"
            data-testid="folder-card"
            @click="selection = folder.id"
          >
            <span class="flex min-w-0 items-center gap-2">
              <FolderMark :folder="folder" :size="22" />
              <b class="truncate">{{ folder.personal ? t('folders.personal') : folder.name }}</b>
              <Icon v-if="folder.id === home?.id" name="check" :size="14" class="ml-auto shrink-0 text-accent" />
            </span>
            <small>{{ t('folders.count', { count: counts.get(folder.id) || 0 }) }}</small>
          </button>
          <button class="create" :disabled="creating" @click="manager = { kind: 'folder' }">
            <Icon name="plus" :size="16" />{{ t('folders.newFolder') }}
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
.folder-cards {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}
.folder-cards button {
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
.folder-cards button:hover {
  border-color: rgb(var(--c-accent) / 0.45);
  background: rgb(var(--c-accent) / 0.025);
}
.folder-cards button[aria-pressed='true'] {
  border-color: rgb(var(--c-accent) / 0.55);
  background: rgb(var(--c-accent) / 0.065);
}
.folder-cards b {
  color: rgb(var(--c-txt));
  font-weight: 550;
  font-size: 13px;
}
.folder-cards small {
  font-size: 11px;
  display: flex;
  gap: 7px;
  align-items: center;
}
.folder-cards button.create {
  display: flex;
  align-items: center;
  justify-content: center;
  border-style: dashed;
  font-size: 13px;
}
@media (max-width: 1020px) {
  .folder-cards {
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
  .folder-cards button {
    padding: 10px;
    gap: 5px;
  }
  .usage {
    font-size: 10px;
  }
}
</style>
