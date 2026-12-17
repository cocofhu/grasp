import { describe, expect, it } from 'vitest'
import enNav from '@/locales/en/nav.json'
import zhNav from '@/locales/zh-CN/nav.json'
import { isRunSectionPath, isHomeSectionPath, sidebarNavGroups } from './sidebarNav'

describe('sidebarNav (plan g1.1)', () => {
  it('workspace primary is exactly home / runs / workflows / usage / settings', () => {
    expect(sidebarNavGroups).toHaveLength(1)
    expect(sidebarNavGroups[0].titleKey).toBeUndefined()
    const items = sidebarNavGroups[0].items
    expect(items.map((i) => i.to)).toEqual([
      '/dashboard',
      '/runs',
      '/workflows',
      '/stats',
      '/settings',
    ])
    expect(items.find((i) => i.to === '/runs')).toEqual({
      to: '/runs',
      icon: 'runs',
      labelKey: 'nav.runs',
    })
    expect(items.find((i) => i.to === '/workflows')).toEqual({
      to: '/workflows',
      icon: 'workflow',
      labelKey: 'nav.workflows',
    })
    expect(items.find((i) => i.to === '/stats')).toEqual({
      to: '/stats',
      icon: 'chart',
      labelKey: 'nav.stats',
    })
    expect(zhNav.nav.runs).toBe('运行记录')
    expect(enNav.nav.runs).toBe('Run history')
  })

  it('does not expose collapsed pages or config group as workspace primary', () => {
    const allTos = sidebarNavGroups.flatMap((g) => g.items.map((i) => i.to))
    expect(allTos).not.toContain('/notifications')
    expect(allTos).not.toContain('/artifacts')
    expect(allTos).not.toContain('/agents')
    expect(allTos).not.toContain('/sandboxes')
    expect(allTos).toContain('/runs')
    expect(allTos).not.toContain('/integrations')
    expect(allTos).not.toContain('/triggers')
    expect(sidebarNavGroups.some((g) => g.titleKey === 'nav.groupConfig')).toBe(false)
  })

  it('keeps the runs label key and does not put gates in the workspace nav', () => {
    const items = sidebarNavGroups[0].items
    expect(items.find((i) => i.to === '/runs')?.labelKey).toBe('nav.runs')
    expect(items.find((i) => i.to === '/gates')).toBeUndefined()
  })

  it('treats the run list/detail as the runs section', () => {
    expect(isRunSectionPath('/runs')).toBe(true)
    expect(isRunSectionPath('/runs/run-1')).toBe(true)
    expect(isRunSectionPath('/runs/run-1/live')).toBe(true)
    expect(isRunSectionPath('/dashboard')).toBe(false)
    expect(isRunSectionPath('/workflows')).toBe(false)
    expect(isRunSectionPath('/gates')).toBe(false)
  })

  it('treats Solo chat as the home section', () => {
    expect(isHomeSectionPath('/dashboard')).toBe(true)
    expect(isHomeSectionPath('/solo')).toBe(true)
    expect(isHomeSectionPath('/solo/abc')).toBe(true)
    expect(isHomeSectionPath('/runs/run-1')).toBe(false)
    expect(isHomeSectionPath('/runs/run-1/live')).toBe(false)
    expect(isHomeSectionPath('/gates')).toBe(false)
    expect(isHomeSectionPath('/runs')).toBe(false)
  })
})
