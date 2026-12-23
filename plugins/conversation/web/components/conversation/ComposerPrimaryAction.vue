<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/ui/Icon.vue'

type ComposerPrimaryKind = 'send' | 'stop'

const props = defineProps<{
  kind: ComposerPrimaryKind
  disabled?: boolean
  busy?: boolean
  label: string
  testid?: string
}>()

const emit = defineEmits<{ click: [kind: ComposerPrimaryKind] }>()
const iconName = computed(() => props.kind === 'stop' ? 'chat-stop' : props.busy ? 'spinner' : 'chat-send')
</script>

<template>
  <button
    type="button"
    class="composer-primary chat-action-button"
    :class="kind === 'stop' ? 'chat-action-stop' : 'chat-action-primary'"
    :data-kind="kind"
    :data-testid="testid"
    :title="label"
    :aria-label="label"
    :aria-busy="busy ? 'true' : undefined"
    :disabled="disabled"
    @click="emit('click', kind)"
  >
    <Transition name="composer-primary-icon" mode="out-in">
      <Icon
        :key="iconName"
        :name="iconName"
        :busy="iconName === 'spinner'"
        :size="kind === 'stop' ? 16 : 18"
      />
    </Transition>
  </button>
</template>

<style scoped>
/* Motion only; colours and sizes come from chat-action-* in chat.css. */
.composer-primary {
  overflow: hidden;
  white-space: nowrap;
  transition: background-color .2s ease, border-color .2s ease, color .2s ease, border-radius .24s ease;
}
.composer-primary-icon-enter-active, .composer-primary-icon-leave-active { transition: opacity .12s ease, transform .12s ease; }
.composer-primary-icon-enter-from { opacity: 0; transform: rotate(-90deg) scale(.6); }
.composer-primary-icon-leave-to { opacity: 0; transform: rotate(90deg) scale(.6); }
@media (prefers-reduced-motion: reduce) {
  .composer-primary, .composer-primary-icon-enter-active, .composer-primary-icon-leave-active { transition: none; }
}
</style>
