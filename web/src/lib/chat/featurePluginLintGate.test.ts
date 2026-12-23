// @vitest-environment node
import { fileURLToPath } from 'node:url'
import { ESLint } from 'eslint'
import { beforeAll, describe, expect, it } from 'vitest'

const eslint = new ESLint({
  cwd: fileURLToPath(new URL('../../../..', import.meta.url)),
  overrideConfigFile: fileURLToPath(new URL('../../../eslint.config.mjs', import.meta.url)),
})

// ESLint loads the full plugin graph lazily. Load it once in suite setup
// so the first rule assertion has the same work as subsequent assertions.
beforeAll(async () => {
  await eslint.calculateConfigForFile('web/src/plugins/direct.ts')
})

async function boundaryProblems(filePath: string, source: string) {
  const [result] = await eslint.lintText(source, { filePath })
  expect(result!.messages.filter((message) => message.fatal)).toHaveLength(0)
  return result!.messages.filter((message) => message.ruleId === 'grasp-features/boundary')
}

describe('feature plugin import boundary', () => {
  const directImport = "import { register } from '../../../plugins/reference/web/plugin'"

  it('reserves imports to the feature entry for the generated registry', async () => {
    expect(await boundaryProblems('web/src/plugins/direct.ts', directImport)).toHaveLength(1)
    expect(await boundaryProblems('web/src/plugins/registry.generated.ts', directImport)).toHaveLength(0)
    expect(await boundaryProblems('web/src/plugins/direct.ts', "export const later = () => import('../../../plugins/reference/web/plugin')")).toHaveLength(1)
  })

  it('keeps feature implementation imports local and limits imports from core', async () => {
    expect(await boundaryProblems('plugins/reference/web/probe.ts', `
      import type { FeatureRegistry } from '@/plugins/api'
      import Icon from '@/components/ui/Icon.vue'
      import { referenceSources } from './source'
    `)).toHaveLength(0)
    expect(await boundaryProblems('plugins/reference/web/probe.ts', `
      import { api } from '@/lib/api/api'
      import Other from '../../other/web'
    `)).toHaveLength(2)
  })
})
