import { authGuideOrder } from '@/plugins/api/product'
import { codingToolsById, type CodingToolId } from '@/plugins/api/shared/codingTools'
import type { BackendId } from '@/plugins/api/shared/regionPolicy'

export const BACKEND_AUTH_KEYS = Object.fromEntries(
  (authGuideOrder as CodingToolId[]).map(id => [id, codingToolsById[id].envKey]),
) as Record<BackendId, string>

export function backendAuthNoteKey(backend: BackendId): string {
  return `pages.agentStudio.env.authNotes.${codingToolsById[backend]?.authNote ?? backend}`
}

/** Relative path for backend config file written into Agent workspace/files. */
export const AGENT_SETTINGS_REL_PATH = 'settings.json'
const AGENT_OPENCODE_CONFIG_REL_PATH = 'opencode.json'

export function agentConfigRelPath(backend: BackendId): string {
  return backend === 'opencode' ? AGENT_OPENCODE_CONFIG_REL_PATH : AGENT_SETTINGS_REL_PATH
}

/** Default JSON placeholder when user switches to custom config mode. */
export function defaultSettingsPlaceholder(backend: BackendId): string {
  switch (backend) {
    case 'claude_code':
      return JSON.stringify({ env: { ANTHROPIC_API_KEY: 'sk-ant-...' } }, null, 2)
    case 'codebuddy':
      return JSON.stringify({ env: { CODEBUDDY_API_KEY: 'your-key' } }, null, 2)
    case 'cursor':
      return JSON.stringify({ env: { CURSOR_API_KEY: 'your-key' } }, null, 2)
    case 'trae':
      return JSON.stringify({ env: { TRAECLI_PERSONAL_ACCESS_TOKEN: 'trae-lt-...' } }, null, 2)
    case 'opencode':
      return JSON.stringify(
        {
          $schema: 'https://opencode.ai/config.json',
          model: 'openai/gpt-4.1',
          provider: {
            openai: {
              options: { apiKey: '{env:OPENCODE_API_KEY}' },
            },
          },
        },
        null,
        2,
      )
    default:
      return '{\n  \n}'
  }
}
