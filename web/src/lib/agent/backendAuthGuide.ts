import type { BackendId } from '@/lib/shared/regionPolicy'

/** The env key each coding tool authenticates with; its note is pages.agentStudio.env.authNotes.<backend>. */
export const BACKEND_AUTH_KEYS: Record<BackendId, string> = {
  cursor: 'GRASP_CURSOR_API_KEY',
  claude_code: 'GRASP_CLAUDE_API_KEY',
  codebuddy: 'GRASP_CODEBUDDY_API_KEY',
  trae: 'GRASP_TRAE_API_KEY',
  opencode: 'GRASP_OPENCODE_API_KEY',
  deepseek_harness: 'GRASP_DEEPSEEK_API_KEY',
  kimi_code: 'GRASP_KIMI_CODE_API_KEY',
  codex: 'GRASP_CODEX_AUTH_JSON',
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
