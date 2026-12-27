// @vitest-environment happy-dom
import { expect, it } from 'vitest'
import { api } from './client'

it('uses the authenticated sandbox sockets for video and audio', () => {
  expect(api.sandboxVncWsUrl(3)).toMatch(/\/sandbox-vnc\/3\/ws$/)
  expect(api.sandboxAudioWsUrl(3, 'view &1')).toMatch(/\/sandbox-audio\/3\/ws\?viewer=view%20%261$/)
})
