import '../src/styles/global.css'
import { createApp, defineComponent, h, ref } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import ChatUserMessage from '../../plugins/conversation/web/components/conversation/ChatUserMessage.vue'
import ChatComposer from '../../plugins/conversation/web/components/chat/ChatComposer.vue'
import { useChatComposerDraft } from '../../plugins/conversation/web/lib/chat/useChatComposerDraft'
import ArtifactFileAttachments from '../../plugins/artifact/web/components/chat/ArtifactFileAttachments.vue'
import ReferenceChipHost from '../../plugins/conversation/web/components/conversation/ReferenceChipHost.vue'
import { toReferenceInput } from '../../plugins/conversation/web/contracts/referenceTokens'
import type { ReferenceInput } from '../src/plugins/api/transport/apiTypes'

initLocale()
setTheme('light')

const App = defineComponent({
  name: 'ReferenceDragHarness',
  setup() {
    const draft = useChatComposerDraft()
    const lastSent = ref<{ text: string; references: ReferenceInput[] } | null>(null)

    function send() {
      lastSent.value = { text: draft.input.value.trim(), references: draft.mention.refs.value.map(toReferenceInput) }
      draft.mention.clear()
    }
    return () =>
      h('div', { class: 'min-h-screen p-4 max-w-3xl mx-auto' }, [
        h(ChatUserMessage, {
          text: '请以 @原始三视图.png 为准',
          references: [{ kind: 'artifact', target: 'art-image', title: '原始三视图.png', anchor: '3' }],
        }),
        h(ReferenceChipHost, {
          link: true,
          reference: { kind: 'artifact', target: 'art-long', title: 'screenshot_2026-12-12_224815_release_preview_final_v1.png', anchor: '1' },
        }),
        h('section', { class: 'mb-3 flex flex-wrap items-center gap-2', 'data-testid': 'drag-sources' }, [
          h(ArtifactFileAttachments, {
            files: [{ artifactId: 'art-1', revision: 2, kind: 'markdown', name: 'design.md', sizeBytes: 48 }],
          }),
          h(ReferenceChipHost, { reference: { kind: 'conversation', target: 'sess-other', title: '登录重构', id: 'ref-1', messages: 4 } }),
        ]),
        h('pre', { class: 'mb-3 rounded border border-line bg-elevated p-2 text-[11px]', 'data-testid': 'reference-drag-last-sent' },
          lastSent.value ? JSON.stringify(lastSent.value) : '(尚未发送)'),
        h('div', { 'data-testid': 'clarify-hot-actions' }, [h(ChatComposer, {
          draft, scope: { sessionId: 'run-reference-drag' },
          picks: [], placeholder: 'Enter a message', testPrefix: 'clarify', pickTestId: 'preview-pick',
          scopedSearch: async () => ({ lane: 'conversation', items: [], source: 'search' }),
          onSend: send,
        }, { actions: () => h('button', { 'data-testid': 'clarify-send-icon', onClick: send }, 'Send') })]),
      ])
  },
})

createApp(App).use(i18n).mount('#app')
