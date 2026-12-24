import { getFeatures } from '@/plugins/api/features'

export type { ExtensionReferenceCandidate, ReferenceExtensionId, ArtifactReferenceCandidate, GitHubReferenceCandidate, MessageReference, ReferenceSearchLane, ConversationReferenceCandidate } from '@/plugins/api/transport/apiTypes'
export type { ReferenceSource } from '@/plugins/api/reference'
export type { ReferenceComposer } from '@plugins/conversation/web/contracts/useReferenceComposer'
export { useReferenceSearch, type GitHubStateFilter, type ReferenceScope, type ReferenceTab, type ScopedReferenceSearch } from '@plugins/conversation/web/contracts/useReferenceSearch'
export { fileBadge, type FileBadge } from '@/plugins/api/shared/artifactBadge'
export { referenceHref, referenceIcon, referenceTone } from '@plugins/conversation/web/contracts/referenceDisplay'
export { applyEdit, referenceLabel, referenceRevision, referenceTargetKey } from '@plugins/conversation/web/contracts/referenceTokens'
export { startReferenceDrag } from '@plugins/conversation/web/contracts/referenceDrag'
export { default as FileTypeIcon } from '@/components/ui/FileTypeIcon.vue'
// Access at render time. The reference plugin itself is loaded by this registry.
export function artifactFilePreview() {
  return getFeatures().artifacts?.filePreview
}
export function artifactRawUrl(id: string, revision?: number) {
  return getFeatures().artifacts?.rawUrl(id, revision) ?? ''
}
export { visibleReferenceSources, referenceSourceByTab } from '@plugins/conversation/web/contracts/referenceSources'
