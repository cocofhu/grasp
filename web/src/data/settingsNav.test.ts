import { describe, it, expect } from 'vitest'
import { settingsNavItems, settingsItemActive, isSettingsChrome } from './settingsNav'

describe('Settings navigation', () => {
  it('retains management, activity and artifact links', () => {
    expect(settingsNavItems.map(item => item.to)).toEqual([
      '/settings', '/agents', '/sandboxes', '/settings/repositories', '/settings/credentials', '/artifacts', '/notifications', '/settings/audit',
    ])
    for (const item of settingsNavItems) {
      expect(settingsItemActive(item, item.to)).toBe(true)
      expect(settingsItemActive(item, item.to + 'x')).toBe(false)
      expect(isSettingsChrome(item.to)).toBe(true)
      expect(isSettingsChrome(item.to, true)).toBe(false)
    }
    expect(settingsItemActive(settingsNavItems[0]!, '/settings/repositories')).toBe(false)
    expect(isSettingsChrome('/conversations/session')).toBe(false)
  })
})
