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
}, 30_000)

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

  it.each(['web/src/App.vue', 'web/src/components/shell/AppShell.vue', 'web/src/components/ui/Control.vue'])(
    'keeps runtime plugin contracts out of %s', async file => {
      const problems = await boundaryProblems(file, `
        <script lang="ts">
          import { type User, client } from '@plugins/identity/web/contracts/client'
          export { api } from '@plugins/conversation/web/contracts/client'
          export const load = () => import('@plugins/identity/web/contracts/client')
        </script>
        <template><div /></template>
      `)
      expect(problems).toHaveLength(3)
    },
  )

  it('permits only explicit public types in the host API, never a runtime re-export', async () => {
    const api = 'web/src/plugins/api/check.ts'
    expect(await boundaryProblems(api, `
      import type { A } from '@plugins/demo/web/contracts/a'
      import { type B } from '@plugins/demo/web/contracts/b'
      export type { C } from '@plugins/demo/web/contracts/c'
      export { type D } from '@plugins/demo/web/contracts/d'
    `)).toHaveLength(0)
    expect(await boundaryProblems(api, `
      export * from '../../../../plugins/demo/web/contracts/view'
      import '@plugins/demo/web/contracts/init'
      import type { Internal } from '@plugins/demo/web/private'
      export const lazy = () => import(\`@plugins/demo/web/contracts/view\`)
    `)).toHaveLength(4)
    expect(await boundaryProblems('plugins/agent/web/probe.ts', `
      import InstallationPage from '@plugins/identity/web/contracts/InstallationPage.vue'
    `)).toHaveLength(0)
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
