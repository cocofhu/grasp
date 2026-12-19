<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@/lib/api/api'
import type { Project, Space } from '@/lib/api/clients/projectsClient'
import { useProjects, spacePath } from '@/lib/conversation/useProjects'
import { useConversations } from '@/lib/conversation/useConversations'
import { conversationErrorText } from '@/lib/conversation/conversationErrors'
import { descendants } from './workspaceTree'

const { project, space } = defineProps<{ project: Project; space: Space }>()
const { t, te, locale } = useI18n()
const { save, manager, refresh } = useProjects()
const chats = useConversations()
const route = useRoute()
const router = useRouter()
const deleteChildren = ref(false)
const deleteSessions = ref(false)
const busy = ref(false)
const error = ref('')
// Freeze the preview when opened. A background refresh must never silently
// expand the deletion scope under the user's cursor.
const nested = descendants(project, space)
const direct = nested.filter((item) => item.parentId === space.id)
const removed = computed(() => (deleteChildren.value ? [space, ...nested] : [space]))
const preview = ref<Awaited<ReturnType<typeof api.previewSpaceRemoval>>>()
const affected = computed(
  () => preview.value?.sessions.filter((s) => removed.value.some((item) => item.id === s.spaceId)) ?? [],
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
async function remove() {
  if (!preview.value || busy.value || space.id === project.defaultSpaceId) return
  busy.value = true
  error.value = ''
  const start = manager.value
  try {
    const result = await api.deleteSpace(space, {
      deleteChildren: deleteChildren.value,
      ...(deleteSessions.value
        ? { deleteSessions: true, expectedSessionIds: affected.value.map((s) => s.id) }
        : { deleteSessions: false }),
      expectedSpaceIds: removed.value.map((s) => s.id),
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
    error.value =
      (e as { status?: number }).status === 409 ? t('projects.deleteBlocked') : conversationErrorText(e, t, te, locale.value)
    void refresh()
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppModal
    open
    :width="536"
    :title="t('projects.deleteSpace')"
    :close-label="t('common.buttons.close')"
    trap-focus
    close-on-esc
    @close="dismiss"
  >
    <div class="space-y-4 text-[13px] text-txt2">
      <p>{{ t('projects.deleteHint') }}</p>
      <p v-if="space.removalPending" class="text-warn">{{ t('projects.resumeRemoval') }}</p>
      <fieldset :disabled="busy" class="space-y-2">
        <label v-if="nested.length" class="flex items-center gap-2">
          <input v-model="deleteChildren" type="checkbox" class="accent-accent" data-testid="delete-children" />
          {{ t('projects.deleteChildren') }}
        </label>
        <label class="flex items-center gap-2">
          <input v-model="deleteSessions" type="checkbox" class="accent-accent" data-testid="delete-sessions" />
          {{ t('projects.deleteSessions') }}
        </label>
      </fieldset>
      <section class="rounded-lg border border-line p-3">
        <strong>{{ t('projects.deleteList') }}</strong>
        <ul data-testid="delete-list" class="mb-2 mt-1 text-err">
          <li v-for="row in removed" :key="row.id" class="break-words">{{ spacePath(project, row) }}</li>
        </ul>
        <p v-if="preview">{{ t('projects.count', { count: affected.length }) }}</p>
        <AppButton v-else-if="error" size="sm" @click="loadPreview">{{ t('common.buttons.retry') }}</AppButton>
        <p v-else>{{ t('common.loading.inProgress') }}</p>
        <ul v-if="affected.length" class="max-h-24 overflow-auto text-xs text-txt3">
          <li v-for="row in affected" :key="row.id">{{ row.title || t('pages.conversation.untitled') }}</li>
        </ul>
        <p v-if="!deleteSessions" class="mt-1 text-xs text-txt3">{{ t('projects.readOnly') }}</p>
      </section>
      <section v-if="direct.length && !deleteChildren">
        <strong>{{ t('projects.promote') }}</strong>
        <ul>
          <li v-for="row in direct" :key="row.id" class="break-words">{{ spacePath(project, row) }}</li>
        </ul>
      </section>
      <p v-if="error" role="alert" class="text-err">{{ error }}</p>
    </div>
    <template #footer>
      <AppButton variant="ghost" :disabled="busy" @click="dismiss">{{ t('common.buttons.cancel') }}</AppButton>
      <AppButton
        variant="danger"
        :disabled="!preview"
        :loading="busy"
        data-testid="confirm-delete-space"
        @click="remove"
        >{{ t('projects.deleteSpace') }}</AppButton
      >
    </template>
  </AppModal>
</template>
