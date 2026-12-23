import { featurePlugins } from '@/plugins/registry.generated'

export type SidebarNavItem = { to: string; icon: string; labelKey: string; badge?: () => number }
type SidebarNavGroup = { titleKey?: string; items: SidebarNavItem[] }

export const sidebarNavGroups: SidebarNavGroup[] = [
  {
    items: featurePlugins.menus.filter(item => item.target === 'sidebar'),
  },
]

export function isHomeSectionPath(path: string): boolean {
  return path === featurePlugins.home
}
