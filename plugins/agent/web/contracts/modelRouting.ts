import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ConcreteModelBinding, CredentialItem, ModelBinding, ModelConfiguration, ModelConnection, ModelProtocol, ToolCapability } from '@/plugins/api/transport/apiTypes'

export const MODEL_RUNTIME_ENV_KEYS = new Set(['ACP_BRIDGE_MODEL', 'ACP_BRIDGE_REASONING_EFFORT', 'GRASP_OPENCODE_PROVIDER', 'GRASP_OPENCODE_BASE_URL', 'GRASP_OPENCODE_MODEL_VISION'])
export const MODEL_PROTOCOLS: ModelProtocol[] = ['openai-chat-completions', 'openai-responses', 'anthropic-messages']
export const MODEL_PROVIDER_PRESETS: { id: string; label: string; protocol: ModelProtocol; baseUrl: string; scheme: 'bearer' | 'x-api-key'; docsUrl?: string }[] = [
  { id: 'deepseek', label: 'DeepSeek', protocol: 'openai-chat-completions', baseUrl: 'https://api.deepseek.com/v1', scheme: 'bearer' },
  { id: 'anthropic', label: 'Anthropic', protocol: 'anthropic-messages', baseUrl: 'https://api.anthropic.com', scheme: 'x-api-key' },
  { id: 'openai', label: 'OpenAI', protocol: 'openai-responses', baseUrl: 'https://api.openai.com/v1', scheme: 'bearer' },
  { id: 'moonshot', label: 'Moonshot / Kimi', protocol: 'anthropic-messages', baseUrl: 'https://api.moonshot.ai/anthropic', scheme: 'bearer' },
  { id: 'zai', label: 'Z.ai / GLM', protocol: 'anthropic-messages', baseUrl: 'https://api.z.ai/api/anthropic', scheme: 'bearer' },
  // Standard API endpoints. Coding/Token Plan keys can require a different base URL.
  { id: 'qwen', label: 'Qwen / 阿里云百炼', protocol: 'openai-chat-completions', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', scheme: 'bearer', docsUrl: 'https://help.aliyun.com/zh/model-studio/base-url' },
  { id: 'doubao', label: 'Doubao / 火山方舟', protocol: 'openai-chat-completions', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3', scheme: 'bearer', docsUrl: 'https://docs.volcengine.com/docs/ark/base-url-and-authentication?lang=zh' },
  { id: 'siliconflow', label: 'SiliconFlow / 硅基流动', protocol: 'openai-chat-completions', baseUrl: 'https://api.siliconflow.cn/v1', scheme: 'bearer', docsUrl: 'https://docs.siliconflow.cn/docs/userguide/quickstart' },
  { id: 'minimax', label: 'MiniMax', protocol: 'openai-chat-completions', baseUrl: 'https://api.minimax.cn/v1', scheme: 'bearer', docsUrl: 'https://platform.minimax.cn/docs/api-reference/text-openai-api' },
  { id: 'zhipu', label: '智谱 / GLM', protocol: 'openai-chat-completions', baseUrl: 'https://open.bigmodel.cn/api/paas/v4', scheme: 'bearer', docsUrl: 'https://docs.bigmodel.cn/cn/guide/develop/openai/introduction' },
  { id: 'google', label: 'Google / Gemini', protocol: 'openai-chat-completions', baseUrl: 'https://generativelanguage.googleapis.com/v1beta/openai', scheme: 'bearer', docsUrl: 'https://ai.google.dev/gemini-api/docs/openai' },
  { id: 'openrouter', label: 'OpenRouter', protocol: 'openai-chat-completions', baseUrl: 'https://openrouter.ai/api/v1', scheme: 'bearer', docsUrl: 'https://openrouter.ai/docs/api_reference/authentication' },
  { id: 'xai', label: 'xAI / Grok', protocol: 'openai-chat-completions', baseUrl: 'https://api.x.ai/v1', scheme: 'bearer', docsUrl: 'https://docs.x.ai/developers/model-capabilities/legacy/chat-completions' },
  { id: 'hunyuan', label: '腾讯混元 / TokenHub', protocol: 'openai-chat-completions', baseUrl: 'https://tokenhub.tencentmaas.com/v1', scheme: 'bearer', docsUrl: 'https://cloud.tencent.com/document/product/1823/130079' },
  { id: 'qianfan', label: '百度千帆', protocol: 'openai-chat-completions', baseUrl: 'https://qianfan.baidubce.com/v2', scheme: 'bearer', docsUrl: 'https://ai.baidu.com/ai-doc/WENXINWORKSHOP/2m3fihw8s' },
]
export function modelProviderPreset(id: string) { return MODEL_PROVIDER_PRESETS.find((preset) => preset.id === id) }

export function credentialUsable(item: CredentialItem): boolean {
  return item.configured && item.enabled !== false && !item.revokedAt && item.state !== 'cleared' && item.state !== 'revoked'
}

export function isModelCredential(item: CredentialItem): boolean {
  return item.purpose === 'model_api'
}
export function isToolCredential(item: CredentialItem, toolId: string): boolean {
  return item.purpose === 'tool_auth' && item.toolId === toolId
}
export function connectionCapabilities(capabilities: ToolCapability[], toolId: string, connection?: ModelConnection) {
  if (toolId === 'cursor' || toolId === 'trae') return []
  if (connection) {
    if (connection.auth.scheme === 'custom-header') return []
    if (connection.protocol === 'anthropic-messages' && toolId !== 'claude_code' && connection.auth.scheme !== 'x-api-key') return []
    if (connection.protocol !== 'anthropic-messages' && connection.auth.scheme !== 'bearer') return []
  }
  return capabilities.filter((cap) => cap.toolId === toolId && cap.adapterState === 'existing' && cap.modes.includes('connection') && (!connection || cap.protocols?.includes(connection.protocol)))
}
export function bindingProblem(binding: ModelBinding | ConcreteModelBinding | undefined, toolId: string, connections: ModelConnection[], credentials: CredentialItem[], capabilities: ToolCapability[], configurations: ModelConfiguration[] = []): string {
  if (binding?.kind === 'configuration') {
    const configuration = configurations.find((item) => item.id === binding.configurationId)
    if (!configuration || configuration.state !== 'active') return 'missingConfiguration'
    if (configuration.backend !== toolId) return 'configurationBackendMismatch'
    return bindingProblem(configuration.binding, toolId, connections, credentials, capabilities)
  }
  if (!binding) return 'missingConfiguration'
  if (binding.kind === 'platform') return credentials.some((item) => item.id === binding.credentialId && credentialUsable(item) && isToolCredential(item, toolId)) ? '' : 'missingCredential'
  const connection = connections.find((item) => item.id === binding.connectionId)
  if (!connection || connection.state !== 'active') return 'missingConnection'
  if (!credentials.some((item) => item.id === connection.credentialId && credentialUsable(item) && isModelCredential(item))) return 'missingCredential'
  const caps = connectionCapabilities(capabilities, toolId, connection)
  if (!caps.length) return 'unsupported'
  if (!binding.modelId.trim() || !connection.models.some((model) => model.id === binding.modelId)) return 'missingModel'
  const roles = binding.toolSettings?.modelRoles || {}
  if (Object.values(roles).some((model) => model && !connection.models.some((entry) => entry.id === model))) return 'missingModel'
  if (roles.main && roles.main !== binding.modelId) return 'missingModel'
  if (caps.some((cap) => (cap.requiredRoles || []).some((role) => !roles[role as keyof typeof roles]))) return 'requiredRoles'
  return ''
}

/** Model routing copy in the UI language, from common.routing. */
import type { RoutingCopy } from '@/plugins/api/product'
export type { RoutingCopy } from '@/plugins/api/product'

export function useRoutingCopy() {
  const { t, tm } = useI18n()
  return computed(() => Object.fromEntries(Object.keys(tm('common.routing') as object).map((key) => [key, t(`common.routing.${key}`)])) as RoutingCopy)
}
