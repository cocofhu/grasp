import { getCurrentScope, onScopeDispose, ref, watch } from 'vue'
import { getFeatures } from '@/plugins/api/features'

/** Retry interval while the sandbox cannot answer the desktop status yet. */
export const DESKTOP_IMAGE_RETRY_MS = 3_000
/** Gives up after ~5 minutes: a stopped sandbox or an old runtime. */
export const DESKTOP_IMAGE_MAX_TRIES = 100

function rememberedMode(id: number) {
  try {
    const mode = sessionStorage.getItem('grasp.desktopMode:' + id)
    if (mode === 'desktop' || mode === 'browser') return mode
  } catch { /* Storage is optional. */ }
}

/**
 * Whether the sandbox runs the desktop image. A starting sandbox fails the
 * status request, so it is retried until the sandbox answers, and asked again
 * whenever `refreshKey` changes (the sandbox finished booting). `onBrowser`
 * runs when the sandbox reports the browser image, `onUnavailable` when the
 * retries run out without an answer. `pending` distinguishes the initial
 * probe (including retries) from a known mode or the legacy browser fallback.
 */
export function useDesktopImage(
  sandboxId: () => number | null | undefined,
  opts: {
    enabled?: () => boolean
    refreshKey?: () => unknown
    /** Use the last confirmed mode in this tab while rechecking the same sandbox. */
    rememberMode?: boolean
    onBrowser?: () => void
    onUnavailable?: () => void
  } = {},
) {
  const desktopImage = ref(false)
  const pending = ref(false)
  const desktop = getFeatures().desktop
  if (!desktop) return { desktopImage, pending, panel: undefined }
  const { status, panel } = desktop
  let timer: ReturnType<typeof setTimeout> | undefined
  let gen = 0

  function stop() {
    if (timer) clearTimeout(timer)
    timer = undefined
    gen++
  }

  async function probe(id: number, g: number, tries: number) {
    try {
      const st = await status(id)
      if (g !== gen) return
      desktopImage.value = st.mode === 'desktop'
      pending.value = false
      if (opts.rememberMode && (st.mode === 'desktop' || st.mode === 'browser')) {
        try {
          sessionStorage.setItem('grasp.desktopMode:' + id, st.mode)
        } catch { /* Storage is optional. */ }
      }
      if (!desktopImage.value) opts.onBrowser?.()
    } catch {
      if (g !== gen) return
      if (tries + 1 >= DESKTOP_IMAGE_MAX_TRIES) {
        pending.value = false
        opts.onUnavailable?.()
        return
      }
      timer = setTimeout(() => void probe(id, g, tries + 1), DESKTOP_IMAGE_RETRY_MS)
    }
  }

  watch(
    () => (opts.enabled?.() ?? true ? sandboxId() : null),
    (id) => {
      stop()
      const mode = id && opts.rememberMode ? rememberedMode(id) : undefined
      desktopImage.value = mode === 'desktop'
      pending.value = !!id && !mode
      if (id) void probe(id, gen, 0)
    },
    { immediate: true },
  )

  watch(
    () => opts.refreshKey?.(),
    () => {
      const id = opts.enabled?.() ?? true ? sandboxId() : null
      if (!id) return
      stop()
      void probe(id, gen, 0)
    },
  )

  if (getCurrentScope()) onScopeDispose(stop)

  return { desktopImage, pending, panel }
}
