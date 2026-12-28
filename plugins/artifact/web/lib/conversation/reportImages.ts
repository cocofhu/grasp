import type { InjectionKey, Ref } from 'vue'
import type { Artifact } from '@/plugins/api/shared/types'
import { api } from '../api/api'

// Structured reports can be nested under a plan, a root cause, or a zoom
// modal. Their images use the same reader as the enclosing preview.
export const reportReadSession: InjectionKey<Readonly<Ref<string | undefined>>> = Symbol('reportReadSession')

export function reportImageUrl(artifact: Artifact, session?: string): string {
  if (!session) return api.artifactDownloadUrl(artifact.id)
  const revision = artifact.revision
  if (!revision || !Number.isSafeInteger(revision) || revision < 1) return ''
  return api.sessionArtifactUrl(session, artifact.id, revision)
}
