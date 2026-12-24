<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppModal from '@/components/ui/AppModal.vue'
import AppButton from '@/components/ui/AppButton.vue'
import Icon from '@/components/ui/Icon.vue'
import { api } from '@plugins/sandbox/web/contracts/client'
import type { SandboxView, Conversation } from '@/plugins/api/transport/apiTypes'
import { isConversationComputing, useConversations } from '../../contracts/useConversations'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ (e: 'close'): void; (e: 'freed'): void }>()
const { t } = useI18n()
const store = useConversations()
const { projects } = useProjects()
const inventory = ref<SandboxView[]>()
// A refresh can replace one running guest with another at the same usage.
watch([() => props.open, store.sessions], async ([open], _, onCleanup) => {
  inventory.value = undefined
  if (!open) return
  let current = true
  onCleanup(() => { current = false })
  try {
    const rows = await api.listSandboxes()
    if (current) inventory.value = rows
  } catch {
    // Session bindings still identify shared guests during an inventory outage.
  }
}, { immediate: true })

const holders = computed(() => {
  const groups = new Map<number, { id: number; projectId?: string; name?: string; chats: Conversation[] }>()
  // An idle project can keep its guest even after the last chat closes.
  for (const row of inventory.value ?? []) {
    if (row.status !== 'stopped' && row.status !== 'error') {
      groups.set(row.id, { id: row.id, projectId: row.projectId, name: row.name, chats: [] })
    }
  }
  for (const session of store.sessions.value) {
    const id = session.sandboxId || session.sandbox?.id
    if (!id || session.sandbox?.paused || session.status === 'closed') continue
    let group = groups.get(id)
    if (!group && !inventory.value && (isConversationComputing(session) || session.status === 'error')) {
      group = { id, projectId: session.projectId, name: session.sandbox?.name, chats: [] }
      groups.set(id, group)
    }
    if (group) {
      group.projectId ||= session.projectId
      group.chats.push(session)
    }
  }
  return [...groups.values()].map(group => ({
    ...group,
    project: projects.value.find(p => p.id === group.projectId)?.name,
    titles: group.chats.map(chat => chat.title || t('pages.conversation.untitled')).join(' · '),
  }))
})
const others = computed(() => Math.max(0, store.usedSandboxes.value - holders.value.length))
const slotAvailable = computed(() => store.loaded.value && !store.loading.value && !store.error.value && store.usedSandboxes.value < store.maxSandboxes.value)
</script>

<template>
  <AppModal :open="open" :title="t('pages.conversation.limitTitle')" :width="460" close-on-esc @close="emit('close')">
    <div class="space-y-3 text-[13px] text-txt2" data-testid="conversation-limit-modal">
      <p v-if="slotAvailable">{{ t('pages.conversation.limitFreed') }}</p>
      <p v-else-if="store.usedSandboxes.value > 0">{{ t('pages.conversation.limitUsage', { used: store.usedSandboxes.value, max: store.maxSandboxes.value }) }}</p>
      <p v-else>{{ t('pages.conversation.limitHint', { max: store.maxSandboxes.value }) }}</p>
      <ul v-if="holders.length && !slotAvailable" class="max-h-64 divide-y divide-line/70 overflow-y-auto rounded-lg border border-line">
        <li v-for="guest in holders" :key="guest.id" class="flex items-center gap-3 px-3 py-2.5">
          <Icon name="terminal" :size="16" class="shrink-0 text-txt3" />
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <span class="truncate font-medium text-txt">{{ guest.project || guest.name || t('pages.sandboxes.title') }}</span>
              <span class="text-xs text-txt3">#{{ guest.id }}</span>
              <span class="ml-auto shrink-0 text-xs">{{ t('projects.count', { count: guest.chats.length }) }}</span>
            </div>
            <p v-if="guest.titles" class="mt-0.5 line-clamp-2 break-words text-xs text-txt3" :title="guest.titles">{{ guest.titles }}</p>
          </div>
        </li>
      </ul>
      <p v-if="others && !slotAvailable" class="text-xs text-txt3" data-testid="conversation-limit-others">{{ t('pages.conversation.limitOthers', { count: others }) }}</p>
    </div>
    <template #footer>
      <RouterLink v-if="!slotAvailable" to="/sandboxes" class="mr-auto text-[13px] text-accent-2 hover:underline" @click="emit('close')">
        {{ t('pages.conversation.manageSandboxes') }}
      </RouterLink>
      <AppButton v-if="slotAvailable" variant="primary" data-testid="sandbox-limit-retry" @click="emit('freed')">{{ t('common.buttons.retry') }}</AppButton>
      <AppButton v-else variant="outline" :loading="store.loading.value" data-testid="sandbox-limit-refresh" @click="store.refresh()">{{ t('common.buttons.refresh') }}</AppButton>
      <AppButton variant="ghost" @click="emit('close')">{{ t('common.buttons.close') }}</AppButton>
    </template>
  </AppModal>
</template>
