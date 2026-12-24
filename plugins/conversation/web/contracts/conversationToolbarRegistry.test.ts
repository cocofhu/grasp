// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import ConversationToolbarWidgets from '../components/chat/ConversationToolbarWidgets.vue'
import { sandboxInfoToolbarEntry } from '@plugins/sandbox/web/contracts/sandboxInfoToolbar'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as identityApi } from '@plugins/identity/web/contracts/client'
import type { Conversation } from '@/plugins/api/transport/apiTypes'
import { featureHttp } from '@/plugins/api/index'
import { resetSSHGatewayForTest } from '@plugins/identity/web/contracts/useSSHGateway'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { ConversationToolbarContext } from './conversationToolbarRegistry'
import { withoutWorkspaceChanges } from '@/test/plugins'

const session: Conversation = {
  id: 'conversation-1', userId: 'user-1', title: 'Conversation', agentName: 'Agent',
  status: 'running', restarts: 0, createdAt: '', updatedAt: '', busy: false, waiting: 0,
}

function render(context: ConversationToolbarContext) {
  return mount(ConversationToolbarWidgets, {
    attachTo: document.body,
    props: { context },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })] },
  })
}

afterEach(() => {
  document.body.replaceChildren()
  resetSSHGatewayForTest()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('conversation toolbar registrations', () => {
  it.skipIf(withoutWorkspaceChanges)('aborts the workspace summary and removes its outside listener when unmounted', async () => {
    const list = vi.spyOn(featureHttp, 'request').mockReturnValue(new Promise(() => {}))
    const add = vi.spyOn(document, 'addEventListener')
    const remove = vi.spyOn(document, 'removeEventListener')
    const wrapper = render({
      surface: 'conversation',
      workspace: { target: { kind: 'conversation', id: 'session-1' } },
    })
    const trigger = wrapper.get('[data-testid="workspace-changes"]')
    vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(10, 10, 32, 32))
    await trigger.trigger('click')
    expect(document.querySelector('[data-testid="workspace-changes-card"]')).not.toBeNull()
    const signal = list.mock.calls[0]?.[1]?.signal
    const listener = add.mock.calls.find(call => call[0] === 'pointerdown' && call[2] === true)?.[1]
    expect(signal?.aborted).toBe(false)
    expect(listener).toBeTypeOf('function')

    wrapper.unmount()

    expect(signal?.aborted).toBe(true)
    expect(remove).toHaveBeenCalledWith('pointerdown', listener, true)
    expect(document.querySelector('[data-testid="workspace-changes-card"]')).toBeNull()
  })

  it('stops the sandbox refresh timer and aborts pending details when unmounted', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
    vi.spyOn(identityApi, 'sshGateway').mockResolvedValue({ enabled: false })
    const loadDetails = vi.spyOn(conversationApi, 'getConversationTaskInfo').mockReturnValue(new Promise(() => {}))
    const refresh = vi.fn()
    const wrapper = render({
      surface: 'conversation',
      widgets: [sandboxInfoToolbarEntry],
      sandboxInfo: { loadTask: conversationApi.getConversationTaskInfo, session, busy: false, paused: false, waking: false, onRefresh: refresh },
    })
    await wrapper.get('[data-testid="sandbox-info-toggle"]').trigger('click')
    await flushPromises()
    const details = document.querySelector<HTMLButtonElement>('[data-testid="sandbox-info-details-toggle"]')
    expect(details).not.toBeNull()
    details?.click()
    await flushPromises()
    const signal = loadDetails.mock.calls[0]?.[1]
    expect(signal?.aborted).toBe(false)
    vi.advanceTimersByTime(10_000)
    expect(refresh).toHaveBeenCalledTimes(2)

    wrapper.unmount()

    expect(signal?.aborted).toBe(true)
    vi.advanceTimersByTime(30_000)
    expect(refresh).toHaveBeenCalledTimes(2)
    expect(document.querySelector('[data-testid="sandbox-info-panel"]')).toBeNull()
  })
})
