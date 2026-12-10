import { neutralTone, plainKey, titleLabel, type ReferenceSource } from './types'

export const soloSource: ReferenceSource = {
  kind: 'solo',
  tab: 'solo',
  lane: 'solo',
  workspace: true,
  sameSession: true,
  menu: { label: 'session', icon: 'chat' },
  key: plainKey,
  label: titleLabel,
  icon: () => 'chat',
  tone: neutralTone,
  href: (ref) => `/solo/${encodeURIComponent(ref.target)}`,
}
