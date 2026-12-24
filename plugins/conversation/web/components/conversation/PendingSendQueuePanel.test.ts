// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { h } from 'vue'
import { createI18n } from 'vue-i18n'
import { describe, expect, it } from 'vitest'
import PendingSendQueuePanel, { type PendingQueueRow } from './PendingSendQueuePanel.vue'
import pages from '@/locales/zh-CN/pages.json'
import { withoutReference } from '@/test/plugins'

const row = (id: string, over: Partial<PendingQueueRow> = {}): PendingQueueRow => ({ id, text: id, images: [], annotations: [], ...over })

function mountPanel(props: Record<string, unknown>, slots: Record<string, unknown> = {}) {
  return mount(PendingSendQueuePanel, {
    props: props as never,
    slots: slots as never,
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh-CN', missingWarn: false, fallbackWarn: false, messages: { 'zh-CN': pages } })],
      stubs: { Icon: true },
    },
  })
}

function drop(w: ReturnType<typeof mountPanel>, from: number, to: number) {
  const rows = w.findAll('[data-testid="clarify-queue-item"]')
  return rows[from]!.trigger('dragstart', { dataTransfer: { setData() {}, getData: () => String(from) } }).then(() =>
    rows[to]!.trigger('drop', { dataTransfer: { getData: () => String(from) } }))
}

describe('PendingSendQueuePanel', () => {
  it.skipIf(withoutReference)('shows reference chips on queued rows that carry them', () => {
    const w = mountPanel({ items: [row('a', { references: [{ id: 'r1', kind: 'conversation', target: 's1', title: '登录重构' }] }), row('b')] })
    const rows = w.findAll('[data-testid="clarify-queue-item"]')
    expect(rows[0]!.find('[data-testid="clarify-queue-references"]').text()).toContain('登录重构')
    expect(rows[1]!.find('[data-testid="clarify-queue-references"]').exists()).toBe(false)
  })

  it('offers steer only while a turn runs, never on locked, readonly or unacknowledged rows', async () => {
    expect(mountPanel({ items: [row('a')] }).find('[data-testid="clarify-queue-steer"]').exists()).toBe(false)
    expect(mountPanel({ items: [row('', { id: undefined })], steerable: true }).find('[data-testid="clarify-queue-steer"]').exists()).toBe(false)
    expect(mountPanel({ items: [row('a')], steerable: true, readonly: true }).find('[data-testid="clarify-queue-steer"]').exists()).toBe(false)
    const w = mountPanel({ items: [row('a', { locked: true }), row('b')], steerable: true })
    const buttons = w.findAll('[data-testid="clarify-queue-steer"]')
    expect(buttons).toHaveLength(1)
    await buttons[0]!.trigger('click')
    expect(w.emitted('steer')).toEqual([[1]])
  })

  it('shows a disabled pending steer while the capability is unknown', async () => {
    const w = mountPanel({ items: [row('a'), row('', { id: undefined })], steerPending: true })
    const pending = w.findAll('[data-testid="clarify-queue-steer-pending"]')
    expect(pending).toHaveLength(1)
    expect(pending[0]!.attributes('disabled')).toBeDefined()
    await pending[0]!.trigger('click')
    expect(w.emitted('steer')).toBeUndefined()
    const known = mountPanel({ items: [row('a')], steerable: true, steerPending: true })
    expect(known.find('[data-testid="clarify-queue-steer"]').exists()).toBe(true)
    expect(known.find('[data-testid="clarify-queue-steer-pending"]').exists()).toBe(false)
  })

  it('shows a row being steered as loading, without steer or edit, until the server settles it', async () => {
    const w = mountPanel({ items: [row('a', { steer: 'pending' }), row('b')], steerable: true })
    const rows = w.findAll('[data-testid="clarify-queue-item"]')
    expect(rows[0]!.find('[data-testid="clarify-queue-steering"]').text()).toContain('引导中')
    expect(rows[0]!.find('[data-testid="clarify-queue-steer"]').exists()).toBe(false)
    expect(rows[0]!.find('[data-testid="clarify-queue-edit"]').exists()).toBe(false)
    expect(rows[0]!.find('[data-testid="clarify-queue-cancel"]').exists()).toBe(true)
    expect(rows[1]!.find('[data-testid="clarify-queue-steer"]').exists()).toBe(true)
    await w.setProps({ items: [row('b')] })
    expect(w.find('[data-testid="clarify-queue-steering"]').exists()).toBe(false)
  })

  it('labels a row the running turn handed back and does not offer to steer it again', () => {
    const w = mountPanel({ items: [row('a', { steer: 'queued' })], steerable: true, steerPending: true })
    const badge = w.find('[data-testid="clarify-queue-steer-queued"]')
    expect(badge.text()).toBe('本轮结束后处理')
    expect(badge.attributes('title')).toContain('本轮结束后发送')
    expect(w.find('[data-testid="clarify-queue-steer"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-queue-steer-pending"]').exists()).toBe(false)
    expect(w.find('[data-testid="clarify-queue-edit"]').exists()).toBe(true)
  })

  it('renders unlocked rows with handle, edit and cancel, and emits each action', async () => {
    const w = mountPanel({ items: [row('a'), row('b')] })
    const rows = w.findAll('[data-testid="clarify-queue-item"]')
    expect(rows).toHaveLength(2)
    expect(rows[0]!.attributes('draggable')).toBe('true')
    expect(rows[0]!.findAll('button')).toHaveLength(3)
    await rows[1]!.find('[data-testid="clarify-queue-edit"]').trigger('click')
    await rows[1]!.find('[data-testid="clarify-queue-cancel"]').trigger('click')
    await drop(w, 1, 0)
    expect(w.emitted('edit')).toEqual([[1]])
    expect(w.emitted('cancel')).toEqual([[1]])
    expect(w.emitted('reorder')).toEqual([[1, 0]])
  })

  it('locks a row: no handle or buttons, not draggable, and ignored as drag source or drop target', async () => {
    const w = mountPanel({ items: [row('a'), row('b'), row('local', { locked: true })] })
    const rows = w.findAll('[data-testid="clarify-queue-item"]')
    expect(rows[2]!.attributes('draggable')).toBe('false')
    expect(rows[2]!.findAll('button')).toHaveLength(0)
    expect(rows[2]!.text()).toContain('local')
    await drop(w, 0, 2)
    await drop(w, 2, 0)
    expect(w.emitted('reorder')).toBeUndefined()
    await drop(w, 1, 0)
    expect(w.emitted('reorder')).toEqual([[1, 0]])
  })

  it('renders the row-extra slot with its row before the badges', () => {
    const w = mountPanel(
      { items: [row('a', { images: [{ mimeType: 'image/png', data: 'x' }] })] },
      { 'row-extra': ({ item, index }: { item: PendingQueueRow; index: number }) => h('span', { 'data-testid': 'extra' }, `${index}:${item.id}`) },
    )
    const extra = w.find('[data-testid="extra"]')
    expect(extra.text()).toBe('0:a')
    const html = w.find('[data-testid="clarify-queue-item"]').html()
    expect(html.indexOf('data-testid="extra"')).toBeLessThan(html.indexOf('rounded-full border border-line px-1.5'))
  })

  it('keeps readonly rows free of actions without the new fields', () => {
    const w = mountPanel({ items: [row('a')], readonly: true })
    const item = w.find('[data-testid="clarify-queue-item"]')
    expect(item.attributes('draggable')).toBe('false')
    expect(item.findAll('button')).toHaveLength(0)
  })
})
