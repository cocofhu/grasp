import { client } from './contracts/client'
import { defineWebPlugin } from '@/plugins/api/web'
import type { FeatureRegistry } from '@/plugins/api'
import ComposerReferenceChips from './ComposerReferenceChips.vue'
import ReferenceChip from './ReferenceChip.vue'
import ReferencePicker from './ReferencePicker.vue'
import type { ReferenceSource } from '@/plugins/api/reference'
import { hasReferenceDrag, readReferenceDrag } from './lib/referenceDrop'

function register(registry: FeatureRegistry, ...sources: ReferenceSource[]) {
  const kinds = new Set<string>()
  const tabs = new Set<string>()
  for (const source of sources) {
    const { kind, lane, tab } = source
    if (kinds.has(kind) || tabs.has(tab)) throw new Error(`Duplicate reference source ${kind} or tab ${tab}`)
    if ([kind, lane, tab].some(name => name.startsWith('x_')) &&
        (!/^x_[a-z][a-z0-9_]*$/.test(kind) || kind !== lane || kind !== tab || !source.tabLabel)) {
      throw new Error(`Invalid reference extension ${kind}`)
    }
    kinds.add(kind)
    tabs.add(tab)
  }
  registry.registerReference({
    client,
    hasReferenceDrag,
    readReferenceDrag: event => readReferenceDrag(event, sources),
    picker: ReferencePicker,
    chip: ReferenceChip,
    composerChips: ComposerReferenceChips,
    sources,
    defaultGitHubReference: sources.find(source => source.githubSegment === 'issues'),
  })
}

export default defineWebPlugin({ register })
