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

/** The host pins all reads to this revision, even if a new head arrives. */
export type PreviewFile = Readonly<Pick<Artifact, 'name' | 'mimeType'> &
  Partial<Pick<Artifact, 'kind' | 'sizeBytes'>> & { artifactId: string; revision: number }>

export interface ArtifactPreviewContext {
  file: PreviewFile
  source: string
  /** Owning session for authorized saves. Always use source for reads. */
  sessionId?: string
  readOnly: boolean
  active: boolean
}

export interface ArtifactPreviewRegistration {
  id: string
  /** Highest first. Ties are ordered by ID. Selectors are alternatives. */
  priority?: number
  extensions?: readonly string[]
  mimeTypes?: readonly string[]
  match?(file: PreviewFile): boolean
  /** Lazy Vue component receiving ArtifactPreviewContext as props. */
  load(): Promise<{ default: Component }>
}
