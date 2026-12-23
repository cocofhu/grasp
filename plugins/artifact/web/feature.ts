import { defineAsyncComponent } from 'vue'
import type { ArtifactFeature } from '@/plugins/api/artifact'
import { artifactsClient } from './lib/api/clients/artifactsClient'
import { changedArtifacts, artifactButtonAriaLabel } from './lib/chat/artifactUnread'
import ArtifactUnreadMark from './components/chat/ArtifactUnreadMark.vue'

export const artifactFeature: ArtifactFeature = {
  panel: defineAsyncComponent(() => import('./components/conversation/ReactArtifactStage.vue')),
  fileAttachments: defineAsyncComponent(() => import('./components/chat/ArtifactFileAttachments.vue')),
  filePreview: defineAsyncComponent(() => import('./components/conversation/ArtifactFilePreview.vue')),
  rawUrl: artifactsClient.artifactRawUrl,
  badge: ArtifactUnreadMark,
  changedArtifacts,
  buttonLabel: artifactButtonAriaLabel,
}
