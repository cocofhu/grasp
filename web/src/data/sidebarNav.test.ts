import { describe, it, expect } from 'vitest'
import { isHomeSectionPath, sidebarNavGroups } from './sidebarNav'

describe('Application navigation', () => {
  it('keeps the primary rail focused on chat, search, usage and settings', () => {
    const primary = sidebarNavGroups.flatMap(group => group.items)
    expect(primary.map(item => item.to)).toEqual(['/dashboard', '/solo', '/stats', '/settings'])
    expect(primary.filter(item => isHomeSectionPath(item.to))).toHaveLength(1)
    expect(isHomeSectionPath('/solo/id')).toBe(false)
  })
})
