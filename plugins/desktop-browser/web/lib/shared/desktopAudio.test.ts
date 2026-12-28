import { describe, it, expect, vi } from 'vitest'
import { DesktopAudioPlayer, DESKTOP_AUDIO_RATE, type DesktopAudioState } from './desktopAudio'

function fakeContext() {
  const starts: number[] = []
  const channels: Float32Array[][] = []
  const ctx = {
    currentTime: 1,
    destination: {},
    resume: vi.fn(() => Promise.resolve()),
    close: vi.fn(() => Promise.resolve()),
    createBuffer: vi.fn((n: number, frames: number, rate: number) => {
      const data = Array.from({ length: n }, () => new Float32Array(frames))
      channels.push(data)
      return { rate, getChannelData: (ch: number) => data[ch] }
    }),
    createBufferSource: vi.fn(() => {
      const src = { buffer: null as unknown, connect: vi.fn(), start: (t: number) => starts.push(t) }
      return src
    }),
  }
  return { ctx, starts, channels }
}

function pcm(frames: number, l: number, r: number): ArrayBuffer {
  const a = new Int16Array(frames * 2)
  for (let i = 0; i < frames; i++) {
    a[i * 2] = l
    a[i * 2 + 1] = r
  }
  return a.buffer
}

function setup() {
  const { ctx, starts, channels } = fakeContext()
  const request = vi.fn()
  const states: DesktopAudioState[] = []
  const player = new DesktopAudioPlayer(request, (s) => states.push(s), {
    createContext: () => ctx as unknown as AudioContext,
  })
  return { player, ctx, starts, channels, request, states }
}

describe('DesktopAudioPlayer', () => {
  it('decodes stereo PCM and schedules frames back to back', () => {
    const { player, ctx, starts, channels, request, states } = setup()
    player.start()
    expect(states).toEqual(['connecting'])
    expect(request).toHaveBeenCalledWith(true, 1)
    expect(ctx.resume).toHaveBeenCalled()
    player.status(1, true)
    expect(player.state).toBe('on')

    player.play(pcm(960, 16384, -32768))
    player.play(pcm(960, 0, 0))
    expect(starts).toHaveLength(2)
    expect(ctx.createBuffer).toHaveBeenCalledWith(2, 960, DESKTOP_AUDIO_RATE)
    expect(channels[0]![0]![0]).toBe(0.5)
    expect(channels[0]![1]![0]).toBe(-1)
    expect(starts[0]).toBeCloseTo(1.08)
    expect(starts[1]).toBeCloseTo(1.1)

    player.start() // already running
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('resyncs after an underrun and drops audio queued too far ahead', () => {
    const { player, ctx, starts } = setup()
    player.start()
    player.status(1, true)
    player.play(pcm(960, 1, 1))
    ctx.currentTime = 5
    player.play(pcm(960, 1, 1))
    expect(starts[1]).toBeCloseTo(5.08)
    // 0.5 s in one frame pushes the queue past its cap; the next one is dropped.
    player.play(pcm(24000, 1, 1))
    player.play(pcm(960, 1, 1))
    expect(starts).toHaveLength(3)
    player.play(new ArrayBuffer(2)) // under one frame
    expect(starts).toHaveLength(3)
  })

  it('stops cleanly and reports failures', () => {
    const { player, ctx, request, states } = setup()
    player.start()
    player.status(1, true)
    player.stop()
    expect(request).toHaveBeenLastCalledWith(false, 1)
    expect(ctx.close).toHaveBeenCalled()
    expect(player.state).toBe('off')

    player.start()
    player.status(2, false) // closed before open: image without sound
    expect(player.state).toBe('error')

    player.start()
    player.status(3, true)
    player.status(3, false) // stream ended after playing
    expect(player.state).toBe('off')

    player.start()
    player.status(4, false)
    expect(player.state).toBe('error')
    expect(states).toContain('connecting')
  })

  it('reports an AudioContext that cannot be created', () => {
    const states: DesktopAudioState[] = []
    const player = new DesktopAudioPlayer(vi.fn(), (s) => states.push(s), {
      createContext: () => {
        throw new Error('no audio')
      },
    })
    player.start()
    expect(states).toEqual(['error'])
  })

  it('ignores a late acknowledgement and PCM while the next start is pending', () => {
    const { player, starts } = setup()
    player.start()
    player.stop()
    player.status(1, true)
    expect(player.state).toBe('off')
    player.start()
    player.status(1, true)
    player.play(pcm(960, 1, 1))
    expect(player.state).toBe('connecting')
    expect(starts).toHaveLength(0)
    player.status(2, true)
    player.status(1, false)
    player.play(pcm(960, 1, 1))
    expect(starts).toHaveLength(1)
  })

  it('releases the AudioContext when sending the control fails', () => {
    const { ctx } = fakeContext()
    const player = new DesktopAudioPlayer(() => { throw new Error('closed') }, () => {}, {
      createContext: () => ctx as unknown as AudioContext,
    })
    player.start()
    expect(player.state).toBe('error')
    expect(ctx.close).toHaveBeenCalled()
  })
})
