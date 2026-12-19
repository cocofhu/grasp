
export type SidebarNavItem = { to: string; icon: string; labelKey: string }
type SidebarNavGroup = { titleKey?: string; items: SidebarNavItem[] }

export const sidebarNavGroups: SidebarNavGroup[] = [
  {
    items: [
      { to: '/dashboard', icon: 'home-start', labelKey: 'projects.goHome' },
      { to: '/solo', icon: 'search', labelKey: 'projects.search' },
      { to: '/stats', icon: 'chart', labelKey: 'nav.stats' },
      { to: '/settings', icon: 'settings', labelKey: 'nav.settings' },
    ],
  },
]

export function isHomeSectionPath(path: string): boolean {
  return path === '/dashboard'
}
