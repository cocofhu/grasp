<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import SessionAvatarIcon from '../../contracts/SessionAvatarIcon.vue'
import ConversationStatusDot from '../../contracts/ConversationStatusDot.vue'
import { draftTab, type SideChats } from '../../lib/conversation/useSideChats'

const props = defineProps<{ chats: SideChats; expanded: boolean; compact: boolean }>()
const emit = defineEmits<{ expand: [] }>()
const { tabs, byId, active, pending, unread, open, close, home, creatable } = props.chats
const { t } = useI18n()
const bar = ref<HTMLElement>()
const items = computed(() => tabs.value.map(id => {
  const row = byId.value.get(id)
  const label = row ? row.title || t('pages.conversation.untitled') : t('pages.conversation.sideChat.draftTitle')
  return { id, row, label }
}))
watch(active, async () => {
  await nextTick()
  bar.value?.querySelector('[aria-pressed="true"]')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
}, { immediate: true })
</script>

<template>
  <nav ref="bar" data-testid="side-chat-tabs" :aria-label="t('pages.conversation.sideChat.title')" class="flex min-w-0 shrink-0 items-center gap-1 border-b border-line p-1.5 text-xs text-txt2">
    <button type="button" class="tab-action" data-testid="side-chat-back" :aria-label="t('pages.conversation.sideChat.backMain')" :title="t('pages.conversation.sideChat.backMain')" @click="home">
      <Icon name="arrow-left" :size="16" />
    </button>
    <div class="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
      <div v-for="{ id, row, label } in items" :key="id" class="flex max-w-[180px] shrink-0 items-center rounded-lg pr-0.5" :class="active === id ? 'bg-elevated text-txt' : 'hover:bg-elevated/60'">
        <button type="button" :aria-pressed="active === id" :data-testid="'side-chat-tab-' + id" :title="label"
          class="flex min-w-0 items-center gap-2 rounded-lg py-2 pl-2.5 pr-1" @click="open(id)">
          <span class="relative inline-flex shrink-0">
            <SessionAvatarIcon v-if="row?.avatar" :avatar="row.avatar" :size="17" />
            <Icon v-else name="chat" :size="14" />
            <span v-if="row" class="tab-status">
              <span v-if="unread.has(id)" role="status" class="size-2 rounded-full bg-accent" :aria-label="t('pages.conversation.sideChat.unread')" />
              <ConversationStatusDot v-else :status="row.status" :busy="row.busy" />
            </span>
          </span>
          <span class="truncate">{{ label }}</span>
        </button>
        <button type="button" class="tab-action !size-6" :disabled="id === draftTab && pending" :aria-label="t('pages.conversation.sideChat.closeTab', { title: label })" :data-testid="'side-chat-close-' + id" @click="close(id)">
          <Icon name="close" :size="12" />
        </button>
      </div>
    </div>
    <button v-if="creatable" type="button" class="tab-action" data-testid="side-chat-add" :aria-label="t('pages.conversation.sideChat.draftTitle')" :title="t('pages.conversation.sideChat.draftTitle')" @click="open()">
      <Icon name="plus" :size="16" />
    </button>
    <button v-if="!compact" type="button" class="tab-action" data-testid="side-chat-expand" :aria-label="t(expanded ? 'pages.conversation.sideChat.restore' : 'pages.conversation.sideChat.expand')" @click="emit('expand')">
      <Icon :name="expanded ? 'drawer-collapse' : 'expand'" :size="16" />
    </button>
  </nav>
</template>

<style scoped>
.tab-status { display: flex; position: absolute; bottom: -2px; right: -3px; border-radius: 50%; box-shadow: 0 0 0 1.5px rgb(var(--c-bg)); transform: scale(.85); }
.tab-action { display: grid; place-items: center; flex: none; width: 30px; height: 30px; border-radius: 7px; }
.tab-action:hover:not(:disabled) { background: rgb(var(--c-txt) / .07); color: rgb(var(--c-txt)); }
</style>
