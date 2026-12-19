<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import ProjectIcon from '@/components/projects/ProjectIcon.vue'
import Icon from '@/components/ui/Icon.vue'
import VendorMark from '@/components/agent/VendorMark.vue'
import { modelVendor } from '@/lib/agent/cliModelView'
import { serverNow } from '@/lib/api/httpCore'
import SoloStatusDot from '@/components/solo/SoloStatusDot.vue'
import { api } from '@/lib/api/api'
import type { Project, Space } from '@/lib/api/clients/projectsClient'
import type { SoloSession } from '@/lib/api/apiTypes'
import { spacePath, useProjects } from '@/lib/solo/useProjects'
import { backendLabel } from '@/lib/solo/soloPrefs'
import { SOLO_TITLE_MAX, useSoloSessions } from '@/lib/solo/useSoloSessions'
import { drafts } from '@/lib/solo/sessionDrafts'
import { startReferenceDrag } from '@/lib/solo/referenceDrag'
import { useSidebarPins, orderWithPins } from '@/lib/inbox/sidebarPins'
import OptionsMenu from './OptionsMenu.vue'
import { visibleChildren } from './workspaceTree'
import WorkspaceVisibility from './WorkspaceVisibility.vue'

const { project, space, activeSpaceId } = defineProps<{ project: Project; space: Space; activeSpaceId?: string }>()
const emit = defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const route = useRoute()
const { manager, collapsed } = useProjects()
const store = useSoloSessions()
const { pins, isPinned, pin, unpin } = useSidebarPins()
const root = computed(() => space.id === project.defaultSpaceId)
const name = computed(() => (root.value ? (project.personal ? t('projects.personal') : project.name) : space.name))
const expanded = computed(() => !collapsed.value.has(space.id))
const children = computed(() => visibleChildren(project, space))
const rows = computed(() =>
  orderWithPins(
    store.active.value.filter((s) => s.projectId === project.id && s.spaceId === space.id),
    (row) => 'solo:' + row.id,
    pins.value,
  ),
)
const target = computed(() => ({ path: '/solo', query: { new: '1', space: space.id } }))
const branches = computed(() => [...new Set(space.repos.map((repo) => repo.branch).filter(Boolean))].join(' · '))
const branchDetails = computed(() => space.repos.map((repo) => repo.name + ' · ' + repo.branch).join('\n'))
function modelName(row: SoloSession) {
  const chosen = row.currentModelSet ? row.currentModelId : row.initialModelId
  return chosen || row.model || ''
}
function modelLabel(row: SoloSession) {
  const id = modelName(row)
  const name = id.split('/').pop() || id
  const vendor = modelVendor(id)
  // A long provider prefix repeats the logo. Keep the full ID in the link title.
  return name.length > 11 && vendor && name.toLowerCase().startsWith(vendor + '-')
    ? name.slice(vendor.length + 1)
    : name
}
function recentTime(row: SoloSession) {
  const elapsed = serverNow() - Date.parse(row.lastActiveAt || row.updatedAt || row.createdAt)
  if (!Number.isFinite(elapsed)) return ''
  if (elapsed < 60000) return t('projects.now')
  if (elapsed < 3600000) return t('projects.minutes', { n: Math.floor(elapsed / 60000) })
  if (elapsed < 86400000) return t('projects.hours', { n: Math.floor(elapsed / 3600000) })
  return t('projects.days', { n: Math.floor(elapsed / 86400000) })
}
function chatLabel(row: SoloSession) {
  return [row.title || t('pages.solo.untitled'), backendLabel(row.backend) || row.agentName, modelName(row)].filter(Boolean).join(' · ')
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
  manager.value = { kind, projectId: project.id, spaceId: space.id }
}
</script>

<template>
  <section class="project-branch">
    <div class="space-heading" :class="{ current: activeSpaceId === space.id, nested: !root }">
      <button
        type="button"
        class="space-name"
        :aria-expanded="expanded"
        :title="spacePath(project, space)"
        :data-testid="'space-toggle-' + space.id"
        @click="expanded ? collapsed.add(space.id) : collapsed.delete(space.id)"
      >
        <ProjectIcon v-if="root" :personal="project.personal" />
        <Icon v-else name="git" :size="15" class="space-icon shrink-0" />
        <span class="truncate">{{ name }}</span>
        <Icon
          v-if="children.length || rows.length || branches"
          :name="expanded ? 'chevron-down' : 'chevron-right'"
          :size="14"
          :interactive="false"
          class="-ml-1 shrink-0 text-txt3"
        />
      </button>
      <RouterLink
        v-if="space.ready"
        class="compose"
        :aria-label="t('projects.newHere', { name })"
        :title="t('projects.chat')"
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
        <Icon name="alert" :size="15" />{{ t('projects.notReady') }}
      </button>
      <OptionsMenu :test-id="'project-actions-' + space.id" :label="t('projects.more') + ' · ' + name" v-slot="{ close }">
        <button
          v-if="space.ready"
          type="button"
          data-picker-opt
          @click="close(false); manage('child')"
        >
          <Icon name="git" :size="15" />{{ t('projects.newChild') }}
        </button>
        <button
          type="button"
          data-picker-opt
          @click="close(false); manage('inspect')"
        >
          <Icon name="info" :size="15" />{{ t(root ? 'projects.inspectProject' : 'projects.inspect') }}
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
            <Icon name="trash" :size="15" />{{ t('projects.deleteSpace') }}
          </button>
        </template>
      </OptionsMenu>
    </div>
    <div v-if="expanded && (children.length || rows.length || branches)" class="tree">
      <div v-if="branches || rows.length" class="space-chats" :class="{ current: activeSpaceId === space.id }">
        <div v-if="branches" class="branch-line" :title="branchDetails" :data-testid="'space-branches-' + space.id">
          <Icon name="git" :size="14" class="shrink-0" />
          <span class="truncate">{{ branches }}</span>
          <span v-if="root" class="primary-label">{{ t('projects.primary') }}</span>
        </div>
        <div v-for="row in rows" :key="row.id" class="chat-row" :class="{ selected: route.params.id === row.id }">
          <form v-if="renaming === row.id" class="flex-1" @submit.prevent="commitRename(row)">
            <input
              :ref="(el) => (el as HTMLInputElement | null)?.focus()"
              v-model="title"
              :maxlength="SOLO_TITLE_MAX"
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
              :to="'/solo/' + row.id"
              :title="chatLabel(row)"
              :data-testid="'project-chat-' + row.id"
              @click="emit('navigate')"
              @keydown.f2.prevent="rename(row)"
              @dragstart="startReferenceDrag($event, { kind: 'solo', target: row.id, title: row.title })"
            >
              <SoloStatusDot :status="row.status" :busy="row.busy" />
              <VendorMark v-if="modelVendor(modelName(row))" :vendor="modelVendor(modelName(row))" :size="18" flat />
              <Icon v-else name="chat" :size="15" class="shrink-0" />
              <span class="chat-title truncate">{{ row.title || t('pages.solo.untitled') }}</span>
              <Icon v-if="isPinned('solo:' + row.id)" name="pin" :size="12" />
              <span v-if="drafts.has(row.id)" class="shrink-0 text-[11px] text-accent-2">{{ t('projects.draft') }}</span>
              <span v-else-if="modelName(row)" class="chat-model truncate">{{ modelLabel(row) }}</span>
              <time :datetime="row.lastActiveAt || row.updatedAt || row.createdAt">{{ recentTime(row) }}</time>
            </RouterLink>
            <OptionsMenu
              :test-id="'chat-actions-' + row.id"
              :label="t('projects.more') + ' · ' + row.title"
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
      </div>
      <ProjectBranch
        v-for="child in children"
        :key="child.id"
        :project="project"
        :space="child"
        :active-space-id="activeSpaceId"
        @navigate="emit('navigate')"
      />
    </div>
  </section>
</template>

<style scoped>
.project-branch {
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
  font-weight: 600;
}
.space-heading.nested {
  height: 35px;
  font-size: 13px;
}
.nested .space-icon { color: rgb(var(--c-txt2)); }
.nested.current .space-icon { color: rgb(var(--c-accent-2)); }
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
  margin: 0 0 7px 12px;
}
.tree .tree { margin-left: 9px; }
.tree .tree .tree .tree { margin-left: 3px; }
.space-chats {
  padding: 3px;
  border-radius: 12px;
  border: 1px solid transparent;
}
.space-chats.current {
  background: rgb(var(--c-txt) / .035);
  border-color: rgb(var(--c-txt) / .09);
}
.branch-line {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 3px 9px 5px;
  font-size: 12px;
  color: rgb(var(--c-txt2));
}
.primary-label {
  flex: none;
  padding: 1px 6px;
  border-radius: 5px;
  font-size: 10.5px;
  font-weight: 550;
  background: rgb(var(--c-txt) / .065);
}
.chat-row {
  position: relative;
  padding: 0 2px 0 0;
  color: rgb(var(--c-txt2));
  border-radius: 8px;
  margin-block: 1px;
}
.chat-row.selected {
  background: rgb(var(--c-accent) / .095);
  color: rgb(var(--c-accent-2));
}
.chat-link {
  min-height: 32px;
  gap: 6px;
  padding-inline: 9px 5px;
  font-size: 12.5px;
}
.chat-title { flex: 1; }
.chat-model,
.chat-link time {
  color: rgb(var(--c-txt2) / .8);
  font-size: 10.5px;
  font-variant-numeric: tabular-nums;
}
.chat-model {
  max-width: 30%;
  font-weight: 550;
}
.chat-link time {
  flex: none;
  min-width: 24px;
  text-align: right;
}
@media (pointer: coarse) {
  .space-heading,
  .space-heading.nested,
  .chat-link {
    min-height: 44px;
  }
}
@media (hover: none), (pointer: coarse) {
  .chat-model { display: none; }
}
@media (hover: hover) and (pointer: fine) {
  .chat-row :deep(.options) {
    position: absolute;
    right: 2px;
  }
  .chat-row:is(:hover, :has(:focus-visible, .solo-picker--open)) time {
    visibility: hidden;
  }
  :is(.space-heading, .chat-row):not(:hover, :has(:focus-visible, .solo-picker--open)) :is(.compose, .options) {
    opacity: 0;
    pointer-events: none;
  }
}
</style>
