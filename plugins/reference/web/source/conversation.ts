import { neutralTone, plainKey, titleLabel, type ReferenceSource } from './types'

export const conversationSource: ReferenceSource = {
  kind: 'conversation',
  tab: 'conversation',
  lane: 'conversation',
  workspace: true,
  sameSession: true,
  menu: { label: 'session', icon: 'chat' },
  key: plainKey,
  label: titleLabel,
  icon: () => 'chat',
  tone: neutralTone,
  href: (ref) => `/conversations/${encodeURIComponent(ref.target)}`,
}
