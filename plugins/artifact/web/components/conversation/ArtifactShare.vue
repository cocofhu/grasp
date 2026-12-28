<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppModal from '@/components/ui/AppModal.vue'
import type { Artifact } from '@/plugins/api/shared/types'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { workspaceChats } from '@plugins/conversation/web/contracts/sideChatTree'
import { codedErrorMessage } from '@/plugins/api/transport/apiErrors'
import { api } from '../../lib/api/api'

const props = defineProps<{ file: Artifact; revision: number; sessions: Conversation[] }>()
const { t } = useI18n()
const open = ref(false)
const busy = ref(false)
const error = ref('')
const shared = ref<string[]>([])
const owner = computed(() => props.sessions.find(s => s.id === props.file.sessionId))
const targets = computed(() => {
  const source = owner.value
  if (!source) return []
  const peers = props.sessions.filter(row => !row.workspaceDeleted && row.projectId === source.projectId && row.userId === source.userId)
  return workspaceChats(peers)
    .filter(group => group.main.id !== source.id && !group.sides.some(side => side.id === source.id))
    .map(group => group.main)
})

async function load() {
  if (busy.value) return
  open.value = true
  busy.value = true
  error.value = ''
  try {
    shared.value = await api.artifactShares(props.file.sessionId!, props.file.id, props.revision)
  } catch (e) {
    error.value = codedErrorMessage(e)
  } finally {
    busy.value = false
  }
}

async function change(target: string) {
  if (busy.value) return
  busy.value = true
  const grant = !shared.value.includes(target)
  try {
    await api.setArtifactShare(props.file.sessionId!, props.file.id, props.revision, target, grant)
    shared.value = grant ? [...shared.value, target] : shared.value.filter(id => id !== target)
  } catch (e) {
    error.value = codedErrorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AppButton v-if="owner?.projectId && !owner.workspaceDeleted" size="sm" variant="subtle" data-testid="artifact-share" :disabled="busy" @click="load">
    {{ t('pages.artifactShare.share') }}
  </AppButton>
  <AppModal :open="open" :title="t('pages.artifactShare.title')" :width="460" trap-focus close-on-esc @close="open = false">
    <div class="space-y-3 text-sm">
      <div class="flex items-center gap-2 font-medium">
        <span class="min-w-0 truncate" :title="file.name">{{ file.name }}</span>
        <span class="shrink-0 rounded bg-elevated px-2 py-1 text-xs">v{{ revision }}</span>
      </div>
      <p class="text-xs leading-relaxed text-txt2">{{ t('pages.artifactShare.hint') }}</p>
      <div v-if="error" role="alert" class="text-err">
        {{ error }}
        <AppButton size="sm" @click="load">{{ t('pages.artifactShare.retry') }}</AppButton>
      </div>
      <p v-else-if="busy && !shared.length" role="status">{{ t('pages.artifactShare.loading') }}</p>
      <p v-else-if="!targets.length">{{ t('pages.artifactShare.empty') }}</p>
      <ul v-else class="divide-y divide-line" :aria-busy="busy">
        <li v-for="target in targets" :key="target.id" class="flex items-center gap-3 py-3" :data-target="target.id">
          <div class="min-w-0 flex-1">
            <p class="break-words">{{ target.title || target.agentName }}</p>
            <p class="break-all font-mono text-xs text-txt3">{{ target.id }}</p>
          </div>
          <span v-if="shared.includes(target.id)" class="text-xs text-txt2">{{ t('pages.artifactShare.shared') }}</span>
          <AppButton :disabled="busy" :variant="shared.includes(target.id) ? 'outline' : 'primary'" @click="change(target.id)">
            {{ shared.includes(target.id) ? t('pages.artifactShare.revoke') : t('pages.artifactShare.share') }}
          </AppButton>
        </li>
      </ul>
    </div>
  </AppModal>
</template>
