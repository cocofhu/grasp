// @vitest-environment happy-dom
import { flushPromises, mount } from '@vue/test-utils'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { h, nextTick, ref, render } from 'vue'
import { createI18n } from 'vue-i18n'
import { getFeatures } from '@/plugins/api/features'
import ChatUserMessage from './ChatUserMessage.vue'
import { createConversationChatClient } from '../../api/conversationClient'
import { useReferenceComposer } from '../../contracts/useReferenceComposer'
import { rememberReferenceCopy, toReferenceInput } from '../../contracts/referenceTokens'
import { referenceSource } from '../../contracts/referenceSources'

describe('ChatUserMessage markdown', () => {
  beforeAll(async () => {
    const preview = getFeatures().artifacts?.filePreview
    if (!preview || !referenceSource('artifact')) return
    // Start the selected plugin's lazy import outside the interaction timer.
    // Unmount synchronously so the preview never opens a file.
    const host = document.createElement('div')
    render(h(preview), host)
    render(null, host)
    await vi.dynamicImportSettled()
  }, 30_000)

  it('shows the selected skill separately from its task', () => {
    const w = mount(ChatUserMessage, { props: { text: '/skill review 检查 **移动端** 版式' } })
    expect(w.get('[data-testid="chat-skill-tag"] code').text()).toBe('review')
    expect(w.get('.chat-prose').text()).toBe('检查 移动端 版式')
    expect(w.get('.chat-prose strong').text()).toBe('移动端')
    w.unmount()
  })
  it('shows the recorded time on hover without inventing a time for older rows', () => {
    const known = mount(ChatUserMessage, { props: { text: 'A question', createdAt: '2026-10-28T08:00:00Z' } })
    expect(known.get('.chat-user-message').attributes('title')).toMatch(/2026-10-28/)
    expect(known.get('[data-testid="chat-user-actions"] time').attributes('datetime')).toBe('2026-10-28T08:00:00Z')
    const old = mount(ChatUserMessage, { props: { text: 'Old question' } })
    expect(old.get('.chat-user-message').attributes('title')).toBeUndefined()
    expect(old.find('[data-testid="chat-user-actions"] time').exists()).toBe(false)
    known.unmount(); old.unmount()
  })
  it('copies the raw message text, like Codex, and skips command echoes', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('isSecureContext', true)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const w = mount(ChatUserMessage, { props: { text: '请按 **Markdown** 验收' } })
    const button = w.get('[data-testid="chat-message-copy"]')
    expect(button.attributes('aria-label')).toBe('Copy message')
    await button.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('请按 **Markdown** 验收')
    expect(button.attributes('data-copy-state')).toBe('copied')
    const echo = mount(ChatUserMessage, { props: { text: '/new', copyable: false, bubbleClass: '!p-0' } })
    expect(echo.find('[data-testid="chat-user-actions"]').exists()).toBe(false)
    expect(echo.get('.chat-user-message').classes()).toContain('!p-0')
    w.unmount(); echo.unmount()
    vi.unstubAllGlobals()
  })
  it.skipIf(!referenceSource('artifact'))('sends the displayed file revision after copying and pasting a saved message', async () => {
    const text = 'check @report.pdf'
    const file = { kind: 'artifact' as const, target: 'file1', title: 'report.pdf', anchor: '2' }
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockClear().mockResolvedValue(undefined)
    vi.stubGlobal('isSecureContext', true)
    const w = mount(ChatUserMessage, {
      props: { text, references: [file] },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })] },
    })
    try {
      await nextTick()
      expect(w.get('a.ref-chip--artifact').attributes('href')).toContain('revision=2')
      await w.get('[data-testid="chat-message-copy"]').trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenCalledWith(text)
      const clipboardData = new DataTransfer()
      clipboardData.setData('text/plain', writeText.mock.lastCall![0])
      const composer = useReferenceComposer({ input: ref(''), textarea: ref(document.createElement('textarea')), composing: ref(false), defaultRepo: ref('') })
      composer.onPaste(new ClipboardEvent('paste', { clipboardData }))
      const request = vi.fn().mockResolvedValue({})
      const client = createConversationChatClient(request, path => path, id => '/conversations/' + id)
      await client.sendConversationTurn('dest', {
        clientMessageId: 'm1', text: composer.text.value, references: composer.refs.value.map(toReferenceInput),
      })
      expect(JSON.parse(request.mock.calls[0]![1].body).references).toEqual([{ kind: 'artifact', target: 'file1', revision: 2 }])

      // A different bubble can have the same text without an attachment.
      const plain = mount(ChatUserMessage, { props: { text } })
      await plain.get('[data-testid="chat-message-copy"]').trigger('click')
      await flushPromises()
      expect(writeText).toHaveBeenCalledTimes(2)
      expect(writeText.mock.lastCall![0]).toBe(text)
      composer.set('', [])
      const paste = new ClipboardEvent('paste', { clipboardData, cancelable: true })
      composer.onPaste(paste)
      expect(paste.defaultPrevented).toBe(false)
      expect(composer.refs.value).toEqual([])
      plain.unmount()
    } finally {
      rememberReferenceCopy('', [])
      w.unmount()
      writeText.mockRestore()
      vi.unstubAllGlobals()
    }
  })

  it('renders headings, emphasis, lists and inline code like assistant replies', () => {
    const w = mount(ChatUserMessage, {
      props: {
        testId: 'clarify-human-message',
        text: '请按 **Markdown** 验收这三项:\n\n1. 标题层级\n2. 列表\n3. `code`\n',
      },
    })
    const bubble = w.get('[data-testid="clarify-human-message"]')
    expect(bubble.classes()).toContain('chat-user-message')
    expect(bubble.find('.chat-prose').exists()).toBe(true)
    expect(bubble.find('strong').text()).toBe('Markdown')
    expect(bubble.findAll('li').map((li) => li.text())).toEqual(['标题层级', '列表', 'code'])
    expect(bubble.find('code').text()).toBe('code')
    expect(bubble.text()).not.toContain('**')
    w.unmount()
  })

  it('renders ## headings with or without a space after the hashes', () => {
    for (const text of ['## 上游交接\n\n请重点验收', '##上游交接\n\n请重点验收']) {
      const w = mount(ChatUserMessage, { props: { text } })
      expect(w.text()).toContain('上游交接')
      expect(w.text()).toContain('请重点验收')
      expect(w.text()).not.toContain('##')
      expect(w.find('p').text()).toContain('请重点验收')
      w.unmount()
    }
  })

  it('keeps plain text line breaks', () => {
    const w = mount(ChatUserMessage, { props: { text: '第一行\n第二行' } })
    expect(w.text()).toContain('第一行')
    expect(w.text()).toContain('第二行')
    expect(w.find('br').exists()).toBe(true)
    w.unmount()
  })

  it('shows raw HTML tags as text and does not execute them', () => {
    const tags = ['script', 'style', 'iframe', 'noscript', 'xmp'] as const
    for (const tag of tags) {
      const w = mount(ChatUserMessage, {
        props: { text: `说明：<${tag}>关键步骤</${tag}>` },
      })
      expect(w.text()).toContain('说明：')
      expect(w.text()).toContain('关键步骤')
      expect(w.text()).toContain(`<${tag}>`)
      expect(w.text()).toContain(`</${tag}>`)
      expect(w.element.querySelector(tag)).toBeNull()
      w.unmount()
    }
  })

  it.skipIf(!referenceSource('github_issue'))('renders referenced @labels as chips in place', async () => {
    const references = [
      { kind: 'github_issue' as const, target: 'acme/web#815', title: 'Bug', url: 'https://github.com/acme/web/issues/815', state: 'open' },
      { kind: 'github_pr' as const, target: 'acme/web#814', title: 'Fix', url: 'https://github.com/acme/web/pull/814', state: 'open' },
    ]
    const w = mount(ChatUserMessage, {
      props: { text: '@#815 @#814 这两个看看', references, defaultRepo: 'acme/web' },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: {} })] },
    })
    await nextTick()
    expect(w.find('h1').exists()).toBe(false)
    const chips = w.findAll('[data-testid="conversation-reference-chip"]')
    expect(chips.map((c) => c.text())).toEqual(['#815', '#814'])
    expect(chips[1]!.attributes('href')).toBe('https://github.com/acme/web/pull/814')
    expect(w.text()).toBe('#815 #814 这两个看看')
    w.unmount()
  })
  it.skipIf(!referenceSource('artifact'))('keeps the open preview across history refreshes only for the same artifact revision', async () => {
    const reference = { kind: 'artifact' as const, target: 'a1', title: 'design.png', anchor: '2' }
    const fetcher = vi.fn().mockResolvedValue(new Response(null, { headers: { 'Content-Type': 'image/png' } }))
    vi.stubGlobal('fetch', fetcher)
    const w = mount(ChatUserMessage, {
      props: { text: 'Review @design.png', references: [reference] },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })] },
    })
    const dialog = () => document.querySelector('[role="dialog"]')
    try {
      await nextTick()
      await w.get('a.ref-chip--artifact').trigger('click')
      await vi.dynamicImportSettled()
      await flushPromises()
      await vi.waitFor(() => expect(dialog()?.querySelector('img')).toBeTruthy())
      const opened = dialog()
      expect(opened?.querySelector('img')?.src).toContain('/a1/raw?revision=2')
      await w.setProps({ references: [{ ...reference }] })
      expect(dialog()).toBe(opened)
      expect(fetcher).toHaveBeenCalledTimes(1)
      await w.setProps({ references: [{ ...reference, anchor: '3' }] })
      expect(dialog()).toBeNull()
      await w.get('a.ref-chip--artifact').trigger('click')
      expect(dialog()).not.toBeNull()
      await w.setProps({ references: [] })
      expect(dialog()).toBeNull()
    } finally {
      w.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('renders an unavailable source as text even when other sources are available', async () => {
    const references = [{ kind: 'x_removed' as const, target: 'a1', title: 'Design', url: 'https://example.org' }]
    const w = mount(ChatUserMessage, { props: { text: 'Review @Design now', references } })
    await nextTick()
    expect(w.get('.chat-prose').text()).toBe('Review @Design now')
    expect(w.find('a').exists()).toBe(false)
    expect(w.find('[draggable=true]').exists()).toBe(false)
    w.unmount()
  })

  it.runIf(!referenceSource('artifact'))('keeps referenced @labels as text without their source', async () => {
    const references = [{ kind: 'artifact' as const, target: 'a1', title: 'Design' }]
    const w = mount(ChatUserMessage, { props: { text: 'Review @Design now', references } })
    await nextTick()
    expect(w.get('.chat-prose').text()).toBe('Review @Design now')
    w.unmount()
  })

  it('keeps historical excerpts, paths and notes in saved message chips', () => {
    const w = mount(ChatUserMessage, {
      props: { text: 'Edit', annotations: [{ jsonPath: 'fields.title', quote: 'Old title', note: 'Rename' }, { quote: 'Excerpt' }] },
      global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false, messages: {} })] },
    })
    const chip = w.get('[data-chip-kind="quote"]')
    expect(chip.text()).toBe('❝Old title')
    expect(chip.attributes('title')).toContain('fields.title')
    expect(chip.attributes('aria-label')).toContain('Rename')
    expect(w.get('[data-chip-kind="unbound"]').text()).toContain('Excerpt')
    expect(w.get('.chat-prose').text()).toBe('Edit')
    w.unmount()
  })

  it('renders structured picks as separate chips', () => {
    const w = mount(ChatUserMessage, {
      props: { text: '调整标题', annotations: [{ selector: '#title' }] },
      global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: {} })] },
    })
    expect(w.get('.chat-prose').text()).toBe('调整标题')
    expect(w.get('[data-testid="chat-message-annotations"]').text()).toBe('#title')
    w.unmount()
  })

  it.each(['/page · #title', '{"selector":"#title","label":"/page · #title"}', 'A normal sentence'])(
    'keeps selector-like text in the user message: %s',
    (line) => {
      const text = `调整标题\n\nSelected page elements:\n${line}`
      const w = mount(ChatUserMessage, {
        props: { text },
        global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: {} })] },
      })
      expect(w.get('.chat-prose').text()).toContain('Selected page elements:')
      expect(w.get('.chat-prose').text()).toContain(line)
      expect(w.getComponent({ name: 'ChatCopyButton' }).props('text')).toBe(text)
      expect(w.find('[data-testid="chat-message-annotations"]').exists()).toBe(false)
      w.unmount()
    },
  )

  it('keeps tag-like characters inside a fenced code block', () => {
    const w = mount(ChatUserMessage, {
      props: { text: '```html\n<script>alert(1)</script>\n```' },
    })
    expect(w.find('code').text()).toContain('<script>alert(1)</script>')
    expect(w.element.querySelector('script')).toBeNull()
    w.unmount()
  })
})
