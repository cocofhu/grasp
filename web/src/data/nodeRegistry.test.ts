import { beforeAll, describe, expect, it } from 'vitest'
import { loadAppMessages } from '@/test/appMessages'
import manifest from './nodeManifest.generated.json'
import {
  NODE_DEFS,
  defaultHumanGateForm,
  isPageHtmlGateBody,
  nodeColor,
  syncHumanGateFormDefaults,
} from './nodeRegistry'
import zhNodes from '@/locales/zh-CN/nodes.json'
import enNodes from '@/locales/en/nodes.json'
import { CLARIFY_CAPS, TEST_REVIEW_CAPS } from '@/test/capsFixtures'

function lookup(obj: unknown, key: string): unknown {
  return key.split('.').reduce<unknown>((o, k) => (o && typeof o === 'object' ? (o as Record<string, unknown>)[k] : undefined), obj)
}

describe('nodeRegistry', () => {
  beforeAll(() => loadAppMessages())

  it('defines exactly the manifest node types', () => {
    expect(Object.keys(NODE_DEFS).sort()).toEqual(manifest.nodeTypes.map((n) => n.type).sort())
  })

  it('configures the agent node with profile, goal and timeout only', () => {
    expect(NODE_DEFS.agent.fields.map((f) => f.key)).toEqual(['agent_profile', 'prompt', 'timeout'])
    expect(NODE_DEFS.agent.defaults).toEqual({ agent_profile: '', prompt: '' })
  })

  it('branch cases carry ids for their outlets', () => {
    const cases = NODE_DEFS.branch.defaults.cases as { id: string; when: string }[]
    expect(cases.every((c) => c.id && !('goto' in c))).toBe(true)
  })

  it('exposes merge_request as a non-verdict product of the deliver Agent', () => {
    const mr = manifest.schemas.find((s) => s.name === 'merge_request')
    expect(mr).toMatchObject({
      artifactName: 'merge_request.json',
      setTool: 'set_merge_request',
      outputKey: 'merge_request',
      outputJsonKey: 'merge_request_json',
    })
    expect(mr && 'verdict' in mr).toBe(false)
    const caps = { interaction: 'auto' as const, reads: ['*'], writes: [{ schema: 'merge_request', required: true }] }
  })

  it('every i18n key referenced by node defs exists in both locales', () => {
    const keys = new Set<string>()
    for (const def of Object.values(NODE_DEFS)) {
      for (const k of [def.label, def.desc, def.category, def.help]) if (k) keys.add(k)
      for (const f of def.fields) for (const k of [f.label, f.help, f.placeholder]) if (k) keys.add(k)
      for (const o of def.outputs) keys.add(o.desc)
    }
    for (const s of manifest.schemas) {
      keys.add(`nodes.schemas.${s.name}.label`)
      keys.add(`nodes.schemas.${s.name}.markdown`)
      if ('outputJsonKey' in s && s.outputJsonKey) keys.add(`nodes.schemas.${s.name}.json`)
    }
    for (const k of keys) {
      expect(typeof lookup(zhNodes, k), k).toBe('string')
      expect(typeof lookup(enNodes, k), k).toBe('string')
    }
  })

  it('human_gate page.html body selects an empty form', () => {
    expect(isPageHtmlGateBody('{{nodes.clarify.outputs.page}}')).toBe(true)
    expect(defaultHumanGateForm('{{nodes.clarify.outputs.page}}')).toEqual([])
    expect(defaultHumanGateForm('{{nodes.clarify.outputs.research}}')).toEqual([
      { key: 'comment', label: '评审意见', required: false },
    ])
    const cfg: Record<string, unknown> = { body_template: 'page.html' }
    syncHumanGateFormDefaults(cfg)
    expect(cfg.form).toEqual([])
    const untouched: Record<string, unknown> = {}
    syncHumanGateFormDefaults(untouched)
    expect(untouched.form).toBeUndefined()
  })

  it('colors unknown types like an agent', () => {
    expect(nodeColor('agent')).toBe(nodeColor('nope'))
    expect(nodeColor('input')).not.toBe(nodeColor('agent'))
    expect(nodeColor('agent', 0.13)).toBe('rgb(var(--c-hue-1) / 0.13)')
  })
})
