import { existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const component = new URL('../../plugins/reference/web/ReferencePicker.vue', import.meta.url)
const moved = existsSync(component)

export const referenceMoveAliases = {
  '@reference-ui': fileURLToPath(new URL(moved ? '../../plugins/reference/web' : '../src/components/solo', import.meta.url)),
  '@reference-source': fileURLToPath(new URL(moved ? '../../plugins/reference/web/source' : '../src/lib/solo/referenceSources', import.meta.url)),
}
