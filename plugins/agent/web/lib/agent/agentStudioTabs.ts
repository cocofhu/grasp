import type { IconName } from '@/plugins/api/icons'

export const STUDIO_TABS = ['instructions', 'skills', 'mcp', 'env', 'capabilities', 'meta'] as const
export type StudioTab = typeof STUDIO_TABS[number]

export const tabIcons: Record<StudioTab, IconName> = {
  instructions: 'doc',
  skills: 'skills',
  mcp: 'connector',
  env: 'terminal',
  capabilities: 'lock',
  meta: 'layers',
}

export function studioTabFromQuery(value: unknown): StudioTab {
  return STUDIO_TABS.find(key => key === value) ?? 'instructions'
}
