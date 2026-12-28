<script setup lang="ts">
import type { SideChats } from '../../lib/conversation/useSideChats'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'
import { useI18n } from 'vue-i18n'
import ConversationWorkspace from '../chat/ConversationWorkspace.vue'
import { ensureConversationDrawer, readArtifactPanelOpen, writeArtifactPanelOpen } from '../../lib/chat/conversationDrawer'
import { artifactPanel, type ConversationPanelMode } from '../../lib/chat/conversationPanelRegistry'
import { provideConversationArtifacts } from '../../contracts/conversationArtifacts'
import type { ConversationToolbarContext } from '../../contracts/conversationToolbarRegistry'
import { isLoopbackUrl, stageLinksFor } from '../../lib/conversation/stageLinks'

const props = withDefaults(defineProps<{
  /** Changing the conversation clears the previous panel selection. */
  scopeKey?: string
  sessionId?: string
  /** Embedded page already hosts the product; only render its conversation. */
  chatOnly?: boolean
  nested?: boolean
  sideChat?: boolean
  chats?: SideChats
  /** Conversation hosts a sandbox stage. */
  splitDrawer?: boolean
  /** Workspace shells with an artifact panel read and write the remembered drawer switch. */
  rememberArtifactPanel?: boolean
  /** Chat the remembered switch belongs to. Defaults to the session. */
  panelMemoryKey?: string
  /** Passed through to the conversation toolbar. Omit to keep 「对话」. */
  sessionName?: string
  artifacts?: Artifact[]
  toolbar?: ConversationToolbarContext
}>(), { scopeKey: 'review-conversation', chatOnly: false, splitDrawer: false, rememberArtifactPanel: false })

const emit = defineEmits<{ leaveSide: []; pickSide: [] }>()
const unified = computed(() => !!(props.chats && artifactPanel && props.splitDrawer && !props.chatOnly))
const home = artifactPanel ? 'artifacts' : 'resources'
const { t } = useI18n()
const remembersPanel = () => props.rememberArtifactPanel && !props.chatOnly
const memoryKey = () => props.panelMemoryKey || props.sessionId
function rememberedPanel(): { open: boolean; mode: 'resources' | 'artifacts' | null } {
  const open = remembersPanel() && readArtifactPanelOpen(memoryKey())
  return { open, mode: open && props.splitDrawer ? home : null }
}
const initialPanel = rememberedPanel()
const panelOpen = ref(initialPanel.open)
const panelMode = ref<ConversationPanelMode | null>(initialPanel.mode)
const splitToolbar = () => props.splitDrawer && !props.chatOnly
let applyingSession = false
watch([unified, () => props.chats?.opened.value], () => {
  if (!unified.value || !props.sideChat) return
  panelMode.value = home
  panelOpen.value = true
}, { immediate: true })

function applyRememberedPanel() {
  const next = rememberedPanel()
  applyingSession = true
  panelOpen.value = next.open
  panelMode.value = next.mode
  applyingSession = false
}

watch(() => props.scopeKey, () => {
  if (remembersPanel()) applyRememberedPanel()
  else {
    panelOpen.value = false
    panelMode.value = null
  }
  const entry = ensureConversationDrawer(props.sessionId)
  if (entry && splitToolbar()) entry.resetEpoch += 1
}, { flush: 'sync' })
watch(() => props.chatOnly, (chatOnly) => {
  if (!chatOnly) return
  applyingSession = true
  panelOpen.value = false
  panelMode.value = null
  applyingSession = false
})
watch([panelOpen, panelMode], ([open, mode], [prevOpen]) => {
  if (applyingSession || !remembersPanel() || mode?.startsWith('plugin:')) return
  // A shell without split homes keeps the home a split shell last remembered.
  if (open) writeArtifactPanelOpen(true, props.splitDrawer ? (mode === 'resources' ? 'resources' : 'artifacts') : undefined, memoryKey())
  else if (prevOpen) writeArtifactPanelOpen(false, undefined, memoryKey())
}, { flush: 'sync' })
watch(
  () => [props.sessionId, props.splitDrawer, props.chatOnly, props.sideChat, panelOpen.value, panelMode.value] as const,
  () => {
    const entry = ensureConversationDrawer(props.sessionId)
    if (!entry) return
    entry.split = splitToolbar()
    const mode = panelMode.value ?? (artifactPanel ? 'artifacts' : 'resources')
    entry.mode = !props.sideChat && panelOpen.value && (mode === 'resources' || mode === 'artifacts') ? mode : null
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  const entry = ensureConversationDrawer(props.sessionId)
  if (!entry) return
  entry.split = false
  entry.mode = null
})

provideConversationArtifacts({
  async open(target) {
    if ((!target.preview && !artifactPanel) || props.chatOnly || !props.sessionId || (target.sessionId && target.sessionId !== props.sessionId)) return
    if (props.sideChat) emit('leaveSide')
    const scope = props.scopeKey
    if (splitToolbar()) panelMode.value = home
    panelOpen.value = true
    await nextTick()
    if (scope !== props.scopeKey) return
    const stage = stageLinksFor(props.sessionId)
    if (target.preview) stage?.openPreview()
    else if (target.name) stage?.openArtifact(target.name)
  },
})

/** Loopback links in chat only resolve inside the sandbox: open them in its browser on the right. */
async function onSidebarClick(e: MouseEvent) {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
  if (props.chatOnly || !props.sessionId) return
  const link = (e.target as Element | null)?.closest?.('.chat-prose a[href]')
  if (!(link instanceof HTMLAnchorElement) || !isLoopbackUrl(link.href)) return
  e.preventDefault()
  if (props.sideChat) emit('leaveSide')
  const url = link.href
  const scope = props.scopeKey
  if (splitToolbar()) panelMode.value = home
  panelOpen.value = true
  await nextTick()
  if (scope !== props.scopeKey) return
  if (!stageLinksFor(props.sessionId)?.openUrl?.(url)) window.open(url, '_blank', 'noopener,noreferrer')
}

</script>

<template>
  <div class="relative flex h-full min-h-0 min-w-0 w-full flex-1 overflow-hidden" data-testid="review-shell">
    <ConversationWorkspace
      v-model:open="panelOpen"
      v-model:mode="panelMode"
      :side-chat="sideChat && (!unified || (panelOpen && panelMode === home))"
      :chats="unified ? chats : undefined"
      @pick-side="emit('pickSide')"
      :nested="nested"
      @leave-side="emit('leaveSide')"
      :split-modes="splitDrawer && !chatOnly"
      :retain-open="rememberArtifactPanel && !chatOnly"
      :title="artifactPanel ? t('pages.artifacts.title') : t('pages.conversationWorkspace.resources')"
      :session-name="sessionName"
      :session-id="sessionId"
      :artifacts="artifacts"
      :toolbar="toolbar"
      :scope-key="scopeKey"
      :panel-enabled="!chatOnly || sideChat"
      :show-toolbar="!chatOnly || !!$slots.actions"
      class="min-h-0 min-w-0 flex-1"
    >
      <div class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden" data-testid="review-shell-sidebar" @click="onSidebarClick">
        <slot name="sidebar" />
      </div>
      <template #side-chat="layout">
        <slot name="side-chat" v-bind="layout" :unified="unified" :open-link="onSidebarClick" />
      </template>
      <template #panel>
        <section v-if="!chatOnly" class="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden" data-testid="review-shell-stage">
          <slot name="stage" />
        </section>
      </template>
      <template v-if="$slots.leading" #leading><slot name="leading" /></template>
      <template v-if="$slots['session-icon']" #session-icon><slot name="session-icon" /></template>
      <template v-if="$slots.actions" #actions><slot name="actions" /></template>
    </ConversationWorkspace>
  </div>
</template>
