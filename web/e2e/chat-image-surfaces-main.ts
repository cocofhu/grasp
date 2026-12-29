import '../src/styles/global.css'
import { createApp, defineComponent, h, ref } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import ParagraphInput from '../src/components/ui/ParagraphInput.vue'
import ChatImageThumb from '../src/components/ui/ChatImageThumb.vue'
import ChatImagePreviewModal from '../src/components/ui/ChatImagePreviewModal.vue'
import { useChatImagePreview } from '../src/plugins/api/composables/useChatImagePreview'
import type { ClarifyImage } from '../src/plugins/api/shared/types'

initLocale()
setTheme('light')

const PNG_A =
  'iVBORw0KGgoAAAANSUhEUgAAAPAAAACgCAIAAAC9uXYyAAABRElEQVR42u3SQQ0AAAgDsQmbfxWIQQUf0qQKLpdp4Y1IgKHB0GBoMDSGBkODocHQYGgMDYYGQ4OhwdAYGgwNhgZDg6ExNBgaDA2GBkNjaDA0GBoMDYbG0GBoMDQYGgyNocHQYGgwNIYGQ4OhwdBgaAwNhgZDg6HB0BgaDA2GBkODoTE0GBoMDYYGQ2NoMDQYGgwNhsbQYGgwNBgaDI2hwdBgaDA0GBpDg6HB0GBoDA2GBkODocHQGBoMDYYGQ4OhMTQYGgwNhgZDY2gwNBgaDA2GxtBgaDA0GBoMjaHB0GBoMDQYGkODocHQYGgMrQKGBkODocHQGBoMDYYGQ4OhMTQYGgwNhgZDY2gwNBgaDA2GxtBgaDA0GBoMjaHB0GBoMDQYGkODocHQYGgwNIYGQ4OhwdAYGgwNhgZDg6ExNBgaDA03FrNxQ6p/RCs5AAAAAElFTkSuQmCC'
const PNG_B =
  'iVBORw0KGgoAAAANSUhEUgAAAPAAAACgCAIAAAC9uXYyAAABRElEQVR42u3SQQ0AAAjEsJODJtQhFRV5SJMqWJaahjciAYYGQ4OhwdAYGgwNhgZDg6ExNBgaDA2GBkNjaDA0GBoMDYbG0GBoMDQYGgyNocHQYGgwNBgaQ4OhwdBgaDA0hgZDg6HB0BgaDA2GBkODoTE0GBoMDYYGQ2NoMDQYGgwNhsbQYGgwNBgaDI2hwdBgaDA0GBpDg6HB0GBoMDSGBkODocHQYGgMDYYGQ4OhMTQYGgwNhgZDY2gwNBgaDA2GxtBgaDA0GBoMjaHB0GBoMDQYGkODocHQYGgwNIYGQ4OhwdBgaAwNhgZDg6ExtAoYGgwNhgZDY2gwNBgaDA2GxtBgaDA0GBoMjaHB0GBoMDQYGkODocHQYGgwNIYGQ4OhwdBgaAwNhgZDg6HB0BgaDA2GBkNjaDA0GBoMDYbG0GBoMDTcWANS9egxNJk8AAAAAElFTkSuQmCC'

type Surf = 'para' | 'shared'

const App = defineComponent({
  name: 'ChatImageSurfacesHarness',
  setup() {
    const surf = ref<Surf>('para')
    const paraImages = ref<ClarifyImage[]>([
      { data: PNG_A, mimeType: 'image/png', name: '段落附件.png' },
      { data: 'DOC', mimeType: 'application/pdf', name: '审计记录.txt' },
    ])
    const paraText = ref('补充说明…')
    const { preview, openChatImagePreview, closeChatImagePreview } = useChatImagePreview()

    const tabs: { id: Surf; label: string }[] = [
      { id: 'para', label: '段落输入' },
      { id: 'shared', label: '共享组件' },
    ]

    return () =>
      h('div', { class: 'min-h-screen p-4', 'data-testid': 'chat-image-surfaces-root' }, [
        h('h1', { class: 'mb-3 text-lg font-semibold' }, '聊天缩略图窗口预览 · 多入口验收'),
        h(
          'div',
          { class: 'mb-3 flex flex-wrap gap-2', role: 'tablist' },
          tabs.map((tab) =>
            h(
              'button',
              {
                type: 'button',
                class:
                  surf.value === tab.id
                    ? 'border-b-2 border-accent px-3 py-1.5 text-sm text-txt'
                    : 'px-3 py-1.5 text-sm text-txt3',
                'data-testid': `surf-tab-${tab.id}`,
                onClick: () => {
                  closeChatImagePreview()
                  surf.value = tab.id
                },
              },
              tab.label,
            ),
          ),
        ),
        surf.value === 'para'
          ? h('div', { class: 'max-w-xl rounded-md border border-line p-4', 'data-testid': 'surf-panel-para' }, [
              h('p', { class: 'mb-2 text-xs text-txt3' }, '段落输入框附件'),
              h(ParagraphInput, {
                text: paraText.value,
                images: paraImages.value,
                'onUpdate:text': (v: string) => {
                  paraText.value = v
                },
                'onUpdate:images': (v: ClarifyImage[]) => {
                  paraImages.value = v
                },
              }),
            ])
          : null,
        surf.value === 'shared'
          ? h('div', { class: 'space-y-4', 'data-testid': 'surf-panel-shared' }, [
              h('div', { class: 'flex flex-wrap items-end gap-3' }, [
                h(ChatImageThumb, {
                  src: `data:image/png;base64,${PNG_A}`,
                  label: '历史.md.png',
                  mode: 'previewable',
                  size: 'md',
                  testId: 'shared-md-thumb',
                  onPreview: () => openChatImagePreview(`data:image/png;base64,${PNG_A}`, '历史.md.png'),
                }),
                h(ChatImageThumb, {
                  src: `data:image/png;base64,${PNG_B}`,
                  label: '草稿.sm.png',
                  mode: 'previewable',
                  size: 'sm',
                  thumbClass: 'rounded-md',
                  testId: 'shared-sm-thumb',
                  onPreview: () => openChatImagePreview(`data:image/png;base64,${PNG_B}`, '草稿.sm.png'),
                }),
                h(ChatImageThumb, {
                  src: `data:image/png;base64,${PNG_A}`,
                  label: '元素.xs.png',
                  mode: 'previewable',
                  size: 'xs',
                  thumbClass: 'rounded',
                  testId: 'shared-xs-thumb',
                  onPreview: () => openChatImagePreview(`data:image/png;base64,${PNG_A}`, '元素.xs.png'),
                }),
                h(ChatImageThumb, {
                  src: `data:image/png;base64,${PNG_B}`,
                  label: '锁定.png',
                  mode: 'locked',
                  size: 'md',
                  thumbClass: 'rounded-md',
                  testId: 'shared-locked-thumb',
                }),
                h(ChatImageThumb, {
                  src: 'http://127.0.0.1:9/missing-preview.png',
                  label: '失效图.png',
                  mode: 'previewable',
                  size: 'sm',
                  testId: 'shared-fail-thumb',
                  onPreview: () => openChatImagePreview('http://127.0.0.1:9/missing-preview.png', '失效图.png'),
                }),
              ]),
              h(ChatImagePreviewModal, {
                open: !!preview.value,
                src: preview.value?.src || '',
                label: preview.value?.label || '',
                testIdPrefix: 'shared-image-preview',
                onClose: closeChatImagePreview,
              }),
            ])
          : null,
      ])
  },
})

createApp(App).use(i18n).mount('#app')
