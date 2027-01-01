<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'

defineProps<{ testId: string; label?: string }>()
const { t } = useI18n()
</script>

<template>
  <ConversationPickerShell
    class="options"
    :label="label || t('projects.more')"
    :test-id="testId"
    :panel-width="215"
    content-role="group"
    compact
    flat
  >
    <template #trigger><Icon name="more-horizontal" :size="18" /></template>
    <template #label="{ label: text }"
      ><span class="sr-only">{{ text }}</span></template
    >
    <template #default="{ close }"><slot :close="close" /></template>
  </ConversationPickerShell>
</template>

<style scoped>
.options {
  flex: none;
}
.options :deep(.conversation-picker__chev) {
  display: none;
}
.options :deep(.conversation-picker__trigger) {
  height: 29px;
  width: 29px;
  padding: 0;
  justify-content: center;
  border-radius: 7px;
  color: rgb(var(--c-txt2));
}
.options :deep(.conversation-picker__trigger:hover) {
  background: rgb(var(--c-txt) / 0.065);
}
:slotted(button),
:slotted(a) {
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  text-align: left;
  padding: 9px 10px;
  border-radius: 7px;
  font-size: 13px;
}
:slotted(button:enabled:hover),
:slotted(button:focus-visible),
:slotted(a:hover),
:slotted(a:focus-visible) {
  background: rgb(var(--c-accent) / 0.075);
  color: rgb(var(--c-accent-2));
}
</style>
