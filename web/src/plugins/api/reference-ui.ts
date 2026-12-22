import { artifactsClient } from '@/lib/api/clients/artifactsClient'

export type { ExtensionReferenceCandidate, ReferenceExtensionId, ArtifactReferenceCandidate, GitHubReferenceCandidate, MessageReference, ReferenceSearchLane, ConversationReferenceCandidate } from '@/lib/api/apiTypes'
export type { ReferenceSource } from './reference'
export type { ReferenceComposer } from '@/lib/conversation/useReferenceComposer'
export { useReferenceSearch, type GitHubStateFilter, type ReferenceScope, type ReferenceTab, type ScopedReferenceSearch } from '@/lib/conversation/useReferenceSearch'
export { fileBadge, type FileBadge } from '@/lib/shared/artifactBadge'
export { referenceHref, referenceIcon, referenceTone } from '@/lib/conversation/referenceDisplay'
export { applyEdit, referenceLabel, referenceTargetKey } from '@/lib/conversation/referenceTokens'
export { startReferenceDrag } from '@/lib/conversation/referenceDrag'
export { default as FileTypeIcon } from '@/components/chat/FileTypeIcon.vue'
export { default as ArtifactFilePreview } from '@/components/conversation/ArtifactFilePreview.vue'
export const artifactRawUrl = artifactsClient.artifactRawUrl
export { visibleReferenceSources, referenceSourceByTab } from '@/lib/conversation/referenceSources'
