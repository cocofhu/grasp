<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import AppSwitch from '@/components/ui/AppSwitch.vue'
import Icon from '@/components/ui/Icon.vue'
import type { IconName } from '@/plugins/api/icons'
import type { AgentStudioDraft } from '../../lib/agent/agentStudioDraft'
import {
  GRANTABLE_TOOLS,
  TOOL_GROUPS,
  type GrantableTool,
  capabilityIssueKey,
  validateCapabilities,
} from '../../contracts/agentCapabilities'

const props = defineProps<{ draft: AgentStudioDraft }>()
const { t } = useI18n()
const id = useId()
const icons = {
  collaboration: 'branch',
  conversation: 'chat',
  artifacts: 'artifact',
  files: 'paperclip',
} satisfies Record<(typeof TOOL_GROUPS)[number]['key'], IconName>

const caps = computed(() => props.draft.capabilities)
const issue = computed(() => validateCapabilities(caps.value))
const filter = ref<'all' | 'enabled'>('all')
const filters = ['all', 'enabled'] as const
const enabledCount = computed(() => GRANTABLE_TOOLS.filter(hasTool).length)
const groups = computed(() => TOOL_GROUPS.map(group => ({
  key: group.key,
  tools: filter.value === 'enabled' ? group.tools.filter(hasTool) : group.tools,
})).filter(group => group.tools.length))

function hasTool(tool: GrantableTool) {
  return caps.value?.tools?.includes(tool) ?? false
}

function toggleTool(tool: GrantableTool, on: boolean) {
  const current = props.draft.capabilities
  if (!current) return
  const rest = (current.tools ?? []).filter(item => item !== tool)
  current.tools = on ? [...rest, tool] : rest
}
</script>

<template>
  <div class="permissions scroll-area min-h-0 flex-1 overflow-y-auto" data-testid="agent-capabilities-panel">
    <div class="mx-auto w-full max-w-[1104px] px-4 pb-14 pt-2 sm:px-6 sm:pb-7 sm:pt-3">
      <header class="toolbar-inline-row flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-[18px] font-semibold tracking-tight text-txt">{{ t('pages.agentStudio.capabilities.toolsTitle') }}</h2>
        <div v-if="caps" class="flex gap-0.5 rounded-lg bg-overlay/65 p-[3px]">
          <button
            v-for="mode in filters"
            :key="mode"
            type="button"
            :aria-pressed="filter === mode"
            class="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 sm:px-3 text-[12px] font-medium transition-colors"
            :class="filter === mode ? 'bg-surface text-txt shadow-sm' : 'text-txt2/85 hover:text-txt'"
            :data-testid="'caps-' + mode"
            @click="filter = mode"
          >
            {{ t('pages.agentStudio.capabilities.' + mode) }}
            <span class="tabular-nums" :class="mode === 'enabled' && enabledCount ? 'text-accent-2' : 'text-txt2/85'">
              {{ mode === 'enabled' ? enabledCount : GRANTABLE_TOOLS.length }}
            </span>
          </button>
        </div>
      </header>

      <div v-if="!caps" class="mt-3 rounded-lg border border-line px-4 py-8 text-center">
        <Icon name="lock" :size="22" class="mx-auto mb-3 text-txt2" />
        <h3 class="text-sm font-medium text-txt">{{ t('pages.agentStudio.capabilities.undeclaredTitle') }}</h3>
        <p class="mt-1 text-xs leading-5 text-txt2">{{ t('pages.agentStudio.capabilities.undeclaredDesc') }}</p>
        <AppButton class="mt-4" size="sm" variant="primary" icon="plus" data-testid="caps-declare" @click="draft.capabilities = {}">
          {{ t('pages.agentStudio.capabilities.declare') }}
        </AppButton>
      </div>

      <template v-else>
        <p class="text-[13px] leading-5 text-txt2/85">{{ t('pages.agentStudio.capabilities.toolsDesc') }}</p>
        <div
          v-if="issue"
          class="mt-3 break-words rounded-md border border-err/30 bg-err/10 px-3 py-2 text-xs text-err"
          role="alert"
          data-testid="caps-error"
        >
          {{ t(capabilityIssueKey(issue), { value: issue.value }) }}
        </div>

        <div class="permission-groups mt-5 grid items-start gap-5">
          <section v-for="group in groups" :key="group.key" :aria-labelledby="id + group.key">
            <h3 :id="id + group.key" class="mb-2.5 flex items-center gap-2 text-sm font-semibold text-txt">
              <Icon :name="icons[group.key]" :size="17" class="text-accent-2" :interactive="false" />
              {{ t('pages.agentStudio.capabilities.groups.' + group.key) }}
            </h3>
            <ul class="divide-y divide-line overflow-hidden rounded-lg border border-line">
              <li v-for="tool in group.tools" :key="tool">
                <label
                  class="flex min-h-[60px] cursor-pointer items-center justify-between gap-4 px-4 py-2.5 transition-colors hover:bg-elevated/70 focus-within:bg-elevated/70"
                  :title="tool"
                >
                  <span>
                    <span class="block text-sm font-medium leading-5 text-txt">{{ t('agentCapabilities.tools.' + tool + '.label') }}</span>
                    <span :id="id + tool" class="mt-0.5 block text-xs leading-[18px] text-txt2/85">
                      {{ t('agentCapabilities.tools.' + tool + '.desc') }}
                    </span>
                  </span>
                  <AppSwitch
                    class="permission-switch"
                    :aria-label="t('agentCapabilities.tools.' + tool + '.label')"
                    :aria-describedby="id + tool"
                    :model-value="hasTool(tool)"
                    :data-testid="'caps-tool-' + tool"
                    @update:model-value="toggleTool(tool, $event)"
                  />
                </label>
              </li>
            </ul>
          </section>
        </div>
        <p v-if="!groups.length" role="status" class="py-8 text-center text-sm text-txt2">
          {{ t('pages.agentStudio.capabilities.empty') }}
        </p>
      </template>
    </div>
  </div>
</template>

<style scoped>
.permissions {
  container-type: inline-size;
}

.permission-switch[aria-checked="false"] {
  --c-base: var(--c-line-strong);
  --c-txt2: 255 255 255;
}

@container (min-width: 820px) {
  .permission-groups {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 24px;
  }
}
</style>
