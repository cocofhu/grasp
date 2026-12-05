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
    const src = read('SettingsView.vue')
    expect(src).toMatch(/max-width: 640px/)
    expect(src).not.toMatch(/overflow-y-auto/)
    expect(src).toMatch(/min-height: 44px/)
  })

  it('shared settings rows can stack on narrow screens', () => {
    const row = readFileSync(join(dir, '../components/settings/SettingsRow.vue'), 'utf8')
    expect(row).toMatch(/@media \(max-width: 639px\)/)
    expect(row).toMatch(/flex-direction: column; align-items: stretch/)
    expect(row).toMatch(/settings-row-inline \.settings-row-main \{ flex-direction: row; align-items: center/)
    expect(row).toMatch(/'settings-row-inline': inline && !stacked/)
  })

  it('Notifications controls keep touch height', () => {
    expect(read('NotificationsView.vue')).toMatch(/notification-mark-all h-8 max-md:min-h-11/)
    expect(read('NotificationsView.vue')).toMatch(/min-h-11 border-b-2 border-transparent px-4/)
  })
})
