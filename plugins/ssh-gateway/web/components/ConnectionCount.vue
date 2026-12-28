<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{ count: number }>()
const { t } = useI18n()
</script>

<template>
  <span data-testid="sandbox-info-connections">{{ t('pages.conversation.sandboxInfo.ide.connections', count) }}</span>
</template>
