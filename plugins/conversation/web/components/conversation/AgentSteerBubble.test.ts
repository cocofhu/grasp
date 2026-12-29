// @vitest-environment happy-dom
import { createI18n } from 'vue-i18n'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import { EMBED_IMAGE_PREVIEW_KEY } from '../../lib/inbox/embedImagePreview'
import ChatImagePreviewModal from '@/components/ui/ChatImagePreviewModal.vue'
import ChatCopyButton from '../chat/ChatCopyButton.vue'
import AgentSteerBubble from './AgentSteerBubble.vue'

function mountBubble(props: Record<string, unknown>, provide: Record<symbol, unknown> = {}) {
  const i18n = createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })
  return mount(AgentSteerBubble, {
    props: { label: '引导', text: '', ...props },
    global: {
      plugins: [i18n],
      provide,
      stubs: {
        Icon: true,
        ChatImagePreviewModal: true,
      },
    },
  })
}

describe('AgentSteerBubble', () => {
  it('renders markdown blocks inside the shared steer bubble', () => {
    const w = mountBubble({ text: '**加粗**\n\n- 第一项\n- 第二项\n\n```sh\nnpm test\n```' })
    expect(w.get('.agent-steer-markdown strong').text()).toBe('加粗')
    expect(w.findAll('.agent-steer-markdown li').map((item) => item.text())).toEqual(['第一项', '第二项'])
    expect(w.get('.agent-steer-markdown pre').text()).toContain('npm test')
    expect(w.get('.agent-steer-body').classes()).toContain('agent-steer-body-block')
  })

  it('copies the original Markdown without the badge or thumbnail count', () => {
    const text = 'Check **both**\n\n- API\n- UI'
    const w = mountBubble({ text: text + '\n[attachments] spec.pdf, 1 image', imageUrls: ['https://example.com/a.png'] })
    expect(w.getComponent(ChatCopyButton).props('text')).toBe(text + '\n[attachments] spec.pdf')
    expect(w.find('[data-testid="chat-user-actions"] time').exists()).toBe(false)
    w.unmount()
  })

  it('omits an invalid timestamp and keeps text copyable', () => {
    const w = mountBubble({ text: 'one more thing', createdAt: 'invalid' })
    expect(w.find('time').exists()).toBe(false)
    expect(w.get('[data-testid="agent-steer-bubble"]').attributes('title')).toBeUndefined()
    expect(w.getComponent(ChatCopyButton).props('text')).toBe('one more thing')
    w.unmount()
  })

  it('can show the time on an image without offering to copy the thumbnail count', () => {
    const createdAt = '2026-10-28T08:00:25Z'
    const w = mountBubble({ text: '[附件] 图片 ×1', imageUrls: ['https://example.com/a.png'], createdAt })
    expect(w.get('time').attributes('datetime')).toBe(createdAt)
    expect(w.findComponent(ChatCopyButton).exists()).toBe(false)
    w.unmount()
  })

  it('shows an image-only steer as badged thumbnails without an empty bubble', () => {
    const w = mountBubble({
      text: '[附件] 图片 ×1',
      imageUrls: ['data:image/png;base64,AAAA'],
    })
    const image = w.get('[data-testid="agent-steer-image-0"]')
    expect(image.get('[data-testid="agent-steer-image-thumb"] img').attributes('src')).toBe('data:image/png;base64,AAAA')
    expect(image.get('[data-testid="agent-steer-image-thumb"] img').attributes('loading')).toBe('lazy')
    expect(image.get('[data-testid="agent-steer-image-thumb"]').classes()).toEqual(expect.arrayContaining(['h-20', 'w-20']))
    expect(image.get('[data-testid="agent-steer-image-badge"]').text()).toBe('引导')
    expect(w.find('[data-testid="agent-steer-bubble"]').exists()).toBe(false)
    expect(w.find('[data-testid="chat-user-actions"]').exists()).toBe(false)
    expect(w.find('[data-testid="agent-steer-text-badge"]').exists()).toBe(false)
    expect(w.get('[data-testid="agent-timeline-steer"]').text()).not.toMatch(/附件|图片 ×/u)
  })

  it('badges both the images and the text bubble, without an inline prefix', () => {
    const w = mountBubble({
      text: '按钮换成蓝色\n[附件] 图片 ×2',
      imageUrls: ['https://example.com/a.png', 'data:image/png;base64,BBBB'],
    })
    expect(w.findAll('[data-testid="agent-steer-image-badge"]').map((badge) => badge.text())).toEqual(['引导', '引导'])
    expect(w.get('[data-testid="agent-steer-text-badge"]').text()).toBe('引导')
    expect(w.get('.agent-steer-markdown').text()).toBe('按钮换成蓝色')
    expect(w.getComponent(ChatCopyButton).props('text')).toBe('按钮换成蓝色')
    expect(w.find('.agent-steer-label').exists()).toBe(false)
  })

  it('preserves inline counts written by the user', () => {
    const text = '展示图标、图片 ×2 和插图'
    const w = mountBubble({ text, imageUrls: ['https://example.com/a.png'] })
    expect(w.get('.agent-steer-markdown').text()).toBe(text)
  })

  it('drops the image count from an English attachment line and keeps the files', () => {
    const w = mountBubble({
      text: 'make it blue\n[attachments] spec.pdf, 2 images',
      imageUrls: ['https://example.com/a.png', 'data:image/png;base64,BBBB'],
    })
    const body = w.get('.agent-steer-markdown').text()
    expect(body).toContain('[attachments] spec.pdf')
    expect(body).not.toContain('images')
    const imagesOnly = mountBubble({ text: '[attachments] 1 image', imageUrls: ['https://example.com/a.png'] })
    expect(imagesOnly.find('.agent-steer-markdown').exists()).toBe(false)
  })

  it('opens a clicked thumbnail in the image preview', async () => {
    const w = mountBubble({ text: '', imageUrls: ['https://example.com/a.png'] })
    const modal = w.getComponent(ChatImagePreviewModal)
    expect(modal.props('open')).toBe(false)
    await w.get('[data-testid="agent-steer-image-thumb"]').trigger('click')
    expect(modal.props('open')).toBe(true)
    expect(modal.props('src')).toBe('https://example.com/a.png')
    expect(modal.props('label')).toBe('引导 1')
    modal.vm.$emit('close')
    await w.vm.$nextTick()
    expect(modal.props('open')).toBe(false)
  })

  it('hands the preview to the embed window when one is provided', async () => {
    const embed = { open: vi.fn(), close: vi.fn() }
    const w = mountBubble({ text: '', imageUrls: ['https://example.com/a.png'] }, { [EMBED_IMAGE_PREVIEW_KEY as symbol]: embed })
    expect(w.findComponent(ChatImagePreviewModal).exists()).toBe(false)
    await w.get('[data-testid="agent-steer-image-thumb"]').trigger('click')
    expect(embed.open).toHaveBeenCalledWith('https://example.com/a.png', '引导 1')
  })

  it('drops duplicate and unsupported image URLs', () => {
    const w = mountBubble({
      text: '看这里',
      imageUrls: [' https://example.com/a.png ', 'https://example.com/a.png', 'javascript:alert(1)', 'file:///etc/passwd', ''],
    })
    expect(w.findAll('[data-testid="agent-steer-image-thumb"] img').map((img) => img.attributes('src'))).toEqual(['https://example.com/a.png'])
    expect(w.findComponent(ChatImagePreviewModal).exists()).toBe(true)
  })

  it('renders an image embedded in Markdown', () => {
    const w = mountBubble({ text: '![diagram](data:image/png;base64,AAAA)' })
    expect(w.get('.agent-steer-markdown img').attributes('src')).toBe('data:image/png;base64,AAAA')
    expect(w.get('[data-testid="agent-steer-text-badge"]').text()).toBe('引导')
  })
})
