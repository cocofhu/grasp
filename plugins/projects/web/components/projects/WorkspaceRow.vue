<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { copyToClipboard } from '@/plugins/api/shared/copyToClipboard'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import SessionAvatarIcon from '@plugins/conversation/web/contracts/SessionAvatarIcon.vue'
import { api as sandboxApi } from '@plugins/sandbox/web/contracts/client'
import { sandboxManagementAllowed, sandboxRuntimeKind, sandboxTarget } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import type { Project, Space } from '../../api/projectsClient'
import OptionsMenu from '../../contracts/OptionsMenu.vue'
import { useProjects } from '../../contracts/useProjects'
import SpaceRetry from './SpaceRetry.vue'
import WorkspaceStatus from './WorkspaceStatus.vue'

const { project, space, chat, disabled } = defineProps<{
  project: Project; space: Space; chat?: Conversation; disabled: boolean
}>()
defineEmits<{ navigate: [] }>()
const { manager } = useProjects()
const { user } = useAuth()
const { t } = useI18n()
const baseline = computed(() => space.id === project.defaultSpaceId)
const title = computed(() => chat ? chat.title || t('pages.conversation.untitled') : space.name)
const incomplete = computed(() => !space.ready || space.repos.some(repo => !repo.ready))
const retry = ref<InstanceType<typeof SpaceRetry>>()
defineExpose({ busy: computed(() => !!retry.value?.busy) })

const directory = computed(() => {
  if (!chat?.workDir || chat.status !== 'running' || space.removalPending) return
  const sb = sandboxTarget(chat, !sandboxManagementAllowed(chat, user.value?.username))
  if (!sb?.hasCodeServer || sb.paused || sandboxRuntimeKind(sb.status, sb.containerStatus) !== 'running') return
  return sandboxApi.sandboxIdeUrl(sb.id, chat.workDir)
})
const path = computed(() => '.grasp-spaces/' + space.id)
const copied = ref<boolean>()
let timer: number | undefined
onUnmounted(() => window.clearTimeout(timer))
async function copy() {
  copied.value = await copyToClipboard(path.value)
  window.clearTimeout(timer)
  if (copied.value) timer = window.setTimeout(() => { copied.value = undefined }, 2000)
}
</script>

<template>
  <section class="workspace-row" :data-testid="'workspace-row-' + space.id">
    <div v-if="!baseline" class="identity">
      <RouterLink v-if="chat" :to="'/conversations/' + chat.id" class="name"
        :data-testid="'open-workspace-' + space.id" :title="title" @click="$emit('navigate')">
        <SessionAvatarIcon v-if="chat.avatar" :avatar="chat.avatar" :size="28" />
        <span v-else class="mark"><Icon name="chat" :size="16" /></span>
        <span class="truncate">{{ title }}</span>
      </RouterLink>
      <div v-else class="name">
        <span class="mark"><Icon name="folder" :size="16" /></span>
        <span class="truncate" :title="title">{{ title }}</span>
      </div>
      <span v-if="copied" role="status" class="copied"><Icon name="check" :size="14" />{{ t('projects.pathCopied') }}</span>
      <a v-if="directory" :href="directory" target="_blank" rel="noopener" class="folder"
        :aria-label="t('projects.openDirectory') + ' · ' + title" :title="t('projects.openDirectory')">
        <Icon name="folder" :size="17" />
      </a>
      <OptionsMenu v-slot="{ close }" :test-id="'workspace-actions-' + space.id" :label="t('projects.more') + ' · ' + title">
        <button type="button" data-picker-opt data-testid="copy-workspace-path" @click="close(); copy()">
          <Icon name="copy" :size="15" />{{ t('projects.copyWorkspacePath') }}
        </button>
        <button v-if="!project.shared && space.kind === 'isolated'" type="button" data-picker-opt class="text-err"
          :disabled="disabled" :data-testid="'delete-space-' + space.id"
          @click="close(false); manager = { kind: 'delete', projectId: project.id, spaceId: space.id }">
          <Icon name="trash" :size="15" />{{ t('projects.deleteSpace') }}
        </button>
      </OptionsMenu>
    </div>
    <div v-if="copied === false" class="notice" role="alert">
      <p class="text-warn">{{ t('projects.pathCopyFailed') }}</p>
      <code class="break-all select-all">{{ path }}</code>
    </div>
    <p v-if="space.removalPending" class="notice text-warn">{{ t('projects.resumeRemoval') }}</p>
    <template v-else>
      <template v-if="baseline">
        <p v-if="space.ready && !space.repos.length" class="notice text-txt2">{{ t('projects.noRepo') }}</p>
        <div v-for="repo in space.repos.filter(r => r.ready)" :key="repo.repositoryId" class="identity">
          <span class="mark"><Icon name="git" :size="16" /></span>
          <strong class="min-w-0 truncate" :title="repo.name">{{ repo.name }}</strong>
          <span class="branch"><Icon name="branch" :size="14" />{{ t('projects.sourceBranch') }}
            <code class="truncate" :title="repo.branch">{{ repo.branch }}</code>
          </span>
        </div>
      </template>
      <div v-if="incomplete" class="notice">
        <p v-if="project.shared" class="text-warn">{{ t('projects.notReady') }}</p>
        <SpaceRetry v-else ref="retry" :baseline="baseline" :space="space" />
      </div>
      <template v-if="!project.shared">
        <WorkspaceStatus v-for="repo in space.repos.filter(r => r.ready)" :key="repo.repositoryId"
          :repo="repo" :space="space" />
      </template>
    </template>
  </section>
</template>

<style scoped>
.identity, .name, .branch, .copied { display: flex; align-items: center; }
.identity { padding: 0 6px 0 8px; gap: 8px; min-height: 55px; border-radius: 11px; font-size: 14px; }
.identity:hover, .identity:focus-within { background: rgb(var(--c-txt) / .04); }
.name { min-width: 0; gap: 13px; flex: 1; min-height: 54px; font-weight: 500; border-radius: 8px; }
.mark, .folder { display: grid; place-items: center; flex: none; width: 30px; height: 30px; border-radius: 8px; }
.mark { background: rgb(var(--c-accent-dim)); color: rgb(var(--c-accent-2)); }
.folder { color: rgb(var(--c-txt2)); }
.folder:hover { background: rgb(var(--c-txt) / .07); }
.copied { gap: 4px; font-size: 12px; color: light-dark(#087b58,#6cdfbc); flex: none; }
.branch { min-width: 0; gap: 6px; margin-left: auto; color: rgb(var(--c-txt2)); font-size: 12px; white-space: nowrap; }
.notice { font-size: 13px; margin: 4px 8px 12px; }
@media (max-width: 520px) {
  .name { gap: 10px; }
  .identity { gap: 4px; }
  .identity :deep(.conversation-picker__trigger), .folder { height: 36px; width: 36px; }
}
</style>
