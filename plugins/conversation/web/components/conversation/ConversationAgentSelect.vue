<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/ui/Icon.vue'
import ConversationPickerShell from '@/components/ui/ConversationPickerShell.vue'
import { agentHueVar, agentInitial } from '@plugins/agent/web/contracts/agentAvatar'
import AgentIdentityGlyph from '@plugins/agent/web/contracts/AgentIdentityGlyph.vue'
import { identityIcon, identityTint } from '@plugins/agent/web/contracts/identityIcons'
import { backendLabel } from '../../contracts/conversationPrefs'
import type { Agent } from '@/plugins/api/transport/apiTypes'

const props = withDefaults(
  defineProps<{ agents: Agent[]; modelValue: string; disabled?: boolean; loading?: boolean; invalid?: boolean }>(),
  { disabled: false, loading: false, invalid: false },
)
const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>()
const { t } = useI18n()

const current = computed(() => props.agents.find((a) => a.name === props.modelValue) ?? null)

function groups(q: string) {
  const out = new Map<string, Agent[]>()
  for (const a of props.agents) {
    const label = backendLabel(a.acpBackend)
    if (q && !a.name.toLowerCase().includes(q) && !label.toLowerCase().includes(q)) continue
    const list = out.get(label) ?? []
    list.push(a)
    out.set(label, list)
  }
  return [...out.entries()]
}

function avatar(name: string) {
  const v = agentHueVar(name)
  return { background: `rgb(var(${v}) / 0.16)`, color: `rgb(var(${v}))` }
}

function identityOf(agent: Agent) {
  if (!agent.icon || !identityIcon(agent.icon.iconId)) return null
  return identityTint(agent.icon.color)
}

function markStyle(agent: Agent) {
  return identityOf(agent) ?? avatar(agent.name)
}

function choose(name: string, close: () => void) {
  emit('update:modelValue', name)
  close()
}
</script>

<template>
  <ConversationPickerShell
    :label="current?.name || t('pages.conversation.agentSelect.placeholder')"
    :placeholder="!current"
    :invalid="invalid"
    :disabled="disabled"
    :search-placeholder="t('pages.conversation.agentSelect.search')"
    test-id="conversation-agent-select"
  >
    <template #trigger>
      <span v-if="current" class="conversation-agent-avatar" :style="markStyle(current)" :data-testid="identityOf(current) ? 'conversation-agent-glyph' : 'conversation-agent-initial'">
        <AgentIdentityGlyph v-if="identityOf(current)" :icon-id="current.icon!.iconId" :size="12" />
        <template v-else>{{ agentInitial(current.name) }}</template>
      </span>
      <Icon v-else name="robot" :size="14" class="shrink-0 text-accent" />
    </template>
    <template #default="{ query, close }">
      <div v-if="loading && !agents.length" class="conversation-picker-empty">
        <Icon name="spinner" :size="14" class="mr-1 inline" />
      </div>
      <div v-else-if="!agents.length" class="conversation-picker-empty">{{ t('pages.conversation.agentSelect.noAgents') }}</div>
      <template v-else>
        <template v-for="[group, list] in groups(query)" :key="group">
          <div class="conversation-picker-group">{{ group }}</div>
          <button
            v-for="a in list"
            :key="a.name"
            type="button"
            role="option"
            data-picker-opt
            :aria-selected="a.name === modelValue"
            :data-testid="`conversation-agent-option-${a.name}`"
            @click="choose(a.name, close)"
          >
            <span class="conversation-agent-avatar" :style="markStyle(a)" :data-testid="identityOf(a) ? 'conversation-agent-glyph' : 'conversation-agent-initial'">
              <AgentIdentityGlyph v-if="identityOf(a)" :icon-id="a.icon!.iconId" :size="12" />
              <template v-else>{{ agentInitial(a.name) }}</template>
            </span>
            <span class="min-w-0 flex-1 truncate">{{ a.name }}</span>
            <Icon v-if="a.name === modelValue" name="check" :size="14" class="shrink-0 text-accent" />
          </button>
        </template>
        <div v-if="!groups(query).length" class="conversation-picker-empty">{{ t('pages.conversation.agentSelect.empty') }}</div>
      </template>
    </template>
    <template #footer="{ close }">
      <RouterLink to="/agents" data-picker-opt class="text-txt2" @click="close(false)">
        <Icon name="settings" :size="14" class="shrink-0 text-txt3" />
        <span>{{ t('pages.conversation.agentSelect.manage') }}</span>
      </RouterLink>
    </template>
  </ConversationPickerShell>
</template>

<style scoped>
.conversation-agent-avatar {
  display: inline-flex;
  width: 20px;
  height: 20px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  font-size: 10.5px;
  font-weight: 700;
}
</style>
