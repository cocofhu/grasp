<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import type { SandboxDisplayKind } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import { useSSHGateway } from '../composables/useSSHGateway'
import SandboxIdeMenu from './SandboxIdeMenu.vue'

const props = defineProps<{ sandboxId: number; workDir?: string; state: SandboxDisplayKind }>()
defineEmits<{ launch: []; dismiss: [] }>()
const { t } = useI18n()
const { info, load } = useSSHGateway()
onMounted(() => { void load(true) })

const blocked = computed(() => {
  switch (props.state) {
    case 'preparing':
    case 'closing':
    case 'closed':
    case 'error':
      return t(`pages.conversation.sandboxInfo.ide.unavailable.${props.state}`)
    default:
      return ''
  }
})
</script>

<template>
  <template v-if="info?.enabled">
    <div class="min-w-0" data-testid="sandbox-info-ide">
      <p v-if="!info.allowed" class="connection-note">{{ t('pages.conversation.sandboxInfo.ide.adminsOnly') }}</p>
      <div v-else-if="!info.hasKey" class="connection-note flex flex-wrap items-center gap-x-2" data-testid="sandbox-info-no-key">
        <span>{{ t('pages.conversation.sandboxInfo.ide.noKey') }}</span>
        <RouterLink to="/settings/ssh-keys" class="text-xs text-accent-2 hover:underline" @click="$emit('dismiss')">{{ t('pages.conversation.sandboxInfo.ide.addKey') }}</RouterLink>
      </div>
      <SandboxIdeMenu v-else :work-dir="workDir" :sandbox-id="sandboxId" :info="info" :blocked="blocked" @launch="$emit('launch')" />
    </div>
    <template v-if="info.allowed && info.hasKey">
      <p v-if="blocked" class="connection-note order-last basis-full" data-testid="sandbox-info-ide-blocked">{{ blocked }}</p>
      <p v-else-if="state === 'paused' || state === 'waking'" class="connection-note order-last basis-full">{{ t('pages.conversation.sandboxInfo.ide.pausedHint') }}</p>
    </template>
  </template>
</template>

<style scoped>
.connection-note {
  font-size: 11.5px; line-height: 1.5;
  color: color-mix(in srgb, rgb(var(--c-txt3)), rgb(var(--c-txt2)) 45%);
}
</style>
