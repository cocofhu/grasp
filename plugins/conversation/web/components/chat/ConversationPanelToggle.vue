<script setup lang="ts">
import type { Component } from 'vue'
import Icon from '@/components/ui/Icon.vue'

defineProps<{
  icon: string
  testId: string
  active: boolean
  split?: boolean
  label: string
  title?: string
  text?: string
  badge?: { component: Component; count: number; panelOpen: boolean }
}>()
</script>

<template>
  <button
    type="button"
    :class="split ? 'conversation-mode-toggle' : 'conversation-panel-toggle'"
    :data-testid="testId"
    :aria-pressed="split ? active : undefined"
    :aria-expanded="active"
    :aria-label="label"
    :title="title"
  >
    <component v-if="badge" :is="badge.component" :count="badge.count" :panel-open="badge.panelOpen">
      <Icon :name="icon" :size="16" aria-hidden="true" />
    </component>
    <Icon v-else :name="icon" :size="16" aria-hidden="true" />
    {{ text }}
  </button>
</template>
