// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import { embedDemoChannelName } from '../lib/inbox/embedDemoPreview'
import { SANDBOX_ATTR } from '@/plugins/api/shared/htmlPreviewSandbox'

vi.mock('vue-router', () => ({
  useRoute: () => ({ params: { sessionId: 'run-1' } }),
}))

import EmbedSessionDemoView from './EmbedSessionDemoView.vue'

const channels: BroadcastChannel[] = []

function i18n() {
  return createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common } } })
}

function listen() {
  const ch = new BroadcastChannel(embedDemoChannelName('run-1'))
  channels.push(ch)
  const seen: unknown[] = []
  ch.onmessage = (ev) => seen.push(ev.data)
  return { ch, seen }
}

afterEach(() => {
  for (const ch of channels.splice(0)) ch.close()
  document.documentElement.classList.remove('light')
})

describe('EmbedSessionDemoView', () => {
  it('renders the one frame from the same-origin channel, not from the host message', async () => {
    const { ch, seen } = listen()
    const w = mount(EmbedSessionDemoView, { global: { plugins: [i18n()] }, attachTo: document.body })
    await vi.waitFor(() => expect(seen).toContainEqual({ kind: 'ready', sessionId: 'run-1' }))
    window.dispatchEvent(
      new MessageEvent('message', { data: { type: 'grasp-embed:demo', action: 'open', html: '<p>nope</p>' } }),
    )
    await flushPromises()
    expect(document.body.textContent).not.toContain('nope')
    ch.postMessage({ kind: 'show', sessionId: 'run-1', html: '<p>preview-b</p>', label: '方案 B' })
    await flushPromises()
    const frame = document.body.querySelector('iframe')
    expect(frame?.getAttribute('sandbox')).toBe(SANDBOX_ATTR)
    expect(frame?.getAttribute('srcdoc')).toContain('preview-b')
    expect(document.body.querySelector('[role="dialog"]')).toBeNull()
    w.unmount()
  })
})
