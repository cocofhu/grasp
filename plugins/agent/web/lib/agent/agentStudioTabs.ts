export const STUDIO_TABS = ['instructions', 'skills', 'mcp', 'env', 'capabilities', 'meta'] as const
export type StudioTab = typeof STUDIO_TABS[number]

export function studioTabFromQuery(value: unknown): StudioTab {
  return STUDIO_TABS.find(key => key === value) ?? 'instructions'
}
