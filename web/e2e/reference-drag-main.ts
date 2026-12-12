import '../src/styles/global.css'
import { createApp, defineComponent, h, ref } from 'vue'
import { i18n } from '../src/lib/shared/i18n'
import { initLocale } from '../src/lib/shared/locale'
import { setTheme } from '../src/lib/shared/theme'
import ClarifyChat from '../src/components/run/ClarifyChat.vue'
import ArtifactFileAttachments from '../src/components/chat/ArtifactFileAttachments.vue'
import ReferenceChip from '../src/components/solo/ReferenceChip.vue'
import type { ReferenceInput } from '../src/lib/api/apiTypes'
import type { ClarifyTurn } from '../src/lib/shared/types'

initLocale()
setTheme('light')

const App = defineComponent({
  name: 'ReferenceDragHarness',
  setup() {
    const turns = ref<ClarifyTurn[]>([
      {
        role: 'human', text: '请以 @原始三视图.png 为准', at: '2026-12-01T00:00:00Z',
        references: [
          { kind: 'artifact', target: 'art-image', title: '原始三视图.png', anchor: '3' },
          { kind: 'artifact', target: 'art-long', title: 'screenshot_2026-12-12_224815_release_preview_final_v1.png', anchor: '1' },
        ],
      },
      { role: 'agent', text: '把要参考的会话或产物拖进下方输入框。', at: '2026-12-01T00:00:00Z' },
    ])
    const lastSent = ref<{ text: string; references: ReferenceInput[] } | null>(null)

    return () =>
      h('div', { class: 'min-h-screen p-4 max-w-3xl mx-auto' }, [
        h('section', { class: 'mb-3 flex flex-wrap items-center gap-2', 'data-testid': 'drag-sources' }, [
          h(ArtifactFileAttachments, {
            files: [{ artifactId: 'art-1', revision: 2, kind: 'markdown', name: 'design.md', sizeBytes: 48 }],
          }),
          h(ReferenceChip, { reference: { kind: 'solo', target: 'sess-other', title: '登录重构', id: 'ref-1', messages: 4 } }),        ]),
        h('pre', { class: 'mb-3 rounded border border-line bg-elevated p-2 text-[11px]', 'data-testid': 'reference-drag-last-sent' },
          lastSent.value ? JSON.stringify(lastSent.value) : '(尚未发送)'),
        h(ClarifyChat, {
          runId: 'run-reference-drag',
          nodeId: 'react-1',
          iteration: 1,
          turns: turns.value,
          done: false,
          active: true,
          reviewMode: true,
          annotateEnabled: false,
          referencesEnabled: true,
          referenceSearch: async () => ({ lane: 'solo', items: [], source: 'search' }),
          onSend: (text: string, _images: unknown, _annotations: unknown, _id?: string, references?: ReferenceInput[]) => {
            lastSent.value = { text, references: references || [] }
          },
        }),
      ])
  },
})

createApp(App).use(i18n).mount('#app')
