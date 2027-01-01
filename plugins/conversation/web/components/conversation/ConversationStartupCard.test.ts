// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zh from '@/locales/zh-CN/pages.json'
import ConversationStartupCard from './ConversationStartupCard.vue'
import { conversationBootPhase } from '../../lib/conversation/conversationBoot'
import type { ConversationSandboxInfo, Conversation } from '@/plugins/api/transport/apiTypes'

const i18n = () => createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': zh } })
const T0 = '2026-11-15T00:00:00Z'

function session(sandbox: Partial<ConversationSandboxInfo> | null, status: Conversation['status'] = 'starting'): Conversation {
  return {
    id: 's1', userId: 'u', title: '', agentName: 'Conversation', status, restarts: 0, busy: false, waiting: 0,
    createdAt: T0, updatedAt: T0,
    sandbox: sandbox ? { id: 7, name: 'sb', status: 'creating', connected: false, keepAlive: false, hasCodeServer: false, createdAt: T0, ...sandbox } : undefined,
  }
}
const mountCard = (s: Conversation, hasMessage = false) =>
  mount(ConversationStartupCard, { props: { session: s, hasMessage }, global: { plugins: [i18n()] } })
const states = (w: ReturnType<typeof mountCard>) =>
  w.findAll('[data-testid="conversation-startup-step"]').map((s) => s.attributes('data-state'))

describe('conversationBootPhase', () => {
  it('follows sandbox status, container status and session status', () => {
    expect(conversationBootPhase(session(null))).toBe(0)
    expect(conversationBootPhase(session({ status: 'pulling' }))).toBe(0)
    expect(conversationBootPhase(session({ status: 'creating' }))).toBe(0)
    expect(conversationBootPhase(session({ status: 'creating', containerStatus: 'created' }))).toBe(0)
    expect(conversationBootPhase(session({ status: 'creating', containerStatus: 'running' }))).toBe(1)
    expect(conversationBootPhase(session({ status: 'running', containerStatus: 'running' }))).toBe(2)
    expect(conversationBootPhase(session({ status: 'running' }, 'running'))).toBe(3)
  })
})

describe('ConversationStartupCard', () => {
  afterEach(() => vi.useRealTimers())

  it('keeps the steps expandable below a sent message without prompting a second send', async () => {
    const w = mountCard(session({ status: 'pulling' }), true)
    const head = w.get('[data-testid="conversation-startup-head"]')
    expect(head.attributes('aria-expanded')).toBe('false')
    expect(states(w)).toEqual([])
    expect(w.get('[data-testid="conversation-startup-hint"]').text()).toBe('首次拉取镜像可能需要几分钟。')
    await head.trigger('click')
    expect(states(w)).toEqual(['running', 'pending', 'pending'])
    await w.setProps({ session: session({ status: 'creating' }) })
    expect(w.find('[data-testid="conversation-startup-hint"]').exists()).toBe(false)
    w.unmount()
  })

  it('uses the session boot checklist steps and advances only on real states', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(Date.parse(T0) + 42_000)
    const w = mountCard(session({ status: 'pulling' }))
    expect(w.findAll('[data-testid="conversation-startup-step"]').map((s) => s.text())).toEqual(['启动沙箱', '准备工作区', '连接 Agent'])
    expect(w.get('[data-testid="conversation-startup-title"]').text()).toBe('正在启动 Agent')
    expect(w.get('[data-testid="conversation-startup-elapsed"]').text()).toBe('42s')
    expect(w.get('[data-testid="conversation-startup-context"]').text()).toBe('正在拉取镜像…')
    expect(w.get('[data-testid="conversation-startup-hint"]').text()).toContain('首次拉取镜像')
    expect(states(w)).toEqual(['running', 'pending', 'pending'])

    vi.advanceTimersByTime(60_000)
    await w.vm.$nextTick()
    expect(states(w)).toEqual(['running', 'pending', 'pending'])

    await w.setProps({ session: session({ status: 'creating', containerStatus: 'running' }) })
    expect(states(w)).toEqual(['done', 'running', 'pending'])
    expect(w.get('[data-testid="conversation-startup-context"]').text()).toBe('正在准备工作环境…')
    expect(w.get('[data-testid="conversation-startup-hint"]').text()).not.toContain('首次拉取镜像')

    await w.setProps({ session: session({ status: 'running', containerStatus: 'running' }) })
    expect(states(w)).toEqual(['done', 'done', 'running'])
    expect(w.get('[data-testid="conversation-startup-context"]').text()).toBe('正在连接 Agent…')
  })

  it('does not step back when a poll loses the live container status', async () => {
    const w = mountCard(session({ status: 'creating', containerStatus: 'running' }))
    await w.setProps({ session: session({ status: 'creating' }) })
    expect(states(w)).toEqual(['done', 'running', 'pending'])
  })

  it('starts over for a new sandbox', async () => {
    const w = mountCard(session({ status: 'creating', containerStatus: 'running' }))
    await w.setProps({ session: session({ id: 8, status: 'pulling' }) })
    expect(states(w)).toEqual(['running', 'pending', 'pending'])
  })

  it('hides the elapsed time without a sandbox timestamp', () => {
    const w = mountCard(session({ createdAt: undefined }))
    expect(w.find('[data-testid="conversation-startup-elapsed"]').exists()).toBe(false)
  })
})
