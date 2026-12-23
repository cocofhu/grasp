import type { ConversationToolbarWidget } from '@plugins/conversation/web/contracts/conversationToolbarRegistry'
import SandboxInfoButton from '../components/sandbox/SandboxInfoButton.vue'

export type SandboxInfoToolbarProps = Pick<
  InstanceType<typeof SandboxInfoButton>['$props'],
  'session' | 'loadTask' | 'busy' | 'queued' | 'paused' | 'waking' | 'readonly' | 'pending' | 'keepAliveSaving' |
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
