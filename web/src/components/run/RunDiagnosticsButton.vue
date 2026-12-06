<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import DiagnosticExportDialog from '@/components/sandbox/DiagnosticExportDialog.vue'

defineProps<{ runId: string; compact?: boolean }>()
const { t } = useI18n()
const open = ref(false)
</script>

<template>
  <AppButton
    variant="ghost" size="sm" icon="download" data-testid="run-diagnostics-button"
    :title="t('pages.runDetail.diagnostics.title')" :aria-label="t('pages.runDetail.diagnostics.title')"
    @click="open = true"
  >
    <span v-if="!compact">{{ t('pages.runDetail.diagnostics.title') }}</span>
  </AppButton>
  <DiagnosticExportDialog v-if="open" :open="open" owner="run" :owner-id="runId" @close="open = false" />
</template>
