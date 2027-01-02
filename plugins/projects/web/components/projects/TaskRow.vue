<script setup lang="ts">
import SpaceNameEditor from './SpaceNameEditor.vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import ConversationStatusDot from '@plugins/conversation/web/contracts/ConversationStatusDot.vue'
import SessionAvatarIcon from '@plugins/conversation/web/contracts/SessionAvatarIcon.vue'
import type { Project, Space } from '../../api/projectsClient'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { useSidebarNavigation } from '@/plugins/api/composables/useSidebarNavigation'
import { spacePath, useProjects } from '../../contracts/useProjects'
import { backendLabel } from '@plugins/conversation/web/contracts/conversationPrefs'
import { CONVERSATION_TITLE_MAX, useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { drafts } from '@plugins/conversation/web/contracts/sessionDrafts'
import { startReferenceDrag } from '@plugins/conversation/web/contracts/referenceDrag'
import { useSidebarPins, orderWithPins } from '@plugins/conversation/web/contracts/sidebarPins'
import OptionsMenu from '../../contracts/OptionsMenu.vue'

const { project, space, current } = defineProps<{ project: Project; space: Space; current: boolean }>()
const emit = defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const { newRequestPending } = useSidebarNavigation()
const { manager, collapsed } = useProjects()
const store = useConversations()
const { pins, isPinned, pin, unpin } = useSidebarPins()
const name = computed(() => space.name)
const expanded = computed(() => !collapsed.value.has(space.id))
const rows = computed(() =>
  orderWithPins(
    store.mainChats.value.filter((s) => s.projectId === project.id && s.taskId === space.taskId),
    (row) => 'conversation:' + row.id,
    pins.value,
  ),
)
const target = computed(() => ({ path: '/dashboard', query: { new: '1', space: space.id } }))
function toggle() {
  if (expanded.value) collapsed.value.add(space.id)
  else collapsed.value.delete(space.id)
}
async function compose() {
  if (!space.ready || space.removalPending) {
    manage(space.removalPending && !project.shared ? 'delete' : 'inspect')
    return
  }
  collapsed.value.delete(space.id)
  await router.push(target.value)
  newRequestPending.value = true
  emit('navigate')
}
function chatTitle(row: Conversation) {
  return row.title || t('pages.conversation.untitled')
}
function chatLabel(row: Conversation) {
  const backend = backendLabel(row.backend)
  return [row.title || t('pages.conversation.untitled'), row.agentName, backend !== row.agentName && backend]
    .filter(Boolean)
    .join(' · ')
}
const editingSpace = ref(false)
const renaming = ref('')
const title = ref('')
const renameError = ref('')
const saving = ref(false)
function rename(row: Conversation) {
  title.value = row.title
  renameError.value = ''
  renaming.value = row.id
}
async function commitRename(row: Conversation) {
  if (!title.value.trim() || saving.value) return
  saving.value = true
  try {
    await store.updatePresentation(row.id, { title: title.value.trim() })
    renaming.value = ''
  } catch {
    renameError.value = t('nav.pendingRenameFailed')
  } finally {
    saving.value = false
  }
}
function manage(kind: 'inspect' | 'delete') {
  manager.value = { kind, projectId: project.id, spaceId: space.id }
}
</script>

<template>
  <section class="workspace-run" :class="{ current }">
    <div v-hover-ink class="space-heading nested" :class="{ focused: route.query?.space === space.id }">
      <SpaceNameEditor v-if="editingSpace" :space="space" inline @close="editingSpace = false" />
      <button
        v-else
        type="button"
        class="space-name"
        @keydown.f2.prevent="!project.shared && !space.removalPending && (editingSpace = true)"
        :aria-label="name"
        :aria-current="route.query?.space === space.id ? 'page' : undefined"
        :title="spacePath(project, space)"
        :data-testid="'space-toggle-' + space.id"
        @click="compose"
      >
        <Icon name="task-list" :size="18" :interactive="false" class="tree-icon" />
        <span class="space-title truncate">{{ name }}</span>

        <span v-if="!space.ready || space.removalPending" class="shrink-0 text-xs font-normal text-warn">{{
          t('projects.notReady')
        }}</span>
      </button>
      <OptionsMenu
        v-if="!editingSpace"
        :test-id="'project-actions-' + space.id"
        :label="t('projects.more') + ' · ' + name"
        v-slot="{ close }"
      >
        <button
          v-if="space.ready && !space.removalPending"
          type="button"
          data-picker-opt
          @click="close(false); compose()"
        >
          <Icon name="new-request" :size="15" />
          {{ t('projects.collaborate') }}
        </button>
        <button
          v-if="!project.shared && !space.removalPending"
          type="button"
          data-picker-opt
          :data-testid="'rename-task-' + space.id"
          @click="close(false); editingSpace = true"
        >
          <Icon name="edit" :size="15" />{{ t('projects.renameAction') }}
        </button>
        <button
          type="button"
          data-picker-opt
          @click="close(false); manage('inspect')"
        >
          <Icon name="info" :size="15" />{{ t('projects.inspect') }}
        </button>
        <template v-if="!project.shared && space.id !== project.defaultSpaceId">
          <button
            type="button"
            data-picker-opt
            :data-testid="'delete-space-' + space.id"
            class="text-err"
            @click="close(false); manage('delete')"
          >
            <Icon name="trash" :size="15" />{{ t('projects.deleteSpace') }}
          </button>
        </template>
      </OptionsMenu>
      <button
        v-if="rows.length"
        type="button"
        class="disclose"
        :aria-label="t('projects.toggleWorkspace', { name })"
        :aria-expanded="expanded"
        :data-testid="'space-expand-' + space.id"
        @click="toggle"
      >
        <span v-if="rows.length" class="chat-count">{{ rows.length }}</span>
        <Icon :name="expanded ? 'chevron-down' : 'chevron-right'" :size="13" :interactive="false" />
      </button>
    </div>
    <div v-if="expanded && rows.length" class="space-chats">
      <svg aria-hidden="true" class="fork" viewBox="0 0 12 18" preserveAspectRatio="none">
        <path d="M0 0 C0 9 12 9 12 18" fill="none" stroke="currentColor" stroke-width="1.5" />
      </svg>
      <div
        v-for="row in rows"
        :key="row.id"
        v-hover-ink
        class="chat-row"
        :class="{ selected: route.params.id === row.id }"
      >
        <form v-if="renaming === row.id" class="min-w-0 flex-1" @submit.prevent="commitRename(row)">
          <input
            :ref="(el) => (el as HTMLInputElement | null)?.focus()"
            v-model="title"
            :maxlength="CONVERSATION_TITLE_MAX"
            :aria-label="t('projects.rename')"
            :readonly="saving"
            class="input w-full !py-1 !text-sm"
            @keydown.esc="renaming = ''"
            @blur="commitRename(row)"
          />
          <span v-if="renameError" class="text-xs text-err" role="alert">{{ renameError }}</span>
        </form>
        <template v-else>
          <RouterLink
            class="chat-link"
            :to="'/conversations/' + row.id"
            :title="chatLabel(row)"
            :aria-description="row.agentName || undefined"
            :data-testid="'project-chat-' + row.id"
            @click="emit('navigate')"
            @keydown.f2.prevent="rename(row)"
            @dragstart="startReferenceDrag($event, { kind: 'conversation', target: row.id, title: row.title })"
          >
            <ConversationStatusDot :status="row.status" :busy="row.busy" />
            <SessionAvatarIcon v-if="row.avatar" :avatar="row.avatar" :size="18" class="-mx-px" />
            <Icon v-else name="chat" :size="16" :interactive="false" class="tree-icon" />
            <span class="chat-title truncate">{{ chatTitle(row) }}</span>
            <Icon v-if="isPinned('conversation:' + row.id)" name="pin" :size="12" />
            <span v-if="drafts.has(row.id)" class="shrink-0 text-[11px] text-accent-2">{{ t('projects.draft') }}</span>
          </RouterLink>
          <OptionsMenu
            :test-id="'chat-actions-' + row.id"
            :label="t('projects.more') + ' · ' + row.title"
            v-slot="{ close }"
          >
            <button
              v-if="row.spaceId && !row.workspaceDeleted && project.spaces.some(s => s.id === row.spaceId)"
              data-picker-opt
              :data-testid="'chat-workspace-' + row.id"
              @click="close(false); manager = { kind: 'inspect', projectId: project.id, spaceId: row.spaceId, chatId: row.id }"
            >
              <Icon name="git" :size="15" />{{ t('projects.inspect') }}
            </button>
            <button
              data-picker-opt
              @click="close(false); rename(row)"
            >
              <Icon name="edit" :size="15" />{{ t('nav.pendingRename') }}
            </button>
            <button
              v-if="row.avatar && !row.workspaceDeleted"
              data-picker-opt
              data-testid="chat-customize"
              @click="close(); store.avatarTarget.value = row"
            >
              <SessionAvatarIcon :avatar="row.avatar" :size="16" />{{ t('projects.avatar.edit') }}
            </button>
            <button
              data-picker-opt
              @click="close(); isPinned('conversation:' + row.id) ? unpin('conversation:' + row.id) : pin('conversation:' + row.id)"
            >
              <Icon name="pin" :size="15" />{{
                t(isPinned('conversation:' + row.id) ? 'nav.pendingUnpin' : 'nav.pendingPin')
              }}
            </button>
            <button
              type="button"
              data-picker-opt
              v-if="!project.shared"
              :data-testid="'chat-delete-' + row.id"
              class="chat-delete"
              @click="close(false); store.requestDelete(row)"
            >
              <Icon name="trash" :size="15" />{{ t('pages.conversation.delete.title') }}
            </button>
          </OptionsMenu>
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped>
.workspace-run {
  position: relative;
  min-width: 0;
  --branch: var(--track);
  --toggle-width: 36px;
  --ink: light-dark(#2386ef, #6ab5ff);
}
.space-heading,
.chat-row {
  position: relative;
  display: flex;
  align-items: center;
  min-height: var(--row);
  padding-right: 4px;
  border-radius: 7px;
  font-size: 13px;
  isolation: isolate;
}
.space-heading::after,
.chat-row::after {
  content: '';
  position: absolute;
  inset: 1px 0;
  z-index: -2;
  pointer-events: none;
  border-radius: inherit;
  transition: background 0.15s;
}
.space-heading,
.chat-row {
  --hover-ink-color: rgb(var(--c-txt) / 0.045);
}
.space-heading.focused::after,
.chat-row.selected::after {
  background: var(--sidebar-active-bg);
}
.disclose {
  color: rgb(var(--c-txt3));
}
.tree-icon {
  flex: none;
  color: var(--project-color);
  fill: color-mix(in srgb, currentColor 12%, transparent);
  stroke-width: 1.85;
}
.chat-link .tree-icon {
  color: light-dark(#5582b2, #88b6e4);
  stroke-width: 1.7;
}
.chat-row.selected .tree-icon {
  color: var(--ink);
  fill: color-mix(in srgb, currentColor 20%, transparent);
}
.space-name,
.chat-link {
  display: flex;
  align-items: center;
  flex: 1;
  min-width: 0;
  min-height: var(--row);
  gap: 8px;
  text-align: left;
  border-radius: 7px;
}
.disclose {
  flex: none;
  min-width: var(--toggle-width);
  min-height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 4px;
  padding: 0 5px;
}
.chat-count {
  font-size: 11px;
  font-weight: normal;
  font-variant-numeric: tabular-nums;
  opacity: 0.78;
}
.disclose:hover {
  color: rgb(var(--c-txt));
}

.workspace-run:not(:last-child)::before,
.chat-row::before {
  content: '';
  position: absolute;
  pointer-events: none;
  left: var(--rail);
  top: calc(var(--row) / 2);
  bottom: calc(var(--row) / -2);
  width: 1.5px;
  transform: translateX(-50%);
  background: var(--track);
}
.space-name,
.chat-link,
.chat-row form {
  padding-left: var(--icon-left);
}
.chat-link :deep(.conversation-dot) {
  position: absolute;
  transform: translateX(-50%);
  border-radius: 50%;
  outline: 2px solid rgb(var(--c-surface));
  z-index: 1;
}
.space-chats {
  position: relative;
}
.fork {
  position: absolute;
  left: var(--rail);
  width: 12px;
  bottom: 100%;
  height: calc(var(--row) / 2);
  color: var(--branch);
  pointer-events: none;
  overflow: visible;
}
.chat-row {
  color: rgb(var(--c-txt2));
}
.chat-row.selected {
  color: rgb(var(--c-txt));
}
button.chat-delete[data-picker-opt] {
  color: rgb(var(--c-err));
}
button.chat-delete[data-picker-opt]:is(:hover, :focus-visible) {
  background: rgb(var(--c-err) / 0.09);
}
.chat-title {
  flex: 1;
  min-width: 0;
}
@media (pointer: coarse) {
  .disclose {
    min-height: 38px;
  }
}
@media (hover: hover) and (pointer: fine) {
  :is(.space-heading, .chat-row):not(:hover, :has(:focus-visible, .conversation-picker--open)) :deep(.options) {
    position: absolute;
    right: 4px;
    opacity: 0;
    pointer-events: none;
  }
}
</style>
