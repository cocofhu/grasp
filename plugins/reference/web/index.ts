import type { FeatureRegistry } from '@/plugins/api'
import ComposerReferenceChips from './ComposerReferenceChips.vue'
import ReferenceChip from './ReferenceChip.vue'
import ReferencePicker from './ReferencePicker.vue'
import { defaultGitHubReference, referenceSources } from './source'

export function register(registry: FeatureRegistry) {
  registry.registerReference({
    picker: ReferencePicker,
    chip: ReferenceChip,
    composerChips: ComposerReferenceChips,
    sources: referenceSources,
    defaultGitHubReference,
  })
}
