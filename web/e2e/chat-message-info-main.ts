import '../src/styles/global.css'
import { createApp, h, ref } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import VendorMark from '../../plugins/agent/web/contracts/VendorMark.vue'
import CredentialProviderLogo from '../../plugins/agent/web/components/installation/CredentialProviderLogo.vue'
import AgentTimeline from '../../plugins/conversation/web/components/conversation/AgentTimeline.vue'
import ChatUserMessage from '../../plugins/conversation/web/components/conversation/ChatUserMessage.vue'
import ConversationModelSelect from '../../plugins/conversation/web/components/conversation/ConversationModelSelect.vue'
import type { ChatMessageMetadata } from '../src/plugins/api/shared/types'

const marks = [
  ['anthropic', 'claude'], ['openai', 'openai'], ['google', 'google'], ['xai', 'xai'],
  ['deepseek', 'deepseek'], ['moonshot', 'moonshot'], ['kimi', 'kimi'], ['bytedance', 'bytedance'],
  ['qwen', 'qwen'], ['doubao', 'doubao'], ['siliconflow', 'siliconflow'], ['minimax', 'minimax'],
  ['zhipu', 'zhipu'], ['zai', 'zai'], ['hunyuan', 'hunyuan'], ['qianfan', 'qianfan'], ['openrouter', 'openrouter'],
  ['cursor', 'cursor'], ['codex', 'codex'], ['claude_code', 'claude_code'], ['codebuddy', 'codebuddy'],
  ['trae', 'trae'], ['opencode', 'opencode'], ['deepseek_harness', 'deepseek_harness'], ['github', 'github'], ['gitlab', 'gitlab'],
] as const
const backends = new Set(['cursor', 'codex', 'claude_code', 'codebuddy', 'trae', 'opencode', 'deepseek_harness'])
const metadata: ChatMessageMetadata = {
  createdAt: '2026-10-28T08:00:25Z', startedAt: '2026-10-28T08:00:00Z', endedAt: '2026-10-28T08:00:25Z', durationMs: 25000,
  execution: { agentName: 'Recorded Agent', backend: 'opencode', configurationId: 'recorded-group', modelId: 'glm-recorded', reasoningEffort: 'high' },
  usage: { inputTokens: 1000, outputTokens: 200, cacheReadTokens: 300, cacheWriteTokens: 0 },
  usageByModel: { 'glm-recorded': { inputTokens: 1000, outputTokens: 200, cacheReadTokens: 300, cacheWriteTokens: 0 } },
}
async function bootstrap() {
  await initLocale(); await setLocale('en')
  setTheme(new URLSearchParams(location.search).get('theme') === 'light' ? 'light' : 'dark')
  createApp({ setup() {
    const selected = ref('glm-current')
    const active = ref<Record<string, boolean>>({})
    return () => h('main', { class: 'mx-auto max-w-[1280px] p-5', 'data-testid': 'shared-chat-audit' }, [
      h('h1', { class: 'mb-4 text-lg font-semibold' }, 'Model and provider marks'),
      h('div', { class: 'mb-8 grid grid-cols-2 gap-3 md:grid-cols-4' }, marks.map(([vendor, provider]) => h('section', { class: 'rounded-lg border border-line p-3', 'data-brand': vendor }, [
        h('div', { class: 'mb-2 text-xs text-txt2' }, vendor),
        h('div', { class: 'flex items-center gap-3' }, [
          h('button', { type: 'button', 'data-testid': 'compact-mark' }, [h(VendorMark, { vendor, backend: backends.has(vendor), size: 18, flat: true })]),
          h(VendorMark, { vendor, backend: backends.has(vendor), size: 32 }),
          h(CredentialProviderLogo, { provider }),
        ]),
      ]))),
      h('section', { class: 'mb-8 rounded-lg border border-line p-4', 'data-testid': 'actual-selector' }, [
        h(ConversationModelSelect, { modelValue: selected.value, 'onUpdate:modelValue': (value: string) => { selected.value = value }, flat: true, models: [
          { id: 'glm-current', name: 'GLM current selection', vendor: 'zhipu', backend: false, unavailable: false },
          { id: 'deepseek-current', name: 'DeepSeek', vendor: 'deepseek', backend: false, unavailable: false },
        ] }),
      ]),
      ...['Conversation', 'Handoff'].map(kind => h('section', { class: 'mb-8 rounded-lg border border-line p-4', 'data-testid': 'chat-'+kind.toLowerCase() }, [
        h('h2', { class: 'mb-4 text-sm text-txt2' }, kind),
        h(ChatUserMessage, { text: 'Continue the task.', createdAt: '2026-10-28T08:00:00Z' }),
        h(AgentTimeline, { parts: [{ kind: 'message', text: 'This reply records its own execution and token usage.' }], completed: true, metadata, startedAt: metadata.startedAt, endedAt: metadata.endedAt }),
      ])),
      ...['conversation', 'handoff'].map(kind => h('section', { class: 'mb-8 rounded-lg border border-line p-4', 'data-testid': 'fold-'+kind }, [
        h('button', { type: 'button', 'data-testid': 'start-turn', onClick: () => { active.value[kind] = true } }, 'Start next turn'),
        h('button', { type: 'button', 'data-testid': 'finish-turn', onClick: () => { active.value[kind] = false } }, 'Finish turn'),
        h(AgentTimeline, {
          ...(kind === 'conversation'
            ? { parts: [
              { kind: 'thought', text: 'Private process detail' },
              { kind: 'steer', text: 'Check **both** versions.', createdAt: '2026-10-28T08:01:03.123456789Z' },
              { kind: 'tool', title: 'Read', status: 'completed' },
              { kind: 'message', text: 'Final answer remains visible.' },
              { kind: 'steer', text: 'Include the tests.', createdAt: '2026-10-28T08:02:20Z' },
            ] }
            : { thought: 'Private process detail', tools: [{ title: 'Read', status: 'completed' }], text: 'Final answer remains visible.' }),
          streaming: !!active.value[kind], completed: !active.value[kind], startedAt: metadata.startedAt, endedAt: '2026-10-28T08:02:25Z',
        }),
      ])),
    ])
  } }).use(i18n).mount('#app')
}
void bootstrap()
