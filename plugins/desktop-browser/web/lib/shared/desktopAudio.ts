/**
 * Plays a sandbox desktop's sound from the viewer's PCM frames of
 * signed 16-bit little-endian interleaved stereo PCM at 48 kHz (sandbox
 * grasp-desktop vnc-ws). Plain AudioBufferSourceNode scheduling keeps it
 * working on HTTP deployments, where AudioWorklet and WebCodecs are missing.
 */

export const DESKTOP_AUDIO_RATE = 48000
export const DESKTOP_AUDIO_CHANNELS = 2

/** Scheduling headroom after an underrun; absorbs network jitter. */
const LEAD_SECONDS = 0.08
/** Queued audio beyond this is dropped so sound never drifts behind the picture. */
const MAX_QUEUE_SECONDS = 0.4

export type DesktopAudioState = 'off' | 'connecting' | 'on' | 'error'

export interface DesktopAudioDeps {
  createContext?: () => AudioContext
}

export class DesktopAudioPlayer {
  private ctx: AudioContext | null = null
  private id = 0
  private nextTime = 0
  private _state: DesktopAudioState = 'off'

  constructor(
    private readonly request: (on: boolean, id: number) => void,
    private readonly onState: (s: DesktopAudioState) => void,
    private readonly deps: DesktopAudioDeps = {},
  ) {}

  get state(): DesktopAudioState {
    return this._state
  }

  /** Call from a user gesture: browsers only let a clicked page start sound. */
  start(): void {
    if (this.ctx) return
    let ctx: AudioContext
    try {
      ctx = this.deps.createContext ? this.deps.createContext() : new AudioContext()
    } catch {
      this.setState('error')
      return
    }
    this.ctx = ctx
    void ctx.resume?.()?.catch(() => {})
    this.nextTime = 0
    this.setState('connecting')
    try {
      this.request(true, ++this.id)
    } catch {
      this.teardown('error')
    }
  }

  status(id: number, on: boolean): void {
    if (!this.ctx || id !== this.id) return
    if (on) this.setState('on')
    else this.teardown(this._state === 'on' ? 'off' : 'error')
  }

  stop(): void {
    if (this.ctx) {
      try {
        this.request(false, this.id)
      } catch {
        /* Closing the screen also cancels sound. */
      }
    }
    this.teardown('off')
  }

  play(data: ArrayBuffer): void {
    const ctx = this.ctx
    if (!ctx || this._state !== 'on') return
    const pcm = new Int16Array(data, 0, Math.floor(data.byteLength / 2))
    const frames = Math.floor(pcm.length / DESKTOP_AUDIO_CHANNELS)
    if (frames === 0) return
    const now = ctx.currentTime
    if (this.nextTime < now) this.nextTime = now + LEAD_SECONDS
    if (this.nextTime - now > MAX_QUEUE_SECONDS + LEAD_SECONDS) return
    const buf = ctx.createBuffer(DESKTOP_AUDIO_CHANNELS, frames, DESKTOP_AUDIO_RATE)
    for (let ch = 0; ch < DESKTOP_AUDIO_CHANNELS; ch++) {
      const out = buf.getChannelData(ch)
      for (let i = 0; i < frames; i++) out[i] = (pcm[i * DESKTOP_AUDIO_CHANNELS + ch] ?? 0) / 32768
    }
    const src = ctx.createBufferSource()
    src.buffer = buf
    src.connect(ctx.destination)
    src.start(this.nextTime)
    this.nextTime += frames / DESKTOP_AUDIO_RATE
  }

  private teardown(next: DesktopAudioState): void {
    const ctx = this.ctx
    this.ctx = null
    void ctx?.close?.()?.catch(() => {})
    this.setState(next)
  }

  private setState(s: DesktopAudioState): void {
    if (this._state === s) return
    this._state = s
    this.onState(s)
  }
}
