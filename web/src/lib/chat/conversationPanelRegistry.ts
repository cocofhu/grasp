import type { Component } from 'vue'
import ArtifactUnreadMark from '@/components/chat/ArtifactUnreadMark.vue'
import ConversationPanelContent from '@/components/chat/ConversationPanelContent.vue'
import ConversationPanelToggle from '@/components/chat/ConversationPanelToggle.vue'
import { artifactButtonAriaLabel } from './artifactUnread'

export type ConversationPanelMode = 'resources' | 'artifacts'

interface PanelUnreadState {
  artifactEdits: number
}

type PanelLabelContext = {
  open: boolean
  count: number
  openLabel: string
  closeLabel: string
  translate: (key: string, params?: { n: string }) => string
}

export interface ConversationPanel {
  id: ConversationPanelMode
  order: number
  icon: string
  titleKey: string
  openKey: string
  closeKey: string
  tipKey: string
  testId: string
  splitOnly: boolean
  component: Component
  toggle: Component
  badge?: {
    component: Component
    count: (state: PanelUnreadState) => number
    ariaLabel: (context: PanelLabelContext) => string
  }
}

// Both modes keep the same stage mounted. The stage reads the active drawer mode
// to choose its home, while the shell controls visibility and focus.
export const conversationPanels: Record<ConversationPanelMode, ConversationPanel> = {
  resources: {
    id: 'resources',
    order: 30,
    icon: 'stage-resources',
    titleKey: 'pages.conversationWorkspace.resources',
    openKey: 'pages.conversationWorkspace.openResources',
    closeKey: 'pages.conversationWorkspace.closeResources',
    tipKey: 'pages.conversationWorkspace.resourceTip',
    testId: 'conversation-resource-toggle',
    splitOnly: true,
    component: ConversationPanelContent,
    toggle: ConversationPanelToggle,
  },
  artifacts: {
    id: 'artifacts',
    order: 40,
    icon: 'doc',
    titleKey: 'pages.conversationWorkspace.artifacts',
    openKey: 'pages.conversationWorkspace.openArtifacts',
    closeKey: 'pages.conversationWorkspace.closeArtifacts',
    tipKey: 'pages.conversationWorkspace.artifacts',
    testId: 'conversation-panel-toggle',
    splitOnly: false,
    component: ConversationPanelContent,
    toggle: ConversationPanelToggle,
    badge: {
      component: ArtifactUnreadMark,
      count: state => state.artifactEdits,
      ariaLabel: ({ open, count, openLabel, closeLabel, translate }) => artifactButtonAriaLabel(open, count, {
        open: openLabel,
        close: closeLabel,
        unread: (n) => translate('pages.conversationWorkspace.openArtifactsUnread', { n }),
        cap: translate('pages.conversationWorkspace.openArtifactsUnreadCap'),
      }),
    },
  },
}
