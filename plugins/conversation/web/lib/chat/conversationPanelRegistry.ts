import type { Component } from 'vue'
import { getFeatures } from '@/plugins/api/features'
import ConversationPanelContent from '../../components/chat/ConversationPanelContent.vue'
import ConversationPanelToggle from '../../components/chat/ConversationPanelToggle.vue'

type ExtensionMode = `plugin:${string}`
export type ConversationPanelMode = 'resources' | 'artifacts' | ExtensionMode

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
  extension?: Component
  toggle: Component
  badge?: {
    component: Component
    count: (state: PanelUnreadState) => number
    ariaLabel: (context: PanelLabelContext) => string
  }
}

// Both modes keep the same stage mounted. The stage reads the active drawer mode
// to choose its home, while the shell controls visibility and focus.
const artifacts = getFeatures().artifacts
export const artifactPanel = getFeatures().panels.find(panel => panel.component === artifacts?.panel)
type Panels = { resources: ConversationPanel; artifacts?: ConversationPanel } & Partial<Record<ExtensionMode, ConversationPanel>>
export const conversationPanels: Panels = {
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
}

if (artifacts && artifactPanel) {
  conversationPanels.artifacts = {
    id: 'artifacts',
    order: artifactPanel.order,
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
      component: artifacts.badge,
      count: state => state.artifactEdits,
      ariaLabel: ({ open, count, openLabel, closeLabel, translate }) => artifacts.buttonLabel(open, count, {
        open: openLabel,
        close: closeLabel,
        unread: (n) => translate('pages.conversationWorkspace.openArtifactsUnread', { n }),
        cap: translate('pages.conversationWorkspace.openArtifactsUnreadCap'),
      }),
    },
  }
}

// Other contributions are independent views, mounted only while selected.
// Prefix the internal mode so plugin IDs cannot shadow either built-in home.
for (const panel of getFeatures().panels) {
  if (panel === artifactPanel) continue
  const id: ExtensionMode = `plugin:${panel.id}`
  const titleKey = panel.titleKey ?? panel.id
  conversationPanels[id] = {
    id,
    order: panel.order,
    titleKey,
    openKey: titleKey,
    closeKey: titleKey,
    tipKey: titleKey,
    icon: panel.icon ?? 'doc',
    testId: `conversation-panel-${panel.id}`,
    splitOnly: true,
    component: ConversationPanelContent,
    extension: panel.component,
    toggle: ConversationPanelToggle,
  }
}
