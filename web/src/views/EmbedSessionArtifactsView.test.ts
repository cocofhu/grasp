// @vitest-environment happy-dom
import { defineComponent, h } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { saveEmbedSession } from '@/lib/inbox/embedChat'

const mocks = vi.hoisted(() => ({
  artifacts: vi.fn(),
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { sessionId: 'run-1' } }),
}))

vi.mock('@/lib/conversation/conversationEmbedClient', () => ({
  conversationEmbedClient: () => ({ listArtifacts: mocks.artifacts }),
}))

vi.mock('@/components/conversation/ReactArtifactStage.vue', () => ({
  default: defineComponent({
    name: 'ReactArtifactStage',
    props: {
      artifacts: { type: Array, default: () => [] },
      previewArtifact: { type: String, default: '' },
      hideAppPreview: { type: Boolean, default: false },
      remoteKind: { type: String, default: '' },
      token: { type: String, default: '' },
      nodeType: { type: String, default: '' },
    },
    setup(props) {
      return () =>
        h('div', {
          'data-testid': 'stage-stub',
          'data-hide-app': props.hideAppPreview ? '1' : '0',
          'data-remote': props.remoteKind,
          'data-token': props.token,
          'data-count': String((props.artifacts as unknown[]).length),
          'data-pin': String(props.previewArtifact || ''),
          'data-names': (props.artifacts as { name?: string }[]).map((a) => a.name).join(','),
        })
    },
  }),
}))

import EmbedSessionArtifactsView from './EmbedSessionArtifactsView.vue'

function i18n() {
  return createI18n({
    legacy: false,
    locale: 'zh-CN',
    messages: { 'zh-CN': { ...common, ...pages } },
  })
}

beforeEach(() => {
  localStorage.clear()
  sessionStorage.clear()
  history.replaceState(null, '', '/embed/sessions/run-1/artifacts')
  mocks.artifacts.mockResolvedValue({
    status: 'active',
    artifacts: [
      {
        id: 'a1',
        name: 'plan.json',
        kind: 'json',
        sizeBytes: 12,
        createdAt: '2026-09-01T00:00:00Z',
        revision: 1,
      },
    ],
  })
})

afterEach(() => {
  vi.clearAllMocks()
})

describe('EmbedSessionArtifactsView', () => {
  it('reuses the drawer session and mounts the artifact stage without app preview', async () => {
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_' + 'ab'.repeat(16), expiresAt: '2099-01-01T00:00:00Z' })
    const w = mount(EmbedSessionArtifactsView, {
      global: { plugins: [i18n()], stubs: { Icon: true } },
    })
    await flushPromises()
    const stage = w.get('[data-testid="stage-stub"]')
    expect(stage.attributes('data-hide-app')).toBe('1')
    expect(stage.attributes('data-remote')).toBe('off')
    expect(stage.attributes('data-token')).toBe('')
    expect(stage.attributes('data-count')).toBe('1')
    expect(mocks.artifacts).toHaveBeenCalled()
    w.unmount()
  })

  it('shows expired when no session is available', async () => {
    const w = mount(EmbedSessionArtifactsView, {
      global: { plugins: [i18n()], stubs: { Icon: true } },
    })
    await flushPromises()
    expect(w.find('[data-testid="embed-artifacts-expired"]').exists()).toBe(true)
    expect(w.find('[data-testid="stage-stub"]').exists()).toBe(false)
    w.unmount()
  })

  it('opens the first file regardless of its name', async () => {
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_' + 'ab'.repeat(16), expiresAt: '2099-01-01T00:00:00Z' })
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      artifacts: [
        {
          id: 'fb',
          name: 'feedback.project.json',
          kind: 'json',
          sizeBytes: 8,
          createdAt: '2026-09-01T00:00:00Z',
          revision: 1,
        },
        {
          id: 'idx',
          name: 'feedback_index.json',
          kind: 'json',
          sizeBytes: 4,
          createdAt: '2026-09-01T00:00:00Z',
          revision: 1,
        },
        {
          id: 'a1',
          name: 'clarified_requirement.json',
          kind: 'json',
          sizeBytes: 12,
          createdAt: '2026-09-01T00:00:00Z',
          revision: 1,
        },
      ],
    })
    const w = mount(EmbedSessionArtifactsView, {
      global: { plugins: [i18n()], stubs: { Icon: true } },
    })
    await flushPromises()
    const stage = w.get('[data-testid="stage-stub"]')
    expect(stage.attributes('data-count')).toBe('3')
    expect(stage.attributes('data-names')).toContain('clarified_requirement.json')
    expect(stage.attributes('data-pin')).toBe('feedback.project.json')
    expect(stage.attributes('data-names')).toContain('feedback')
    w.unmount()
  })

  it('shows feedback files supplied by the session', async () => {
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_' + 'ab'.repeat(16), expiresAt: '2099-01-01T00:00:00Z' })
    mocks.artifacts.mockResolvedValue({
      status: 'active',
      artifacts: [
        {
          id: 'idx',
          name: 'feedback_index.json',
          kind: 'json',
          sizeBytes: 4,
          createdAt: '2026-09-01T00:00:00Z',
          revision: 1,
        },
        {
          id: 'fb',
          name: 'feedback.report.json',
          kind: 'json',
          sizeBytes: 8,
          createdAt: '2026-09-01T00:00:00Z',
          revision: 1,
        },
      ],
    })
    const w = mount(EmbedSessionArtifactsView, {
      global: { plugins: [i18n()], stubs: { Icon: true } },
    })
    await flushPromises()
    const stage = w.get('[data-testid="stage-stub"]')
    expect(stage.attributes('data-count')).toBe('2')
    expect(stage.attributes('data-pin')).toBe('feedback_index.json')
    expect(stage.attributes('data-names')).toContain('feedback.report.json')
    w.unmount()
  })
})
