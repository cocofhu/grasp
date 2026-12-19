import { artifactsClient } from '@/lib/api/clients/artifactsClient'

export type { ArtifactReferenceCandidate, GitHubReferenceCandidate, MessageReference, ReferenceSearchLane, SoloReferenceCandidate } from '@/lib/api/apiTypes'
export type { ReferenceSource } from './reference'
export type { ReferenceComposer } from '@/lib/solo/useReferenceComposer'
export { useReferenceSearch, type GitHubStateFilter, type ReferenceScope, type ReferenceTab, type ScopedReferenceSearch } from '@/lib/solo/useReferenceSearch'
export { fileBadge, type FileBadge } from '@/lib/shared/artifactBadge'
export { referenceHref, referenceIcon, referenceTone } from '@/lib/solo/referenceDisplay'
export { applyEdit, referenceLabel, referenceTargetKey } from '@/lib/solo/referenceTokens'
export { startReferenceDrag } from '@/lib/solo/referenceDrag'
export { default as FileTypeIcon } from '@/components/chat/FileTypeIcon.vue'
export { default as ArtifactFilePreview } from '@/components/conversation/ArtifactFilePreview.vue'
export const artifactRawUrl = artifactsClient.artifactRawUrl
export { visibleReferenceSources } from '@/lib/solo/referenceSources'
