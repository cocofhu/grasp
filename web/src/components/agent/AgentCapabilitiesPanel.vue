<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '@/components/ui/AppButton.vue'
import type { AgentCapabilities } from '@/lib/api/apiTypes'
import type { AgentStudioDraft } from '@/lib/agent/agentStudioDraft'
import {
  GRANTABLE_TOOLS,
  capabilityIssueKey,
  validateCapabilities,
} from '@/lib/agent/agentCapabilities'

const props = defineProps<{ draft: AgentStudioDraft }>()

const { t } = useI18n()

const caps = computed(() => props.draft.capabilities)

const issue = computed(() => (caps.value ? validateCapabilities(caps.value) : null))
const issueText = computed(() =>
  issue.value ? t(capabilityIssueKey(issue.value), { value: issue.value.value ?? '' }) : '',
)
function declare() {
  props.draft.capabilities = {}
}

function edit(fn: (c: AgentCapabilities) => void) {
  if (props.draft.capabilities) fn(props.draft.capabilities)
}

function hasTool(tool: string) {
  return !!caps.value?.tools?.includes(tool)
}

function toggleTool(tool: string, on: boolean) {
  edit((c) => {
    const rest = (c.tools || []).filter((x) => x !== tool)
    c.tools = on ? [...rest, tool] : rest
  })
}

</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col" data-testid="agent-capabilities-panel">
    <div class="toolbar-inline-row flex items-center justify-between gap-2 border-b border-line px-4">
      <span class="text-[12px] text-txt3">{{ t('pages.agentStudio.capabilities.subtitle') }}</span>
    </div>

    <div v-if="!caps" class="scroll-area min-h-0 flex-1 overflow-y-auto p-4">
      <div class="max-w-lg py-6">
        <p class="text-[13px] font-medium text-txt">{{ t('pages.agentStudio.capabilities.undeclaredTitle') }}</p>
        <p class="mt-1.5 text-[12px] leading-6 text-txt3">{{ t('pages.agentStudio.capabilities.undeclaredDesc') }}</p>
        <AppButton class="mt-3" size="sm" variant="primary" icon="plus" data-testid="caps-declare" @click="declare">
          {{ t('pages.agentStudio.capabilities.declare') }}
        </AppButton>
      </div>
    </div>

    <div v-else class="scroll-area min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
      <div
        v-if="issue"
        class="max-w-3xl rounded-md border border-err/30 bg-err/10 px-3 py-2 text-[12px] text-err"
        role="alert"
        data-testid="caps-error"
      >
        {{ issueText }}
      </div>

      <section class="max-w-3xl border-t border-line/60 py-5">
        <h3 class="text-[13px] font-semibold text-txt">{{ t('pages.agentStudio.capabilities.toolsTitle') }}</h3>
        <p class="mt-0.5 text-[11px] leading-5 text-txt3">{{ t('pages.agentStudio.capabilities.toolsDesc') }}</p>
        <ul class="mt-3 space-y-2">
          <li v-for="tool in GRANTABLE_TOOLS" :key="tool">
            <label class="flex cursor-pointer items-start gap-2">
              <input
                type="checkbox"
                class="mt-1 accent-accent"
                :checked="hasTool(tool)"
                :data-testid="`caps-tool-${tool}`"
                @change="toggleTool(tool, ($event.target as HTMLInputElement).checked)"
              />
              <span>
                <span class="block text-[12px] text-txt">
                  {{ t(`nodes.capabilities.tools.${tool}.label`) }}
                  <span class="ml-1 font-mono text-[11px] text-txt3">{{ tool }}</span>
                </span>
                <span class="block text-[11px] leading-5 text-txt3">{{ t(`nodes.capabilities.tools.${tool}.desc`) }}</span>
              </span>
            </label>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>
