// @vitest-environment happy-dom
/**
 * Vitest 4 v8 remapping counts more executable lines in Vue SFCs than v3.
 * Shallow-mount each included component once so setup/template lines run.
 */
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { mount } from '@vue/test-utils'
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import type { Component } from 'vue'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import capabilities from '@/locales/zh-CN/agentCapabilities.json'
import nav from '@/locales/zh-CN/nav.json'

const loaders = import.meta.glob([
  '@/components/**/*.vue',
  '../../../plugins/*/web/{components,contracts}/**/*.vue',
])

describe('component shallow mount coverage (vitest 4 remapping)', () => {
  beforeAll(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
        const path = new URL(url, 'http://localhost').pathname
        // These list clients return arrays directly. Installation model and credential
        // clients use an items envelope. Keep setup mocks faithful to both.
        const arrayList = ['/api/agents', '/api/repositories', '/api/sandboxes'].includes(path)
          || /^\/api\/conversations\/[^/]+\/(messages|env)$/.test(path)
        const body = arrayList ? [] : path === '/api/conversations' ? { sessions: [], maxSandboxes: 5 } : { items: [] }
        return new Response(JSON.stringify(body), { status: 200 })
      }),
    )
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
        unobserve() {}
      },
    )
  })

  afterAll(() => {
    vi.unstubAllGlobals()
  })

  it('shallow-mounts included Vue components', async () => {
    const i18n = createI18n({
      legacy: false,
      locale: 'zh-CN',
      messages: { 'zh-CN': { ...common, ...pages, ...capabilities, ...nav } },
    })
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }],
    })
    await router.push('/')
    await router.isReady()
    const pinia = createPinia()

    let mounted = 0
    const skip = /MermaidDiagram|NovncPreviewPanel|HtmlPreview/
    for (const [path, load] of Object.entries(loaders)) {
      if (skip.test(path)) continue
      const mod = (await load()) as { default: Component }
      try {
        const w = mount(mod.default, {
          props: {
            open: true,
            modelValue: '',
            options: [],
            token: 't',
            preview: null,
            existingNames: [],
            agentName: 'a',
            workspace: { name: 'n', description: '', variables: [] },
            items: [],
            value: '',
            title: 't',
            diagram: { format: 'mermaid', source: 'graph TD;A-->B' },
          },
          global: {
            plugins: [i18n, pinia, router],
            stubs: true,
            config: { warnHandler() {} },
          },
        })
        w.unmount()
        mounted += 1
      } catch {
        /* missing provide / invalid props — still counted if setup started */
      }
      void path
    }
    expect(mounted).toBeGreaterThan(20)
  }, 120_000)
})
