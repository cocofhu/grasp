<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import { useSSHGateway } from '../composables/useSSHGateway'

const props = defineProps<{ keyCount: number }>()
const { t } = useI18n()
const { info, load } = useSSHGateway()
watch(() => props.keyCount, () => { void load(true) }, { immediate: true })

const notice = computed(() => {
  if (!info.value) return ''
  if (!info.value.enabled) return t('pages.sshKeys.gatewayOff')
  if (!info.value.allowed) return t('pages.sshKeys.adminsOnly')
  return ''
})
</script>

<template>
  <p v-if="notice" class="mb-4 flex items-start gap-2 rounded-lg border border-warn/30 bg-warn/10 px-3 py-2 text-[12.5px] text-warn" role="status" data-testid="ssh-keys-gateway-notice">
    <Icon name="alert" :size="14" class="mt-0.5 shrink-0" />{{ notice }}
  </p>
  <p v-else-if="info?.enabled" class="mb-4 text-[12.5px] text-txt2">{{ t('pages.sshKeys.howTo') }}</p>
</template>
