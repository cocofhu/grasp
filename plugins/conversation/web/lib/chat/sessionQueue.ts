const controlEvents = new Set(['queue_state', 'turn_begin', 'turn_done', 'error'])

/** A FIFO mutation is only meaningful in the queue generation that published it. */
export function validSessionFrame(frame: Record<string, unknown>): boolean {
  if (typeof frame.event !== 'string' || !controlEvents.has(frame.event)) return true
  const { sessionGeneration, revision } = frame
  return typeof sessionGeneration === 'number' && Number.isSafeInteger(sessionGeneration) && sessionGeneration >= 0 &&
    typeof revision === 'number' && Number.isSafeInteger(revision) && revision >= 0
}

/** A chat stream belongs to one session. Reset its cursor on reconnect. */
export function createSessionStateCursor() {
  let generation = -1
  let revision = -1
  return {
    acceptServer(frame: Record<string, unknown>): boolean {
      if (!validSessionFrame(frame)) return false
      const next = frame.sessionGeneration
      const rev = frame.revision
      if (typeof next !== 'number' || typeof rev !== 'number') return true
      if (next < generation || (next === generation && rev < revision)) return false
      generation = next
      revision = rev
      return true
    },
    reset() {
      generation = revision = -1
    },
  }
}
