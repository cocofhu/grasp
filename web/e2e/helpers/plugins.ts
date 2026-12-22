import { readFileSync } from 'node:fs'

const registry = readFileSync(new URL('../../src/plugins/registry.generated.ts', import.meta.url), 'utf8')

/** True when the build leaves out the @ reference plugin, as profiles/minimal.yaml does. */
export const withoutReference = !registry.includes('/plugins/reference/web')
