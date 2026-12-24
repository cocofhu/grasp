<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { directPreviewEmbedUrl, directPreviewReachableUrl, type EmbedTicket } from '../../contracts/embedChat'
import { theme } from '@/plugins/api/shared/theme'
import { locale } from '@/plugins/api/shared/locale'

const props = defineProps<{
  directUrl: string
  /** Mints the chat-drawer ticket; the preview opens without a drawer when this fails. */
  issueTicket?: () => Promise<EmbedTicket>
  /** Toolbar button next to the noVNC preview instead of a full-panel launcher. */
  compact?: boolean
}>()

const { t } = useI18n()
const shownUrl = computed(() => directPreviewReachableUrl(props.directUrl))
const opening = ref(false)
const tip = ref<'chat' | 'blocked' | null>(null)
const blockedUrl = ref('')

async function open() {
  if (opening.value) return
  tip.value = null
  // Open synchronously inside the click so the popup is not blocked; navigate
  // once the ticket is in hand.
  const win = window.open('about:blank', '_blank')
  if (win) win.opener = null
  opening.value = true
  let url = shownUrl.value
  try {
    if (props.issueTicket) url = directPreviewEmbedUrl(shownUrl.value, await props.issueTicket(), theme.value, locale.value)
  } catch {
    tip.value = 'chat'
  } finally {
    opening.value = false
  }
  if (win && !win.closed) {
    win.location.href = url
    return
  }
  blockedUrl.value = url
  tip.value = 'blocked'
}
</script>

<template>
  <span v-if="compact" class="relative inline-flex items-center" data-testid="app-preview-direct">
    <button
      type="button"
      class="rounded px-2 py-0.5 text-[11px] text-txt2 hover:bg-overlay hover:text-txt disabled:opacity-60"
      :disabled="opening"
      :title="shownUrl"
      data-testid="app-preview-direct-open"
      @click="open"
    >
      {{ t('pages.appPreview.directOpenTabShort') }} ↗
    </button>
    <span
      v-if="tip === 'chat'"
      class="rounded-md absolute left-0 top-full z-20 mt-1 w-[260px] border border-warn/40 bg-warn/10 px-2.5 py-1.5 text-[11px] text-warn shadow-card"
      role="status"
      data-testid="direct-preview-tip"
    >
      {{ t('pages.appPreview.directChatUnavailable') }}
    </span>
    <a
      v-else-if="tip === 'blocked'"
      :href="blockedUrl"
      target="_blank"
      rel="noopener"
      class="rounded-md absolute left-0 top-full z-20 mt-1 w-max border border-line bg-overlay px-2.5 py-1.5 text-[11px] text-accent shadow-card hover:underline"
      data-testid="direct-preview-tip"
    >{{ t('pages.appPreview.directPopupBlocked') }}</a>
  </span>
  <div
    v-else
    class="flex h-full min-h-0 flex-col items-center justify-center gap-3 px-6 text-center"
    data-testid="app-preview-direct"
  >
    <button
      type="button"
      class="max-w-full truncate rounded border border-line bg-base px-2 py-1 font-mono text-[12px] text-txt2 hover:border-accent hover:text-txt"
      data-testid="direct-preview-address"
      :disabled="opening"
      @click="open"
    >
      {{ shownUrl }}
    </button>
    <button
      type="button"
      class="inline-flex min-h-9 items-center rounded-md bg-accent px-3.5 text-sm font-medium text-white hover:bg-accent-hover disabled:opacity-60"
      :disabled="opening"
      data-testid="app-preview-direct-open"
      @click="open"
    >
      {{ t('pages.appPreview.directOpenTab') }}
    </button>
    <p class="max-w-[46ch] text-[12px] text-txt3">{{ t('pages.appPreview.directLauncherHint') }}</p>
    <p
      v-if="tip === 'chat'"
      class="max-w-[46ch] rounded-md border border-warn/40 bg-warn/10 px-2.5 py-1.5 text-[11px] text-warn"
      role="status"
      data-testid="direct-preview-tip"
    >
      {{ t('pages.appPreview.directChatUnavailable') }}
    </p>
    <a
      v-else-if="tip === 'blocked'"
      :href="blockedUrl"
      target="_blank"
      rel="noopener"
      class="text-[12px] text-accent hover:underline"
      data-testid="direct-preview-tip"
    >{{ t('pages.appPreview.directPopupBlocked') }}</a>
  </div>
</template>
