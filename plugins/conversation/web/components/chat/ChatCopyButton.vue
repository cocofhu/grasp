<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { rememberReferenceCopy, type ReferenceToken } from '../../contracts/referenceTokens'
import Icon from '@/components/ui/Icon.vue'
import { copyToClipboard } from '@/plugins/api/shared/copyToClipboard'
import { i18n } from '@/plugins/api/shared/i18n'

const props = defineProps<{ text: string; tokens?: ReferenceToken[]; label?: string; tipAlign?: 'start' | 'end' }>()
const state = ref<'idle' | 'pending' | 'copied' | 'failed'>('idle')
let reset: ReturnType<typeof setTimeout> | undefined

const idleLabel = computed(() => props.label || i18n.global.t('pages.chatMessageInfo.copy', 'Copy'))
const shownLabel = computed(() => state.value === 'copied'
  ? i18n.global.t('pages.chatMessageInfo.copied', 'Copied')
  : state.value === 'failed' ? i18n.global.t('pages.chatMessageInfo.copyFailed', 'Copy failed') : idleLabel.value)

async function copy() {
  if (state.value === 'pending') return
  clearTimeout(reset)
  state.value = 'pending'
  const { text, tokens } = props
  const copied = await copyToClipboard(text)
  // Plain copies must replace the previous message's references too.
  if (copied) rememberReferenceCopy(text, tokens ?? [])
  state.value = copied ? 'copied' : 'failed'
  reset = setTimeout(() => { state.value = 'idle' }, 1500)
}
onBeforeUnmount(() => clearTimeout(reset))
</script>

<template>
  <button
    type="button"
    class="chat-copy-button"
    :aria-label="shownLabel"
    :data-copy-state="state"
    :data-tip="shownLabel"
    :data-tip-align="tipAlign || 'start'"
    data-testid="chat-message-copy"
    @click.stop="copy"
  >
    <Icon :name="state === 'copied' ? 'check' : 'copy'" :size="15" :interactive="false" aria-hidden="true" />
    <span class="sr-only" role="status">{{ state === 'copied' || state === 'failed' ? shownLabel : '' }}</span>
  </button>
</template>

<style scoped>
.chat-copy-button { position: relative; display: inline-flex; width: 24px; height: 24px; align-items: center; justify-content: center; flex-shrink: 0; border: 0; border-radius: 6px; background: transparent; color: rgb(var(--c-txt3)); cursor: pointer; }
.chat-copy-button:hover { background: rgb(var(--c-elevated)); color: rgb(var(--c-txt)); }
.chat-copy-button:focus-visible { outline: 2px solid rgb(var(--c-accent) / .6); outline-offset: 2px; }
.chat-copy-button[data-copy-state='copied'] { color: rgb(var(--c-ok)); }
.chat-copy-button[data-copy-state='failed'] { color: rgb(var(--c-err)); }
.chat-copy-button::after { content: attr(data-tip); position: absolute; bottom: calc(100% + 6px); z-index: 20; padding: 4px 10px; border-radius: 8px; background: rgb(24 24 27); color: rgb(250 250 250); box-shadow: 0 4px 14px rgb(0 0 0 / .18); font-size: 12px; line-height: 1.5; white-space: nowrap; pointer-events: none; opacity: 0; transform: translateY(2px); transition: opacity var(--dur-ui), transform var(--dur-ui); }
.chat-copy-button[data-tip-align='start']::after { left: 0; }
.chat-copy-button[data-tip-align='end']::after { right: 0; }
html.dark .chat-copy-button::after { background: rgb(var(--c-elevated)); color: rgb(var(--c-txt)); box-shadow: 0 0 0 1px rgb(var(--c-line-strong)), 0 6px 18px rgb(0 0 0 / .5); }
.chat-copy-button:hover::after, .chat-copy-button:focus-visible::after, .chat-copy-button:is([data-copy-state='copied'], [data-copy-state='failed'])::after { opacity: 1; transform: none; }
@media (hover: none) { .chat-copy-button:not([data-copy-state='copied'], [data-copy-state='failed'])::after { display: none; } }
@media (pointer: coarse) { .chat-copy-button { width: 32px; height: 32px; } }
</style>
