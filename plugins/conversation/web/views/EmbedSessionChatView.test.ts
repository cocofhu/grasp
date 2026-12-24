// @vitest-environment happy-dom
import { getFeatures } from '@/plugins/api/features'
import { defineComponent, h } from 'vue'
import { createI18n } from 'vue-i18n'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import pages from '@/locales/zh-CN/pages.json'

const mocks = vi.hoisted(() => ({ redeem: vi.fn(), addPick: vi.fn() }))

vi.mock('vue-router', () => ({ useRoute: () => ({ params: { sessionId: 'run-1' } }) }))
vi.mock('../contracts/embedChat', async () => {
  const actual = await vi.importActual<typeof import('../contracts/embedChat')>('../contracts/embedChat')
  return { ...actual, redeemEmbedTicket: mocks.redeem }
})
vi.mock('../lib/conversation/conversationEmbedClient', () => ({
  conversationEmbedClient: (_: string, token: string, expire: () => void) => ({ token, expire }),
}))
vi.mock('../components/conversation/ConversationPane.vue', () => ({
  default: defineComponent({
    props: ['embedded'],
    emits: ['ready'],
    setup(props, { expose }) {
      expose({ addPick: mocks.addPick })
      return () => h('div', {
        'data-testid': 'chat-stub',
        'data-token': props.embedded.token,
        onClick: props.embedded.expire,
      })
    },
  }),
}))

import EmbedSessionChatView from './EmbedSessionChatView.vue'
import { loadEmbedSession, saveEmbedSession } from '../contracts/embedChat'
import { LOCALE_STORAGE_KEY, locale, setLocale } from '@/plugins/api/shared/locale'
import * as localeSettings from '@/plugins/api/shared/locale'

function mountView() {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })
  return mount(EmbedSessionChatView, { global: { plugins: [i18n] } })
}

beforeEach(() => {
  sessionStorage.clear()
  localStorage.clear()
  mocks.redeem.mockReset()
  mocks.addPick.mockClear()
  history.replaceState(null, '', '/embed/sessions/run-1/chat')
})
afterEach(() => vi.restoreAllMocks())

describe('EmbedSessionChatView', () => {
  it('applies the opening language before announcing the chat, including after refresh', async () => {
    await setLocale('en')
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_a', expiresAt: '2099-01-01T00:00:00Z' })
    history.replaceState(null, '', '/embed/sessions/run-1/chat#theme=light&lang=zh-CN')
    const w = mountView()
    await vi.waitFor(() => expect(w.get('[data-testid="chat-stub"]').attributes('data-token')).toBe('gse_a'))
    expect(locale.value).toBe('zh-CN')
    expect(document.documentElement.lang).toBe('zh-CN')
    expect(w.get('[data-testid="chat-stub"]').attributes('data-token')).toBe('gse_a')
    w.unmount()
  })

  it('redeems the fragment ticket, strips it from the URL and keeps the token', async () => {
    history.replaceState(null, '', '/embed/sessions/run-1/chat#ticket=tk1')
    mocks.redeem.mockResolvedValue({ kind: 'conversation', token: 'gse_a', expiresAt: '2099-01-01T00:00:00Z' })
    const w = mountView()
    await flushPromises()
    expect(mocks.redeem).toHaveBeenCalledWith('tk1', 'run-1')
    expect(window.location.hash).toBe('')
    expect(w.get('[data-testid="chat-stub"]').attributes('data-token')).toBe('gse_a')
    expect(loadEmbedSession('run-1')?.token).toBe('gse_a')
  })

  it('reuses the stored token after a reload without a ticket', async () => {
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_b', expiresAt: '2099-01-01T00:00:00Z' })
    const w = mountView()
    await flushPromises()
    expect(mocks.redeem).not.toHaveBeenCalled()
    expect(w.get('[data-testid="chat-stub"]').attributes('data-token')).toBe('gse_b')
  })

  it('shows the reopen hint without a usable credential', async () => {
    history.replaceState(null, '', '/embed/sessions/run-1/chat#ticket=spent')
    mocks.redeem.mockResolvedValue(null)
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-testid="chat-stub"]').exists()).toBe(false)
    expect(w.get('[data-testid="embed-chat-expired"]').text()).toContain('对话已断开')
  })

  it('drops the token when the chat reports it invalid', async () => {
    saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_c', expiresAt: '2099-01-01T00:00:00Z' })
    const w = mountView()
    await flushPromises()
    await w.getComponent<import('vue').ComponentPublicInstance>('[data-testid="chat-stub"]').trigger('click')
    await flushPromises()
    expect(loadEmbedSession('run-1')).toBeNull()
    expect(w.find('[data-testid="embed-chat-expired"]').exists()).toBe(true)
  })

  it('shows a network error when redemption fails and nothing is stored', async () => {
    history.replaceState(null, '', '/embed/sessions/run-1/chat#ticket=tk2')
    mocks.redeem.mockRejectedValue(new Error('502'))
    const w = mountView()
    await flushPromises()
    expect(w.find('[data-testid="embed-chat-network"]').exists()).toBe(true)
  })

  it('tells the preview page it is ready only once the chat is live', async () => {
    const parent = { postMessage: vi.fn() }
    Object.defineProperty(window, 'parent', { value: parent, configurable: true })
    try {
      saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_d', expiresAt: '2099-01-01T00:00:00Z' })
      const w = mountView()
      await flushPromises()
      expect(parent.postMessage).not.toHaveBeenCalled()
      await w.getComponent<import('vue').ComponentPublicInstance>('[data-testid="chat-stub"]').vm.$emit('ready')
      await w.getComponent<import('vue').ComponentPublicInstance>('[data-testid="chat-stub"]').vm.$emit('ready')
      expect(parent.postMessage.mock.calls.map((c) => c[0])).toEqual([
        { type: 'grasp-embed:ready', artifacts: !!getFeatures().artifacts },
        { type: 'grasp-embed:lang', lang: locale.value },
      ])
    } finally {
      Object.defineProperty(window, 'parent', { value: window, configurable: true })
    }
  })

  it('passes a language switch in the main Grasp tab on to the preview page', async () => {
    const parent = { postMessage: vi.fn() }
    Object.defineProperty(window, 'parent', { value: parent, configurable: true })
    const before = locale.value
    try {
      saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_l', expiresAt: '2099-01-01T00:00:00Z' })
      const w = mountView()
      await flushPromises()
      await w.getComponent<import('vue').ComponentPublicInstance>('[data-testid="chat-stub"]').vm.$emit('ready')
      parent.postMessage.mockClear()
      const next = before === 'en' ? 'zh-CN' : 'en'
      window.dispatchEvent(new StorageEvent('storage', { key: LOCALE_STORAGE_KEY, newValue: next }))
      await vi.waitFor(() => expect(parent.postMessage).toHaveBeenCalledWith({ type: 'grasp-embed:lang', lang: next }, '*'))
    } finally {
      await setLocale(before)
      Object.defineProperty(window, 'parent', { value: window, configurable: true })
    }
  })

  it('tells the preview page when there is no usable session, so it can grey out Pick and Chat', async () => {
    const parent = { postMessage: vi.fn() }
    Object.defineProperty(window, 'parent', { value: parent, configurable: true })
    try {
      const w = mountView()
      await flushPromises()
      expect(w.find('[data-testid="embed-chat-expired"]').exists()).toBe(true)
      expect(parent.postMessage.mock.calls.map((c) => c[0])).toEqual([{ type: 'grasp-embed:session', ok: false }])

      parent.postMessage.mockClear()
      saveEmbedSession('run-1', { kind: 'conversation', token: 'gse_e', expiresAt: '2099-01-01T00:00:00Z' })
      const live = mountView()
      await flushPromises()
      await live.getComponent<import('vue').ComponentPublicInstance>('[data-testid="chat-stub"]').trigger('click')
      expect(parent.postMessage.mock.calls.map((c) => c[0])).toEqual([{ type: 'grasp-embed:session', ok: false }])
    } finally {
      Object.defineProperty(window, 'parent', { value: window, configurable: true })
    }
  })

  it('follows the preview page theme without saving it', async () => {
    localStorage.setItem('grasp-theme', 'dark')
    history.replaceState(null, '', '/embed/sessions/run-1/chat#theme=light')
    const parent = { postMessage: vi.fn() }
    Object.defineProperty(window, 'parent', { value: parent, configurable: true })
    const root = document.documentElement
    try {
      const w = mountView()
      await flushPromises()
      expect(window.location.hash).toBe('')
      expect(root.classList.contains('light')).toBe(true)

      window.dispatchEvent(
        new MessageEvent('message', { data: { type: 'grasp-embed:theme', theme: 'dark' }, source: parent as never }),
      )
      expect(root.classList.contains('light')).toBe(false)
      window.dispatchEvent(new MessageEvent('message', { data: { type: 'grasp-embed:theme', theme: 'light' } }))
      expect(root.classList.contains('light')).toBe(false)
      expect(localStorage.getItem('grasp-theme')).toBe('dark')

      w.unmount()
      expect(root.classList.contains('light')).toBe(false)
    } finally {
      Object.defineProperty(window, 'parent', { value: window, configurable: true })
    }
  })

  it('forwards a pick only from the parent preview page', async () => {
    const parent = { postMessage: vi.fn() }
    vi.stubGlobal('parent', parent)
    try {
      saveEmbedSession('run-1', { kind: 'conversation', token: 'valid', expiresAt: '2099-01-01T00:00:00Z' })
      const w = mountView()
      await flushPromises()
      const data = { type: 'grasp-embed:pick', payload: { selector: 'button.next', tagName: 'BUTTON' } }
      window.dispatchEvent(new MessageEvent('message', { data }))
      expect(mocks.addPick).not.toHaveBeenCalled()
      window.dispatchEvent(new MessageEvent('message', { data, source: parent as unknown as Window }))
      expect(mocks.addPick).toHaveBeenCalledWith(expect.objectContaining({ selector: 'button.next' }))
      w.unmount()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
