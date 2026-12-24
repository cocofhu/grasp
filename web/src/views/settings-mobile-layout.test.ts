import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const dir = dirname(fileURLToPath(import.meta.url))

function read(name: string) {
  return readFileSync(join(dir, name), 'utf8')
}

describe('settings-family narrow-screen stacking (g3)', () => {
  it('General settings uses a narrow form with touch-sized mobile controls', () => {
    const src = read('../../../plugins/identity/web/views/SettingsView.vue')
    expect(src).toMatch(/max-width: 640px/)
    expect(src).not.toMatch(/overflow-y-auto/)
    expect(src).toMatch(/min-height: 44px/)
  })

  it('Notifications controls keep touch height', () => {
    expect(read('../../../plugins/conversation/web/views/NotificationsView.vue')).toMatch(/notification-mark-all h-8 max-md:min-h-11/)
    expect(read('../../../plugins/conversation/web/views/NotificationsView.vue')).toMatch(/min-h-11 border-b-2 border-transparent px-4/)
  })
})
