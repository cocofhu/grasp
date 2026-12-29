<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { sandboxConnectionAllowed, type SandboxConnectionState } from '@plugins/sandbox/web/contracts/sandboxDisplayState'
import { useSSHGateway } from '../composables/useSSHGateway'
import SandboxIdeMenu from './SandboxIdeMenu.vue'

const props = defineProps<{ sandboxId: number; workDir?: string; state: SandboxConnectionState }>()
defineEmits<{ launch: []; dismiss: [] }>()
const { t } = useI18n()
const { info, load } = useSSHGateway()
onMounted(() => { void load(true) })

const blocked = computed(() => !sandboxConnectionAllowed(props.state))
</script>

<template>
  <template v-if="info?.enabled">
    <div class="min-w-0" data-testid="sandbox-info-ide">
      <p v-if="!info.allowed" class="connection-note">{{ t('pages.conversation.sandboxInfo.ide.adminsOnly') }}</p>
      <div v-else-if="!info.hasKey" class="connection-note flex flex-wrap items-center gap-x-2" data-testid="sandbox-info-no-key">
        <span>{{ t('pages.conversation.sandboxInfo.ide.noKey') }}</span>
        <RouterLink to="/settings/ssh-keys" class="text-xs text-accent-2 hover:underline" @click="$emit('dismiss')">{{ t('pages.conversation.sandboxInfo.ide.addKey') }}</RouterLink>
      </div>
      <!-- Remove any teleported picker or SSH command dialog as soon as access changes. -->
      <SandboxIdeMenu v-else :key="blocked ? 'blocked' : sandboxId" :work-dir="workDir" :sandbox-id="sandboxId" :info="info" :blocked="blocked" @launch="$emit('launch')" />
    </div>
    <p v-if="info.allowed && info.hasKey && (state === 'paused' || state === 'waking')" class="connection-note order-last basis-full">
      {{ t('pages.conversation.sandboxInfo.ide.pausedHint') }}
    </p>
  </template>
</template>

<style scoped>
.connection-note {
  font-size: 11.5px; line-height: 1.5;
  color: color-mix(in srgb, rgb(var(--c-txt3)), rgb(var(--c-txt2)) 45%);
}
</style>
