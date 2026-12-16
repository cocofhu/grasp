
export type SidebarNavItem = { to: string; icon: string; labelKey: string }
type SidebarNavGroup = { titleKey?: string; items: SidebarNavItem[] }

export const sidebarNavGroups: SidebarNavGroup[] = [
  {
    items: [
      { to: '/dashboard', icon: 'dashboard', labelKey: 'nav.dashboard' },
      { to: '/runs', icon: 'runs', labelKey: 'nav.runs' },
      { to: '/workflows', icon: 'workflow', labelKey: 'nav.workflows' },
      { to: '/stats', icon: 'chart', labelKey: 'nav.stats' },
      { to: '/settings', icon: 'settings', labelKey: 'nav.settings' },
    ],
  },
]

export function isRunSectionPath(path: string): boolean {
  return path === '/runs' || path.startsWith('/runs/')
}

export function isHomeSectionPath(path: string): boolean {
  return path === '/dashboard' || path.startsWith('/solo')
}
