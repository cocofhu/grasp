import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { resolveIcon } from '@/lib/icons/catalog'

/** Rest between two plays of a working glyph, so it breathes instead of strobing. */
const REST_MS = 500

/**
 * motionKey for a process-row glyph. Icon replays its own one-shot motion each
 * time the key changes: once when a row lands live, once when its state
 * changes (done / failed), and on a calm loop while the step is still working.
 * Rows restored from history stay still until hovered.
 */
export function useStepIconMotion(icon: Ref<string>, state: Ref<string>, working: Ref<boolean>, live: Ref<boolean>) {
  const key = ref(0)
  let timer: ReturnType<typeof setInterval> | undefined
  const bump = () => { key.value++ }
  const stop = () => {
    if (timer !== undefined) clearInterval(timer)
    timer = undefined
  }
  const loop = () => {
    stop()
    if (!working.value) return
    timer = setInterval(bump, Math.max(0, resolveIcon(icon.value).duration) + REST_MS)
  }
  onMounted(() => {
    if (live.value || working.value) setTimeout(bump)
    loop()
  })
  watch(state, (next, prev) => { if (next !== prev) bump() })
  watch([working, icon], loop)
  onBeforeUnmount(stop)
  return key
}
