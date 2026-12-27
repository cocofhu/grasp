import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { DesktopAudioPlayer, type DesktopAudioDeps, type DesktopAudioState } from '../lib/shared/desktopAudio'

/**
 * Desktop sound beside a VNC panel. Off until the viewer turns it on (browsers
 * only start audio from a click); stops when the sandbox changes or the panel
 * unmounts. Public share tickets pass undefined: they have no sound.
 */
export function useDesktopAudio(
  sandboxId: () => number | undefined,
  send: (message: unknown) => void,
  deps?: DesktopAudioDeps,
) {
  const state = ref<DesktopAudioState>('off')
  const viewer = ref('')
  const available = computed(() => (sandboxId() ?? 0) > 0 && !!viewer.value)
  let player: DesktopAudioPlayer | null = null

  function bind(view = '') {
    player?.stop()
    viewer.value = view
    player = available.value ? new DesktopAudioPlayer(
      (on, id) => send({ type: 'audio', viewer: view, id, on }),
      (next) => { state.value = next },
      deps,
    ) : null
  }

  function toggle() {
    if (state.value === 'on' || state.value === 'connecting') player?.stop()
    else player?.start()
  }

  watch(sandboxId, () => bind(), { flush: 'sync' })
  onBeforeUnmount(() => bind())

  return {
    state, available, toggle, bind,
    status(view: string, id: number, on: boolean) {
      if (view === viewer.value) player?.status(id, on)
    },
    play: (data: ArrayBuffer) => player?.play(data),
  }
}
