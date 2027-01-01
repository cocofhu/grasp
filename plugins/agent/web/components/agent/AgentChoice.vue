<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/ui/Icon.vue'
import type { ResourceListItem } from '@/components/ui/ResourceList.vue'
import type { AgentIcon } from '@/plugins/api/transport/apiTypes'
import AgentIdentityGlyph from '../../contracts/AgentIdentityGlyph.vue'
import { identityColor, identityIcon } from '../../contracts/identityIcons'
import { agentHueVar, agentInitial } from '../../contracts/agentAvatar'

const props = defineProps<{ node: ResourceListItem & { agentIcon?: AgentIcon | null }; selected: boolean }>()
const mark = computed(() => props.node.agentIcon)
const ink = computed(() => {
  if (mark.value?.color === 'black') return 'rgb(var(--c-txt))'
  return identityColor(mark.value?.color)?.hex ?? `rgb(var(${agentHueVar(props.node.label)}))`
})
</script>

<template>
  <span class="grid size-6 shrink-0 place-items-center" :style="{ color: ink }" aria-hidden="true">
    <AgentIdentityGlyph v-if="mark && identityIcon(mark.iconId)" :icon-id="mark.iconId" :size="22" />
    <span v-else class="initial" :data-letter="agentInitial(node.label)" />
  </span>
  <span class="min-w-0 flex-1 truncate text-sm leading-10" :class="{ 'agent-studio-emphasis font-medium': selected }">{{ node.label }}</span>
  <Icon v-if="selected" name="check" :size="16" :interactive="false" />
</template>

<style scoped>
.initial::before {
  content: attr(data-letter);
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  font-weight: 600;
  border-radius: 50%;
  background: color-mix(in srgb, currentColor 10%, transparent);
}
</style>
