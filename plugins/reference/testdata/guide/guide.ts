import type { ReferenceSource } from '@/plugins/api/reference'

export const sources = [{
  kind: 'x_guide',
  tab: 'x_guide',
  lane: 'x_guide',
  workspace: true,
  tabLabel: locale => locale.startsWith('zh') ? '指南' : 'Guides',
  menu: { label: 'x_guide', icon: 'chat' },
  key: target => `x_guide:${target}`,
  label: ref => ref.title,
  icon: () => 'chat',
  tone: () => '',
  href: () => '',
}] satisfies ReferenceSource[]
