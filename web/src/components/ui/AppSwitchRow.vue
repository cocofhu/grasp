<script setup lang="ts">
import { useId } from 'vue'
import AppSwitch from './AppSwitch.vue'
import Icon from './Icon.vue'

const active = defineModel<boolean>({ required: true })
defineProps<{
  label: string
  icon?: string
  description?: string
  activeDescription?: string
  destructive?: boolean
  disabled?: boolean
  inlineFields?: boolean
  testId?: string
}>()
const switchId = useId()
const descriptionId = switchId + '-description'
</script>

<template>
  <component
    :is="$slots.default ? 'div' : 'label'"
    class="items-center px-4 py-2.5 transition-colors [overflow-wrap:anywhere]"
    :class="[
      $slots.default && !inlineFields ? 'row-with-fields grid gap-x-3 gap-y-2.5' : 'flex gap-4',
      description ? 'min-h-[60px]' : 'min-h-[50px]',
      disabled ? 'cursor-not-allowed' : 'hover:bg-elevated/70 focus-within:bg-elevated/70',
      { 'cursor-pointer': !disabled && !$slots.default },
    ]"
  >
    <component :is="$slots.default ? 'label' : 'span'" :for="$slots.default ? switchId : undefined"
      class="flex min-w-0 flex-1 items-center gap-2.5" :class="{ 'cursor-pointer': $slots.default && !disabled, 'self-stretch': inlineFields }">
      <Icon v-if="icon" :name="icon" class="shrink-0 text-accent-2" :size="16" :interactive="false" />
      <span class="min-w-0">
        <span class="block text-sm font-medium leading-5 text-txt" :class="{ truncate: $slots.default }"
          :title="$slots.default ? label : undefined">{{ label }}</span>
        <!-- Reserve the taller description in both states so a wrapped hint never moves the switch. -->
        <span v-if="description" :id="descriptionId" class="mt-0.5 grid max-[480px]:text-balance text-xs leading-[18px] text-txt2/85"
          :class="{ warning: active && destructive }" :aria-live="activeDescription ? 'polite' : undefined">
          <span class="col-start-1 row-start-1" :class="{ invisible: active && activeDescription }" :aria-hidden="!!(active && activeDescription)">
            {{ description }}
          </span>
          <span v-if="activeDescription" class="col-start-1 row-start-1" :class="{ invisible: !active }" :aria-hidden="!active">
            {{ activeDescription }}
          </span>
        </span>
      </span>
    </component>
    <AppSwitch :id="switchId" v-model="active" class="row-switch" :class="{ 'order-last': inlineFields }"
      :aria-label="label" :aria-describedby="description ? descriptionId : undefined"
      :disabled="disabled" :data-testid="testId" />
    <div v-if="$slots.default" class="row-fields min-w-0"><slot /></div>
  </component>
</template>

<style scoped>
.row-with-fields { grid-template-columns: minmax(0, 1fr) auto; }
.row-fields { grid-column: 1 / -1; }
@container (min-width: 420px) {
  .row-with-fields { grid-template-columns: minmax(0, 1fr) var(--row-fields-width, 196px) auto; }
  .row-fields { grid-area: 1 / 2; }
}
.row-switch[aria-checked="false"] {
  --c-base: var(--c-line-strong);
  --c-txt2: 255 255 255;
}
.row-switch:focus-visible { outline: 2px solid rgb(var(--c-accent) / 0.45); outline-offset: 3px; }
.warning { color: light-dark(#b72d34, #ff9999); }
</style>
