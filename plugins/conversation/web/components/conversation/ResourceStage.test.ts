// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { selectedPlugins } from '@/plugins/api/product'
import { stageLinksFor } from '../../lib/conversation/stageLinks'
import ResourceStage from './ResourceStage.vue'

const preview = { sessionId: 's1', kind: 'port', port: 5173, healthy: true, proxyUrl: '/preview/s1/5173/' }

function mountResources() {
  return mount(ResourceStage, {
    props: { sessionId: 's1', registeredPreview: preview },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })],
      stubs: {
        AppPreviewPanel: {
          props: ['registeredPreview', 'shared', 'sandboxPaused', 'sandboxWaking', 'sandboxUnavailable'],
          emits: ['resume'],
          template: `<button v-if="sandboxPaused" data-testid="wake-app" :disabled="sandboxWaking" @click="$emit('resume')" />
            <div v-else data-testid="app" :data-shared="shared">{{ sandboxUnavailable?.kind || registeredPreview.proxyUrl }}</div>`,
        },
        SandboxStageSurface: { props: ['kind'], template: '<div data-testid="surface">{{ kind }}</div>' },
        SandboxPausedPlaceholder: { template: '<button data-testid="resume" @click="$emit(\'resume\')" />' },
        NovncPreviewPanel: { props: ['openRequest'], template: '<div data-testid="browser">{{ openRequest?.url }}</div>' },
        ResourceCardIllustration: true, Icon: true,
      },
    },
  })
}

afterEach(() => vi.unstubAllGlobals())

describe('resource-only conversation stage', () => {
  it('keeps the ordinary app preview, refuses file actions and clears state on session changes', async () => {
    const fetcher = vi.fn()
    vi.stubGlobal('fetch', fetcher)
    const w = mountResources()
    try {
      const stage = stageLinksFor('s1')!
      expect(stage.hasArtifact('old.html')).toBe(false)
      stage.openArtifact('old.html')
      expect(stage.openUrl?.('http://localhost:8080')).toBe(false)
      expect(stage.canOpenPreview()).toBe(true)
      stage.openPreview()
      await flushPromises()
      expect(w.get('[data-testid="app"]').text()).toBe(preview.proxyUrl)
      await w.setProps({ shared: true })
      expect(w.get('[data-testid="app"]').attributes('data-shared')).toBe('true')
      await w.setProps({ sessionId: 's2', registeredPreview: null })
      expect(stageLinksFor('s1')).toBeNull()
      expect(stageLinksFor('s2')?.canOpenPreview()).toBe(false)
      expect(w.find('[data-testid="app"]').exists()).toBe(false)
      expect(w.find('[data-testid="resource-card-app"]').exists()).toBe(false)
      expect(fetcher).not.toHaveBeenCalled()
    } finally { w.unmount() }
    expect(stageLinksFor('s2')).toBeNull()
  })

  it('forwards the port preview status and wake action without the artifact panel', async () => {
    const w = mountResources()
    try {
      await w.setProps({ shared: true, sandboxUnavailable: { id: 7, kind: 'unknown' } })
      await w.get('[data-testid="resource-card-app"]').trigger('click')
      expect(w.get('[data-testid="app"]').text()).toBe('unknown')
      await w.setProps({ sandboxPaused: true, sandboxUnavailable: { id: 7, kind: 'stopped' } })
      await w.get('[data-testid="wake-app"]').trigger('click')
      expect(w.emitted('resume')).toHaveLength(1)
      await w.setProps({ sandboxWaking: true })
      expect(w.get('[data-testid="wake-app"]').attributes('disabled')).toBeDefined()
      await w.setProps({ sandboxPaused: false, sandboxWaking: false, sandboxUnavailable: undefined, sandbox: { id: 7 } })
      expect(w.get('[data-testid="app"]').attributes('data-shared')).toBe('true')
      expect(w.get('[data-testid="app"]').text()).toBe(preview.proxyUrl)
    } finally { w.unmount() }
  })

  it('preserves the terminal, sandbox resume control, logs and browser actions', async () => {
    const hasDesktop = selectedPlugins.has('desktop-browser')
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ mode: 'browser' })))
    vi.stubGlobal('fetch', fetcher)
    const w = mountResources()
    try {
      await w.setProps({ sandbox: { id: 7 }, sandboxPaused: true })
      await w.get('[data-testid="resource-card-terminal"]').trigger('click')
      await w.get('[data-testid="resume"]').trigger('click')
      expect(w.emitted('resume')).toHaveLength(1)
      await w.setProps({ sandboxPaused: false })
      expect(w.get('[data-testid="surface"]').text()).toBe('terminal')
      expect(stageLinksFor('s1')?.openUrl?.('http://localhost:3000')).toBe(hasDesktop)
      await flushPromises()
      if (hasDesktop) {
        expect(w.get('[data-testid="browser"]').text()).toBe('http://localhost:3000')
      } else {
        expect(w.find('[data-testid="browser"]').exists()).toBe(false)
        expect(fetcher).not.toHaveBeenCalled()
      }
      await w.get('nav button').trigger('click')
      await w.get('[data-testid="resource-card-log"]').trigger('click')
      expect(w.findAll('[data-testid="surface"]').map(node => node.text())).toEqual(['terminal', 'log'])
    } finally { w.unmount() }
  })
})
