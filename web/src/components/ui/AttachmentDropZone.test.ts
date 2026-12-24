// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import common from '@/locales/zh-CN/common.json'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import { REFERENCE_DRAG_TYPE, type ReferenceDropOutcome } from '@/plugins/api/reference'
import AttachmentDropZone from './AttachmentDropZone.vue'
import { withoutReference } from '@/test/plugins'

function mountZone(disabled = false, extra: { noFiles?: boolean; acceptReference?: (ref: MessageReference) => ReferenceDropOutcome } = {}) {
  return mount(AttachmentDropZone, {
    props: { disabled, ...extra },
    slots: { default: '<textarea /><button><span>attach</span></button>' },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': common } })] },
  })
}

async function drag(element: Element, type: string, dataTransfer: Partial<DataTransfer>) {
  const event = new Event(type, { bubbles: true, cancelable: true })
  Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
  element.dispatchEvent(event)
  await nextTick()
  return event
}

describe('AttachmentDropZone', () => {
  it('keeps the hint across nested elements and clears it on leave, Escape, blur and external drop', async () => {
    const w = mountZone()
    const data = { types: ['Files'], dropEffect: 'none' } as Partial<DataTransfer>
    expect((await drag(w.element, 'dragenter', data)).defaultPrevented).toBe(true)
    await drag(w.get('span').element, 'dragenter', data)
    await drag(w.get('textarea').element, 'dragleave', data)
    expect(w.find('[data-testid="attachment-drop-hint"]').exists()).toBe(true)
    await drag(w.element, 'dragleave', data)
    expect(w.find('[data-testid="attachment-drop-hint"]').exists()).toBe(false)
    for (const event of [new KeyboardEvent('keydown', { key: 'Escape' }), new Event('blur'), new Event('drop'), new Event('dragend')]) {
      await drag(w.element, 'dragover', data)
      expect(data.dropEffect).toBe('copy')
      window.dispatchEvent(event)
      await nextTick()
      expect(w.find('[data-testid="attachment-drop-hint"]').exists()).toBe(false)
    }
    w.unmount()
  })

  it('passes multiple files once while leaving text drags to the editor', async () => {
    const w = mountZone()
    const files = [new File(['a'], 'a.txt'), new File(['b'], 'b.mp4')]
    const data = { types: ['Files'], files } as unknown as DataTransfer
    await drag(w.element, 'dragenter', data)
    expect((await drag(w.get('textarea').element, 'drop', data)).defaultPrevented).toBe(true)
    expect(w.emitted('files')).toEqual([[files]])
    expect(w.find('[role="status"]').exists()).toBe(false)
    expect((await drag(w.element, 'dragover', { types: ['text/plain'] })).defaultPrevented).toBe(false)
    expect((await drag(w.element, 'drop', { types: ['text/plain'] })).defaultPrevented).toBe(false)
    w.unmount()
  })

  it('leaves a disabled reference source to the plain-text editor', async () => {
    const w = mountZone(false, { acceptReference: () => { throw new Error('unsupported reference') } })
    const data = {
      types: [REFERENCE_DRAG_TYPE, 'text/plain'],
      getData: (type: string) => type === 'text/plain' ? 'old' : JSON.stringify({ kind: 'x_removed', target: '123', title: 'old' }),
    }
    const event = await drag(w.get('textarea').element, 'drop', data)
    expect(event.defaultPrevented).toBe(false)
    expect(w.emitted('files')).toBeUndefined()
    w.unmount()
  })

  it('prevents native navigation when disabled and resets when disabled during a drag', async () => {
    const w = mountZone()
    const data = { types: ['Files'], files: [new File(['a'], 'a.txt')], dropEffect: 'copy' } as unknown as DataTransfer
    await drag(w.element, 'dragenter', data)
    await w.setProps({ disabled: true })
    await drag(w.element, 'dragover', data)
    expect(data.dropEffect).toBe('none')
    expect(w.find('[role="status"]').exists()).toBe(false)
    expect((await drag(w.element, 'drop', data)).defaultPrevented).toBe(true)
    expect(w.emitted('files')).toBeUndefined()
    w.unmount()
  })

  it('rejects directories without discarding the other files', async () => {
    const w = mountZone()
    const file = new File(['a'], 'a.txt')
    await drag(w.element, 'drop', {
      types: ['Files'],
      items: [
        { kind: 'file', webkitGetAsEntry: () => ({ isDirectory: true }), getAsFile: () => new File([], 'folder') },
        { kind: 'file', webkitGetAsEntry: () => ({ isDirectory: false }), getAsFile: () => file },
      ],
    } as unknown as DataTransfer)
    expect(w.emitted('files')).toEqual([[[file]]])
    expect(w.get('[role="alert"]').text()).toContain('文件夹')
    w.unmount()
  })

  describe('references', () => {
    const payload = JSON.stringify({ kind: 'conversation', target: 's1', title: '登录' })
    const refData = (raw = payload) => ({ types: [REFERENCE_DRAG_TYPE, 'text/plain'], dropEffect: 'none', getData: (type: string) => (type === REFERENCE_DRAG_TYPE ? raw : '') }) as unknown as DataTransfer

    it.skipIf(withoutReference)('shows the reference hint and hands the dropped reference over', async () => {
      const seen: MessageReference[] = []
      const w = mountZone(false, { acceptReference: (ref) => (seen.push(ref), 'ok') })
      const data = refData()
      const read = vi.spyOn(data, 'getData')
      await drag(w.element, 'dragenter', data)
      await drag(w.element, 'dragover', data)
      expect(data.dropEffect).toBe('copy')
      expect(read).not.toHaveBeenCalled()
      expect(w.get('[data-testid="attachment-drop-hint"]').attributes('data-kind')).toBe('reference')
      expect(w.get('[data-testid="attachment-drop-hint"]').text()).toContain('松开以引用')
      expect((await drag(w.get('textarea').element, 'drop', data)).defaultPrevented).toBe(true)
      expect(read).toHaveBeenCalledExactlyOnceWith(REFERENCE_DRAG_TYPE)
      expect(seen).toEqual([{ kind: 'conversation', target: 's1', title: '登录' }])
      expect(w.find('[data-testid="attachment-drop-notice"]').exists()).toBe(false)
      expect(w.emitted('files')).toBeUndefined()
      w.unmount()
    })

    it.skipIf(withoutReference)('explains a refused or malformed reference', async () => {
      const w = mountZone(false, { acceptReference: () => 'full' })
      await drag(w.element, 'drop', refData())
      expect(w.get('[data-testid="attachment-drop-notice"]').text()).toContain('5')
      await drag(w.element, 'drop', refData('{'))
      expect(w.get('[data-testid="attachment-drop-notice"]').text()).toBe('这里不支持这类引用')
      w.unmount()
    })

    it('leaves reference drags to the editor when the host does not accept them', async () => {
      const w = mountZone()
      expect((await drag(w.element, 'dragover', refData())).defaultPrevented).toBe(false)
      expect((await drag(w.element, 'drop', refData())).defaultPrevented).toBe(false)
      w.unmount()
    })

    it.skipIf(withoutReference)('refuses files but still takes references when files are off', async () => {
      const seen: MessageReference[] = []
      const w = mountZone(false, { noFiles: true, acceptReference: (ref) => (seen.push(ref), 'ok') })
      const files = { types: ['Files'], files: [new File(['a'], 'a.txt')], dropEffect: 'copy' } as unknown as DataTransfer
      await drag(w.element, 'dragover', files)
      expect(files.dropEffect).toBe('none')
      expect(w.find('[data-testid="attachment-drop-hint"]').exists()).toBe(false)
      expect((await drag(w.element, 'drop', files)).defaultPrevented).toBe(true)
      expect(w.emitted('files')).toBeUndefined()
      await drag(w.element, 'drop', refData())
      expect(seen).toHaveLength(1)
      w.unmount()
    })
  })
})
