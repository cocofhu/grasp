import type { HtmlPreviewHost } from '@/plugins/api/shared/htmlPreviewSandbox'
import CommentPinInspectCard from './CommentPinInspectCard.vue'
import { CONVERSATION_PANEL_SHOWN_EVENT } from './conversationArtifacts'

/** Supplied only to previews hosted in the conversation and artifact surfaces. */
export const htmlPreviewHost: HtmlPreviewHost = Object.freeze({
  editor: CommentPinInspectCard,
  whenShown(refresh: () => void) {
    window.addEventListener(CONVERSATION_PANEL_SHOWN_EVENT, refresh)
    return () => window.removeEventListener(CONVERSATION_PANEL_SHOWN_EVENT, refresh)
  },
})
