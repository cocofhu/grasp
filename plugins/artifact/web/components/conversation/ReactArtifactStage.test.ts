// @vitest-environment happy-dom
import { defineComponent, shallowRef } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import enCommon from '@/locales/en/common.json'
import enPages from '@/locales/en/pages.json'
import { selectedPlugins } from '@/plugins/api/product'
import { getFeatures } from '@/plugins/api/features'
import type { Artifact } from '@/plugins/api/shared/types'
import { ensureConversationDrawer, resetConversationDrawers, stageLinksFor } from '@plugins/conversation/web/contracts/artifact-host'
import { sidebarKey, type SidebarStage } from '@plugins/conversation/web/contracts/sidebar'
import ReactArtifactStage from './ReactArtifactStage.vue'
import ArtifactCardThumbnail from './ArtifactCardThumbnail.vue'
import Icon from '@/components/ui/Icon.vue'
import { api } from '../../lib/api/api'

vi.mock('../../lib/api/api', () => ({
  api: {
    sessionArtifactPage: vi.fn(),
    sessionArtifactText: vi.fn(),
    sessionArtifactUrl: (session: string, id: string, revision: number) => `/session/${session}/${id}/${revision}`,
    artifactRawUrl: (id: string, revision: number) => `/raw/${id}/${revision}`,
    artifactContent: vi.fn(async () => ({
      id: 'thumb',
      name: 'thumb.html',
      kind: 'html',
      sessionId: 'run-1',
      sizeBytes: 18,
      createdAt: '2026-08-01T00:00:00Z',
      content: '<html>thumb</html>',
    })),
    artifactVersions: vi.fn(async () => []),
    artifactVersionContent: vi.fn(async () => ({
      artifactId: 'live',
      revision: 1,
      sizeBytes: 8,
      createdAt: '2026-08-01T00:00:00Z',
      content: '<p>old</p>',
    })),
  },
}))

vi.mock('@plugins/conversation/web/contracts/client', () => ({
  api: { sessionPreview: vi.fn(async () => ({ preview: null })) },
}))

vi.mock('@plugins/sandbox/web/contracts/client', () => ({
  api: {
    sandboxLog: vi.fn(async () => ({ content: 'stdout line', live: true, found: true })),
    sandboxIdeUrl: (id: number) => `about:blank#ide-${id}`,
    sandboxTerminalWsUrl: (id: number, sessionId: string) => `ws://test.local/sandboxes/${id}/terminal?sessionId=${sessionId}`,
  },
}))

vi.mock('@xterm/xterm', () => {
  class Terminal {
    cols = 80
    rows = 24
    loadAddon() {}
    open() {}
    write() {}
    dispose() {}
    onData() {
      return { dispose() {} }
    }
  }
  return { Terminal }
})

vi.mock('@xterm/addon-fit', () => {
  class FitAddon {
    fit() {}
  }
  return { FitAddon }
})

vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

const hasDesktop = selectedPlugins.has('desktop-browser')
const sandboxCards = hasDesktop ? ['ide', 'terminal', 'browser'] : ['ide', 'terminal']
const fixedCards = [...sandboxCards, 'log']
const appCardIds = [...sandboxCards, 'app', 'log'].map(id => `react-artifact-card-${id}`)

function cardTestIds(wrapper: { findAll: (selector: string) => { attributes: (name: string) => string | undefined }[] }) {
  return wrapper
    .findAll('[data-testid^="react-artifact-card-"]')
    .map((c) => c.attributes('data-testid'))
    .filter((id) => id && id !== 'react-artifact-card-readonly' && !id.includes('summary') && !id.includes('version'))
}

function i18n(locale: 'zh-CN' | 'en' = 'zh-CN') {
  return createI18n({
    legacy: false,
    locale,
    messages: {
      'zh-CN': { ...common, ...pages },
      en: { ...enCommon, ...enPages },
    },
  })
}

function art(partial: Partial<Artifact> & Pick<Artifact, 'id' | 'name'>): Artifact {
  return {
    kind: 'json',
    sessionId: 'run-1',
    sizeBytes: 12,
    createdAt: '2026-08-01T00:00:00Z',
    revision: 1,
    ...partial,
  }
}

const stubs = {
  Icon: true,
  HtmlPreview: true,
  NovncPreviewPanel: defineComponent({
    props: { sandboxId: Number, inspectable: Boolean, openRequest: Object },
    template: '<div data-testid="novnc-stub" :data-inspectable="inspectable ? \'1\' : \'0\'" :data-open-url="openRequest?.url" :data-open-seq="openRequest?.seq" />',
  }),
  ArtifactPreview: defineComponent({
    props: {
      artifact: Object,
      previewActive: { type: Boolean, default: true },
    },
    template:
      '<div data-testid="artifact-preview" :data-preview-active="previewActive ? \'1\' : \'0\'">{{ artifact?.name }}{{ artifact?.content ? \'|\' + artifact.content : \'\' }}</div>',
  }),
  AppPreviewPanel: defineComponent({
    props: { sessionId: String, shared: Boolean },
    emits: ['pick', 'stagedPick'],
    template:
      '<div data-testid="app-preview-stub" :data-shared="shared">' +
      '<button type="button" data-testid="app-preview-pick" @click="$emit(\'pick\', { selector: \'#hero\', tagName: \'DIV\', outerHTML: \'<div id=hero></div>\', url: \'http://app/\' })">pick</button>' +
      '</div>',
  }),
  PublicAppPreviewPanel: defineComponent({
    template: '<div data-testid="public-app-preview-stub" />',
  }),
}

// Each case gets its own persisted stage. Remounts within the case share it.
let testSessionId: string
beforeEach(({ task }) => {
  testSessionId = 'run-' + task.id
  if (hasDesktop) vi.spyOn(getFeatures().desktop!, 'status').mockResolvedValue({ mode: 'browser' })
})
afterEach(() => vi.restoreAllMocks())

describe('ReactArtifactStage', () => {
  beforeEach(() => {
    resetConversationDrawers()
    vi.mocked(api.artifactContent).mockImplementation(async () =>
      art({ id: 'thumb', name: 'thumb.html', kind: 'html', content: '<html>thumb</html>' }),
    )
    vi.mocked(api.artifactVersions).mockResolvedValue([])
    vi.mocked(api.artifactVersionContent).mockResolvedValue({
      artifactId: 'live',
      revision: 1,
      sizeBytes: 8,
      createdAt: '2026-08-01T00:00:00Z',
      content: '<p>old</p>',
    })
  })
  afterEach(() => {
    resetConversationDrawers()
    document.body.innerHTML = ''
  })

  function mockTwoVersions(v1Content = '<p>old</p>') {
    vi.mocked(api.artifactVersions).mockResolvedValue([
      {
        artifactId: 'live',
        revision: 1,
        sizeBytes: v1Content.length,
        createdAt: '2026-08-01T00:00:00Z',
      },
    ])
    vi.mocked(api.artifactVersionContent).mockResolvedValue({
      artifactId: 'live',
      revision: 1,
      sizeBytes: v1Content.length,
      createdAt: '2026-08-01T00:00:00Z',
      content: v1Content,
    })
  }

  it('keeps the standalone catalog from loading image and video files alongside a JSON summary', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sessionId: testSessionId, remoteKind: 'off',
        artifacts: [
          art({ id: 'report', name: 'report.json', content: '{"title":"Report","image":"shot.png"}' }),
          art({ id: 'shot', name: 'shot.png', kind: 'image', local: true }),
          art({ id: 'film', name: 'film.mp4', kind: 'video', local: true }),
        ],
      },
      global: { plugins: [i18n()], stubs },
    })
    try {
      expect(wrapper.get('[data-testid="react-artifact-card-summary"]').text()).toBe('Report')
      expect(wrapper.findAll('.artifact-file-card')).toHaveLength(3)
      expect(wrapper.find('.artifact-card-cover img, .artifact-card-cover video').exists()).toBe(false)
      expect(wrapper.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('keeps scoped thumbnails and open tabs separate across revocation of a same-name revision', async () => {
    const shared = art({ id: 'a', sessionId: 'producer', name: 'page.html', kind: 'html', shared: true })
    const local = art({ id: 'b', name: 'page.html', kind: 'html', local: true })
    const text = vi.mocked(api.sessionArtifactText).mockImplementation(async (session, id, revision) =>
      `<title>${session}-${id}-v${revision}</title>`,
    )
    vi.mocked(api.artifactContent).mockClear()
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [local, shared, { ...shared, revision: 2 }], sessionId: 'run-1', remoteKind: 'off' },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    const cards = () => wrapper.findAll('.artifact-file-card')
    expect(cards().map(card => card.get('[data-testid="react-artifact-card-summary"]').text())).toEqual([
      'run-1-b-v1', 'run-1-a-v1', 'run-1-a-v2',
    ])
    expect(text).toHaveBeenCalledTimes(3)
    expect(api.artifactContent).not.toHaveBeenCalled()
    const tabs = () => wrapper.findAll('[data-testid="react-artifact-tab-page.html"]')
    expect(tabs()).toHaveLength(0)
    await cards()[1]!.trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await cards()[2]!.trigger('click')
    expect(tabs().map(tab => tab.attributes('aria-selected'))).toEqual(['false', 'true'])
    await wrapper.setProps({ artifacts: [local, { ...shared, shared: false, referenced: true, ref: 'saved' }] })
    await flushPromises()
    expect(tabs()).toHaveLength(1)
    expect(tabs()[0]!.text()).toContain('v1')
    expect(cards()).toHaveLength(2)
    expect(cards()[1]!.text()).toContain('run-1-a-v1')
    expect(cards()[1]!.text()).toContain('引用')
    wrapper.unmount()
  })

  it('paginates by cursor and discards obsolete search results and rows outside the snapshot', async () => {
    const rows = Array.from({ length: 25 }, (_, i) =>
      art({ id: String(i), sessionId: 'producer', name: `${i}.txt`, kind: 'text', shared: true }),
    )
    const page = vi.mocked(api.sessionArtifactPage).mockReset()
      .mockResolvedValueOnce({ items: rows.slice(0, 24), nextCursor: 'at-23' })
      .mockResolvedValueOnce({ items: rows.slice(23), nextCursor: '' })
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: rows, sessionId: testSessionId, remoteKind: 'off' },
      global: { plugins: [i18n()], stubs },
    })
    const files = () => wrapper.findAll('.artifact-file-card').map(card => card.attributes('data-artifact-id'))
    await flushPromises()
    expect(files()).toHaveLength(24)
    await wrapper.get('[data-testid="artifact-grid-more"]').trigger('click')
    await flushPromises()
    expect(page.mock.calls[1]![1].get('cursor')).toBe('at-23')
    expect(files()).toEqual(rows.map(row => row.id))
    expect(wrapper.find('[data-testid="artifact-grid-more"]').exists()).toBe(false)
    let finish!: (result: { items: Artifact[]; nextCursor: string }) => void
    page.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ items: [rows[2]!, { ...rows[2]!, revision: 3 }], nextCursor: '' })
    await wrapper.get('[data-testid="artifact-grid-search"]').setValue('2.txt')
    await wrapper.get('[data-testid="artifact-grid-source-trigger"]').trigger('click')
    const shared = document.querySelector<HTMLButtonElement>('[data-testid="artifact-source-shared"]')!
    expect(shared.getAttribute('aria-selected')).toBe('false')
    shared.click()
    await flushPromises()
    expect(document.querySelector('[data-testid="artifact-grid-source-panel"]')).toBeNull()
    expect(wrapper.get('[data-testid="artifact-grid-source-trigger"]').text()).toContain('分享')
    expect(page.mock.calls[2]![2].aborted).toBe(true)
    expect(Object.fromEntries(page.mock.calls[3]![1])).toEqual({ limit: '24', q: '2.txt', source: 'shared' })
    finish({ items: rows, nextCursor: 'obsolete' })
    await flushPromises()
    expect(files()).toEqual(['2'])
    expect(wrapper.find('[data-testid="artifact-grid-more"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('defaults to session artifacts grid, then opens a named preview tab on card click (g2.1)', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-preview"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-preview-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-grid"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="hard-load-layer"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="artifact-preview"]').exists()).toBe(false)
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-grid"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="artifact-preview"]').text()).toBe('research.json')
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('false')
    wrapper.unmount()
  })

  it('lets the chat open its artifacts and preview through stage links', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: 'run-links',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    const links = stageLinksFor('run-links')!
    expect(links.hasArtifact('research.json')).toBe(true)
    expect(links.hasArtifact('missing.json')).toBe(false)
    expect(links.canOpenPreview()).toBe(false)
    links.openPreview()
    links.openArtifact('research.json')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
    expect(stageLinksFor('run-links')).toBeNull()
  })

  it('opens a chat url only when the sandbox browser is available', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [], sessionId: 'run-open-url', sandbox: { id: 7 } },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    const links = stageLinksFor('run-open-url')!
    expect(links.openUrl?.('http://127.0.0.1:5173/')).toBe(hasDesktop)
    await flushPromises()
    if (hasDesktop) {
      expect(wrapper.get('[data-testid="react-artifact-tab-browser"]').attributes('aria-selected')).toBe('true')
      const novnc = wrapper.get('[data-testid="react-artifact-preview-browser"] [data-testid="novnc-stub"]')
      expect(novnc.attributes('data-open-url')).toBe('http://127.0.0.1:5173/')
      links.openUrl?.('http://127.0.0.1:5173/')
      await flushPromises()
      expect(novnc.attributes('data-open-seq')).toBe('2')
      wrapper.findComponent(stubs.NovncPreviewPanel).vm.$emit('open-sent')
      await flushPromises()
      expect(novnc.attributes('data-open-url')).toBeUndefined()
    } else {
      expect(wrapper.find('[data-testid="react-artifact-tab-browser"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
    }
    wrapper.unmount()

    const hidden = mount(ReactArtifactStage, {
      props: { artifacts: [], sessionId: 'run-open-url-off', sandbox: { id: 7 }, hideAppPreview: true },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(stageLinksFor('run-open-url-off')!.openUrl?.('http://127.0.0.1:5173/')).toBe(false)
    hidden.unmount()
  })

  it('keeps session artifact cards compact instead of stretching the row (g1.1 / g1.2 / g2.2)', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: 'run-compact',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()

    const scroller = wrapper.get('[data-testid="react-artifact-grid"]')
    expect(scroller.classes()).toEqual(expect.arrayContaining(['overflow-y-auto', 'p-4']))
    expect(scroller.classes()).not.toContain('overflow-hidden')

    const layout = scroller.get('.grid')
    const layoutClass = layout.attributes('class') || ''
    expect(layoutClass).not.toContain('auto-rows-fr')
    expect(layoutClass).not.toContain('h-full')
    expect(layoutClass).toContain('gap-3')
    expect(layoutClass).toContain('minmax(176px,1fr)')

    for (const id of [...sandboxCards, 'research.json']) {
      const card = wrapper.get(`[data-testid="react-artifact-card-${id}"]`)
      const cardClass = card.attributes('class') || ''
      expect(cardClass).toContain('rounded-lg')
      expect(cardClass).toContain('border')
      expect(cardClass).toContain('border-line')
      expect(cardClass).toContain('hover:border-line-strong')
      expect(cardClass).not.toContain('h-full')
      const thumb = card.element.firstElementChild as HTMLElement
      expect(thumb.className).toContain('h-[110px]')
      expect(thumb.className).not.toContain('flex-1')
    }

    wrapper.unmount()
  })

  it('adds another preview tab instead of replacing the open one', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [
          art({ id: 'a1', name: 'research.json', kind: 'json' }),
          art({ id: 'a2', name: 'plan.json', kind: 'json' }),
        ],
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-plan.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-plan.json"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('false')
    const previews = wrapper.findAll('[data-testid="artifact-preview"]')
    expect(previews.map((n) => n.text())).toEqual(['research.json', 'plan.json'])
    wrapper.unmount()
  })

  it.each([false, true])('pins the previous head in the same poll as an update (late history: %s)', async (late) => {
    const a = art({ id: 'demo', name: 'demo.txt', kind: 'text', local: true })
    let finish!: () => void
    const history = vi.mocked(api.artifactVersions).mockClear()
      .mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve([]) }))
      .mockResolvedValueOnce([{ artifactId: a.id, revision: 1, createdAt: a.createdAt, sizeBytes: 5 }])
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [a], sessionId: testSessionId, remoteKind: 'off' },
      global: { plugins: [i18n()], stubs },
    })
    await wrapper.get('[data-testid="react-artifact-card-demo.txt"]').trigger('click')
    if (!late) finish()
    await flushPromises()
    await wrapper.setProps({ artifacts: [{ ...a, revision: 2 }], previewArtifact: { artifactId: a.id, revision: 1 } })
    await flushPromises()
    const preview = () => wrapper.getComponent(stubs.ArtifactPreview).props('artifact')
    expect(preview()).toMatchObject({ id: 'demo', revision: 1, sizeBytes: 5 })
    if (late) finish()
    await flushPromises()
    expect(preview()).toMatchObject({ id: 'demo', revision: 1 })
    expect(wrapper.find('[data-testid="react-artifact-version-chip-btn-demo.txt"]').exists()).toBe(true)
    expect(history).toHaveBeenCalledTimes(2)
    expect(history).toHaveBeenLastCalledWith('demo', { session: testSessionId })
    wrapper.unmount()
  })

  it.each([true, false])('keeps the open editor while a pin resolves and releases it on removal (available: %s)', async available => {
    const a = art({ id: 'draft', name: 'plan.draw', kind: 'file', local: true, revision: 2 })
    let finish!: () => void
    vi.mocked(api.artifactVersions).mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve(available ? [{ artifactId: a.id, revision: 1, createdAt: a.createdAt, sizeBytes: 5 }] : [])
    }))
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [a], sessionId: testSessionId, remoteKind: 'off' },
      global: { plugins: [i18n()], stubs },
    })
    const open = () => wrapper.get('[data-testid="react-artifact-card-plan.draw"]').trigger('click')
    await open()
    const editor = () => wrapper.getComponent(stubs.ArtifactPreview)
    const original = editor().vm
    await wrapper.setProps({ previewArtifact: { artifactId: a.id, revision: 1 } })
    // No stale live content may be visible under the pinned revision's label.
    expect(wrapper.find('[data-testid="artifact-preview"]').exists()).toBe(false)
    finish()
    await flushPromises()
    if (available) expect(editor().props('artifact')).toMatchObject({ revision: 1 })
    else expect(wrapper.find('[data-testid="artifact-preview"]').exists()).toBe(false)
    await wrapper.setProps({ previewArtifact: null })
    await flushPromises()
    expect(editor().props('artifact')).toMatchObject({ revision: 2 })
    expect(editor().vm === original).toBe(true)
    await wrapper.setProps({ artifacts: [] })
    await wrapper.setProps({ artifacts: [a] })
    await open()
    expect(editor().vm === original).toBe(false)
    wrapper.unmount()
  })

  it('opens the exact pinned file when another name differs only by a leading space', async () => {
    const name = ' report.html'
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'old', name: 'report.html' }), art({ id: 'new', name })],
        previewArtifact: { artifactId: 'new' },
        sessionId: 'exact-pin',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab- report.html"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-report.html"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('keeps a fixed revision across edits and switches same-name tabs and revisions by ID', async () => {
    const name = 'demo.html'
    const first = art({ id: 'a', name, kind: 'html', revision: 1, content: '<p>A1</p>' })
    const other = art({ id: 'b', name, kind: 'html', revision: 1, content: '<p>B1</p>' })
    const pin = { artifactId: first.id, revision: 1 }
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [other, first], previewArtifact: pin, sessionId: 'run-twins' },
      global: { plugins: [i18n()], stubs },
    })
    const render = (id: string) => wrapper.get(`[data-testid="react-artifact-preview-demo.html"][data-artifact-id="${id}"]`).text()
    await flushPromises()
    expect(render('a')).toContain('A1')
    const edited = { ...first, content: '<p>A2</p>', revision: 2 }
    await wrapper.setProps({ artifacts: [edited, other], previewArtifact: { ...pin } })
    await flushPromises()
    expect(render('a')).toBe('demo.html|<p>A1</p>')
    await wrapper.setProps({ previewArtifact: { artifactId: other.id } })
    expect(render('b')).toContain('B1')
    expect(wrapper.findAll('[data-testid="react-artifact-tab-demo.html"]')).toHaveLength(2)
    await wrapper.setProps({ previewArtifact: { artifactId: first.id, revision: 2 } })
    await flushPromises()
    expect(render('a')).toContain('A2')
    await wrapper.setProps({ previewArtifact: { artifactId: first.id } })
    await wrapper.setProps({ artifacts: [{ ...edited, revision: 3, content: '<p>A3</p>' }, other] })
    expect(render('a')).toContain('A3')
    await wrapper.setProps({ artifacts: [other] })
    expect(wrapper.findAll('[data-testid="react-artifact-tab-demo.html"]')).toHaveLength(1)
    expect(render('b')).toContain('B1')
    wrapper.unmount()
  })

  it('reads the archive when a pin becomes historical during loading and never substitutes the live body', async () => {
    const a = art({ id: 'live', name: 'demo.html', kind: 'html', revision: 1 })
    const changed = { ...a, revision: 2, content: '<p>changed</p>' }
    vi.mocked(api.artifactContent).mockResolvedValueOnce(changed)
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [a], previewArtifact: { artifactId: a.id, revision: 1 }, sessionId: 'run-race' },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="artifact-preview"]').text()).toContain('<p>old</p>')
    vi.mocked(api.artifactVersionContent).mockRejectedValueOnce(new Error('unavailable'))
    await wrapper.setProps({ artifacts: [{ ...changed, revision: 3 }], previewArtifact: { artifactId: a.id, revision: 2 } })
    await flushPromises()
    expect(wrapper.find('[data-testid="artifact-preview"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-preview-demo.html"]').text()).toContain('加载失败')
    expect(wrapper.text()).not.toContain('changed')
    wrapper.unmount()
  })

  it('pins a preview tab when previewArtifact is set without dropping other open tabs', async () => {
    const first = art({ id: 'a1', name: 'page.html', kind: 'html', revision: 1, updatedAt: 't1' })
    const note = art({ id: 'a2', name: 'research.json', kind: 'json' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [first, note],
        previewArtifact: { artifactId: 'a1' },
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-page.html"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    await wrapper.setProps({
      artifacts: [{ ...first, revision: 2, updatedAt: 't2', sizeBytes: 99 }, note],
      previewArtifact: { artifactId: 'a1' },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="react-artifact-preview-page.html"]').text()).toContain('page.html')
    wrapper.unmount()
  })

  it('keeps the tab bar when a single visual page is pinned', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'page.html', kind: 'html' })],
        previewArtifact: { artifactId: 'a1' },
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tabs"]').isVisible()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').text()).toContain('产物')
    expect(wrapper.get('[data-testid="react-artifact-tab-page.html"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('opens a pinned tab when the artifact arrives after previewArtifact while still on the grid', async () => {
    const note = art({ id: 'a2', name: 'research.json', kind: 'json' })
    const page = art({ id: 'a1', name: 'page.html', kind: 'html', revision: 1 })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [note],
        previewArtifact: { artifactId: 'a1' },
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-preview"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="hard-load-layer"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(false)
    await wrapper.setProps({ artifacts: [note, page], previewArtifact: { artifactId: 'a1' } })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-page.html"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('does not steal focus when a pinned artifact arrives after the user opened another tab', async () => {
    const note = art({ id: 'a2', name: 'research.json', kind: 'json' })
    const page = art({ id: 'a1', name: 'page.html', kind: 'html', revision: 1 })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [note],
        previewArtifact: { artifactId: 'a1' },
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    await wrapper.setProps({ artifacts: [note, page], previewArtifact: { artifactId: 'a1' } })
    await flushPromises()
    // Pin must still appear on the tab bar (g2.1); focus stays on the open tab.
    expect(wrapper.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="react-artifact-tab-page.html"]').attributes('aria-selected')).toBe('false')
    expect(wrapper.get('[data-testid="react-artifact-tab-unread-page.html"]').attributes('data-unread')).toBe('new')
    expect(wrapper.get('[data-testid="react-artifact-tab-unread-page.html"]').text()).toBe('新')
    wrapper.unmount()
  })

  it('does not steal focus when an unrelated artifact is added under the same pin', async () => {
    const page = art({ id: 'a1', name: 'page.html', kind: 'html' })
    const note = art({ id: 'a2', name: 'research.json', kind: 'json' })
    const extra = art({ id: 'a3', name: 'plan.json', kind: 'json' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [page, note],
        previewArtifact: { artifactId: 'a1' },
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-page.html"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await wrapper.setProps({ artifacts: [page, note, extra], previewArtifact: { artifactId: 'a1' } })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('closes a preview tab and keeps the remaining one', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [
          art({ id: 'a1', name: 'research.json', kind: 'json' }),
          art({ id: 'a2', name: 'plan.json', kind: 'json' }),
        ],
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-plan.json"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-close-plan.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-plan.json"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('opens a browser tab from the session card without replacing artifact tabs', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sandbox: { id: 42 },
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-card-browser"]').exists()).toBe(hasDesktop)
    expect(wrapper.text()).not.toContain('远程桌面')
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    if (hasDesktop) {
      await wrapper.get('[data-testid="react-artifact-card-browser"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(true)
      expect(wrapper.get('[data-testid="react-artifact-tab-browser"]').attributes('aria-selected')).toBe('true')
      expect(wrapper.get('[data-testid="novnc-stub"]').attributes('data-inspectable')).toBe('0')
      await wrapper.get('[data-testid="react-artifact-tab-close-browser"]').trigger('click')
      expect(wrapper.find('[data-testid="react-artifact-tab-browser"]').exists()).toBe(false)
    } else {
      expect(wrapper.find('[data-testid="react-artifact-card-computer"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(true)
      await wrapper.get('[data-testid="react-artifact-tab-research.json"]').trigger('click')
    }
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('keeps the selected fixed cards on an empty grid and opens the container log once', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sandbox: { id: 42 }, sandboxLogId: 42,
        artifacts: [],
        sessionId: 'run-fixed-empty',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-grid-empty"]').exists()).toBe(false)
    const hint = wrapper.get('[data-testid="react-artifact-grid-empty-hint"]')
    expect(hint.text()).toContain('产物')
    expect(hint.text()).toContain('本次会话还没有产物')
    expect(wrapper.text()).not.toContain('远程桌面')
    expect(wrapper.find('[data-testid="react-artifact-card-app"]').exists()).toBe(false)
    const title = (id: string) => wrapper.get(`[data-testid="react-artifact-card-${id}"]`).text()
    expect(title('ide')).toContain('IDE')
    expect(title('ide')).toContain('沙箱 IDE')
    expect(title('terminal')).toContain('Terminal')
    expect(title('terminal')).toContain('沙箱终端')
    if (hasDesktop) {
      expect(title('browser')).toContain('浏览器')
      expect(title('browser')).toContain('沙箱浏览器')
      expect(title('browser')).not.toContain('取点标注')
    }
    expect(title('log')).toContain('日志')
    expect(title('log')).toContain('容器日志 · stdout/stderr')
    for (const id of fixedCards) {
      const card = wrapper.get(`[data-testid="react-artifact-card-${id}"]`)
      expect(card.get('[data-testid="react-artifact-kind-badge"]').text()).toBe('资源')
      expect(card.classes()).toContain('bg-accent-dim/40')
    }

    await wrapper.get('[data-testid="react-artifact-card-log"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-log"]').attributes('aria-selected')).toBe('true')
    const logPane = wrapper.get('[data-testid="react-artifact-preview-log"]')
    expect(logPane.text()).toContain('沙箱容器日志')
    expect(logPane.text()).toContain('stdout line')
    expect(logPane.text()).not.toContain('执行日志')

    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-log"]').trigger('click')
    expect(wrapper.findAll('[data-testid="react-artifact-tab-log"]').length).toBe(1)
    await wrapper.get('[data-testid="react-artifact-tab-close-log"]').trigger('click')
    expect(wrapper.find('[data-testid="react-artifact-tab-log"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('keeps the centered empty state when neither fixed resources nor artifacts exist', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-nothing',
        hideAppPreview: true,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-grid-empty"]').text()).toContain('本次会话还没有产物')
    expect(wrapper.find('[data-testid="react-artifact-grid-empty-hint"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-kind-badge"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('badges both card kinds in one grid and hides the empty hint once an artifact exists', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: 'run-mixed',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(cardTestIds(wrapper)).toEqual([
      ...fixedCards.map(id => `react-artifact-card-${id}`),
      'react-artifact-card-research.json',
    ])
    for (const id of fixedCards) {
      const badge = wrapper.get(`[data-testid="react-artifact-card-${id}"] [data-testid="react-artifact-kind-badge"]`)
      expect(badge.text()).toBe('资源')
      expect(badge.classes()).toContain('bg-accent-dim')
      expect(badge.classes()).toContain('text-accent')
    }
    const artifactCard = wrapper.get('[data-testid="react-artifact-card-research.json"]')
    const artifactBadge = artifactCard.get('[data-testid="react-artifact-kind-badge"]')
    expect(artifactBadge.text()).toBe('产物')
    expect(artifactBadge.classes()).toContain('bg-ok/15')
    expect(artifactBadge.classes()).toContain('text-ok')
    expect(artifactCard.classes()).toContain('bg-surface')
    expect(artifactCard.find('[data-testid="react-artifact-card-readonly"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-grid-empty-hint"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('本次会话还没有产物')

    await wrapper.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    if (hasDesktop) {
      await wrapper.get('[data-testid="react-artifact-card-browser"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="react-artifact-tab-browser"]').attributes('aria-selected')).toBe('true')
      await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    }
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('badges app preview as a resource between browser and log', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'plan.json', kind: 'json' })],
        sessionId: 'run-app-badge',
        shared: true,
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(cardTestIds(wrapper)).toEqual([...appCardIds, 'react-artifact-card-plan.json'])
    expect(
      wrapper.get('[data-testid="react-artifact-card-app"] [data-testid="react-artifact-kind-badge"]').text(),
    ).toBe('资源')
    expect(
      wrapper.get('[data-testid="react-artifact-card-plan.json"] [data-testid="react-artifact-kind-badge"]').text(),
    ).toBe('产物')
    expect(wrapper.find('[data-testid="react-artifact-grid-empty-hint"]').exists()).toBe(false)
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-app"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="app-preview-stub"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="app-preview-stub"]').attributes('data-shared')).toBe('true')
    wrapper.unmount()
  })

  it('uses Resource and Artifact badges in English', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: 'run-en-badges',
        remoteKind: 'off',
      },
      global: { plugins: [i18n('en')], stubs },
    })
    await flushPromises()
    expect(
      wrapper.get('[data-testid="react-artifact-card-ide"] [data-testid="react-artifact-kind-badge"]').text(),
    ).toBe('Resource')
    expect(
      wrapper.get('[data-testid="react-artifact-card-research.json"] [data-testid="react-artifact-kind-badge"]').text(),
    ).toBe('Artifact')
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').text()).toContain('Artifacts')
    wrapper.unmount()

    const empty = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-en-empty',
        remoteKind: 'off',
      },
      global: { plugins: [i18n('en')], stubs },
    })
    await flushPromises()
    const hint = empty.get('[data-testid="react-artifact-grid-empty-hint"]')
    expect(hint.text()).toContain('Artifacts')
    expect(hint.text()).toContain('This chat has no artifacts yet')
    expect(empty.get('[data-testid="react-artifact-card-log"] [data-testid="react-artifact-kind-badge"]').text()).toBe(
      'Resource',
    )
    empty.unmount()
  })

  it('draws distinct decorative resource illustrations and keeps compact glyphs on tabs', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-fixed-glyphs',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs: { ...stubs, Icon: false } },
    })
    await flushPromises()
    const illustrations = fixedCards.map((id) =>
      wrapper.get(`[data-testid="react-artifact-card-${id}"]`).find('svg'),
    )
    expect(new Set(illustrations.map((svg) => svg.element.innerHTML)).size).toBe(fixedCards.length)
    for (const illustration of illustrations) {
      expect(illustration.attributes()).toMatchObject({
        viewBox: '0 0 96 72',
        width: '96',
        height: '72',
        'aria-hidden': 'true',
      })
    }

    for (const id of fixedCards) {
      await wrapper.get(`[data-testid="react-artifact-card-${id}"]`).trigger('click')
      await flushPromises()
      const tab = wrapper.get(`[data-testid="react-artifact-tab-${id}"]`)
      expect(tab.findComponent(Icon).props()).toMatchObject({ name: `stage-${id}`, size: 15 })
      expect(tab.find('svg').attributes('width')).toBe('15')
    }
    wrapper.unmount()
  })

  it('draws the app preview card as its own illustration, distinct from the browser', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-fixed-glyphs-app',
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs: { ...stubs, Icon: false } },
    })
    await flushPromises()
    const app = wrapper.get('[data-testid="react-artifact-card-app"]').find('svg')
    expect(app.attributes()).toMatchObject({ viewBox: '0 0 96 72', width: '96', height: '72' })
    expect(app.find('.resource-bars').exists()).toBe(true)
    expect(app.find('.resource-live').exists()).toBe(true)
    if (hasDesktop) {
      const browser = wrapper.get('[data-testid="react-artifact-card-browser"]').find('svg')
      expect(browser.attributes()).toMatchObject({ viewBox: '0 0 96 72', width: '96', height: '72' })
      expect(browser.find('.resource-select').exists()).toBe(true)
      expect(browser.find('.resource-cursor').exists()).toBe(true)
      expect(browser.element.innerHTML).not.toBe(app.element.innerHTML)
    }
    expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').find('svg').html()).toContain('r="10"')
    wrapper.unmount()
  })

  it('keeps switched panels alive and releases only the closed IDE or terminal', async () => {
    const close = vi.fn()
    const opened = vi.fn()
    vi.stubGlobal('WebSocket', class {
      constructor(url: string) { opened(url) }
      close = close
    })
    const wrapper = mount(ReactArtifactStage, {
      props: { sandbox: { id: 7, hasCodeServer: true }, artifacts: [], sessionId: 'run-close-fixed', remoteKind: 'off' },
      global: { plugins: [i18n()], stubs },
    })
    const click = async (id: string) => {
      await wrapper.get(`[data-testid="react-artifact-${id}"]`).trigger('click')
      await flushPromises()
    }
    try {
      await flushPromises()
      await click('card-terminal')
      await click('tab-grid')
      await click('card-ide')
      await click('tab-terminal')
      expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(true)
      expect(opened).toHaveBeenCalledTimes(1)
      expect(opened).toHaveBeenCalledWith('ws://test.local/sandboxes/7/terminal?sessionId=run-close-fixed')
      await click('tab-close-ide')
      expect(wrapper.find('iframe[title="code-server"]').exists()).toBe(false)
      expect(close).not.toHaveBeenCalled()
      await click('tab-close-terminal')
      expect(close).toHaveBeenCalledTimes(1)
      expect(wrapper.find('[data-testid="react-artifact-preview-terminal"]').exists()).toBe(false)
      await click('card-terminal')
      expect(opened).toHaveBeenCalledTimes(2)
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('uses a no-sandbox message until a sandbox exists, and code-server copy only when the image lacks it', async () => {
    const missing = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-fixed-no-sandbox',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    await missing.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await flushPromises()
    const ide = missing.get('[data-testid="react-artifact-preview-ide"]')
    expect(ide.text()).toContain('当前会话没有可用沙箱，无法打开 IDE。')
    expect(ide.text()).not.toContain('code-server')
    await missing.get('[data-testid="react-artifact-card-terminal"]').trigger('click')
    await flushPromises()
    const term = missing.get('[data-testid="react-artifact-preview-terminal"]')
    expect(term.text()).toContain('当前会话没有可用沙箱，无法打开终端。')
    expect(term.text()).not.toContain('连接已断开')
    missing.unmount()

    const image = mount(ReactArtifactStage, {
      props: {
        sandbox: { id:7,hasCodeServer:false },
        artifacts: [],
        sessionId: 'run-fixed-no-codeserver',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    await image.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await flushPromises()
    expect(image.get('[data-testid="react-artifact-ide-unavailable"]').text()).toContain('code-server')
    expect(image.find('iframe[title="code-server"]').exists()).toBe(false)
    image.unmount()

    const ready = mount(ReactArtifactStage, {
      props: {
        sandbox: { id:8,hasCodeServer:true },
        artifacts: [],
        sessionId: 'run-fixed-ide-ready',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    await ready.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await flushPromises()
    expect(ready.find('iframe[title="code-server"]').exists()).toBe(true)
    expect(ready.find('[data-testid="react-artifact-ide-unavailable"]').exists()).toBe(false)
    ready.unmount()
  })

  it('inserts app preview between browser and log and keeps their panels distinct', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sandbox: {id: 42}, sandboxLogId: 42,
        artifacts: [],
        sessionId: 'run-fixed-app',
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(
      wrapper.findAll('[data-testid^="react-artifact-card-"]').map((c) => c.attributes('data-testid')),
    ).toEqual(appCardIds)
    expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').text()).toContain('应用预览')
    if (hasDesktop) {
      await wrapper.get('[data-testid="react-artifact-card-browser"]').trigger('click')
      await flushPromises()
      expect(
        wrapper.get('[data-testid="react-artifact-preview-browser"]').find('[data-testid="novnc-stub"]').exists(),
      ).toBe(true)
      expect(
        wrapper.get('[data-testid="react-artifact-preview-browser"]').find('[data-testid="app-preview-stub"]').exists(),
      ).toBe(false)
    }
    expect(
      wrapper.get('[data-testid="react-artifact-preview-novnc"]').find('[data-testid="app-preview-stub"]').exists(),
    ).toBe(true)
    expect(
      wrapper.get('[data-testid="react-artifact-preview-novnc"]').find('[data-testid="novnc-stub"]').exists(),
    ).toBe(false)
    if (hasDesktop) await wrapper.get('[data-testid="react-artifact-card-browser"]').trigger('click')
    expect(wrapper.findAll('[data-testid="react-artifact-tab-browser"]')).toHaveLength(hasDesktop ? 1 : 0)
    wrapper.unmount()
  })

  it('lists an unpinned .page.html file without a companion page', async () => {
    const file = art({ id: 'report', name: 'report.page.html', kind: 'html' })
    const wrapper = mount(ReactArtifactStage, {
      props: { artifacts: [file], sessionId: 'report-session' },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    const card = wrapper.get('[data-testid="react-artifact-card-report.page.html"]')
    expect(card.text()).toContain('report.page.html')
    await card.trigger('click')
    expect(wrapper.find('[data-testid="react-artifact-tab-report.page.html"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('opens app preview inside the remote tab without sandbox noVNC', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'note.md', kind: 'markdown' })],
        sessionId: testSessionId,
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="novnc-stub"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="app-preview-stub"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').text()).toContain('应用预览')
    wrapper.unmount()
  })

  it('keeps the reviewed preview Agent remote tab even when the port list is still empty (plan g2.3)', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: 'run-app-preview',
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-novnc"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="app-preview-stub"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('emits remote pick once without staging a local annotation', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: testSessionId,
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    await wrapper.get('[data-testid="app-preview-pick"]').trigger('click')
    expect(wrapper.emitted('pick')).toEqual([
      [{ selector: '#hero', tagName: 'DIV', outerHTML: '<div id=hero></div>', url: 'http://app/' }],
    ])
    wrapper.unmount()
  })

  it('shows versions and keeps independent HTML files in the grid', async () => {
    mockTwoVersions('<p>old</p>')
    const live = art({
      id: 'live',
      name: 'page.html',
      kind: 'html',
      content: '<p>new</p>',
      revision: 2,
    })
    const alias = art({
      id: 'alias',
      name: 'report.page.html',
      kind: 'html',
      content: '<p>new</p>',
    })
    const json = art({ id: 'json', name: 'research.json', kind: 'json' })
    const complete = art({ id: 'nc', name: 'summary.json', kind: 'json' })
    const other = art({
      id: 'other',
      name: 'second.page.html',
      kind: 'html',
      content: '<p>other</p>',
    })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [live, alias, json, complete, other],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs: { ...stubs, Teleport: false } },
      attachTo: document.body,
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-card-page.html"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-card-report.page.html"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-card-research.json"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-card-summary.json"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-card-second.page.html"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="react-artifact-card-page.html"]').length).toBe(1)
    expect(wrapper.get('[data-testid="react-artifact-version-chip-btn-page.html"]').text()).toContain('v2 · 最新')
    expect(wrapper.find('[data-testid="react-artifact-card-iteration"]').exists()).toBe(false)
    await wrapper.get('[data-testid="react-artifact-version-chip-btn-page.html"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="react-artifact-version-option-v1"]')?.textContent).toBe('v1')
    expect(document.querySelector('[data-testid="react-artifact-version-option-v2"]')?.textContent).toContain(
      'v2 · 最新',
    )
    ;(document.querySelector('[data-testid="react-artifact-version-option-v1"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(wrapper.findAll('[data-testid="react-artifact-card-page.html"]').length).toBe(1)
    expect(wrapper.get('[data-testid="artifact-preview"]').text()).toBe('page.html|<p>old</p>')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-version-chip-btn-page.html"]').trigger('click')
    await flushPromises()
    ;(document.querySelector('[data-testid="react-artifact-version-option-v2"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(wrapper.get('[data-testid="artifact-preview"]').text()).toBe('page.html|<p>new</p>')
    wrapper.unmount()
  })

  it('hides the version chip for a single snapshot and still shows json cards', async () => {
    const live = art({ id: 'live', name: 'page.html', kind: 'html', content: '<p>only</p>' })
    const json = art({ id: 'json', name: 'research.json', kind: 'json' })
    const complete = art({ id: 'nc', name: 'summary.json', kind: 'json' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [live, json, complete],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-version-chip"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-card-research.json"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-card-summary.json"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('shows the version chip when archived snapshots exist for any product', async () => {
    mockTwoVersions('<p>v1</p>')
    const live = art({
      id: 'live',
      name: 'page.html',
      kind: 'html',
      content: '<p>v2</p>',
      revision: 2,
    })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [live],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs: { ...stubs, Teleport: false } },
      attachTo: document.body,
    })
    await flushPromises()
    expect(wrapper.findAll('[data-testid="react-artifact-card-page.html"]').length).toBe(1)
    expect(wrapper.get('[data-testid="react-artifact-version-chip-btn-page.html"]').text()).toContain('v2 · 最新')
    await wrapper.get('[data-testid="react-artifact-version-chip-btn-page.html"]').trigger('click')
    await flushPromises()
    expect(document.querySelector('[data-testid="react-artifact-version-option-v1"]')?.textContent).toBe('v1')
    ;(document.querySelector('[data-testid="react-artifact-version-option-v1"]') as HTMLButtonElement).click()
    await flushPromises()
    expect(wrapper.get('[data-testid="artifact-preview"]').text()).toBe('page.html|<p>v1</p>')
    wrapper.unmount()
  })

  it('tells the web preview when its tab is hidden and selected again', async () => {
    const live = art({ id: 'live', name: 'page.html', kind: 'html' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        previewArtifact: { artifactId: live.id },
        artifacts: [live],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    const preview = () =>
      wrapper.get('[data-testid="react-artifact-preview-page.html"] [data-testid="artifact-preview"]')
    expect(preview().attributes('data-preview-active')).toBe('1')
    await wrapper.get('[data-testid="react-artifact-tab-grid"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-preview-page.html"]').exists()).toBe(true)
    expect(preview().attributes('data-preview-active')).toBe('0')
    await wrapper.get('[data-testid="react-artifact-tab-page.html"]').trigger('click')
    await flushPromises()
    expect(preview().attributes('data-preview-active')).toBe('1')
    wrapper.unmount()
  })

  it('keeps a clarify pin ahead of newest-HTML fallback (s2)', async () => {
    const html = art({ id: 'h', name: 'brand-row-preview.html', kind: 'html' })
    const md = art({ id: 'm', name: 'note.md', kind: 'markdown' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [html, md],
        previewArtifact: { artifactId: 'm' },
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-note.md"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('stays on artifact grid when only JSON is on stage and still opens on click (s4 g2.1)', async () => {
    const json = art({ id: 'j', name: 'research.json', kind: 'json' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [json],
        sessionId: testSessionId,
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-grid"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-preview"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-preview-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(false)
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('does not fetch main-site version history for an embedded drawer', async () => {
    vi.mocked(api.artifactVersions).mockClear()
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sessionId: testSessionId, remoteKind: 'off', inlineContent: true,
        artifacts: [art({ id: 'file', name: 'plan.draw', revision: 3, kind: 'file' })],
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-card-plan.draw"]').exists()).toBe(true)
    expect(api.artifactVersions).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each(['research.json', 'clarified_requirement.json', 'constructor', 'toString', '__proto__'])(
    'shows the original name %s on the card and tab', async (name) => {
      const wrapper = mount(ReactArtifactStage, {
        props: {
          artifacts: [art({ id: 'file', name, kind: 'json', content: '{"budget":100}' })],
          sessionId: testSessionId,
          remoteKind: 'off',
          inlineContent: true,
        },
        global: { plugins: [i18n()], stubs },
      })
      await flushPromises()
      const card = wrapper.get('[data-testid="react-artifact-card-' + name + '"]')
      expect(card.get('.artifact-card-title').text()).toBe(name)
      expect(card.text()).toContain('JSON')
      await card.trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="react-artifact-tab-' + name + '"]').text()).toContain(name)
      wrapper.unmount()
    },
  )

  it('renders JSON and visual HTML title+summary thumbs and keeps icon on parse failure (g1)', async () => {
    const research = art({
      id: 'r',
      name: 'research.json',
      kind: 'json',
      content: JSON.stringify({ title: '产物卡片「简单预览」技术调研', summary: '上游诉求对照截图。' }),
    })
    const empty = art({
      id: 'e',
      name: 'plan.json',
      kind: 'json',
      content: JSON.stringify({ goals: [] }),
    })
    const page = art({
      id: 'p',
      name: 'page.html',
      kind: 'html',
      content:
        '<html><head><title>Grasp · Demo</title></head><body><div class="banner"><h1>主标题</h1><p>banner 摘要</p></div></body></html>',
    })
    vi.mocked(api.artifactContent).mockImplementation(async (id: string) => {
      if (id === 'r') return research
      if (id === 'e') return empty
      if (id === 'p') return page
      return art({ id, name: id, content: '' })
    })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [
          { ...research, content: undefined },
          { ...empty, content: undefined },
          { ...page, content: undefined },
        ],
        sessionId: 'run-summary',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    const researchSummary = wrapper.get(
      '[data-testid="react-artifact-card-research.json"] [data-testid="react-artifact-card-summary"]',
    )
    expect(researchSummary.text()).toContain('产物卡片「简单预览」技术调研')
    expect(researchSummary.text()).toContain('上游诉求对照截图。')
    expect(
      wrapper.find('[data-testid="react-artifact-card-plan.json"] [data-testid="react-artifact-card-summary"]').exists(),
    ).toBe(false)
    const pageSummary = wrapper.get(
      '[data-testid="react-artifact-card-page.html"] [data-testid="react-artifact-card-summary"]',
    )
    expect(pageSummary.text()).toContain('Grasp · Demo')
    expect(pageSummary.text()).toContain('banner 摘要')
    wrapper.unmount()
  })

  it('restores open tabs from sessionStorage and prefers restore over pin (g3)', async () => {
    const research = art({ id: 'r', name: 'research.json', kind: 'json' })
    const clarified = art({
      id: 'c',
      name: 'clarified_requirement.json',
      kind: 'json',
    })
    const page = art({ id: 'p', name: 'page.html', kind: 'html' })
    const stageProps = {
      artifacts: [research, clarified, page],
      sessionId: 'run-restore',
      remoteKind: 'off' as const,
    }
    const first = mount(ReactArtifactStage, {
      props: stageProps,
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    // visual pin opens page.html; open clarified and activate it, then close page
    await first.get('[data-testid="react-artifact-card-clarified_requirement.json"]').trigger('click')
    await flushPromises()
    if (first.find('[data-testid="react-artifact-tab-close-page.html"]').exists()) {
      await first.get('[data-testid="react-artifact-tab-close-page.html"]').trigger('click')
      await flushPromises()
    }
    expect(first.get('[data-testid="react-artifact-tab-clarified_requirement.json"]').attributes('aria-selected')).toBe(
      'true',
    )
    expect(first.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(false)
    first.unmount()

    const second = mount(ReactArtifactStage, {
      props: stageProps,
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(second.find('[data-testid="react-artifact-tab-clarified_requirement.json"]').exists()).toBe(true)
    expect(second.get('[data-testid="react-artifact-tab-clarified_requirement.json"]').attributes('aria-selected')).toBe(
      'true',
    )
    // closed page.html must not be restored even though visual pin would otherwise open it
    expect(second.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(false)
    expect(second.get('[data-testid="react-artifact-tab-clarified_requirement.json"]').text()).toContain(
      'clarified_requirement.json',
    )
    second.unmount()
  })

  it('skips vanished artifacts when restoring open state (g3.3)', async () => {
    sessionStorage.setItem(
      'grasp.reactStageOpen:run-gone',
      JSON.stringify({
        openIds: ['p:1', 'gone:1', 'r:1'],
        activeTab: 'preview:gone:1',
        novncOpen: false,
      }),
    )
    const research = art({ id: 'r', name: 'research.json', kind: 'json' })
    const page = art({ id: 'p', name: 'page.html', kind: 'html' })
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [research, page],
        sessionId: 'run-gone',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-gone.json"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-tab-research.json"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-tab-page.html"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-research.json"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

})

describe('ArtifactCardThumbnail', () => {
  afterEach(() => vi.unstubAllGlobals())
  const loading = '[data-testid="artifact-thumbnail-loading"]'

  it('defers both the spinner and the raw image until the row approaches the viewport', async () => {
    let intersect!: (entries: { isIntersecting: boolean }[]) => void
    vi.stubGlobal('IntersectionObserver', class {
      constructor(callback: typeof intersect) { intersect = callback }
      observe() {}
      disconnect() {}
    })
    const file = art({ id: 'screen', name: 'screen.png', kind: 'image', revision: 3 })
    const wrapper = mount(ArtifactCardThumbnail, {
      props: { file, compact: true, readSession: '', pending: false }, global: { stubs },
    })
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.find(loading).exists()).toBe(false)
    intersect([{ isIntersecting: true }])
    await wrapper.vm.$nextTick()
    expect(wrapper.get('img').attributes('src')).toBe('/raw/screen/3')
    expect(wrapper.find(loading).exists()).toBe(true)
    wrapper.unmount()
  })

  it('ignores late errors and first frames from a previous revision', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const file = art({ id: 'demo', name: 'demo.mp4', kind: 'video' })
    const wrapper = mount(ArtifactCardThumbnail, {
      props: { file, compact: false, readSession: 'run-1', pending: false }, global: { stubs },
    })
    const old = wrapper.get('video').element
    await wrapper.setProps({ file: { ...file, revision: 2 } })
    old.dispatchEvent(new Event('loadeddata'))
    await wrapper.vm.$nextTick()
    expect(wrapper.find(loading).exists()).toBe(true)
    old.dispatchEvent(new Event('error'))
    await wrapper.vm.$nextTick()
    expect(wrapper.get('video').attributes('src')).toBe('/session/run-1/demo/2')
    await wrapper.get('video').trigger('loadeddata')
    expect(wrapper.find(loading).exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('ReactArtifactStage split drawer', () => {
  function mountSplit(mode: 'resources' | 'artifacts' | null, extra: { locale?: 'zh-CN' | 'en'; artifacts?: ReturnType<typeof art>[] } = {}) {
    const entry = ensureConversationDrawer(testSessionId)
    entry!.split = true
    entry!.mode = mode
    return mount(ReactArtifactStage, {
      props: {
        artifacts: extra.artifacts ?? [
          art({ id: 'own', name: 'notes.md', kind: 'markdown', sessionId: testSessionId }),
          art({ id: 'up', name: 'upstream.json', kind: 'json', sessionId: testSessionId }),
        ],
        sessionId: testSessionId,
      },
      global: { plugins: [i18n(extra.locale || 'zh-CN')], stubs },
    })
  }
  beforeEach(() => {
    localStorage.removeItem('grasp.conversation.shortcuts')
    resetConversationDrawers()
  })
  afterEach(() => {
    resetConversationDrawers()
  })

  function delayMode() {
    let answer!: (value: { mode: string }) => void
    vi.mocked(getFeatures().desktop!.status).mockImplementationOnce(() => new Promise(resolve => { answer = resolve }))
    return (mode: string) => answer({ mode })
  }
  const loadingRow = '[data-testid="sidebar-tools-loading"]'
  const shortcuts = (mode: string) => ['ide', 'terminal', mode, 'log'].map(id => 'react-artifact-card-' + id)

  it.runIf(hasDesktop)('reveals all shortcuts together after the sandbox identifies its mode', async () => {
    const answer = delayMode()
    const wrapper = mountSplit('resources', { artifacts: [] })
    try {
      const expectLoading = () => {
        expect(cardTestIds(wrapper)).toEqual([])
        expect(wrapper.get(loadingRow).findAll('.tool')).toHaveLength(4)
        expect(wrapper.text()).not.toContain('浏览器')
      }
      await wrapper.setProps({ sandboxLoading: true })
      expectLoading()
      await wrapper.setProps({ sandboxLoading: false, sandboxUnavailable: { id: 142, kind: 'preparing' } })
      expectLoading()
      await wrapper.setProps({ sandboxUnavailable: undefined, sandbox: { id: 142 } })
      await flushPromises()
      expect(getFeatures().desktop!.status).toHaveBeenCalledTimes(1)
      expectLoading()
      answer('desktop')
      await flushPromises()
      expect(wrapper.find(loadingRow).exists()).toBe(false)
      expect(cardTestIds(wrapper)).toEqual(shortcuts('computer'))
      expect(wrapper.get('[data-testid="react-artifact-card-computer"]').text()).toBe('电脑')
      const another = delayMode()
      await wrapper.setProps({ sandbox: { id: 143 } })
      expectLoading()
      another('browser')
      await flushPromises()
      expect(cardTestIds(wrapper)).toEqual(shortcuts('browser'))
    } finally {
      wrapper.unmount()
    }
  })

  it.runIf(hasDesktop)('shows confirmed shortcuts on return and preserves the open tab if the mode changes', async () => {
    const first = mountSplit('resources', { artifacts: [] })
    const initial = delayMode()
    await first.setProps({ sandbox: { id: 144 } })
    initial('desktop')
    await flushPromises()
    first.unmount()
    const answer = delayMode()
    const wrapper = mountSplit('resources', { artifacts: [] })
    try {
      await wrapper.setProps({ sandbox: { id: 144 } })
      expect(wrapper.find(loadingRow).exists()).toBe(false)
      expect(cardTestIds(wrapper)).toEqual(shortcuts('computer'))
      await wrapper.get('[data-testid="react-artifact-card-computer"]').trigger('click')
      expect(wrapper.get('[data-testid="react-artifact-tab-computer"]').attributes('aria-selected')).toBe('true')
      answer('browser')
      await flushPromises()
      expect(cardTestIds(wrapper)).toEqual(shortcuts('browser'))
      expect(wrapper.get('[data-testid="react-artifact-tab-browser"]').attributes('aria-selected')).toBe('true')
      expect(wrapper.find('[data-testid="react-artifact-tab-computer"]').exists()).toBe(false)
      expect(getFeatures().desktop!.status).toHaveBeenCalledTimes(2)
    } finally {
      wrapper.unmount()
    }
  })

  it.runIf(hasDesktop).each([
    { id: 146, hidden: 'browser', mode: 'desktop', shortcut: 'computer' },
    { id: 147, hidden: 'computer', mode: 'browser', shortcut: 'browser' },
  ])('reserves the $shortcut slot when only $hidden is hidden', async ({ id, hidden, mode, shortcut }) => {
    localStorage.setItem('grasp.conversation.shortcuts', JSON.stringify({ hidden: [hidden] }))
    const answer = delayMode()
    const wrapper = mountSplit('resources', { artifacts: [] })
    try {
      await wrapper.setProps({ sandbox: { id } })
      expect(wrapper.get(loadingRow).findAll('.tool')).toHaveLength(4)
      expect(cardTestIds(wrapper)).toEqual([])
      answer(mode)
      await flushPromises()
      expect(cardTestIds(wrapper)).toEqual(shortcuts(shortcut))
    } finally {
      wrapper.unmount()
    }
  })

  it.runIf(hasDesktop)('keeps search and hidden shortcut preferences usable during startup', async () => {
    for (const hidden of [['log'], ['computer', 'browser']]) {
      localStorage.setItem('grasp.conversation.shortcuts', JSON.stringify({ order: ['computer', 'log'], hidden }))
      const wrapper = mountSplit('resources', { artifacts: [] })
      try {
        await wrapper.setProps({ sandboxLoading: true })
        if (hidden.includes('computer')) {
          expect(wrapper.find(loadingRow).exists()).toBe(false)
          expect(cardTestIds(wrapper)[0]).toBe('react-artifact-card-log')
        } else {
          expect(wrapper.get(loadingRow).findAll('.tool')).toHaveLength(3)
        }
        await wrapper.get('[data-testid="artifact-grid-search"]').setValue('ide')
        expect(wrapper.find(loadingRow).exists()).toBe(false)
        expect(cardTestIds(wrapper)).toEqual(['react-artifact-card-ide'])
      } finally {
        wrapper.unmount()
      }
    }
  })

  it.runIf(hasDesktop)('lets unrelated tools open if the desktop takes too long', async () => {
    vi.useFakeTimers()
    const wrapper = mountSplit(null, { artifacts: [] })
    try {
      const answer = delayMode()
      await wrapper.setProps({ sandbox: { id: 145 } })
      await vi.advanceTimersByTimeAsync(5000)
      ensureConversationDrawer(testSessionId)!.mode = 'resources'
      await flushPromises()
      expect(wrapper.get(loadingRow).findAll('.tool')).toHaveLength(4)
      await vi.advanceTimersByTimeAsync(3000)
      expect(cardTestIds(wrapper)).toEqual(['ide', 'terminal', 'log'].map(id => 'react-artifact-card-' + id))
      await wrapper.get('[data-testid="react-artifact-card-log"]').trigger('click')
      answer('desktop')
      await flushPromises()
      expect(cardTestIds(wrapper)).toEqual(shortcuts('computer'))
      expect(wrapper.get('[data-testid="react-artifact-tab-log"]').attributes('aria-selected')).toBe('true')
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('keeps the view icons steady and exactly one view selected even in an empty drawer', async () => {
    const wrapper = mountSplit('artifacts', { artifacts: [] })
    const group = wrapper.get('[role="group"][aria-label="产物"]')
    const list = group.get('button[aria-label="列表视图"]')
    const cards = group.get('button[aria-label="卡片视图"]')
    expect(list.getComponent(Icon).props()).toMatchObject({ name: 'stage-log', interactive: false })
    expect(cards.getComponent(Icon).props()).toMatchObject({ name: 'stage-resources', interactive: false })
    expect(list.attributes('aria-pressed')).toBe('true')
    expect(cards.attributes('aria-pressed')).toBe('false')
    await cards.trigger('click')
    expect(list.attributes('aria-pressed')).toBe('false')
    expect(cards.attributes('aria-pressed')).toBe('true')
    wrapper.unmount()
  })

  it('restores both artifact views after remounting the drawer', async () => {
    const file = '[data-testid="react-artifact-card-notes.md"]'
    const first = mountSplit('artifacts')
    expect(first.get(file).classes()).toContain('file-row')
    await first.get('[data-testid="sidebar-view-cards"]').trigger('click')
    first.unmount()
    const cards = mountSplit('artifacts')
    await flushPromises()
    expect(cards.get('[data-testid="sidebar-view-cards"]').attributes('aria-pressed')).toBe('true')
    expect(cards.get(file).classes()).toContain('artifact-file-card')
    await cards.get('[data-testid="sidebar-view-list"]').trigger('click')
    cards.unmount()
    const list = mountSplit('artifacts')
    await flushPromises()
    expect(list.get('[data-testid="sidebar-view-list"]').attributes('aria-pressed')).toBe('true')
    expect(list.get(file).classes()).toContain('file-row')
    list.unmount()
  })

  it('keeps scoped thumbnails across list and card views and recovers from an unavailable revision', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const local = art({ id: 'screen', name: 'screen.png', kind: 'image', local: true, sizeBytes: 1536 })
    const shared = art({ id: 'other', name: 'photo.webp', kind: 'image', shared: true, sessionId: 'producer', revision: 4 })
    const wrapper = mountSplit('artifacts', { artifacts: [local, shared] })
    try {
      const screen = () => wrapper.get('[data-testid="react-artifact-card-screen.png"]')
      const loading = '[data-testid="artifact-thumbnail-loading"]'
      const firstImage = screen().get('.file-row-cover img').element
      expect(firstImage.getAttribute('src')).toBe(`/session/${testSessionId}/screen/1`)
      expect(screen().find('[data-testid="file-type-icon"]').exists()).toBe(false)
      expect(wrapper.findAll(loading)).toHaveLength(2)
      const photo = wrapper.get('[data-testid="react-artifact-card-photo.webp"]')
      const sharedImage = photo.get('.file-row-cover img').element
      expect(sharedImage.getAttribute('src')).toBe(`/session/${testSessionId}/other/4`)
      await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
      expect(screen().get('.artifact-card-cover img').element).toBe(firstImage)
      expect(wrapper.findAll(loading)).toHaveLength(2)
      expect(screen().get('img').attributes('src')).toBe(`/session/${testSessionId}/screen/1`)
      expect(screen().text().match(/screen\.png/g)).toHaveLength(1)
      expect(screen().text()).toContain('1.5 KB')
      expect(screen().text()).not.toContain('v1')
      expect(screen().find('[data-testid="react-artifact-kind-badge"]').exists()).toBe(false)
      expect(photo.get('img').attributes('src')).toBe(`/session/${testSessionId}/other/4`)
      expect(photo.get('[data-testid="artifact-card-source"]').text()).toContain('分享')
      let finish!: () => void
      const decode = new Promise<void>(resolve => { finish = resolve })
      vi.spyOn(photo.get('img').element, 'decode').mockReturnValueOnce(decode)
      await photo.get('img').trigger('load')
      expect(photo.find(loading).exists()).toBe(true)
      finish()
      await flushPromises()
      expect(photo.find(loading).exists()).toBe(false)
      expect(photo.find('[aria-busy="false"]').exists()).toBe(true)
      await wrapper.get('[data-testid="sidebar-view-list"]').trigger('click')
      expect(photo.get('.file-row-cover img').element).toBe(sharedImage)
      expect(photo.find(loading).exists()).toBe(false)
      expect(screen().find(loading).exists()).toBe(true)
      await screen().get('img').trigger('error')
      expect(screen().find(loading).exists()).toBe(false)
      expect(screen().get('[data-testid="file-type-icon"]').text()).toBe('PNG')
      await wrapper.setProps({ artifacts: [{ ...local, revision: 2 }] })
      expect(screen().find(loading).exists()).toBe(true)
      expect(screen().get('img').attributes('src')).toBe(`/session/${testSessionId}/screen/2`)
      expect(wrapper.find('[data-testid="react-artifact-card-photo.webp"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('reveals video thumbnails on the first frame and skips loading for unsupported files', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    const wrapper = mountSplit('artifacts', { artifacts: [
      art({ id: 'demo', name: 'demo.mp4', kind: 'video', local: true }),
      art({ id: 'archive', name: 'docs.zip', kind: 'file' }),
    ] })
    try {
      const video = wrapper.get('.file-row-cover video')
      expect(wrapper.get('[data-testid="react-artifact-card-demo.mp4"]').text()).toContain('视频')
      expect(video.attributes('src')).toBe(`/session/${testSessionId}/demo/1`)
      expect(video.attributes('preload')).toBe('metadata')
      expect(video.attributes('autoplay')).toBeUndefined()
      expect(wrapper.get('[data-testid="file-type-icon"]').text()).toBe('ZIP')
      expect(wrapper.findAll('[data-testid="artifact-thumbnail-loading"]')).toHaveLength(1)
      await video.trigger('loadeddata')
      expect(wrapper.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(false)
      expect(wrapper.get('.thumbnail').attributes('aria-busy')).toBe('false')
      await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
      expect(wrapper.get('.artifact-card-cover video').element).toBe(video.element)
      expect(wrapper.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(false)
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('reveals each summary as soon as it arrives and stops loading on failure', async () => {
    vi.stubGlobal('IntersectionObserver', undefined)
    let fail!: () => void
    const slow = new Promise<never>((_, reject) => { fail = () => reject(new Error('Unavailable')) })
    vi.mocked(api.sessionArtifactText)
      .mockResolvedValueOnce('<title>Ready</title>')
      .mockReturnValueOnce(slow)
    const wrapper = mountSplit('artifacts', { artifacts: [
      art({ id: 'page', name: 'page.html', kind: 'html', local: true }),
      art({ id: 'data', name: 'data.json', local: true }),
    ] })
    try {
      await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
      await flushPromises()
      expect(wrapper.get('[data-testid="react-artifact-card-summary"]').text()).toBe('Ready')
      const data = wrapper.get('[data-testid="react-artifact-card-data.json"]')
      expect(data.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(true)
      expect(data.find('[data-testid="file-type-icon"]').exists()).toBe(false)
      await wrapper.get('[data-testid="sidebar-view-list"]').trigger('click')
      expect(wrapper.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="react-artifact-card-summary"]').exists()).toBe(false)
      expect(data.get('[data-testid="file-type-icon"]').text()).toBe('JSON')
      vi.mocked(api.sessionArtifactText).mockReturnValueOnce(slow)
      await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
      fail()
      await flushPromises()
      expect(data.find('[data-testid="artifact-thumbnail-loading"]').exists()).toBe(false)
      expect(data.get('[data-testid="file-type-icon"]').text()).toBe('JSON')
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('filters tools and files, pins the list locally and keeps keyboard shortcut settings', async () => {
    const wrapper = mountSplit('artifacts')
    const field = wrapper.get('[data-testid="artifact-grid-search"]')
    await field.setValue('notes')
    expect(cardTestIds(wrapper)).toEqual(['react-artifact-card-notes.md'])
    await field.setValue('log')
    expect(cardTestIds(wrapper)).toEqual(['react-artifact-card-log'])
    await field.setValue('')
    await wrapper.get('[data-testid="react-artifact-card-upstream.json"] .file-pin').trigger('click')
    expect(cardTestIds(wrapper).slice(-2)).toEqual(['react-artifact-card-upstream.json', 'react-artifact-card-notes.md'])
    await wrapper.get('[data-testid="sidebar-manage-trigger"]').trigger('click')
    const customize = document.querySelector<HTMLButtonElement>('[data-testid="sidebar-customize"]')!
    customize.click()
    await flushPromises()
    await wrapper.get('[data-testid="react-artifact-card-terminal"]').trigger('keydown', { key: 'ArrowLeft' })
    await wrapper.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await wrapper.get('[data-testid="sidebar-done"]').trigger('click')
    wrapper.unmount()
    const restored = mountSplit('artifacts')
    expect(cardTestIds(restored)[0]).toBe('react-artifact-card-terminal')
    expect(cardTestIds(restored)).not.toContain('react-artifact-card-ide')
    expect(cardTestIds(restored).at(-2)).toBe('react-artifact-card-upstream.json')
    await restored.get('[data-testid="artifact-grid-search"]').setValue('IDE')
    expect(cardTestIds(restored)).toEqual(['react-artifact-card-ide'])
    restored.unmount()
  })

  it('keeps sidebar searches when the first file arrives and resets them on session change', async () => {
    const stage = shallowRef<SidebarStage>()
    const nextSession = testSessionId + '-next'
    for (const id of [testSessionId, nextSession]) {
      const drawer = ensureConversationDrawer(id)!
      drawer.split = true
      drawer.mode = 'artifacts'
    }
    const page = vi.mocked(api.sessionArtifactPage).mockReset().mockResolvedValue({ items: [], nextCursor: '' })
    const wrapper = mount(ReactArtifactStage, {
      props: { sessionId: testSessionId, artifacts: [] },
      global: { plugins: [i18n()], provide: { [sidebarKey]: { stage } }, stubs },
    })
    const field = wrapper.get<HTMLInputElement>('[data-testid="artifact-grid-search"]')
    await field.setValue('IDE')
    stage.value!.newTab()
    await flushPromises()
    await field.setValue('notes')
    await wrapper.setProps({ artifacts: [art({ id: 'own', name: 'notes.md', local: true })] })
    expect(field.element.value).toBe('notes')
    expect(page.mock.calls[0]![1].get('q')).toBe('notes')
    stage.value!.tabs[0]!.select()
    await flushPromises()
    expect(field.element.value).toBe('IDE')
    page.mockClear()
    await wrapper.setProps({ sessionId: nextSession })
    expect(field.element.value).toBe('')
    expect(stage.value!.tabs).toHaveLength(1)
    expect(page).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.runIf(hasDesktop)('opens HTTP URLs in the sandbox without submitting them as artifact searches', async () => {
    const page = vi.mocked(api.sessionArtifactPage).mockClear()
    const wrapper = mountSplit('artifacts', { artifacts: [art({ id: 'own', name: 'report.md', local: true })] })
    await wrapper.setProps({ sandbox: { id: 42 } })
    const field = wrapper.get('[data-testid="artifact-grid-search"]')
    await field.setValue('https://example.com/test?q=demo')
    await field.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(page).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="react-artifact-tab-browser"]').attributes('aria-selected')).toBe('true')
    wrapper.unmount()
  })

  it('defers card previews and version lists until the artifact drawer opens', async () => {
    const entry = ensureConversationDrawer(testSessionId)!
    vi.mocked(api.artifactContent).mockClear()
    vi.mocked(api.artifactVersions).mockClear()
    const wrapper = mountSplit(null, {
      artifacts: [art({ id: 'demo', name: 'demo.html', kind: 'html', sessionId: testSessionId })],
    })
    try {
      await flushPromises()
      expect(api.artifactContent).not.toHaveBeenCalled()
      expect(api.artifactVersions).not.toHaveBeenCalled()
      entry.mode = 'artifacts'
      await flushPromises()
      expect(api.artifactContent).not.toHaveBeenCalled()
      await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
      await flushPromises()
      expect(api.artifactContent).toHaveBeenCalledTimes(1)
      expect(api.artifactVersions).toHaveBeenCalledTimes(1)
      entry.mode = null
      await flushPromises()
      entry.mode = 'artifacts'
      await flushPromises()
      expect(api.artifactVersions).toHaveBeenCalledTimes(1)
    } finally {
      wrapper.unmount()
    }
  })

  it('keeps each summary with its revision when closing the drawer halfway through a refresh', async () => {
    const entry = ensureConversationDrawer(testSessionId)!
    const cards = (revision: number) => ['A', 'B'].map(id =>
      art({ id, name: `${id}.json`, sessionId: testSessionId, revision }))
    let version = 1
    let reads = 0
    const content = vi.mocked(api.artifactContent)
    await content.withImplementation(async (id, options) => {
      if (version === 2 && ++reads === 2) {
        return new Promise<never>((_, reject) => {
          options?.signal?.addEventListener('abort', () => reject(new DOMException('Closed', 'AbortError')))
        })
      }
      return art({ id, name: `${id}.json`, content: JSON.stringify({ title: `version-${id}${version}` }) })
    }, async () => {
      const wrapper = mountSplit('artifacts', { artifacts: cards(1) })
      try {
        await wrapper.get('[data-testid="sidebar-view-cards"]').trigger('click')
        await flushPromises()
        expect(wrapper.text()).toContain('version-A1')
        expect(wrapper.text()).toContain('version-B1')
        version = 2
        await wrapper.setProps({ artifacts: cards(2) })
        await flushPromises()
        expect(reads).toBe(2)
        entry.mode = null
        await flushPromises()
        entry.mode = 'artifacts'
        await flushPromises()
        expect(wrapper.text()).toContain('version-A2')
        expect(wrapper.text()).toContain('version-B2')
      } finally {
        wrapper.unmount()
      }
    })
  })

  it('keeps a dismissed pin closed through a cold snapshot and accepts a different revision', async () => {
    const sessionId = testSessionId
    const a = art({ sessionId, id: 'a', name: 'demo.html', kind: 'html', revision: 1 })
    const previewArtifact = { artifactId: a.id, revision: 1 }
    const tab = '[data-testid="react-artifact-tab-demo.html"]'
    const first = mountSplit('artifacts', { artifacts: [a] })
    await first.setProps({ registeredPreview: null, previewArtifact })
    await first.get('[data-testid="react-artifact-tab-close-demo.html"]').trigger('click')
    expect(first.find(tab).exists()).toBe(false)
    first.unmount()
    const next = mountSplit('artifacts', { artifacts: [] })
    await next.setProps({ registeredPreview: null, resourcesReady: false })
    await next.setProps({ artifacts: [a], previewArtifact, resourcesReady: true })
    expect(next.find(tab).exists()).toBe(false)
    await next.setProps({ artifacts: [{ ...a, revision: 2 }], previewArtifact: { ...previewArtifact, revision: 2 } })
    expect(next.get(tab).attributes('aria-selected')).toBe('true')
    next.unmount()
  })

  it('keeps a running app focused and offers a new pin in a neighboring tab', async () => {
    const sessionId = 'conversation-preview'
    const entry = ensureConversationDrawer(sessionId)!
    entry.split = true
    entry.mode = 'resources'
    const wrapper = mount(ReactArtifactStage, {
      props: {
        sessionId,
        sandbox: { id: 42 },
        artifacts: [art({ id: 'demo', name: 'demo.html', kind: 'html', sessionId, content: '<p>Demo</p>' })],
        registeredPreview: null,
      },
      global: { plugins: [i18n()], stubs },
    })
    try {
      const card = '[data-testid="react-artifact-card-app"]'
      expect(wrapper.find(card).exists()).toBe(false)
      await wrapper.setProps({ registeredPreview: { sessionId, port: 8899, kind: 'port', proxyUrl: '/preview/conversation/', healthy: true } })
      await wrapper.get(card).trigger('click')
      expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').attributes('aria-selected')).toBe('true')
      expect(wrapper.find('[data-testid="app-preview-stub"]').exists()).toBe(true)
      entry.mode = 'artifacts'
      await flushPromises()
      await wrapper.setProps({ previewArtifact: { artifactId: 'demo' } })
      const pinned = wrapper.get('[data-testid="react-artifact-tab-demo.html"]')
      expect(pinned.attributes('aria-selected')).toBe('false')
      expect(wrapper.get('[data-testid="react-artifact-tab-novnc"]').attributes('aria-selected')).toBe('true')
      await pinned.trigger('click')
      expect(pinned.attributes('aria-selected')).toBe('true')
    } finally {
      wrapper.unmount()
    }
  })

  it('uses the plain empty copy when the run has no artifacts and invents no nodes without a graph', async () => {
    const entry = ensureConversationDrawer(testSessionId)
    entry!.split = true
    entry!.mode = 'artifacts'
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [],
        sessionId: testSessionId,
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-grid-empty-hint"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-split-empty"]').text()).toBe('本次会话还没有产物')
    expect(wrapper.text()).not.toContain('ghost')
    wrapper.unmount()
  })

  it('keeps tools and artifacts on one home and switches across their tabs', async () => {
    const entry = ensureConversationDrawer(testSessionId)
    entry!.split = true
    entry!.mode = 'resources'
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'own', name: 'notes.md', kind: 'markdown', sessionId: testSessionId })],
        sessionId: testSessionId,
        remoteKind: 'app',
      },
      global: { plugins: [i18n()], stubs },
    })
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-grid"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-card-notes.md"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-tab-novnc"]').exists()).toBe(false)
    expect(cardTestIds(wrapper)).toEqual([...appCardIds, 'react-artifact-card-notes.md'])
    await wrapper.get('[data-testid="react-artifact-card-ide"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').text()).toContain('IDE')
    expect(wrapper.get('[data-testid="react-artifact-tab-new"]').attributes('aria-label')).toBe('新页签')
    await wrapper.get('[data-testid="react-artifact-tab-new"]').trigger('click')
    await flushPromises()
    // The tab strip stays: the IDE tab is kept and a 「新页签」 shows the home cards.
    expect((wrapper.get('[data-testid="react-artifact-tabs"]').element as HTMLElement).style.display).not.toBe('none')
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').attributes('aria-selected')).toBe('false')
    expect(wrapper.get('[data-testid="react-artifact-tab-newtab"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-new"]').exists()).toBe(false)
    await wrapper.get('[data-testid="react-artifact-tab-close-newtab"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-newtab"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[data-testid="react-artifact-tab-new"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="react-artifact-card-log"]').trigger('click')
    await flushPromises()
    // Picking a card replaces the placeholder; both tabs now coexist.
    expect(wrapper.find('[data-testid="react-artifact-tab-newtab"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="react-artifact-tab-log"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-ide"]').exists()).toBe(true)
    await wrapper.get('[data-testid="react-artifact-tab-close-log"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.find('[data-testid="react-artifact-tab-grid"]').exists()).toBe(false)
    expect((wrapper.get('[data-testid="react-artifact-preview-ide"]').element as HTMLElement).style.display).not.toBe('none')
    await wrapper.get('[data-testid="react-artifact-tab-new"]').trigger('click')
    expect((wrapper.get('[data-testid="react-artifact-preview-ide"]').element as HTMLElement).style.display).toBe('none')
    await wrapper.get('[data-testid="react-artifact-card-notes.md"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-notes.md"]').text()).toContain('notes.md')
    expect(wrapper.get('[data-testid="react-artifact-tab-notes.md"]').text()).not.toContain('产物')
    await wrapper.get('[data-testid="react-artifact-tab-close-notes.md"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-notes.md"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-card-notes.md"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="react-artifact-tab-ide"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[data-testid="react-artifact-tab-new"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-card-notes.md"]').trigger('click')
    await wrapper.get('[data-testid="react-artifact-tab-ide"]').trigger('click')
    expect((wrapper.get('[data-testid="react-artifact-preview-ide"]').element as HTMLElement).style.display).not.toBe('none')
    await wrapper.get('[data-testid="react-artifact-tab-notes.md"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="react-artifact-tab-notes.md"]').attributes('aria-selected')).toBe('true')
    entry!.resetEpoch += 1
    await flushPromises()
    expect(wrapper.find('[data-testid="react-artifact-tab-notes.md"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="react-artifact-card-notes.md"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="react-artifact-preview-ide"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('does not lift unselected stage tabs on hover', async () => {
    const wrapper = mount(ReactArtifactStage, {
      props: {
        artifacts: [art({ id: 'a1', name: 'research.json', kind: 'json' })],
        sessionId: 'run-hover',
        remoteKind: 'off',
      },
      global: { plugins: [i18n()], stubs },
    })
    await wrapper.get('[data-testid="react-artifact-card-research.json"]').trigger('click')
    await flushPromises()
    const grid = wrapper.get('[data-testid="react-artifact-tab-grid"]')
    expect(grid.attributes('aria-selected')).toBe('false')
    expect(grid.classes()).toEqual(expect.arrayContaining(['text-txt3', 'hover:text-txt2']))
    expect(grid.classes()).not.toContain('hover:bg-elevated/60')
    expect(grid.classes()).not.toContain('bg-elevated')
    const selectedShell = wrapper.get('[data-testid="react-artifact-tab-research.json"]').element.parentElement as HTMLElement
    expect(selectedShell.className).toContain('bg-elevated')
    expect(selectedShell.className).toContain('text-txt')
    expect(selectedShell.className).not.toContain('hover:bg-elevated')
    wrapper.unmount()
  })
})
