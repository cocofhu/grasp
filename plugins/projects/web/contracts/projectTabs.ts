import type { WebWidget } from '@/plugins/api/web'

export const projectTabsTarget = 'projects.tabs'

export interface ProjectTabProps {
  projectId: string
  owner?: boolean
  canExecute?: boolean
}

export interface ProjectTab extends WebWidget {
  target: typeof projectTabsTarget
  titleKey: string
  icon: string
  visible?: (context: ProjectTabProps) => boolean
}

export function defineProjectTab(tab: Omit<ProjectTab, 'target'>): ProjectTab {
  return { ...tab, target: projectTabsTarget }
}

export function projectTabs(widgets: readonly WebWidget[], context: ProjectTabProps) {
  return widgets.filter((item): item is ProjectTab =>
    item.target === projectTabsTarget &&
    'titleKey' in item && typeof item.titleKey === 'string' && !!item.titleKey &&
    'icon' in item && typeof item.icon === 'string' && Number.isFinite(item.order) &&
    visible(item, context),
  )
}

function visible(item: WebWidget, context: ProjectTabProps) {
  try {
    return !('visible' in item) || (typeof item.visible === 'function' && item.visible(context))
  } catch {
    // An optional visibility predicate must not prevent navigation.
    return false
  }
}
