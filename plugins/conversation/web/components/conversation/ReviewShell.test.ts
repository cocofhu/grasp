// @vitest-environment happy-dom
import { defineComponent, h, onMounted } from 'vue'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { artifactPanel } from '../../lib/chat/conversationPanelRegistry'
import { createI18n } from 'vue-i18n'
import pages from '@/locales/zh-CN/pages.json'
import ReviewShell from './ReviewShell.vue'
import { useConversationArtifacts, type ConversationArtifacts } from '../../contracts/conversationArtifacts'
import { registerStageLinks } from '../../lib/conversation/stageLinks'
import { PANEL_MEMORY_LIMIT, PANEL_MEMORY_STORAGE_KEY, ensureConversationDrawer, readArtifactPanelOpen, readRememberedPanelMode, resetConversationDrawers, writeArtifactPanelOpen } from '../../lib/chat/conversationDrawer'

enableAutoUnmount(afterEach)
afterEach(() => { document.body.replaceChildren(); localStorage.clear(); resetConversationDrawers() })

function mountShell(props: { scopeKey?: string; sessionId?: string; chatOnly?: boolean; splitDrawer?: boolean; rememberArtifactPanel?: boolean; panelMemoryKey?: string; sessionName?: string } = {}) {
  const mountedChat = vi.fn()
  const mountedStage = vi.fn()
  let artifacts: ConversationArtifacts | null = null
  const Chat = defineComponent({
    setup() {
      artifacts = useConversationArtifacts()
      onMounted(mountedChat)
      return () => h('input', { 'data-testid': 'chat-draft', value: '保留草稿' })
    },
  })
  const Stage = defineComponent({
    setup() { onMounted(mountedStage); return () => h('div', { 'data-testid': 'stage-slot' }, '产物') },
  })
  const wrapper = mount(ReviewShell, {
    props: { scopeKey: 'conversation:session-1', sessionId: 'session-1', ...props },
    slots: { sidebar: () => h(Chat), stage: () => h(Stage) },
    attachTo: document.body,
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })] },
  })
  return { wrapper, mountedChat, mountedStage, openArtifact: (target: Parameters<ConversationArtifacts['open']>[0]) => artifacts!.open(target) }
}

describe('ReviewShell toolbar session name', () => {
  it('shows a passed session name and keeps 对话 when the name is omitted', async () => {
    const named = mountShell({ sessionName: '优化这里的段间距' })
    expect(named.wrapper.get('[data-testid="conversation-title"]').text()).toBe('优化这里的段间距')
    expect(named.wrapper.get('[data-testid="conversation-title"]').attributes('title')).toBe('优化这里的段间距')
    await named.wrapper.setProps({ sessionName: '丙' })
    expect(named.wrapper.get('[data-testid="conversation-title"]').text()).toBe('丙')
    const plain = mountShell()
    expect(plain.wrapper.get('[data-testid="conversation-title"]').text()).toBe('对话')
    expect(plain.wrapper.find('[data-testid="conversation-title-skeleton"]').exists()).toBe(false)
  })

  it('does not render the toolbar for chat-only, even with a session name', () => {
    const host = mountShell({ chatOnly: true, sessionName: '不会出现' })
    expect(host.wrapper.find('.conversation-toolbar').exists()).toBe(false)
    expect(host.wrapper.find('[data-testid="conversation-title"]').exists()).toBe(false)
    expect(host.wrapper.find('[data-testid="conversation-title-skeleton"]').exists()).toBe(false)
  })

  it('shows the placeholder bar for an empty session name', () => {
    const host = mountShell({ sessionName: '' })
    expect(host.wrapper.find('[data-testid="conversation-title-skeleton"]').exists()).toBe(true)
    expect(host.wrapper.find('[data-testid="conversation-title"]').exists()).toBe(false)
    expect(host.wrapper.get('.conversation-heading').text()).not.toContain('对话')
  })
})

describe('ReviewShell conversation layout', () => {
  it.runIf(!artifactPanel)('restores a stale artifact drawer as resources and ignores stale file actions', async () => {
    writeArtifactPanelOpen(true, 'artifacts', 'chat')
    const host = mountShell({ splitDrawer: true, rememberArtifactPanel: true, panelMemoryKey: 'chat' })
    await flushPromises()
    expect(host.wrapper.find('[data-testid="conversation-panel-toggle"]').exists()).toBe(false)
    expect(host.wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('resources')
    await host.wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
    await host.openArtifact({ name: 'old.md' })
    expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
    await host.openArtifact({ preview: true })
    expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
  })

  it.skipIf(!artifactPanel)('starts with the conversation and keeps both the draft and product mounted while toggling', async () => {
    const { wrapper, mountedChat, mountedStage } = mountShell()
    expect(wrapper.find('[data-testid="conversation-resource-toggle"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="review-shell-sidebar"]').isVisible()).toBe(true)
    expect(wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
    expect(mountedStage).toHaveBeenCalledOnce()
    await wrapper.get('[data-testid="chat-draft"]').setValue('尚未发送')
    await wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
    expect(wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
    await wrapper.get('[data-testid="conversation-panel-close"]').trigger('click')
    expect((wrapper.get('[data-testid="chat-draft"]').element as HTMLInputElement).value).toBe('尚未发送')
    expect(mountedChat).toHaveBeenCalledOnce()
    expect(mountedStage).toHaveBeenCalledOnce()
  })

  it.skipIf(!artifactPanel)('opens the existing scoped stage from artifact/tool references and closes on a new execution scope', async () => {
    const openArtifact = vi.fn()
    const openPreview = vi.fn()
    const unregister = registerStageLinks('session-1', { hasArtifact: () => true, openArtifact, canOpenPreview: () => true, openPreview })
    try {
      const host = mountShell()
      await host.openArtifact({ name: 'review.json', sessionId: 'session-1' })
      expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(openArtifact).toHaveBeenCalledWith('review.json')
      await host.openArtifact({ preview: true })
      expect(openPreview).toHaveBeenCalledOnce()
      await host.wrapper.setProps({ scopeKey: 'conversation:session-2' })
      await flushPromises()
      expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
    } finally { unregister() }
  })

  it('keeps embedded chat-only credentials away from product mounting or artifact controls', async () => {
    const host = mountShell({ chatOnly: true })
    expect(host.wrapper.find('[data-testid="conversation-panel-toggle"]').exists()).toBe(false)
    expect(host.wrapper.find('[data-testid="review-shell-stage"]').exists()).toBe(false)
    expect(host.mountedStage).not.toHaveBeenCalled()
    await host.openArtifact({ name: 'private.json' })
    expect(host.wrapper.find('[data-testid="conversation-artifact-panel"]').exists()).toBe(false)
    expect(host.mountedChat).toHaveBeenCalledOnce()
  })

  it('does not open another registered run or borrow a sole stage without an explicit host run', async () => {
    const openArtifact = vi.fn()
    const unregister = registerStageLinks('other-run', { hasArtifact: () => true, openArtifact, canOpenPreview: () => false, openPreview: vi.fn() })
    try {
      const host = mountShell()
      await host.openArtifact({ sessionId: 'other-run', name: 'private.json' })
      expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
      const unscoped = mountShell({ sessionId: '' })
      await unscoped.openArtifact({ name: 'private.json' })
      expect(unscoped.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
      expect(openArtifact).not.toHaveBeenCalled()
    } finally { unregister() }
  })

  it.skipIf(!artifactPanel)('opens one sandbox drawer from icon buttons and drops it when the conversation changes', async () => {
    const entry = ensureConversationDrawer('session-1')
    const host = mountShell({ splitDrawer: true })
    expect(host.wrapper.find('[data-testid="conversation-resource-toggle"]').exists()).toBe(true)
    const artifact = host.wrapper.get('[data-testid="conversation-panel-toggle"]')
    expect(artifact.text()).not.toContain('产物')
    await host.wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
    expect(host.wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('resources')
    await artifact.trigger('click')
    expect(artifact.attributes('aria-pressed')).toBe('true')
    expect(host.wrapper.get('[data-testid="conversation-resource-toggle"]').attributes('aria-pressed')).toBe('false')
    const epoch = entry!.resetEpoch
    await host.wrapper.setProps({ scopeKey: 'conversation:session-2' })
    await flushPromises()
    expect(host.wrapper.get('[data-testid="conversation-artifact-panel"]').isVisible()).toBe(false)
    expect(artifact.attributes('aria-pressed')).toBe('false')
    expect(entry!.resetEpoch).toBe(epoch + 1)
    const embedded = mountShell({ splitDrawer: true, chatOnly: true })
    expect(embedded.wrapper.find('[data-testid="conversation-resource-toggle"]').exists()).toBe(false)
    expect(embedded.wrapper.find('[data-testid="conversation-panel-toggle"]').exists()).toBe(false)
  })

  it.skipIf(!artifactPanel)('opens an artifact reference on the artifact icon and a preview on the resource icon', async () => {
    const openArtifact = vi.fn()
    const openPreview = vi.fn()
    const unregister = registerStageLinks('session-1', { hasArtifact: () => true, openArtifact, canOpenPreview: () => true, openPreview })
    try {
      const host = mountShell({ splitDrawer: true })
      await host.openArtifact({ name: 'review.json', sessionId: 'session-1' })
      expect(host.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('true')
      expect(host.wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('artifacts')
      expect(openArtifact).toHaveBeenCalledWith('review.json')
      await host.openArtifact({ preview: true, sessionId: 'session-1' })
      expect(host.wrapper.get('[data-testid="conversation-resource-toggle"]').attributes('aria-pressed')).toBe('true')
      expect(host.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('false')
      expect(openPreview).toHaveBeenCalledOnce()
    } finally { unregister() }
  })
})

describe('ReviewShell chat links', () => {
  const mountWithLinks = (props: { sessionId?: string; chatOnly?: boolean } = {}) =>
    mount(ReviewShell, {
      props: { scopeKey: 'conversation:session-1', sessionId: 'session-1', splitDrawer: true, ...props },
      slots: {
        sidebar: () => h('div', { class: 'chat-prose' }, [
          h('a', { href: 'http://127.0.0.1:5173/login', 'data-testid': 'local' }, 'local'),
          h('a', { href: 'https://github.com/acme/web/pull/1', 'data-testid': 'remote' }, 'remote'),
        ]),
        stage: () => h('div', { 'data-testid': 'stage-slot' }),
      },
      attachTo: document.body,
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': pages } })] },
    })

  it('opens a loopback link in the sandbox browser on the right and leaves other links alone', async () => {
    const openUrl = vi.fn(() => true)
    const unregister = registerStageLinks('session-1', { hasArtifact: () => false, openArtifact: vi.fn(), canOpenPreview: () => true, openPreview: vi.fn(), openUrl })
    const popup = vi.spyOn(window, 'open').mockImplementation(() => null)
    try {
      const wrapper = mountWithLinks()
      const local = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 })
      wrapper.get('[data-testid="local"]').element.dispatchEvent(local)
      await flushPromises()
      expect(local.defaultPrevented).toBe(true)
      expect(openUrl).toHaveBeenCalledWith('http://127.0.0.1:5173/login')
      expect(wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('resources')

      const remote = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 })
      wrapper.get('[data-testid="remote"]').element.dispatchEvent(remote)
      expect(remote.defaultPrevented).toBe(false)
      expect(openUrl).toHaveBeenCalledTimes(1)
      expect(popup).not.toHaveBeenCalled()
    } finally {
      unregister()
      popup.mockRestore()
    }
  })

  it('falls back to a new window when no stage can open the url', async () => {
    const popup = vi.spyOn(window, 'open').mockImplementation(() => null)
    try {
      const wrapper = mountWithLinks()
      const local = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 })
      wrapper.get('[data-testid="local"]').element.dispatchEvent(local)
      await flushPromises()
      expect(popup).toHaveBeenCalledWith('http://127.0.0.1:5173/login', '_blank', 'noopener,noreferrer')
      const embedded = mountWithLinks({ chatOnly: true })
      const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 })
      embedded.get('[data-testid="local"]').element.dispatchEvent(click)
      expect(click.defaultPrevented).toBe(false)
    } finally {
      popup.mockRestore()
    }
  })
})

describe('ReviewShell artifact panel session', () => {
  it.skipIf(!artifactPanel)('stays open across pending and recent scopes, stays closed after the user closes, and does not open the previous file', async () => {
    const openArtifact = vi.fn()
    const openPreview = vi.fn()
    const links = { hasArtifact: () => true, openArtifact, canOpenPreview: () => true, openPreview }
    const unregisterPending = registerStageLinks('session-pending', links)
    const unregisterRecent = registerStageLinks('session-recent', links)
    try {
      const pending = mountShell({
        rememberArtifactPanel: true,
        splitDrawer: true,
        scopeKey: 'conversation:pending:1',
        sessionId: 'session-pending',
      })
      expect(pending.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
      expect(readArtifactPanelOpen()).toBe(false)
      expect(localStorage.length).toBe(0)

      await pending.wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
      expect(pending.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(pending.wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('artifacts')
      expect(readArtifactPanelOpen()).toBe(true)
      expect(openArtifact).not.toHaveBeenCalled()
      expect(localStorage.getItem(PANEL_MEMORY_STORAGE_KEY)).not.toBeNull()

      const epoch = ensureConversationDrawer('session-pending')!.resetEpoch
      await pending.wrapper.setProps({ scopeKey: 'conversation:pending:2' })
      expect(pending.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(pending.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('true')
      expect(readArtifactPanelOpen()).toBe(true)
      expect(openArtifact).not.toHaveBeenCalled()
      expect(ensureConversationDrawer('session-pending')!.resetEpoch).toBe(epoch + 1)

      pending.wrapper.unmount()
      const recent = mountShell({
        rememberArtifactPanel: true,
        splitDrawer: true,
        scopeKey: 'conversation:recent:1',
        sessionId: 'session-recent',
      })
      expect(recent.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(recent.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('true')
      expect(openArtifact).not.toHaveBeenCalled()

      await recent.wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
      expect(readArtifactPanelOpen()).toBe(false)
      expect(recent.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)

      await recent.wrapper.setProps({ scopeKey: 'conversation:recent:2' })
      expect(recent.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
      expect(recent.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('false')
      expect(readArtifactPanelOpen()).toBe(false)

      recent.wrapper.unmount()
      const back = mountShell({
        rememberArtifactPanel: true,
        scopeKey: 'conversation:pending:3',
        sessionId: 'session-pending',
      })
      expect(back.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(readArtifactPanelOpen('session-pending')).toBe(true)
      expect(readArtifactPanelOpen()).toBe(false)
      back.wrapper.unmount()

      const fresh = mountShell({
        rememberArtifactPanel: true,
        splitDrawer: true,
        scopeKey: 'conversation:new:1',
        sessionId: 'session-new',
      })
      expect(fresh.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
      await fresh.wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
      await fresh.wrapper.setProps({ scopeKey: 'conversation:new:2' })
      expect(fresh.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(readArtifactPanelOpen('session-recent')).toBe(false)
      expect(openArtifact).not.toHaveBeenCalled()
      expect(openPreview).not.toHaveBeenCalled()
    } finally {
      unregisterPending()
      unregisterRecent()
    }
  })

  it.skipIf(!artifactPanel)('reopens each chat on its own home, also after a reload', async () => {
    const conversationA = { rememberArtifactPanel: true, splitDrawer: true, panelMemoryKey: 'conversation:a' }
    const first = mountShell({ ...conversationA, scopeKey: 'conversation:a:pending', sessionId: '' })
    await first.wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
    expect(readArtifactPanelOpen('conversation:a')).toBe(true)
    expect(readRememberedPanelMode('conversation:a')).toBe('resources')
    await first.wrapper.setProps({ scopeKey: 'conversation:a:session-a', sessionId: 'session-a' })
    expect(first.wrapper.get('[data-testid="conversation-artifact-panel"]').attributes('data-drawer-mode')).toBe('resources')
    first.wrapper.unmount()

    const conversationB = { rememberArtifactPanel: true, splitDrawer: true, panelMemoryKey: 'conversation:b' }
    const other = mountShell({ ...conversationB, scopeKey: 'conversation:b:session-b', sessionId: 'session-b' })
    expect(other.wrapper.get('[data-testid="conversation-resource-toggle"]').attributes('aria-pressed')).toBe('true')
    await other.wrapper.get('[data-testid="conversation-resource-toggle"]').trigger('click')
    expect(readArtifactPanelOpen('conversation:b')).toBe(false)
    other.wrapper.unmount()

    const back = mountShell({ ...conversationA, scopeKey: 'conversation:a:session-a', sessionId: 'session-a' })
    expect(back.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
    expect(back.wrapper.get('[data-testid="conversation-resource-toggle"]').attributes('aria-pressed')).toBe('true')
    expect(back.wrapper.get('[data-testid="conversation-panel-toggle"]').attributes('aria-pressed')).toBe('false')
    await back.wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
    expect(readRememberedPanelMode('conversation:a')).toBe('artifacts')
    back.wrapper.unmount()

    const closed = mountShell({ ...conversationB, scopeKey: 'conversation:b:session-b', sessionId: 'session-b' })
    expect(closed.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
  })

  it('ignores broken stored memory', () => {
    localStorage.setItem(PANEL_MEMORY_STORAGE_KEY, '{not json')
    expect(readArtifactPanelOpen('conversation:x')).toBe(false)
    localStorage.setItem(PANEL_MEMORY_STORAGE_KEY, JSON.stringify({ last: { open: 'yes' }, chats: [['conversation:x', { open: true, mode: 'bogus' }], ['conversation:y', null], [7, { open: true }], 'bad'] }))
    expect(readArtifactPanelOpen()).toBe(false)
    expect(readArtifactPanelOpen('conversation:x')).toBe(true)
    expect(readRememberedPanelMode('conversation:x')).toBe('artifacts')
    expect(readArtifactPanelOpen('conversation:y')).toBe(false)
    localStorage.setItem(PANEL_MEMORY_STORAGE_KEY, JSON.stringify({ chats: { 'conversation:x': { open: true } } }))
    expect(readArtifactPanelOpen('conversation:x')).toBe(false)
  })

  it('drops the least recently used chats first, numeric session ids included', () => {
    writeArtifactPanelOpen(true, 'resources', '42')
    for (let i = 0; i < PANEL_MEMORY_LIMIT - 1; i++) writeArtifactPanelOpen(true, 'resources', `chat-${i}`)
    writeArtifactPanelOpen(false, undefined, '42')
    writeArtifactPanelOpen(true, 'artifacts', '7')
    const stored = JSON.parse(localStorage.getItem(PANEL_MEMORY_STORAGE_KEY)!) as { chats: [string, unknown][] }
    const keys = stored.chats.map(([key]) => key)
    expect(keys).toHaveLength(PANEL_MEMORY_LIMIT)
    expect(keys).not.toContain('chat-0')
    expect(keys.slice(-2)).toEqual(['42', '7'])
    expect(readArtifactPanelOpen('42')).toBe(false)
    expect(readRememberedPanelMode('42')).toBe('resources')
  })

  it('keeps chats another tab wrote', () => {
    writeArtifactPanelOpen(true, 'resources', 'conversation:here')
    const stored = JSON.parse(localStorage.getItem(PANEL_MEMORY_STORAGE_KEY)!) as { last: unknown; chats: [string, unknown][] }
    stored.chats.push(['conversation:other-tab', { open: true, mode: 'artifacts' }])
    localStorage.setItem(PANEL_MEMORY_STORAGE_KEY, JSON.stringify(stored))
    writeArtifactPanelOpen(false, undefined, 'conversation:here')
    expect(readArtifactPanelOpen('conversation:other-tab')).toBe(true)
    expect(readArtifactPanelOpen('conversation:here')).toBe(false)
  })

  it.skipIf(!artifactPanel)('opens a cited file once and does not open it again when the scope changes', async () => {
    const openArtifact = vi.fn()
    const unregister = registerStageLinks('session-1', { hasArtifact: () => true, openArtifact, canOpenPreview: () => false, openPreview: vi.fn() })
    try {
      const host = mountShell({ rememberArtifactPanel: true, splitDrawer: true })
      await host.openArtifact({ name: 'review.json', sessionId: 'session-1' })
      expect(openArtifact).toHaveBeenCalledTimes(1)
      expect(openArtifact).toHaveBeenCalledWith('review.json')
      expect(readArtifactPanelOpen()).toBe(true)
      await host.wrapper.setProps({ scopeKey: 'conversation:session-2' })
      expect(host.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
      expect(openArtifact).toHaveBeenCalledTimes(1)
      expect(readArtifactPanelOpen()).toBe(true)
    } finally { unregister() }
  })

  it.skipIf(!artifactPanel)('keeps chat-only and public shells from rewriting the session switch', async () => {
    writeArtifactPanelOpen(true)
    const embedded = mountShell({ chatOnly: true, rememberArtifactPanel: true, scopeKey: 'embedded-review:1' })
    expect(embedded.wrapper.find('[data-testid="conversation-panel-toggle"]').exists()).toBe(false)
    expect(embedded.wrapper.find('[data-testid="review-shell-stage"]').exists()).toBe(false)
    expect(readArtifactPanelOpen()).toBe(true)
    await embedded.wrapper.setProps({ scopeKey: 'embedded-review:2' })
    expect(readArtifactPanelOpen()).toBe(true)

    resetConversationDrawers()
    const pub = mountShell({ rememberArtifactPanel: false, scopeKey: 'public-review:1', sessionId: 'public-share' })
    expect(pub.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
    await pub.wrapper.get('[data-testid="conversation-panel-toggle"]').trigger('click')
    expect(pub.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(true)
    expect(readArtifactPanelOpen()).toBe(false)
    writeArtifactPanelOpen(true)
    await pub.wrapper.setProps({ scopeKey: 'public-review:2' })
    expect(pub.wrapper.get('[data-testid="stage-slot"]').isVisible()).toBe(false)
    expect(readArtifactPanelOpen()).toBe(true)
  })
})
