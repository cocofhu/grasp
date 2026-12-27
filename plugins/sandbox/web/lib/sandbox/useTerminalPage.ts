import { onBeforeUnmount, onMounted } from 'vue'

// A document in the back/forward cache keeps its Vue tree mounted. Its PTY
// must end on departure, even when the browser freezes the WebSocket too.
export function useTerminalPage(dispose: () => void, restore: () => void) {
  let active = true

  function leave() {
    if (!active) return
    active = false
    dispose()
  }

  function show(event: PageTransitionEvent) {
    if (active || !event.persisted) return
    active = true
    restore()
  }

  onMounted(() => {
    window.addEventListener('pagehide', leave)
    window.addEventListener('pageshow', show)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('pagehide', leave)
    window.removeEventListener('pageshow', show)
    leave()
  })

  // Queued nextTick callbacks and metadata requests can outlive the page.
  return () => active
}
