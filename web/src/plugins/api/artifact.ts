import type { Component } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'

/** UI capabilities provided only by builds that include the artifact plugin. */
export interface ArtifactFeature {
  panel: Component
  fileAttachments: Component
  filePreview: Component
  rawUrl(id: string, revision?: number): string
  badge: Component
  changedArtifacts(previous?: Artifact[], current?: Artifact[]): number
  buttonLabel(open: boolean, count: number, labels: {
    open: string
    close: string
    unread(count: string): string
    cap: string
  }): string
}
