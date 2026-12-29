import { describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { errorCatalog, mergePages } from '../../vite-plugins/pluginLocales'

const manifest = {
  not_found: 'Kernel.NotFound',
  failed_operation: 'AgentLoop.FailedOperation',
  omitted: 'SomePlugin.Omitted',
}

describe('error catalog assembly', () => {
  it('never reads or bundles an omitted plugin, even with a full manifest', () => {
    const catalog = errorCatalog(new Set(['agent-loop', 'empty']), manifest)
    const read = vi.fn((path: string) => {
      if (path === 'kernel/errors') return { not_found: 'missing' }
      if (path === 'plugins/agent-loop') return { failed_operation: 'failed' }
      throw new Error(path)
    })
    expect(catalog.ids).toEqual({ not_found: 'Kernel.NotFound', failed_operation: 'AgentLoop.FailedOperation' })
    expect(catalog.messages(read)).toEqual({ errors: { not_found: 'missing', failed_operation: 'failed' } })
    expect(read).toHaveBeenCalledTimes(2)
  })

  it('resolves local names in their own namespaces and keeps explicit codes', async () => {
    const catalog = errorCatalog(new Set(['agent-loop', 'knowledge']), {
      ...manifest,
      'Knowledge.DocumentNotFound': 'Knowledge.DocumentNotFound',
      'AgentLoop.DocumentNotFound': 'AgentLoop.DocumentNotFound',
    })
    const messages = catalog.messages(owner => {
      if (owner === 'kernel/errors') return { not_found: 'missing' }
      if (owner === 'plugins/agent-loop') return { DocumentNotFound: 'result not found', failed_operation: 'failed' }
      return { DocumentNotFound: 'missing {name}' }
    })
    expect(messages.errors).toEqual({
      not_found: 'missing', failed_operation: 'failed',
      AgentLoop: { DocumentNotFound: 'result not found' },
      Knowledge: { DocumentNotFound: 'missing {name}' },
    })
    vi.doMock('virtual:grasp/error-ids', () => ({ default: catalog.ids }))
    try {
      const { apiErrorText } = await import('../plugins/api/transport/apiErrors')
      const { t, te } = createI18n({ legacy: false, locale: 'en', messages: { en: messages } }).global
      const translator = { t, te, locale: 'en' }
      expect(apiErrorText({ id: 'Knowledge.DocumentNotFound', kind: 'NotFound', params: { name: 'design' } }, '', translator)).toBe('missing design')
      expect(apiErrorText({ code: 'AgentLoop.DocumentNotFound' }, '', translator)).toBe('result not found')
      expect(apiErrorText({ code: 'failed_operation' }, '', translator)).toBe('failed')
      expect(apiErrorText({ code: 'SomePlugin.Omitted', kind: 'NotFound' }, '', translator)).toBe('missing')
    } finally {
      vi.doUnmock('virtual:grasp/error-ids')
    }
  })

  it('rejects missing, invalid, undeclared and cross-plugin translations', () => {
    const catalog = errorCatalog(new Set(['agent-loop']), manifest)
    const build = (messages: unknown) => catalog.messages(owner => owner === 'kernel/errors' ? { not_found: 'missing' } : messages)
    expect(() => build(null)).toThrow('plugins/agent-loop: expected an errors catalog')
    expect(() => build({})).toThrow('plugins/agent-loop: missing translation for failed_operation')
    expect(() => build({ failed_operation: ' ' })).toThrow('empty translation for failed_operation')
    expect(() => build({ failed_operation: 42 })).toThrow('empty translation for failed_operation')
    expect(() => build({ other: 'other' })).toThrow('undeclared error other')
    expect(() => build({ not_found: 'other' })).toThrow('plugins/agent-loop: undeclared error not_found')
  })
})

describe('page catalog assembly', () => {
  it.each(['__proto__', 'constructor', 'prototype', 'toString'])('rejects the reserved key %s at every level', name => {
    const pages = { inbox: { title: 'Inbox' } }
    expect(() => mergePages(pages, { [name]: 'Text' })).toThrow(`Invalid translation key pages.${name}`)
    expect(() => mergePages(pages, { inbox: { [name]: { link: 'Open' } } }))
      .toThrow(`Invalid translation key pages.inbox.${name}`)
    expect(pages).toEqual({ inbox: { title: 'Inbox' } })
  })

  it('creates independent branches and leaves inherited messages untouched', () => {
    const inherited = { inbox: { title: 'Other' } }
    const pages = Object.create(inherited)
    mergePages(pages, { inbox: { title: 'Inbox' } })
    mergePages(pages, { inbox: { actions: ['Open', 'Close'] } })
    expect(inherited.inbox).toEqual({ title: 'Other' })
    expect(Object.hasOwn(pages, 'inbox')).toBe(true)
    expect(JSON.parse(JSON.stringify(pages))).toEqual({ inbox: { title: 'Inbox', actions: ['Open', 'Close'] } })
    expect(() => mergePages(pages, { inbox: { actions: [] } })).toThrow('Duplicate translation pages.inbox.actions')
  })

  it('defines a new translation without calling an inherited setter', () => {
    const write = vi.fn()
    const pages = Object.create(Object.defineProperty({}, 'label', { set: write }))
    mergePages(pages, { label: 'Title' })
    expect(write).not.toHaveBeenCalled()
    expect(Object.entries(pages)).toEqual([['label', 'Title']])
  })

  it('rejects empty or mixed translation arrays', () => {
    for (const actions of [[], ['Open', ' '], ['Open', 1]]) {
      expect(() => mergePages({}, { actions })).toThrow('Empty translation pages.actions')
    }
  })

  it('merges independent page branches without overwriting host or plugin text', () => {
    const pages = { inbox: { menu: { pick: 'Pick' } } }
    mergePages(pages, { inbox: { menu: { session: 'Reference' } } })
    expect(pages).toEqual({ inbox: { menu: { pick: 'Pick', session: 'Reference' } } })
    expect(() => mergePages(pages, { inbox: { menu: { pick: 'other' } } })).toThrow('Duplicate translation pages.inbox.menu.pick')
    expect(() => mergePages(pages, { inbox: 'other' })).toThrow('Duplicate translation pages.inbox')
    expect(() => mergePages(pages, { inbox: { menu: { session: {} } } })).toThrow('Duplicate translation pages.inbox.menu.session')
    expect(() => mergePages(pages, { 'inbox.menu': 'other' })).toThrow('Invalid translation key')
    expect(() => mergePages(pages, { empty: ' ' })).toThrow('Empty translation')
  })
})
