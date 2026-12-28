import { ref } from 'vue'
import { api } from '../api/api'
import { isMediaPreviewKind } from './artifactPreviewRegistry'
import { isAbortError } from '@/plugins/api/shared/loadingRequest'
import {
  artifactRevision,
  buildArtifactVersionChoices,
  type ArtifactVersionChoice,
  type ArtifactVersionMeta,
} from './reactArtifactPreview'
import type { Artifact } from '@/plugins/api/shared/types'

function versionContentKey(id: string, rev: number): string {
  return `${id}:${rev}`
}

/** Shared cache for artifact version lists + historical content. */
export function useArtifactVersions() {
  const archivedById = ref<Record<string, ArtifactVersionMeta[]>>({})
  const contentByKey = ref<Record<string, Awaited<ReturnType<typeof api.artifactVersionContent>>>>({})
  const inflight = new Map<string, { head: number; session?: string; task: Promise<void> }>()

  function choicesFor(artifact: Artifact | null | undefined): ArtifactVersionChoice[] {
    if (!artifact?.id) return []
    return buildArtifactVersionChoices(artifactRevision(artifact), archivedById.value[artifact.id] || [])
  }

  // A new head can archive the previous one while its history request is
  // still in flight. Only callers looking at the same head share a request.
  async function ensureVersions(a: Artifact, session?: string): Promise<void> {
    const id = a.id.trim()
    if (!id) return
    const head = artifactRevision(a)
    const pending = inflight.get(id)
    if (pending && pending.head === head && pending.session === session) return pending.task
    const task = api.artifactVersions(id, session ? { session } : undefined)
      .then(rows => {
        if (inflight.get(id)?.task === task) {
          archivedById.value = { ...archivedById.value, [id]: Array.isArray(rows) ? rows : [] }
        }
      })
      .catch(error => {
        if (inflight.get(id)?.task === task && !isAbortError(error)) {
          archivedById.value = { ...archivedById.value, [id]: [] }
        }
      })
      .finally(() => {
        if (inflight.get(id)?.task === task) inflight.delete(id)
      })
    inflight.set(id, { head, session, task })
    await task
  }

  async function ensureVersionContent(id: string, rev: number, signal?: AbortSignal) {
    const key = versionContentKey(id, rev)
    if (!contentByKey.value[key]) {
      const row = await api.artifactVersionContent(id, rev, signal ? { signal } : undefined)
      contentByKey.value[key] = row
    }
    return contentByKey.value[key].content ?? ''
  }

  /** A live selection can become historical between the list and content reads. */
  async function loadRevision(a: Artifact, revision: number, signal: AbortSignal, session?: string): Promise<Artifact> {
    if (session) {
      if (revision === artifactRevision(a)) return a
      const archived = () => archivedById.value[a.id]?.find(row => row.revision === revision)
      if (!archived()) await ensureVersions(a, session)
      const meta = archived()
      if (!meta) throw new Error('Missing archived revision')
      return { ...a, ...meta, content: undefined }
    }
    if (revision === artifactRevision(a)) {
      if (typeof a.content === 'string' || isMediaPreviewKind(a.kind) || a.kind === 'image') return a
      const current = await api.artifactContent(a.id, { signal })
      if (current.revision === revision) return current
    }
    await ensureVersionContent(a.id, revision, signal)
    return resolveVersionedArtifact(a, { index: revision, revision, latest: false, available: true })
  }

  function resolveVersionedArtifact(
    artifact: Artifact,
    choice: ArtifactVersionChoice | null | undefined,
  ): Artifact {
    if (!choice || choice.latest || !choice.available) return artifact
    const row = contentByKey.value[versionContentKey(artifact.id, choice.revision)]
    const html = row?.content
    const meta = archivedById.value[artifact.id]?.find(item => item.revision === choice.revision) ?? row
    return {
      ...artifact,
      revision: choice.revision,
      kind: meta?.kind || artifact.kind,
      mimeType: meta?.mimeType || artifact.mimeType,
      content: html,
      sizeBytes: meta?.sizeBytes ?? html?.length ?? artifact.sizeBytes,
    }
  }

  return {
    choicesFor,
    ensureVersions,
    ensureVersionContent,
    loadRevision,
    resolveVersionedArtifact,
  }
}
