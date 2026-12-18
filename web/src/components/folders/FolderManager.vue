<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { api } from '@/lib/api/api'
import { newClientMessageId } from '@/lib/chat/clientMessageId'
import { spacePath, useFolders } from '@/lib/solo/useFolders'
import { soloErrorText } from '@/lib/solo/soloErrors'
import SpaceFields from './SpaceFields.vue'
import SpaceRetry from './SpaceRetry.vue'
import RepoReview from './RepoReview.vue'

const { folders, manager, save } = useFolders()
const { t, te, locale } = useI18n()
const router = useRouter()
const folder = computed(() => {
  const target = manager.value
  return target && target.kind !== 'folder' ? folders.value.find((f) => f.id === target.folderId) : undefined
})
const space = computed(() => {
  const target = manager.value
  return target && target.kind !== 'folder' ? folder.value?.spaces.find((s) => s.id === target.spaceId) : undefined
})
const inspect = computed(() => manager.value?.kind === 'inspect')
const title = computed(() =>
  inspect.value
    ? space.value?.name || t('folders.inspect')
    : t(folder.value ? 'folders.newChild' : 'folders.newFolder'),
)
const fields = ref<InstanceType<typeof SpaceFields>>()
const busy = ref(false)
const error = ref('')
let attempt: { key: string; id: string } | undefined
function dismiss() {
  if (!busy.value) manager.value = undefined
}
async function create() {
  if (busy.value || !fields.value?.valid || !manager.value) return
  const start = manager.value
  const input = fields.value.input
  const key = JSON.stringify(input)
  if (attempt?.key !== key) attempt = { key, id: newClientMessageId() }
  const requestId = attempt.id
  busy.value = true
  error.value = ''
  try {
    if (start.kind === 'folder') {
      const row = await api.createFolder({ name: input.name, repos: input.repos, requestId })
      if (start !== manager.value) return
      save(row)
      manager.value = undefined
      void router.push('/dashboard')
    } else {
      const row = await api.createSpace(start.folderId, { ...input, requestId })
      if (start !== manager.value) return
      save(row)
      manager.value = { kind: 'inspect', spaceId: row.id, folderId: row.folderId }
    }
  } catch (e) {
    error.value = soloErrorText(e, t, te, locale.value)
  } finally {
    busy.value = false
  }
}
function startChat() {
  if (!space.value?.ready) return
  void router.push({ path: '/solo', query: { new: '1', space: space.value.id } })
  dismiss()
}
</script>

<template>
  <AppModal
    v-if="manager"
    open
    :width="inspect ? 680 : 546"
    :title="title"
    :close-label="t('common.buttons.close')"
    trap-focus
    close-on-esc
    @close="dismiss"
  >
    <div class="space-y-4">
      <p v-if="folder && space" class="break-words text-xs text-txt3">
        {{ t(inspect ? 'folders.location' : 'folders.parent') }} · {{ spacePath(folder, space) }}
      </p>
      <template v-if="inspect && space && folder">
        <SpaceRetry v-if="!space.ready" :space="space" @busy="busy = $event" />
        <p v-else-if="!space.repos.length" class="text-sm text-txt2">{{ t('folders.noRepo') }}</p>
        <template v-else>
          <p v-if="space.id !== folder.defaultSpaceId" class="text-xs text-txt3">{{ t('folders.reviewNeeded') }}</p>
          <RepoReview v-for="repo in space.repos" :key="repo.projectId" :folder="folder" :space="space" :repo="repo" />
        </template>
      </template>
      <SpaceFields
        v-else
        ref="fields"
        :parent="space"
        :project-id="manager.kind === 'folder' ? manager.projectId : undefined"
      />
      <p v-if="error" role="alert" class="text-sm text-err">{{ error }}</p>
    </div>
    <template #footer>
      <AppButton variant="ghost" :disabled="busy" @click="dismiss">{{
        t(inspect ? 'common.buttons.close' : 'common.buttons.cancel')
      }}</AppButton>
      <AppButton v-if="inspect" variant="primary" :disabled="!space?.ready || busy" @click="startChat">{{
        t('folders.chat')
      }}</AppButton>
      <AppButton
        v-else
        variant="primary"
        :disabled="!fields?.valid"
        :loading="busy"
        data-testid="workspace-create"
        @click="create"
        >{{ t('folders.create') }}</AppButton
      >
    </template>
  </AppModal>
</template>
