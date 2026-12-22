import type { FeatureRegistry } from '@/plugins/api'
import ComposerReferenceChips from './ComposerReferenceChips.vue'
import ReferenceChip from './ReferenceChip.vue'
import ReferencePicker from './ReferencePicker.vue'
import type { ReferenceSource } from '@/plugins/api/reference'

export function register(registry: FeatureRegistry, ...sources: ReferenceSource[]) {
  registry.registerReference({
    picker: ReferencePicker,
    chip: ReferenceChip,
    composerChips: ComposerReferenceChips,
    sources,
    defaultGitHubReference: sources.find(source => source.githubSegment === 'issues'),
  })
}
