import { describe, expect, it } from 'vitest'
import { createFeatureRegistry } from '@/plugins/api/registry'
import { defineProjectTab, projectTabs, projectTabsTarget } from './projectTabs'

describe('project tab extension point', () => {
  const basic = { titleKey: 'example.reports', icon: 'chart', component: {}, order: 40 }
  const reports = defineProjectTab({ ...basic, id: 'extra.reports', visible: ctx => ctx.projectId === 'one' })
  const logs = defineProjectTab({ ...basic, id: 'extra.logs', order: 20 })
  it('mounts optional tabs in registry order and checks visibility per project', () => {
    const registry = createFeatureRegistry()
    registry.add('extra', { widgets: [reports, logs] })
    registry.add('projects', { provides: [projectTabsTarget] })
    const items = registry.features().widgets(projectTabsTarget)
    expect(projectTabs(items, { projectId: 'one' })).toEqual([logs, reports])
    expect(projectTabs(items, { projectId: 'two' })).toEqual([logs])
    expect(projectTabs([], { projectId: 'one' })).toEqual([])
  })
  it('excludes incomplete tab declarations', () => {
    const bad = { id: 'extra.invalid', component: {}, order: 1, target: projectTabsTarget } as const
    expect(projectTabs([bad, logs], { projectId: 'one' })).toEqual([logs])
  })
  it('rejects duplicate contributions', () => {
    const registry = createFeatureRegistry()
    registry.add('projects', { provides: [projectTabsTarget] })
    registry.add('extra', { widgets: [logs, logs] })
    expect(() => registry.features()).toThrow(/Duplicate widget/)
  })
})
