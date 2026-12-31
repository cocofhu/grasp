/**
 * Artifact preview: branch routing, version chip, load/delete orchestration.
 */
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { isAbortError } from '@/plugins/api/shared/loadingRequest'
import {
  emptyArtifactPreview,
  isImagePreviewArtifact,
  isMediaPreviewKind,
  resolveArtifactPreview,
} from './artifactPreviewRegistry'
import {
  artifactFingerprint,
  artifactKey,
  type ArtifactVersionChoice,
} from './reactArtifactPreview'
import { useEmbeddedPreview, useExternalPreview } from './useExternalPreview'
import { useArtifactVersions } from './useArtifactVersions'
import { parseJsonState } from '@/plugins/api/shared/highlightJson'
import { fmtTime } from '@/plugins/api/shared/format'
import { api } from '../api/api'
import { copyToClipboard } from '@/plugins/api/shared/copyToClipboard'
import { useToast } from '@/plugins/api/composables/useToast'
import type { Artifact } from '@/plugins/api/shared/types'

export interface ArtifactPreviewProps {
  artifact: Artifact | null
  emptyHint?: string
  /** Session-bound cards may only fetch the selected revision. */
  readSession?: string
  readOnly?: boolean
  hideDelete?: boolean
  hideCopy?: boolean
  hideZoom?: boolean
  hideVersionChip?: boolean
  /** The parent already resolved this exact revision, including any media streams. */
  fixedRevision?: number
  /** Hosts whose tab already names the artifact skip the name / meta row. */
  hideFileRow?: boolean
  /**
   * False while this preview's tab is not the selected one (the pane stays mounted).
   * The HTML frame reloads once the tab is shown again.
   */
  previewActive?: boolean
}

export type ArtifactPreviewEmit = {
  (e: 'deleted', id: string): void
  (e: 'saved'): void
}

export function useArtifactPreview(
  props: ArtifactPreviewProps,
  emit: ArtifactPreviewEmit,
) {

const { t } = useI18n()
const toast = useToast()

const zoom = ref(false)
const loading = ref(false)
const loadErr = ref('')
const copying = ref(false)
let contentLoadGen = 0
let contentLoadAbort: AbortController | null = null
let imageLoadAbort: AbortController | null = null
/** Raw API content only — never store highlighted HTML here. */
const contentCache = ref<Record<string, string>>({})

const imageSrc = ref<string | null>(null)
const imageDownloadLoading = ref(false)
const imageDownloadError = ref(false)
let imageBlobUrl: string | null = null
let imageLoadGen = 0

const showDeleteConfirm = ref(false)
const deleting = ref(false)
const deleteError = ref('')

const versions = useArtifactVersions()
const selectedVersionIndex = ref<number | null>(null)

const versionChoices = computed(() => versions.choicesFor(props.artifact))
const showVersionChip = computed(
  () => !props.hideVersionChip && versionChoices.value.length >= 2,
)

const selectedChoice = computed((): ArtifactVersionChoice | null => {
  const choices = versionChoices.value
  if (!choices.length) return null
  const picked = selectedVersionIndex.value
  return choices.find((c) => c.index === picked) || choices[choices.length - 1]
})

const displayArtifact = computed(() => {
  if (!props.artifact) return null
  return versions.resolveVersionedArtifact(props.artifact, selectedChoice.value)
})

const viewingHistorical = computed(() => {
  const sel = selectedChoice.value
  return !!sel && !sel.latest
})

const mediaFile = computed(() => {
  const file = displayArtifact.value
  return file ? {
    artifactId: file.id, revision: props.fixedRevision ?? file.revision ?? 1,
    name: file.name, kind: file.kind, mimeType: file.mimeType, sizeBytes: file.sizeBytes,
  } : null
})
const { external, component: externalComponent } = useExternalPreview(() => mediaFile.value)
const embedded = useEmbeddedPreview(() => external.value && externalComponent.value ? mediaFile.value : null)
const externalContext = computed(() => {
  const file = mediaFile.value
  const a = displayArtifact.value
  if (!external.value || !file || !a) return
  // Group files are readable from sibling chats, but versions belong to the producer.
  const sessionId = a.sessionId
  return {
    file, sessionId,
    source: embedded ? embedded.source.value : props.readSession ? api.sessionArtifactUrl(props.readSession, file.artifactId, file.revision)
      : api.artifactRawUrl(file.artifactId, file.revision),
    readOnly: !!(embedded || props.readOnly || props.fixedRevision || viewingHistorical.value || a.shared || a.referenced ||
      !a.revision || !sessionId || (props.readSession && !a.local)),
    active: props.previewActive !== false,
  }
})

// The personal library refreshes a live body in place. A session card or
// fixed selection must never reuse the content of a different revision.
function cacheKey(a: Artifact) {
  return props.readSession || props.fixedRevision ? artifactKey(a) : a.id
}

function downloadUrl(a: Artifact) {
  if (props.readSession) return api.sessionArtifactUrl(props.readSession, a.id, a.revision!)
  const revision = props.fixedRevision ?? (viewingHistorical.value ? selectedChoice.value?.revision : undefined)
  return revision ? api.artifactDownloadUrl(a.id, revision) : api.artifactDownloadUrl(a.id)
}

function versionChipLabel(choice: ArtifactVersionChoice): string {
  if (choice.latest) return t('pages.reactArtifactStage.versionChipLatest', { n: choice.index })
  return t('pages.reactArtifactStage.versionChip', { n: choice.index })
}

const currentChipLabel = computed(() => {
  const sel = selectedChoice.value
  return sel ? versionChipLabel(sel) : ''
})

async function selectVersion(choice: ArtifactVersionChoice) {
  if (!choice.available) return
  const a = props.artifact
  if (a && !choice.latest && !isMediaPreviewKind(versions.resolveVersionedArtifact(a, choice).kind)) {
    try {
      await versions.ensureVersionContent(a.id, choice.revision)
    } catch {
      return
    }
  }
  selectedVersionIndex.value = choice.index
}

watch(
  () => `${props.artifact?.id || ''}:${props.artifact?.revision ?? ''}`,
  () => {
    selectedVersionIndex.value = null
    const a = props.artifact
    if (!a?.id || props.hideVersionChip) return
    void versions.ensureVersions(a, props.readSession).then(() => {
      const choices = versions.choicesFor(props.artifact)
      const latest = choices[choices.length - 1]
      if (latest?.available) selectedVersionIndex.value = latest.index
    })
  },
  { immediate: true },
)

const activeContent = computed(() => {
  const a = displayArtifact.value
  if (!a) return ''
  if (viewingHistorical.value && typeof a.content === 'string') return a.content
  return contentCache.value[cacheKey(a)] ?? (typeof a.content === 'string' ? a.content : '')
})
const activeIsHtml = computed(() => !external.value && displayArtifact.value?.kind === 'html')

const preview = computed(() => {
  const a = displayArtifact.value
  if (!a || external.value) return emptyArtifactPreview
  return resolveArtifactPreview({
    name: a.name,
    kind: a.kind,
    content: activeContent.value,
  })
})
const previewBranch = computed(() => preview.value.branch)
const previewComponent = computed(() => preview.value.component)

const jsonState = computed(() =>
  previewBranch.value.kind === 'json' ? parseJsonState(activeContent.value) : null,
)

const isImageBranch = computed(() => previewBranch.value.kind === 'image')

const showDelete = computed(() => !props.hideDelete && !viewingHistorical.value)

function revokeImageBlob() {
  if (imageBlobUrl) {
    URL.revokeObjectURL(imageBlobUrl)
    imageBlobUrl = null
  }
}

function abortImageDownload() {
  imageLoadAbort?.abort()
  imageLoadAbort = null
}

function resetImageDownloadState() {
  imageLoadGen++
  abortImageDownload()
  revokeImageBlob()
  imageSrc.value = null
  imageDownloadError.value = false
  imageDownloadLoading.value = false
}

async function loadImageDownload(a: Artifact) {
  imageLoadGen++
  const gen = imageLoadGen
  abortImageDownload()
  const abort = new AbortController()
  imageLoadAbort = abort
  revokeImageBlob()
  imageSrc.value = null
  imageDownloadError.value = false
  imageDownloadLoading.value = true
  try {
    const download = downloadUrl(a)
    const res = await fetch(download, { credentials: 'include', signal: abort.signal })
    if (!res.ok) throw new Error(String(res.status))
    const blob = await res.blob()
    if (gen !== imageLoadGen) return
    const url = URL.createObjectURL(blob)
    imageBlobUrl = url
    imageSrc.value = url
  } catch {
    if (gen === imageLoadGen) imageDownloadError.value = true
  } finally {
    if (gen === imageLoadGen) {
      imageDownloadLoading.value = false
      imageLoadAbort = null
    }
  }
}

function retryImageDownload() {
  if (displayArtifact.value) void loadImageDownload(displayArtifact.value)
}

function handleImageLoadError() {
  revokeImageBlob()
  imageSrc.value = null
  imageDownloadError.value = true
}

async function loadContent(a: Artifact, opts?: { force?: boolean; silent?: boolean }) {
  if (isMediaPreviewKind(a.kind) || (props.readSession && a.kind === 'image')) { loading.value = false; loadErr.value = ''; return }
  if (!opts?.force && contentCache.value[cacheKey(a)] !== undefined) return
  if (typeof a.content === 'string') {
    contentLoadAbort?.abort()
    contentLoadGen++
    contentCache.value[cacheKey(a)] = a.content
    loading.value = false
    loadErr.value = ''
    return
  }
  contentLoadAbort?.abort()
  const gen = ++contentLoadGen
  contentLoadAbort = new AbortController()
  // A silent refresh keeps the cached content on screen until the new body
  // arrives, so mounted previews are patched instead of torn down.
  loading.value = !opts?.silent
  loadErr.value = ''
  try {
    const signal = contentLoadAbort.signal
    const content = props.readSession
      ? await api.sessionArtifactText(props.readSession, a.id, a.revision!, signal)
      : (await api.artifactContent(a.id, { signal })).content
    if (gen !== contentLoadGen) return
    contentCache.value[cacheKey(a)] = content ?? ''
  } catch (e: any) {
    if (gen !== contentLoadGen || isAbortError(e) || contentLoadAbort.signal.aborted) return
    if (opts?.silent) return
    loadErr.value = t('pages.artifactPreview.loadFailed')
    if (contentCache.value[cacheKey(a)] === undefined) contentCache.value[cacheKey(a)] = ''
  } finally {
    if (gen === contentLoadGen) loading.value = false
  }
}

async function copyContent() {
  if (copying.value) return
  copying.value = true
  try {
    const ok = await copyToClipboard(activeContent.value)
    if (!ok) {
      toast.error(t('common.toast.copyFailed'))
    } else {
      toast.success(t('pages.artifactPreview.copied'))
    }
  } finally {
    copying.value = false
  }
}

function download() {
  const a = displayArtifact.value
  if (!a) return
  if (embedded && externalContext.value) {
    const link = document.createElement('a')
    link.href = embedded.source.value
    link.download = a.name
    if (embedded.source.value) link.click()
    return
  }
  window.open(downloadUrl(a), '_blank')
}

function openDeleteConfirm() {
  if (viewingHistorical.value) return
  deleteError.value = ''
  showDeleteConfirm.value = true
}

function closeDeleteConfirm() {
  if (deleting.value) return
  showDeleteConfirm.value = false
  deleteError.value = ''
}

function mapDeleteError(e: unknown): string {
  const status = (e as { status?: number })?.status
  if (status === 409) return t('pages.artifactPreview.deleteErrorSessionActive')
  if (status === 404) return t('pages.artifactPreview.deleteErrorNotFound')
  const msg = e instanceof Error ? e.message : String(e || '')
  return msg || t('pages.artifactPreview.deleteErrorGeneric')
}

async function confirmDelete() {
  // Always delete the live list artifact, never a synthetic historical id (g2.2).
  const a = props.artifact
  if (!a || deleting.value || viewingHistorical.value) return
  deleting.value = true
  deleteError.value = ''
  try {
    await api.deleteArtifact(a.id)
    delete contentCache.value[cacheKey(a)]
    resetImageDownloadState()
    showDeleteConfirm.value = false
    toast.success(t('pages.artifactPreview.deleteSuccess'))
    emit('deleted', a.id)
  } catch (e) {
    deleteError.value = mapDeleteError(e)
  } finally {
    deleting.value = false
  }
}

watch(
  () => {
    const a = displayArtifact.value
    if (!a) return ''
    const sel = selectedChoice.value
    return `${artifactFingerprint(a)}:${external.value}:${props.fixedRevision ?? (sel && !sel.latest ? sel.revision : 'live')}`
  },
  (fp, prev) => {
    // Same content/version fingerprint: keep mounted previews intact.
    if (fp && prev && fp === prev) return
    const id = displayArtifact.value?.id
    const sameId = !!prev && !!fp && prev.split(':')[0] === fp.split(':')[0]
    if (!sameId) resetImageDownloadState()
    if (external.value) {
      contentLoadAbort?.abort()
      contentLoadGen++
      resetImageDownloadState()
      loading.value = false
      loadErr.value = ''
    } else if (displayArtifact.value) {
      const cached = sameId && contentCache.value[cacheKey(displayArtifact.value)] !== undefined
      void loadContent(displayArtifact.value, { force: sameId, silent: cached })
      if (isImagePreviewArtifact(displayArtifact.value.name, displayArtifact.value.kind)) {
        void loadImageDownload(displayArtifact.value)
      }
    } else {
      loading.value = false
      loadErr.value = ''
    }
    if (!id) zoom.value = false
    showDeleteConfirm.value = false
    deleteError.value = ''
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  contentLoadAbort?.abort()
  contentLoadAbort = null
  contentLoadGen++
  imageLoadGen++
  abortImageDownload()
  revokeImageBlob()
})

  return {
    t,
    zoom,
    loading,
    loadErr,
    copying,
    imageSrc,
    imageDownloadLoading,
    imageDownloadError,
    showDeleteConfirm,
    deleting,
    deleteError,
    versionChoices,
    showVersionChip,
    selectedChoice,
    displayArtifact,
    viewingHistorical,
    versionChipLabel,
    currentChipLabel,
    selectVersion,
    activeContent,
    activeIsHtml,
    jsonState,
    previewBranch,
    previewComponent,
    mediaFile,
    embedded,
    externalComponent,
    externalContext,
    isImageBranch,
    showDelete,
    retryImageDownload,
    handleImageLoadError,
    loadContent,
    copyContent,
    download,
    openDeleteConfirm,
    closeDeleteConfirm,
    confirmDelete,
    fmtTime,
  }
}
