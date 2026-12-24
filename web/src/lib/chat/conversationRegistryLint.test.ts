// @vitest-environment node
import { fileURLToPath } from 'node:url'
import { ESLint } from 'eslint'
import { beforeAll, describe, expect, it } from 'vitest'

const cwd = fileURLToPath(new URL('../../../..', import.meta.url))
const eslint = new ESLint({ cwd, overrideConfigFile: fileURLToPath(new URL('../../../eslint.config.mjs', import.meta.url)) })

// ESLint loads the full plugin graph lazily. Load it once in suite setup
// so the first rule assertion has the same work as subsequent assertions.
beforeAll(async () => {
  await eslint.calculateConfigForFile('plugins/conversation/web/components/chat/ConversationWorkspace.vue')
}, 30_000)

async function lintRegistryImports(filePath: string, code: string) {
  const [result] = await eslint.lintText(`
    <script setup lang="ts">${code}</script>
    <template><div /></template>
  `, { filePath })
  return result!.messages.map((message) => message.ruleId)
}

describe('conversation component registry lint', () => {
  it('rejects a concrete toolbar component in the workspace shell', async () => {
    const rules = await lintRegistryImports('plugins/conversation/web/components/chat/ConversationWorkspace.vue', `
      import WorkspaceChangesEntry from '../changes/WorkspaceChangesEntry.vue'
      const loadSandboxInfo = () => import('../sandbox/SandboxInfoButton.vue')
    `)
    expect(rules).toEqual(['no-restricted-imports', 'no-restricted-syntax'])
  })

  it('rejects a concrete preview component instead of a registry lookup', async () => {
    const rules = await lintRegistryImports('plugins/artifact/web/components/conversation/ArtifactPreview.vue', `
      import HtmlPreview from './HtmlPreview.vue'
      const loadMedia = () => import(\`./ArtifactFilePreview.vue\`)
    `)
    expect(rules).toEqual(['no-restricted-imports', 'no-restricted-syntax'])
  })

  it('allows registry access and shared controls', async () => {
    const rules = await lintRegistryImports('plugins/conversation/web/components/chat/ConversationWorkspace.vue', `
      import { conversationPanels } from '../../lib/chat/conversationPanelRegistry'
      import Icon from '@/components/ui/Icon.vue'
    `)
    expect(rules).toEqual([])
  })
})
