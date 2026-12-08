import { artifactsClient } from '@/lib/api/clients/artifactsClient'
import { neutralTone, plainKey, titleLabel, type ReferenceSource } from './types'

export const artifactSource: ReferenceSource = {
  kind: 'artifact',
  tab: 'artifact',
  lane: 'artifact',
  workspace: true,
  pinsRevision: true,
  menu: { label: 'artifact', icon: 'artifact' },
  key: plainKey,
  label: titleLabel,
  icon: () => 'artifact',
  tone: neutralTone,
  href: (ref) => {
    const revision = Number(ref.anchor)
    return !ref.error && Number.isSafeInteger(revision) && revision > 0 ? artifactsClient.artifactRawUrl(ref.target, revision) : ''
  },
}
