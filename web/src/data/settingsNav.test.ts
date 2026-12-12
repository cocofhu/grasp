import { describe, expect, it } from 'vitest'
import { isSettingsChrome, settingsItemActive, settingsNavItems } from './settingsNav'
import { shellNavPaths } from './shellNavPaths'

describe('workspace settings navigation', () => {
  it('keeps every workspace capability reachable in three clear groups', () => {
    expect(settingsNavItems.map(({ to, groupKey }) => groupKey ? [to, groupKey] : to)).toEqual([
      ['/settings', 'nav.groupConfiguration'],
      '/agents',
      '/sandboxes',
      '/settings/projects',
      '/settings/credentials',
      ['/runs', 'nav.groupWorkspaceTools'],
      '/workflows',
      '/artifacts',
      ['/notifications', 'nav.groupActivity'],
      '/settings/audit',
    ])
  })
  it('lists run history under workspace tools', () => {
    const runs = settingsNavItems.find((item) => item.to === '/runs')!
    expect(runs).toMatchObject({ icon: 'runs', labelKey: 'nav.runs' })
    expect(runs.groupKey).toBe('nav.groupWorkspaceTools')
    expect(runs.exact).toBeUndefined()
    expect(settingsItemActive(runs, '/runs')).toBe(true)
    expect(settingsItemActive(runs, '/runs/abc')).toBe(true)
    expect(settingsItemActive(runs, '/runsx')).toBe(false)
    expect(settingsItemActive(runs, '/board')).toBe(false)
  })
  it('keeps operational tools and full pages in workspace chrome', () => {
    for (const path of ['/dashboard', '/board', '/workflows', '/runs', '/gates', '/stats']) expect(isSettingsChrome(path)).toBe(false)
    for (const path of ['/settings', '/settings/credentials', '/agents', '/artifacts', '/notifications']) expect(isSettingsChrome(path)).toBe(true)
    expect(isSettingsChrome('/sandboxes/1/console', true)).toBe(false)
  })
  it('highlights General only on the settings root', () => {
    const find = (key: string) => settingsNavItems.find((item) => item.labelKey === `nav.${key}`)!
    expect(settingsItemActive(find('general'), '/settings')).toBe(true)
    expect(settingsItemActive(find('general'), '/settings/credentials')).toBe(false)
    expect(settingsItemActive(find('notifications'), '/notifications')).toBe(true)
    expect(shellNavPaths()).toEqual(expect.arrayContaining(['/dashboard', '/workflows', '/settings/credentials', '/stats']))
  })
})
