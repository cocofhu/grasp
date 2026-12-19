import type { ConversationToolbarWidget } from '@/lib/chat/conversationToolbarRegistry'
import SandboxInfoButton from './SandboxInfoButton.vue'

export type SandboxInfoToolbarProps = Pick<
  InstanceType<typeof SandboxInfoButton>['$props'],
  'session' | 'busy' | 'queued' | 'paused' | 'waking' | 'readonly' | 'pending' | 'keepAliveSaving' |
  'conversationActions' | 'onAction' | 'onKeepAlive' | 'onRefresh'
>

export const sandboxInfoToolbarEntry: ConversationToolbarWidget = {
  kind: 'widget',
  id: 'sandbox-info',
  order: 20,
  icon: 'info',
  titleKey: 'pages.conversation.sandboxInfo.button',
  surfaces: ['conversation'],
  component: SandboxInfoButton,
  bindings: context => context.sandboxInfo,
}
