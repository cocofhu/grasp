<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import { getFeatures } from '@/plugins/api/features'
import { errorCode, type ErrorBody } from '@/plugins/api/transport/apiErrors'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import AppSwitchRow from '@/components/ui/AppSwitchRow.vue'
import { api } from '@plugins/projects/web/contracts/client'
import type { Project, Space } from '../../api/projectsClient'
import ProjectIcon, { projectColor } from '../../contracts/ProjectIcon.vue'
import { useProjects, spacePath } from '../../contracts/useProjects'
import { useConversations } from '@plugins/conversation/web/contracts/useConversations'
import { conversationErrorText } from '@plugins/conversation/web/contracts/conversationErrors'

const { project, space } = defineProps<{ project: Project; space: Space }>()
const { t, te, locale } = useI18n()
const { save, manager, refresh } = useProjects()
const chats = useConversations()
const route = useRoute()
const router = useRouter()
const deleteTask = ref(false)
const deleteSessions = ref(false)
const busy = ref(false)
const error = ref('')
const cleanup = getFeatures().widgets('projects.removalServices')[0]
const serviceBlocked = ref(false)
// Freeze the preview when opened. A background refresh must never silently
// expand the deletion scope under the user's cursor.
const copies = space.kind === 'default' ? project.spaces.filter(row => row.kind === 'isolated' && row.taskId === space.taskId) : []
const removed = [space, ...copies]
const removalSpaces = removed.map(s => s.id)
const confirmed = computed(() => !!preview.value && !serviceBlocked.value && (!copies.length || deleteTask.value))
const preview = ref<Awaited<ReturnType<typeof api.previewSpaceRemoval>>>()
const affected = computed(
  () => preview.value?.sessions.filter((s) => removed.some((item) => item.id === s.spaceId)) ?? [],
)
async function loadPreview() {
  error.value = ''
  try {
    preview.value = await api.previewSpaceRemoval(space)
  } catch (e) {
    error.value = conversationErrorText(e, t, te, locale.value)
  }
}
onMounted(loadPreview)
function dismiss() {
  if (!busy.value) manager.value = undefined
}
function servicesCleared() {
  serviceBlocked.value = false
  error.value = ''
}
async function remove() {
  if (!confirmed.value || busy.value || space.id === project.defaultSpaceId) return
  busy.value = true
  error.value = ''
  const start = manager.value
  try {
    const result = await api.deleteSpace(space, {
      deleteTask: deleteTask.value,
      closeSessions: true,
      deleteSessions: deleteSessions.value,
      expectedSessionIds: affected.value.map((s) => s.id),
      expectedSpaceIds: removalSpaces,
    })
    if (start !== manager.value) return
    for (const session of affected.value) {
      if (deleteSessions.value) {
        chats.remove(session.id)
        if (route.params.id === session.id) void router.replace('/dashboard')
      } else {
        const row = chats.sessions.value.find((item) => item.id === session.id)
        if (row) chats.upsert({ ...row, status: 'closed', workspaceDeleted: true })
      }
    }
    save(result)
    manager.value = undefined
    void chats.refresh()
  } catch (e) {
    if (start !== manager.value) return
    const body = e as (ErrorBody & { status?: number }) | undefined
    const code = errorCode(body)
    if (body?.status === 409 && (!code || code === 'request_conflict')) {
      const reason = (body.params as { reason?: string })?.reason
      serviceBlocked.value = reason === 'services' && !!cleanup && !project.shared
      const key = 'projects.deleteReason.' + reason
      error.value = reason && te(key) ? t(key) : t('projects.deleteBlocked')
    } else {
      error.value = conversationErrorText(e, t, te, locale.value)
    }
    void refresh()
    void chats.refresh()
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppModal open appearance="action" :width="500" :title="t('projects.deleteSpace')" :close-label="t('common.buttons.close')"
    trap-focus :close-on-esc="!busy" :close-on-backdrop="!busy" @close="dismiss">
    <div class="space-y-[18px] text-[13px] leading-5 text-txt2 [overflow-wrap:anywhere]">
      <p v-if="space.removalPending" class="text-warn">{{ t('projects.resumeRemoval') }}</p>
      <section class="rounded-xl bg-elevated/70 px-3.5 py-3.5">
        <div class="flex gap-3" :class="copies.length ? 'items-start' : 'items-center'">
          <span class="grid size-10 shrink-0 place-items-center rounded-[11px]"
            :style="{ background: 'color-mix(in srgb, ' + projectColor(project.id, project.icon) + ' 11%, transparent)' }">
            <ProjectIcon :project-id="project.id" :draft="project.icon" :size="24" />
          </span>
          <ul data-testid="delete-list" :aria-label="t('projects.deleteList')" class="max-h-28 min-w-0 flex-1 space-y-1 overflow-y-auto">
            <li v-for="(row, i) in removed" :key="row.id" class="flex items-center gap-1.5" :class="{ 'text-[15px] font-semibold text-txt': !i }">
              <Icon v-if="i" name="copy" :size="13" class="shrink-0" :interactive="false" />
              <span class="min-w-0 break-words">{{ spacePath(project, row) }}</span>
              <code v-if="row.kind === 'isolated'" class="shrink-0 text-xs text-txt3" :title="row.id">{{ row.id.slice(0, 8) }}</code>
            </li>
          </ul>
          <span v-if="preview" class="shrink-0 text-xs leading-5 tabular-nums">{{ t('projects.count', { count: affected.length }) }}</span>
        </div>
        <ul v-if="affected.length" class="mt-3 max-h-28 space-y-1.5 overflow-y-auto border-t border-line pt-3">
          <li v-for="row in affected" :key="row.id" class="flex items-start gap-3">
            <span class="grid h-5 w-10 shrink-0 place-items-center text-txt3"><Icon name="chat" :size="15" :interactive="false" /></span>
            <span>{{ row.title || t('pages.conversation.untitled') }}</span>
          </li>
        </ul>
        <div v-else-if="!preview" class="mt-2">
          <AppButton v-if="error" size="sm" @click="loadPreview">{{ t('common.buttons.retry') }}</AppButton>
          <p v-else role="status">{{ t('common.loading.inProgress') }}</p>
        </div>
      </section>
      <div v-if="copies.length || affected.length || space.removalPending"
        class="divide-y divide-line overflow-hidden rounded-xl border border-line" role="group" :aria-label="t('projects.deleteOptions')">
        <AppSwitchRow v-if="copies.length" v-model="deleteTask" test-id="delete-task" :disabled="busy || !preview"
          :label="t('projects.deleteTask')" :description="t('projects.deleteCopiesHint', { count: copies.length })" />
        <AppSwitchRow v-if="affected.length || space.removalPending" v-model="deleteSessions" test-id="delete-sessions" :disabled="busy || !preview"
          :label="t('projects.deleteSessions')" :description="t('projects.readOnly')" destructive :active-description="t('projects.deleteHistoryWarning')" />
      </div>
      <div class="text-pretty text-xs leading-5">
        <p v-if="affected.length">{{ t('projects.closeChats') }}</p>
        <p title=".grasp-spaces/.retained">{{ t('projects.deleteHint') }}</p>
      </div>
      <p v-if="error" role="alert" class="danger rounded-lg bg-err/5 px-3 py-2">{{ error }}</p>
      <component v-if="serviceBlocked && cleanup" :is="cleanup.component" :project-id="project.id"
        :owner="!project.shared" :removal-spaces="removalSpaces" @cleared="servicesCleared" />
    </div>
    <template #footer>
      <AppButton :disabled="busy" @click="dismiss">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton variant="danger" class="action-danger" :disabled="!confirmed" :loading="busy"
        data-testid="confirm-delete-space" @click="remove">{{ t('projects.deleteSpace') }}</AppButton>
    </template>
  </AppModal>
</template>

<style scoped>
.danger { color: light-dark(#bc2929, #ff9292); }
</style>
