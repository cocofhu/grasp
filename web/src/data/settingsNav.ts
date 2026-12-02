import type { SidebarNavItem } from './sidebarNav'

type SettingsNavItem = SidebarNavItem & { exact?: boolean; groupKey?: string }

export const settingsNavItems: SettingsNavItem[] = [
  { to: '/settings', icon: 'settings', labelKey: 'nav.general', exact: true, groupKey: 'nav.groupConfiguration' },
  { to: '/agents', icon: 'robot', labelKey: 'nav.agents' },
  { to: '/sandboxes', icon: 'terminal', labelKey: 'nav.sandboxes' },
  { to: '/settings/projects', icon: 'git', labelKey: 'nav.projects' },
  { to: '/settings/credentials', icon: 'key', labelKey: 'nav.credentials' },
  { to: '/board', icon: 'board', labelKey: 'nav.board', groupKey: 'nav.groupWorkspaceTools' },
  { to: '/runs', icon: 'runs', labelKey: 'nav.runs' },
  { to: '/workflows', icon: 'workflow', labelKey: 'nav.workflows' },
  { to: '/artifacts', icon: 'artifact', labelKey: 'nav.artifacts' },
  { to: '/notifications', icon: 'bell', labelKey: 'nav.notifications', groupKey: 'nav.groupActivity' },
  { to: '/settings/audit', icon: 'history', labelKey: 'nav.audit' },
]

const SETTINGS_CHROME_PREFIXES = [
  '/notifications',
  '/artifacts',
  '/agents',
  '/sandboxes',
  '/settings',
] as const

/** Default chrome for direct visits; settings navigation also retains context on shared tools. */
export function isSettingsChrome(path: string, full?: boolean): boolean {
  if (full) return false
  return SETTINGS_CHROME_PREFIXES.some((p) => path === p || path.startsWith(`${p}/`))
}

export function settingsItemActive(item: SettingsNavItem, path: string): boolean {
  return path === item.to || (!item.exact && path.startsWith(`${item.to}/`))
}
