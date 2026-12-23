import { artifactRawUrl } from '@/plugins/api/reference-ui'
import { neutralTone, plainKey, titleLabel, type ReferenceSource } from '../source/types'

const artifactSource: ReferenceSource = {
  kind: 'artifact',
  requires: ['artifact.preview'],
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
    return !ref.error && Number.isSafeInteger(revision) && revision > 0 ? artifactRawUrl(ref.target, revision) : ''
  },
}

export const sources = [artifactSource] as const
