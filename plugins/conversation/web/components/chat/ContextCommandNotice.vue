<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import type { TokenUsage } from '@/plugins/api/shared/types'
import Icon from '@/components/ui/Icon.vue'
import { chatCommandIcons, type Compaction, type CompactState, type ContextCommand } from '../../contracts/chatCommands'

const props = defineProps<{ command: ContextCommand; actor?: string; usage?: TokenUsage | null; compactState?: CompactState; compaction?: Compaction }>()
const state = computed(() => props.compactState ?? props.compaction?.state)
const hasDetails = computed(() => !!props.usage || ['applied', 'completed', 'excerpt', 'unknown', 'failed', 'cancelled'].includes(state.value ?? ''))
const { t } = useI18n()
const expanded = ref(false)
const detailId = useId()
</script>

<template>
  <div
    class="context-notice"
    :class="command === 'new' ? 'context-notice-new' : 'context-notice-compact'"
    :data-context-command="command"
    data-testid="chat-context-notice"
  >
    <div v-if="command === 'new'" role="status">
      <div class="context-notice-heading">
        <Icon class="context-notice-icon" :name="chatCommandIcons.new" :size="15" :interactive="false" />
        <span>{{ t('pages.chatCommands.new.status') }}</span>
      </div>
      <p>{{ t('pages.chatCommands.new.detail') }}</p>
    </div>
    <template v-else>
      <div class="context-notice-heading">
        <span class="compact-status" role="status">
          <span class="compact-mark" aria-hidden="true">
            <Icon name="chevron-down" :size="11" :interactive="false" />
            <Icon name="chevron-down" :size="11" :interactive="false" />
          </span>
          <span v-if="actor" class="compact-actor" :title="actor">{{ actor }}</span>
          {{ t('pages.chatCommands.compact.' + (state ?? 'pending')) }}
        </span>
        <template v-if="hasDetails">
          <span class="compact-dot" aria-hidden="true" />
          <button
            type="button"
            class="compact-toggle"
            :aria-controls="detailId"
            :aria-expanded="expanded"
            @click="expanded = !expanded"
            @keydown.esc="expanded = false"
          >
            {{ t(expanded ? 'pages.chatCommands.compact.hideDetails' : 'pages.chatCommands.compact.showDetails') }}
            <Icon name="chevron-down" :size="13" :interactive="false" />
          </button>
        </template>
      </div>
      <div v-if="hasDetails" v-show="expanded" :id="detailId" class="compact-detail">
        <template v-if="state === 'completed'">
          <p>{{ t(compaction?.trimmed ? 'pages.chatCommands.compact.trimmed' : 'pages.chatCommands.compact.nativeDetail') }}</p>
          <p v-if="compaction?.beforeTokens != null && compaction.afterTokens != null">
            {{ t('pages.chatCommands.compact.tokens', { before: compaction.beforeTokens.toLocaleString(), after: compaction.afterTokens.toLocaleString() }) }}
          </p>
          <p v-else-if="compaction?.beforeTokens != null">
            {{ t('pages.chatCommands.compact.before', { count: compaction.beforeTokens.toLocaleString() }) }}
          </p>
          <p v-else-if="compaction?.afterTokens != null">
            {{ t('pages.chatCommands.compact.after', { count: compaction.afterTokens.toLocaleString() }) }}
          </p>
        </template>
        <p v-else-if="state === 'excerpt' || state === 'applied'">{{ t('pages.chatCommands.compact.excerptDetail') }}</p>
        <p v-else>{{ t('pages.chatCommands.compact.unconfirmedDetail') }}</p>
        <p v-if="usage">{{ t(compaction?.usagePartial ? 'pages.chatCommands.compact.partialUsage' : 'pages.chatCommands.compact.usage', {
          input: usage.inputTokens.toLocaleString(), output: usage.outputTokens.toLocaleString(),
          cached: (usage.cacheReadTokens + usage.cacheWriteTokens).toLocaleString(),
        }) }}</p>
        <p>{{ t('pages.chatCommands.compact.history') }}</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
.context-notice {
  min-width: 0;
  color: rgb(var(--c-txt2));
  font-size: 12px;
  line-height: 1.55;
  overflow-wrap: anywhere;
  text-align: center;
}
.context-notice-heading {
  display: flex;
  align-items: center;
  gap: 9px;
}
.context-notice-heading::before,
.context-notice-heading::after {
  flex: 1;
  min-width: 10px;
  height: 1px;
  background: rgb(var(--c-line));
  content: '';
}
.context-notice-new { padding: 5px 0; }
.context-notice-new .context-notice-heading { color: rgb(var(--c-txt)); font-weight: 600; }
.context-notice-icon { flex: none; color: rgb(var(--c-accent-2)); }
.context-notice-new p { margin-top: 4px; }
.context-notice-compact { container: compact-notice / inline-size; font-size: 13px; }
.context-notice-compact .context-notice-heading { min-height: 32px; }
.compact-actor { max-width: 10em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.compact-status, .compact-toggle { display: inline-flex; align-items: center; gap: 6px; }
.compact-mark {
  display: grid;
  place-items: center;
  flex: none;
  grid-template-rows: 7px 7px;
  background: linear-gradient(currentColor, currentColor) center / 11px 1px no-repeat;
}
.compact-mark > :last-child, .compact-toggle[aria-expanded="true"] > :last-child { transform: rotate(180deg); }
.compact-dot { width: 3px; height: 3px; flex: none; border-radius: 50%; background: currentColor; opacity: .7; }
.compact-toggle { gap: 3px; min-height: 32px; border-radius: 5px; white-space: nowrap; }
.compact-toggle:hover, .compact-toggle:focus-visible { color: rgb(var(--c-txt)); }
.compact-detail { max-width: 380px; margin: 8px auto 2px; line-height: 1.8; text-wrap: pretty; }
@container compact-notice (max-width: 300px) {
  .context-notice-heading { font-size: 12px; gap: 5px; }
  .context-notice-heading::before, .context-notice-heading::after { min-width: 0; }
  .compact-mark { display: none; }
}
</style>
