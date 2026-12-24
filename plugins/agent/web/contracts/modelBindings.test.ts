import { describe, expect, it } from 'vitest'
import { boundConfigurationIds, modelRouteValue, parseModelRoute } from './modelBindings'
import type { ModelConfiguration } from '@/plugins/api/transport/apiTypes'

describe('group-qualified model routing', () => {
  it('reads existing singleton bindings and keeps the explicit default first', () => {
    expect(boundConfigurationIds(undefined)).toEqual([])
    expect(boundConfigurationIds({ kind: 'configuration', configurationId: 'primary' })).toEqual(['primary'])
    expect(boundConfigurationIds({ kind: 'configuration', configurationId: 'b', configurationIds: ['a', 'b', 'c', 'a'] })).toEqual(['b', 'a', 'c'])
  })
  it('preserves original model IDs and distinguishes the same model through two groups', () => {
    const id = '厂商/model/with spaces'
    expect(modelRouteValue('first', id)).not.toBe(modelRouteValue('second', id))
    expect(parseModelRoute(modelRouteValue('first', id))).toEqual({ configurationId: 'first', modelId: id })
    expect(parseModelRoute('vendor/model')).toEqual({ modelId: 'vendor/model' })
    expect(parseModelRoute('@group:broken')).toEqual({ modelId: '@group:broken' })
    expect(parseModelRoute('@group:[1,2]')).toEqual({ modelId: '@group:[1,2]' })
  })
  it('resolves all mode from the current active catalog and keeps an unavailable default explicit', () => {
    const binding = { kind: 'configuration' as const, configurationId: 'default', allConfigurations: true }
    const catalog = [{ id: 'first', state: 'active' }, { id: 'default', state: 'disabled' }, { id: 'off', state: 'disabled' }] as ModelConfiguration[]
    expect(boundConfigurationIds(binding, catalog)).toEqual(['default', 'first'])
    expect(boundConfigurationIds(binding, [...catalog, { id: 'new', state: 'active' } as ModelConfiguration])).toEqual(['default', 'first', 'new'])
    expect(boundConfigurationIds(binding)).toEqual(['default'])
  })

})
