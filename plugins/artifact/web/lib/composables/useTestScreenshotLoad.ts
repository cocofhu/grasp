import { onBeforeUnmount, ref, watch, type Ref } from 'vue'
import { reportImageUrl } from '../conversation/reportImages'
import { exactArtifactName, findArtifactByName } from '../conversation/reactArtifactPreview'
import type { Artifact } from '@/plugins/api/shared/types'

export type TestScreenshotInput = {
  artifact?: string
  mimeType?: string
  caption?: string
}

type TestScreenshotState =
  | { status: 'loading'; artifact: string; caption?: string }
  | { status: 'success'; src: string; caption?: string; blobUrl: string }
  | { status: 'error'; artifact: string; caption?: string }

/** Session statuses where a final screenshot error (red frame) is allowed. */
const TERMINAL_SESSION_STATUSES = new Set(['completed', 'failed', 'cancelled'])

/** True when red-frame error is allowed. Missing/empty sessionStatus defaults to terminal (preview-safe). */
export function allowsScreenshotError(sessionStatus?: string | null): boolean {
  if (sessionStatus == null || sessionStatus === '') return true
  return TERMINAL_SESSION_STATUSES.has(sessionStatus)
}

/** Content identity: screenshot name + matched artifact id|size|updatedAt|etag. */
export function buildScreenshotContentFingerprint(
  s: TestScreenshotInput,
  artifacts: Artifact[],
  session?: string,
): string {
  const artifactName = exactArtifactName(s.artifact)
  const art = findArtifactByName(artifacts, artifactName)
  if (session) return JSON.stringify([session, artifactName, art?.id, art?.revision])
  if (!artifactName) return 'unknown'
  if (!art) return `${artifactName}|missing`
  return `${artifactName}|${art.id}|${art.sizeBytes ?? 0}|${art.updatedAt ?? ''}|${art.etag ?? ''}`
}

function withCaption(st: TestScreenshotState, caption?: string): TestScreenshotState {
  if (st.caption === caption) return st
  return { ...st, caption }
}

/** Lazy-load test screenshots by artifact name. */
export function useTestScreenshotLoad(
  screenshots: Ref<TestScreenshotInput[]>,
  artifacts: Ref<Artifact[]>,
  sessionStatus?: Ref<string | undefined | null>,
  readSession?: Readonly<Ref<string | undefined>>,
) {
  const states = ref<TestScreenshotState[]>([])
  const contentFingerprints = ref<string[]>([])
  const blobUrls = new Set<string>()
  const itemGens: number[] = []
  /** Indices that finished a fetch/resolve attempt unsuccessfully (not in-flight). */
  const softFailed: boolean[] = []

  function revokeOne(url: string | undefined) {
    if (!url || !blobUrls.has(url)) return
    URL.revokeObjectURL(url)
    blobUrls.delete(url)
  }

  function revokeAll() {
    itemGens.length = 0
    for (const url of blobUrls) URL.revokeObjectURL(url)
    blobUrls.clear()
  }

  function failureState(
    artifact: string,
    caption: string | undefined,
    prev: TestScreenshotState | undefined,
  ): TestScreenshotState {
    if (prev?.status === 'success') {
      return withCaption(prev, caption)
    }
    if (allowsScreenshotError(sessionStatus?.value)) {
      return { status: 'error', artifact, caption }
    }
    return { status: 'loading', artifact, caption }
  }

  async function fetchArtifact(
    artifact: string,
    caption: string | undefined,
    index: number,
    gen: number,
    prev: TestScreenshotState | undefined,
  ) {
    const match = findArtifactByName(artifacts.value, artifact)
    const url = match && reportImageUrl(match, readSession?.value)
    if (!url) {
      if (itemGens[index] !== gen) return
      softFailed[index] = true
      states.value[index] = failureState(artifact, caption, prev)
      return
    }
    try {
      const res = await fetch(url, { credentials: 'include' })
      if (!res.ok) throw new Error(String(res.status))
      const blob = await res.blob()
      if (itemGens[index] !== gen) return
      softFailed[index] = false
      const blobUrl = URL.createObjectURL(blob)
      blobUrls.add(blobUrl)
      const old = states.value[index]
      if (old?.status === 'success' && old.blobUrl !== blobUrl) {
        revokeOne(old.blobUrl)
      }
      states.value[index] = { status: 'success', src: blobUrl, blobUrl, caption }
    } catch {
      if (itemGens[index] !== gen) return
      softFailed[index] = true
      // Prefer the frame we started from (SWR), not a mid-flight state.
      states.value[index] = failureState(artifact, caption, prev)
    }
  }

  function startFetch(i: number, s: TestScreenshotInput, prev: TestScreenshotState | undefined) {
    const artifact = exactArtifactName(s.artifact)
    if (!artifact) return
    softFailed[i] = false
    itemGens[i] = (itemGens[i] || 0) + 1
    const gen = itemGens[i]
    void fetchArtifact(artifact, s.caption, i, gen, prev)
  }

  watch(
    [screenshots, artifacts, () => sessionStatus?.value, () => readSession?.value] as const,
    ([,,, session], previous) => {
      const items = screenshots.value || []
      const arts = artifacts.value || []
      const prevStates = states.value
      const prevFps = contentFingerprints.value
      const nextStates: TestScreenshotState[] = new Array(items.length)
      const nextFps: string[] = new Array(items.length)
      const toFetch: number[] = []

      for (let i = 0; i < items.length; i++) {
        const s = items[i]
        const contentFp = buildScreenshotContentFingerprint(s, arts, session)
        nextFps[i] = contentFp
        let prev: TestScreenshotState | undefined = prevStates[i]
        const prevFp = prevFps[i]
        if (prevFp !== contentFp) {
          // A missing or ambiguous name also invalidates an outstanding fetch.
          itemGens[i] = (itemGens[i] || 0) + 1
          if (session || previous?.[3]) {
            if (prev?.status === 'success') revokeOne(prev.blobUrl)
            prev = undefined
          }
        }

        // F1: same content identity + already painted → keep frame (poll noise / new array refs).
        // If a prior SWR fetch soft-failed while we still show a success frame, keep the
        // frame but background-retry when the artifact is still resolvable (transient 5xx).
        if (contentFp === prevFp && prev?.status === 'success') {
          nextStates[i] = withCaption(prev, s.caption)
          if (softFailed[i]) {
            const artifact = exactArtifactName(s.artifact)
            if (artifact && findArtifactByName(arts, artifact)) toFetch.push(i)
          }
          continue
        }

        // Same identity while loading/error: in-flight stays put; soft-fail may retry or promote.
        if (contentFp === prevFp && prev) {
          if (prev.status === 'loading' || prev.status === 'error') {
            const artifact = exactArtifactName(s.artifact)
            const art = findArtifactByName(arts, artifact)
            if (!art) {
              softFailed[i] = true
              nextStates[i] = failureState(artifact || '(unknown)', s.caption, undefined)
            } else if (prev.status === 'error' && !allowsScreenshotError(sessionStatus?.value)) {
              // Non-terminal again: demote hard error to loading and retry when resolvable.
              nextStates[i] = { status: 'loading', artifact, caption: s.caption }
              if (art) toFetch.push(i)
            } else if (prev.status === 'loading' && softFailed[i]) {
              // Soft-fail: distinguish from in-flight. Terminal → promote error (F4);
              // non-terminal → retry on poll when artifact is still resolvable (transient 5xx).
              if (allowsScreenshotError(sessionStatus?.value)) {
                nextStates[i] = failureState(artifact, s.caption, undefined)
              } else {
                nextStates[i] = withCaption(prev, s.caption)
                if (art) toFetch.push(i)
              }
            } else {
              // In-flight loading, or terminal hard error: keep.
              nextStates[i] = withCaption(prev, s.caption)
            }
            continue
          }
        }

        // Identity changed or first paint.
        const artifact = exactArtifactName(s.artifact)
        if (!artifact) {
          softFailed[i] = true
          nextStates[i] = failureState('(unknown)', s.caption, prev)
          continue
        }

        const art = findArtifactByName(arts, artifact)
        // F3: keep prior success until the new blob is ready (silent replace).
        if (prev?.status === 'success') {
          nextStates[i] = withCaption(prev, s.caption)
          if (art) toFetch.push(i)
          else {
            softFailed[i] = true
            nextStates[i] = failureState(artifact, s.caption, prev)
          }
          continue
        }

        if (!art) {
          softFailed[i] = true
          nextStates[i] = failureState(artifact, s.caption, prev)
          continue
        }

        nextStates[i] = { status: 'loading', artifact, caption: s.caption }
        toFetch.push(i)
      }

      // Drop blobs for removed trailing items.
      for (let i = items.length; i < prevStates.length; i++) {
        const st = prevStates[i]
        if (st?.status === 'success') revokeOne(st.blobUrl)
        itemGens[i] = (itemGens[i] || 0) + 1
        softFailed[i] = false
      }

      states.value = nextStates
      contentFingerprints.value = nextFps

      for (const i of toFetch) {
        startFetch(i, items[i], nextStates[i])
      }
    },
    { immediate: true, deep: true },
  )

  onBeforeUnmount(revokeAll)

  const successIndices = () =>
    states.value
      .map((st, i) => (st.status === 'success' ? i : -1))
      .filter((i) => i >= 0)

  return { states, successIndices }
}
