import '../src/styles/global.css'
import { createApp, defineComponent, h, ref } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import ArtifactPreview from '../../plugins/artifact/web/components/conversation/ArtifactPreview.vue'
import type { Artifact } from '../src/plugins/api/shared/types'
import { api } from '../../plugins/artifact/web/lib/api/api'

const params = new URLSearchParams(location.search)
const scenario = params.get('scenario') || 'multi'

initLocale()
setTheme('light')
installIdleScrollbar()

const livePage: Artifact = {
  id: 'art-page-live',
  name: 'page.html',
  kind: 'html',
  sessionId: 'run-version-e2e',

  sizeBytes: 64,
  createdAt: '2026-08-21T12:00:00Z',
  revision: scenario === 'single' ? 1 : 2,
  content: '<!doctype html><html><body style="font-family:sans-serif;padding:24px"><h1 id="mark-latest">最新稿 v2</h1><p>产物页版本切换验收</p></body></html>',
}

const planJson: Artifact = {
  id: 'art-plan',
  name: 'plan.json',
  kind: 'json',
  sessionId: 'run-version-e2e',

  sizeBytes: 32,
  createdAt: '2026-08-21T12:00:00Z',
  revision: 1,
}

const historicalHtml = '<!doctype html><html><body style="font-family:sans-serif;padding:24px;background:#fef3c7"><h1 id="mark-v1">历史稿 v1</h1><p>只读预览</p></body></html>'

api.artifactVersions = async (id) => {
  if (scenario === 'versions-error') throw new Error('Version list unavailable')
  if (id === planJson.id && params.has('history')) {
    return [{ artifactId: id, revision: 1, kind: 'text', sizeBytes: 32, createdAt: '2026-08-20T12:00:00Z' }]
  }
  return id === livePage.id && scenario !== 'single'
    ? [{ artifactId: id, revision: 1, sizeBytes: historicalHtml.length, createdAt: '2026-08-20T12:00:00Z' }]
    : []
}
api.artifactVersionContent = async (id, revision) => {
  if (id === planJson.id && params.has('history') && revision === 1) {
    return { artifactId: id, revision, kind: 'text', sizeBytes: 32, createdAt: planJson.createdAt, content: '{"type":"excalidraw","elements":[]}' }
  }
  if (id !== livePage.id || revision !== 1) throw new Error('Unknown artifact version')
  return {
    artifactId: id,
    revision,
    kind: 'html',
    sizeBytes: historicalHtml.length,
    createdAt: '2026-08-20T12:00:00Z',
    content: historicalHtml,
  }
}

;(api as { artifactContent: (id: string) => Promise<Artifact & { content: string }> }).artifactContent =
  async (id: string) => {
    if (id === planJson.id) {
      return { ...planJson, content: JSON.stringify({ title: '计划', goals: [] }, null, 2) }
    }
    return { ...livePage, content: String(livePage.content) }
  }
;(api as { artifactDownloadUrl: (id: string) => string }).artifactDownloadUrl = (id: string) =>
  `http://127.0.0.1:9/api/artifacts/${id}/download`

const App = defineComponent({
  name: 'ArtifactsPageVersionHarness',
  setup() {
    const artifact = ref<Artifact | null>(
      scenario === 'external' ? { ...planJson, kind: 'text', revision: params.has('history') ? 2 : 1, name: 'plan.excalidraw' }
        : scenario === 'json' ? planJson : livePage,
    )

    return () =>
      h(
        'div',
        {
          class: 'mx-auto flex h-[720px] max-w-4xl flex-col border border-line bg-surface',
          'data-testid': 'artifacts-version-harness-root',
          'data-scenario': scenario,
        },
        [
          h('div', { class: 'border-b border-line px-3 py-2 text-sm text-txt2' }, [
            `scenario=${scenario} · 产物页 page.html 版本切换浏览器验收`,
          ]),
          h(ArtifactPreview, {
            artifact: artifact.value,
            hideDelete: scenario === 'single',
            fixedRevision: params.has('pinned') ? 1 : undefined,
            onSaved: () => {
              if (scenario === 'external' && artifact.value) artifact.value = { ...artifact.value, revision: (artifact.value.revision ?? 1) + 1 }
            },
          }),
        ],
      )
  },
})

createApp(App).use(i18n).mount('#app')
