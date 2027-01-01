import { describe, it, expect } from 'vitest'
import { isHomeSectionPath, sidebarNavGroups } from './sidebarNav'

describe('Application navigation', () => {
  it('orders the primary rail as home, projects, usage and settings', () => {
    const primary = sidebarNavGroups.flatMap(group => group.items)
    expect(primary.map(item => item.to)).toEqual(['/dashboard', '/project', '/stats', '/settings'])
    expect(primary.filter(item => isHomeSectionPath(item.to))).toHaveLength(1)
    expect(isHomeSectionPath('/conversations/id')).toBe(false)
  })
})
