<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { useAuth } from '@/lib/composables/useAuth'
import { useFolders } from '@/lib/solo/useFolders'
import { useSoloSessions } from '@/lib/solo/useSoloSessions'
import FolderBranch from './FolderBranch.vue'

defineEmits<{ navigate: [] }>()
const { t } = useI18n()
const { user } = useAuth()
const route = useRoute()
const { refresh, folders, error, manager, home, reveal } = useFolders()
const sessions = useSoloSessions()
const roots = computed(() =>
  folders.value.flatMap((folder) => {
    const root = folder.spaces.find((s) => s.id === folder.defaultSpaceId)
    return root ? [{ folder, root }] : []
  }),
)
const chatSpace = computed(
  () => route.params.id && sessions.sessions.value.find((s) => s.id === route.params.id)?.spaceId,
)
watch(
  [chatSpace, () => roots.value.length],
  ([id]) => {
    if (id) reveal(String(id))
  },
  { immediate: true },
)
function refreshAll() {
  if (!user.value || document.hidden) return
  void refresh()
  void sessions.refresh()
}
let timer: number | undefined
watch(() => user.value?.username, refreshAll)
onMounted(() => {
  refreshAll()
  timer = window.setInterval(refreshAll, 15000)
  document.addEventListener('visibilitychange', refreshAll)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', refreshAll)
})
</script>

<template>
  <div>
    <header class="folder-heading">
      <h2 class="text-xs font-semibold text-txt3">{{ t('folders.title') }}</h2>
      <button
        class="new-folder"
        data-testid="new-folder-action"
        :aria-label="t('folders.newFolder')"
        @click="manager = { kind: 'folder' }"
      >
        <Icon name="plus" :size="14" />{{ t('folders.new') }}
      </button>
    </header>
    <button v-if="error || sessions.error.value" class="my-1 px-3 text-xs text-err" @click="refreshAll">
      {{ error || sessions.error.value }} · {{ t('common.buttons.retry') }}
    </button>
    <FolderBranch
      v-for="{ folder, root } in roots"
      :key="root.id"
      :folder="folder"
      :space="root"
      :active-space-id="chatSpace || (route.path === '/dashboard' ? home?.defaultSpaceId : undefined)"
      @navigate="$emit('navigate')"
    />
  </div>
</template>

<style scoped>
.folder-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 22px 8px 9px 12px;
}
.new-folder {
  display: flex;
  align-items: center;
  height: 26px;
  padding: 0 9px 0 7px;
  gap: 3px;
  font-size: 12px;
  font-weight: 500;
  border-radius: 8px;
  color: rgb(var(--c-txt));
  border: 1px solid rgb(var(--c-txt) / 0.09);
  background: rgb(var(--c-surface));
  box-shadow: 0 1px 2px rgb(21 23 44 / 0.045);
}
.new-folder:hover {
  color: rgb(var(--c-accent-2));
  border-color: rgb(var(--c-accent) / 0.35);
}
</style>
