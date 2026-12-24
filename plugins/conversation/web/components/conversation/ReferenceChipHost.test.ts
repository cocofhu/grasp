// @vitest-environment happy-dom
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import common from '@/locales/zh-CN/common.json'
import pages from '@/locales/zh-CN/pages.json'
import type { MessageReference } from '@/plugins/api/transport/apiTypes'
import ReferenceChipHost from './ReferenceChipHost.vue'
import { referenceSource } from '../../contracts/referenceSources'
import { withoutReference } from '@/test/plugins'

function render(reference: MessageReference, removable = false) {
  return mount(ReferenceChipHost, {
    props: { reference, removable },
    global: { plugins: [createI18n({ legacy: false, locale: 'zh-CN', messages: { 'zh-CN': { ...common, ...pages } } })] },
  })
}

function dragStart(el: Element) {
  const store = new Map<string, string>()
  const dataTransfer = { effectAllowed: 'all', setData: (k: string, v: string) => void store.set(k, v), getData: (k: string) => store.get(k) ?? '', clearData: () => store.clear() }
  const event = new Event('dragstart', { bubbles: true })
  Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
  el.dispatchEvent(event)
  return JSON.parse(store.get('application/x-grasp-reference') || 'null')
}

describe('ReferenceChipHost drag', () => {
  it.skipIf(!referenceSource('artifact'))('drags a sent artifact chip with the revision the server pinned', () => {
    const w = render({ kind: 'artifact', target: 'a1', title: 'design.md', anchor: '2', id: 'ref-1' })
    expect(w.attributes('draggable')).toBe('true')
    expect(w.attributes('title')).toContain('2')
    expect(dragStart(w.element)).toEqual({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 2 })
  })

  it.skipIf(withoutReference)('shows a picked revision and drags sessions without one', () => {
    if (referenceSource('artifact')) expect(render({ kind: 'artifact', target: 'a1', title: 'design.md', revision: 3 }).attributes('title')).toContain('3')
    expect(dragStart(render({ kind: 'conversation', target: 's1', title: '登录', anchor: 'm9' }).element)).toEqual({ kind: 'conversation', target: 's1', title: '登录' })
  })

  it('does not drag composer chips or broken references', () => {
    for (const w of [render({ kind: 'conversation', target: 's1', title: '登录' }, true), render({ kind: 'conversation', target: 's1', title: '登录', error: 'deleted' })]) {
      expect(w.attributes('draggable')).toBeUndefined()
      expect(dragStart(w.element)).toBeNull()
    }
  })
})

describe('ReferenceChipHost denied reason', () => {
  it.skipIf(withoutReference)('translates a stored denial code and keeps an older stored message', () => {
    const denied = (error: string) => render({ kind: 'github_issue', target: 'acme/web#3', title: 'Bug', access: 'denied', error }).attributes('title')
    if (!referenceSource('github_issue')) {
      expect(denied('forbidden')).toBeUndefined()
      expect(render({ kind: 'github_issue', target: 'acme/web#3', title: 'Bug' }).text()).toBe('@Bug')
      return
    }
    expect(denied('forbidden')).toBe('无权访问：GitHub 拒绝访问：凭据没有该仓库的读权限')
    expect(denied('GitHub 凭据无效或已过期')).toBe('无权访问：GitHub 凭据无效或已过期')
  })
})
