import { featurePlugins } from '@/plugins/registry.generated'
import type { SidebarNavItem } from './sidebarNav'

type SettingsNavItem = SidebarNavItem & { exact?: boolean; groupKey?: string }

export const settingsNavItems: SettingsNavItem[] = featurePlugins.menus.filter(item => item.target === 'settings')

/** Default chrome for direct visits; settings navigation also retains context on shared tools. */
export function isSettingsChrome(path: string, full?: boolean): boolean {
  if (full) return false
  return featurePlugins.pages.some(page => page.layout === 'settings' &&
    (path === page.path || path.startsWith(`${page.path}/`)))
}

export function settingsItemActive(item: SettingsNavItem, path: string): boolean {
  return path === item.to || (!item.exact && path.startsWith(`${item.to}/`))
}
