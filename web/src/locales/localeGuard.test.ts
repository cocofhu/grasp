import { describe, expect, it } from 'vitest'
import activeIds from 'virtual:grasp/error-ids'
import zhPlugins from 'virtual:grasp/plugin-messages/zh-CN'
import zhErrors from 'virtual:grasp/error-messages/zh-CN'
import enPlugins from 'virtual:grasp/plugin-messages/en'
import enErrors from 'virtual:grasp/error-messages/en'
import errorIds from '../data/errorIds.generated.json'
import errorCodes from '../data/errorCodes.generated.json'
import { selectedPlugins } from '../plugins/selection.generated'

const zhFiles = import.meta.glob<Record<string, unknown>>('./zh-CN/*.json', { eager: true, import: 'default' })
const enFiles = import.meta.glob<Record<string, unknown>>('./en/*.json', { eager: true, import: 'default' })

const CJK = /[\u3400-\u9fff\uff00-\uffef]/
const ENV_TOKEN = /\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b/

/** Every leaf as [dotted key, value]. */
function leaves(obj: unknown, prefix = ''): [string, string][] {
  if (typeof obj === 'string') return [[prefix, obj]]
  if (!obj || typeof obj !== 'object') return []
  return Object.entries(obj as Record<string, unknown>).flatMap(([k, v]) => leaves(v, prefix ? `${prefix}.${k}` : k))
}

function merged(files: Record<string, Record<string, unknown>>): [string, string][] {
  return Object.values(files).flatMap((f) => leaves(f))
}

const en = merged({ ...enFiles, enPlugins, enErrors })
const zh = merged({ ...zhFiles, zhPlugins, zhErrors })

/** English values that intentionally contain Chinese. */
const CJK_ALLOWED = new Set([
  'shell.langSelect',
  'pages.installation.channels.badgeFeishu',
])

describe('locale guard', () => {
  it('maps every registered API error to a unique identifier', () => {
    expect(Object.keys(errorIds).sort()).toEqual([...errorCodes].sort())
    expect(new Set(Object.values(errorIds)).size).toBe(errorCodes.length)
  })

  it('translates every API error in the selected product', () => {
    for (const entries of [zh, en]) {
      const errorKeys = entries.filter(([key]) => key.startsWith('errors.')).map(([key]) => key)
      expect(errorKeys.sort()).toEqual(Object.keys(activeIds).map((code) => `errors.${code}`).sort())
    }
  })

  it('retains host actions and includes only selected plugin page messages', () => {
    for (const entries of [zh, en]) {
      const keys = new Map(entries)
      expect(keys.has('pages.conversation.reference.menu.pick')).toBe(true)
      expect(keys.has('pages.conversation.reference.menu.upload')).toBe(true)
      for (const key of ['pickerLabel', 'menu.session', 'denied', 'tabs.issue']) {
        expect(keys.has(`pages.conversation.reference.${key}`)).toBe(selectedPlugins.has('reference'))
      }
      for (const key of ['nav.artifacts', 'route.artifacts', 'route.embedArtifacts', 'pages.artifacts.total']) {
        expect(keys.has(key), key).toBe(selectedPlugins.has('artifact'))
      }
      expect(keys.has('pages.workspaceChanges.changes')).toBe(selectedPlugins.has('workspace-changes'))
    }
  })

  it('uses the same named parameters in both language catalogs', () => {
    const params = (text: string) => [...new Set(text.match(/\{\w+\}/g))].sort()
    const english = new Map(en)
    for (const [key, value] of zh) {
      expect(params(value), key).toEqual(params(english.get(key) || ''))
    }
  })

  it('zh-CN and en have the same keys', () => {
    const zhKeys = new Set(zh.map(([k]) => k))
    const enKeys = new Set(en.map(([k]) => k))
    expect([...zhKeys].filter((k) => !enKeys.has(k))).toEqual([])
    expect([...enKeys].filter((k) => !zhKeys.has(k))).toEqual([])
  })

  it('English copy has no Chinese text', () => {
    expect(en.length).toBeGreaterThan(1000)
    const bad = en.filter(([k, v]) => !CJK_ALLOWED.has(k) && CJK.test(v))
    expect(bad).toEqual([])
  })

  it('onboarding and the create wizard never show environment variable names', () => {
    const scoped = (rows: [string, string][]) =>
      rows.filter(([k, v]) => (k.startsWith('pages.onboarding.') || k.startsWith('pages.agentStudio.wizard.apiKey.')) && ENV_TOKEN.test(v))
    expect(scoped(en)).toEqual([])
    expect(scoped(zh)).toEqual([])
  })
})
