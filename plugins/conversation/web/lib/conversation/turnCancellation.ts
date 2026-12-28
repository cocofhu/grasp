import type { components } from '@/plugins/api/schemas'
import { newClientMessageId } from '../../contracts/clientMessageId'

type Input = components['schemas']['ConversationCancelInput']
type Result = components['schemas']['ConversationCancelResult']
type Stop = { session: string; input: Input; timer?: ReturnType<typeof setTimeout> }

// A stop lives independently of queue snapshots and replay cursors. Only a
// matching response can confirm it. A new turn may have its own stop in flight.
export function createTurnCancellation(
  socket: () => WebSocket | null,
  post: (session: string, input: Input) => Promise<Result>,
  failed: (error: unknown, turnId: string) => void,
) {
  const pending = new Map<string, Stop>()

  function acknowledge(result: Result) {
    if (!result?.ok) return
    const stop = pending.get(result.turnId)
    if (!stop || stop.input.controlId !== result.controlId) return
    clearTimeout(stop.timer)
    pending.delete(result.turnId)
  }

  async function deliver(stop: Stop, retry: boolean) {
    const { session, input } = stop
    const current = () => pending.get(input.turnId) === stop
    const ws = socket()
    try {
      if (ws?.readyState === WebSocket.OPEN && !retry) {
        ws.send(JSON.stringify({ type: 'cancel', ...input }))
        return
      }
      const result = await post(session, input)
      if (!current()) return
      acknowledge(result)
    } catch (error) {
      if (!current()) return
      const status = (error as { status?: number } | null)?.status
      if (status && status >= 400 && status < 500) {
        clearTimeout(stop.timer)
        pending.delete(input.turnId)
      }
      failed(error, input.turnId)
    }
  }

  function request(session: string, turnId: string) {
    if (!session || !turnId) return
    const existing = pending.get(turnId)
    const stop: Stop = existing ?? { session, input: { turnId, controlId: newClientMessageId() } }
    pending.set(turnId, stop)
    clearTimeout(stop.timer)
    // One HTTP retry also covers a lost WS reply, a silent socket and a
    // response overtaken by the next turn. Never consult the new queue here.
    stop.timer = setTimeout(() => void deliver(stop, true), 4000)
    return deliver(stop, false)
  }

  function reset() {
    for (const stop of pending.values()) clearTimeout(stop.timer)
    pending.clear()
  }

  return { request, acknowledge, reset, pending: (turnId: string) => pending.has(turnId) }
}
