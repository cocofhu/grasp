import { getCurrentScope, onScopeDispose, ref, watch } from 'vue'
import { getFeatures } from '@/plugins/api/features'

/** Retry interval while the sandbox cannot answer the desktop status yet. */
export const DESKTOP_IMAGE_RETRY_MS = 3_000
/** Gives up after ~5 minutes: a stopped sandbox or an old runtime. */
export const DESKTOP_IMAGE_MAX_TRIES = 100

/**
 * Whether the sandbox runs the desktop image. A starting sandbox fails the
 * status request, so it is retried until the sandbox answers, and asked again
 * whenever `refreshKey` changes (the sandbox finished booting). `onBrowser`
 * runs when the sandbox reports the browser image, `onUnavailable` when the
 * retries run out without an answer.
 */
export function useDesktopImage(
  sandboxId: () => number | null | undefined,
  opts: {
    enabled?: () => boolean
    refreshKey?: () => unknown
    onBrowser?: () => void
    onUnavailable?: () => void
  } = {},
) {
  const desktopImage = ref(false)
  const desktop = getFeatures().desktop
  if (!desktop) return { desktopImage, panel: undefined }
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
      if (!desktopImage.value) opts.onBrowser?.()
    } catch {
      if (g !== gen) return
      if (tries + 1 >= DESKTOP_IMAGE_MAX_TRIES) {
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
      desktopImage.value = false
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

  return { desktopImage, panel }
}
