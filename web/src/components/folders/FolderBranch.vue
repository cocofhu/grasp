<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import SoloStatusDot from '@/components/solo/SoloStatusDot.vue'
import { api } from '@/lib/api/api'
import type { Folder, Space } from '@/lib/api/clients/foldersClient'
import type { SoloSession } from '@/lib/api/apiTypes'
import { spacePath, useFolders } from '@/lib/solo/useFolders'
import { backendLabel } from '@/lib/solo/soloPrefs'
import { SOLO_TITLE_MAX, useSoloSessions } from '@/lib/solo/useSoloSessions'
import { drafts } from '@/lib/solo/sessionDrafts'
import { startReferenceDrag } from '@/lib/solo/referenceDrag'
import { useSidebarPins, orderWithPins } from '@/lib/inbox/sidebarPins'
import OptionsMenu from './OptionsMenu.vue'
import { visibleChildren } from './workspaceTree'
import WorkspaceVisibility from './WorkspaceVisibility.vue'

const { folder, space, activeSpaceId } = defineProps<{ folder: Folder; space: Space; activeSpaceId?: string }>()
const emit = defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const route = useRoute()
const { manager, collapsed } = useFolders()
const store = useSoloSessions()
const { pins, isPinned, pin, unpin } = useSidebarPins()
const root = computed(() => space.id === folder.defaultSpaceId)
const name = computed(() => (root.value ? (folder.personal ? t('folders.personal') : folder.name) : space.name))
const expanded = computed(() => !collapsed.value.has(space.id))
const children = computed(() => visibleChildren(folder, space))
const rows = computed(() =>
  orderWithPins(
    store.active.value.filter((s) => s.folderId === folder.id && s.spaceId === space.id),
    (row) => 'solo:' + row.id,
    pins.value,
  ),
)
const target = computed(() => ({ path: '/solo', query: { new: '1', space: space.id } }))
function chatLabel(row: SoloSession) {
  return [row.title || t('pages.solo.untitled'), backendLabel(row.backend) || row.agentName].filter(Boolean).join(' · ')
}
const renaming = ref('')
const title = ref('')
const renameError = ref('')
const saving = ref(false)
function rename(row: SoloSession) {
  title.value = row.title
  renameError.value = ''
  renaming.value = row.id
}
async function commitRename(row: SoloSession) {
  if (!title.value.trim() || saving.value) return
  saving.value = true
  try {
    store.upsert(await api.renameSoloSession(row.id, title.value.trim()))
    renaming.value = ''
  } catch {
    renameError.value = t('nav.pendingRenameFailed')
  } finally {
    saving.value = false
  }
}
function manage(kind: 'child' | 'inspect' | 'delete') {
  manager.value = { kind, folderId: folder.id, spaceId: space.id }
}
</script>

<template>
  <section class="folder-branch">
    <div class="space-heading" :class="{ current: activeSpaceId === space.id, nested: !root }">
      <button
        type="button"
        class="space-name"
        :aria-expanded="expanded"
        :title="spacePath(folder, space)"
        :data-testid="'space-toggle-' + space.id"
        @click="expanded ? collapsed.add(space.id) : collapsed.delete(space.id)"
      >
        <Icon :name="root ? 'folder' : 'git'" :size="root ? 20 : 16" class="space-icon shrink-0" />
        <span class="truncate">{{ name }}</span>
        <Icon
          v-if="children.length || rows.length"
          :name="expanded ? 'chevron-down' : 'chevron-right'"
          :size="14"
          :interactive="false"
          class="-ml-1 shrink-0 text-txt3"
        />
      </button>
      <RouterLink
        v-if="space.ready"
        class="compose"
        :aria-label="t('folders.newHere', { name })"
        :title="t('folders.chat')"
        :to="target"
        @click="emit('navigate')"
      >
        <Icon name="new-request" :size="16" />
      </RouterLink>
      <button
        v-else
        class="flex shrink-0 gap-1 text-xs text-warn"
        @click="manage(space.removalPending ? 'delete' : 'inspect')"
      >
        <Icon name="alert" :size="15" />{{ t('folders.notReady') }}
      </button>
      <OptionsMenu :test-id="'folder-actions-' + space.id" :label="t('folders.more') + ' · ' + name" v-slot="{ close }">
        <button
          v-if="space.ready"
          type="button"
          data-picker-opt
          @click="close(false); manage('child')"
        >
          <Icon name="git" :size="15" />{{ t('folders.newChild') }}
        </button>
        <button
          type="button"
          data-picker-opt
          @click="close(false); manage('inspect')"
        >
          <Icon name="info" :size="15" />{{ t(root ? 'folders.inspectFolder' : 'folders.inspect') }}
        </button>
        <template v-if="!root">
          <WorkspaceVisibility v-if="!space.removalPending" data-picker-opt :space="space" @done="close(false)" />
          <button
            type="button"
            data-picker-opt
            :data-testid="'delete-space-' + space.id"
            class="text-err"
            @click="close(false); manage('delete')"
          >
            <Icon name="trash" :size="15" />{{ t('folders.deleteSpace') }}
          </button>
        </template>
      </OptionsMenu>
    </div>
    <div v-if="expanded && (children.length || rows.length)" class="tree">
      <div v-for="row in rows" :key="row.id" class="chat-row" :class="{ selected: route.params.id === row.id }">
        <form v-if="renaming === row.id" class="flex-1" @submit.prevent="commitRename(row)">
          <input
            :ref="(el) => (el as HTMLInputElement | null)?.focus()"
            v-model="title"
            :maxlength="SOLO_TITLE_MAX"
            :aria-label="t('folders.rename')"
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
            :to="'/solo/' + row.id"
            :title="chatLabel(row)"
            :data-testid="'folder-chat-' + row.id"
            @click="emit('navigate')"
            @keydown.f2.prevent="rename(row)"
            @dragstart="startReferenceDrag($event, { kind: 'solo', target: row.id, title: row.title })"
          >
            <Icon name="chat" :size="16" class="shrink-0" />
            <span class="truncate">{{ row.title || t('pages.solo.untitled') }}</span>
            <Icon v-if="isPinned('solo:' + row.id)" name="pin" :size="12" />
            <SoloStatusDot v-if="row.busy || row.status !== 'running'" :status="row.status" :busy="row.busy" />
            <span v-else-if="drafts.has(row.id)" class="text-[11px] text-accent-2">{{ t('folders.draft') }}</span>
          </RouterLink>
          <OptionsMenu
            :test-id="'chat-actions-' + row.id"
            :label="t('folders.more') + ' · ' + row.title"
            v-slot="{ close }"
          >
            <button
              data-picker-opt
              @click="close(false); rename(row)"
            >
              <Icon name="edit" :size="15" />{{ t('nav.pendingRename') }}
            </button>
            <button
              data-picker-opt
              @click="close(); isPinned('solo:' + row.id) ? unpin('solo:' + row.id) : pin('solo:' + row.id)"
            >
              <Icon name="pin" :size="15" />{{ t(isPinned('solo:' + row.id) ? 'nav.pendingUnpin' : 'nav.pendingPin') }}
            </button>
          </OptionsMenu>
        </template>
      </div>
      <FolderBranch
        v-for="child in children"
        :key="child.id"
        :folder="folder"
        :space="child"
        :active-space-id="activeSpaceId"
        @navigate="emit('navigate')"
      />
    </div>
  </section>
</template>

<style scoped>
.folder-branch {
  min-width: 0;
  margin-bottom: 2px;
}
.space-heading,
.chat-row {
  display: flex;
  align-items: center;
  border-radius: 10px;
  padding-right: 5px;
  font-size: 13px;
  transition: background 0.15s;
}
.space-heading {
  height: 38px;
  font-size: 14px;
  padding-right: 7px;
  font-weight: 500;
}
.space-heading.nested {
  height: 35px;
  font-size: 13px;
}
.space-icon {
  color: rgb(var(--c-txt2));
}
.space-heading.current .space-icon {
  color: rgb(var(--c-accent-2));
}
.space-heading:hover,
.chat-row:hover {
  background: rgb(var(--c-txt) / 0.043);
}
.space-name,
.chat-link,
.compose {
  display: flex;
  min-width: 0;
  flex: 1;
  height: 100%;
  align-items: center;
  gap: 10px;
  padding: 0 5px 0 10px;
  text-align: left;
}
.compose {
  flex: none;
  justify-content: center;
  width: 27px;
  height: 27px;
  padding: 0;
  border-radius: 7px;
  color: rgb(var(--c-txt2));
}
.compose:hover {
  background: rgb(var(--c-txt) / 0.075);
}
.tree {
  margin: 2px 0 7px 20px;
  padding-left: 7px;
  border-left: 1px solid rgb(var(--c-line) / 0.85);
}
.tree .tree {
  margin-left: 18px;
}
.tree .tree .tree .tree {
  margin-left: 4px;
  padding-left: 0;
}
.chat-row {
  color: rgb(var(--c-txt2));
  min-height: 34px;
  margin-block: 1px;
}
.chat-row:not(.selected) .chat-link [data-icon="chat"] {
  color: rgb(var(--c-txt3));
}
.chat-row.selected {
  background: rgb(var(--c-accent) / 0.095);
  color: rgb(var(--c-accent-2));
}
.chat-link {
  min-height: 34px;
  gap: 8px;
}
@media (pointer: coarse) {
  .space-heading,
  .space-heading.nested,
  .chat-link {
    min-height: 44px;
  }
}
@media (hover: hover) and (pointer: fine) {
  :is(.space-heading, .chat-row):not(:hover, :has(:focus-visible, .solo-picker--open)) :is(.compose, .options) {
    opacity: 0;
    pointer-events: none;
  }
}
</style>
