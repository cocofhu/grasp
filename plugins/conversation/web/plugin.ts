import { embedEnabled } from '@/plugins/api/product'
import SessionNotifications from './components/shell/SessionNotifications.vue'
import { clearAllEmbedSessions } from './contracts/embedChat'
import { defineAsyncComponent } from 'vue'
import { useSessionNotifications } from './contracts/useSessionNotifications'
import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  provides: ['conversation.panel'],
  widgets: [
    {
      id: 'conversation.projectSwitch', target: 'shell.leading', order: 10,
      component: defineAsyncComponent(() => import('./components/shell/ConversationProjectSwitch.vue')),
    },
    {
      id: 'conversation.overlay', target: 'shell.overlay', order: 20,
      component: defineAsyncComponent(() => import('./components/shell/ConversationShell.vue')),
    },
    {
      id: 'conversation.trailing', target: 'shell.trailing', order: 10,
      component: SessionNotifications,
    },
    {
      id: 'conversation.status', target: 'shell.status', order: 10,
      component: defineAsyncComponent(() => import('./components/shell/StatusMetrics.vue')),
    },
  ],
  onSignOut: embedEnabled ? clearAllEmbedSessions : undefined,
  pages: [
    {
      id: 'conversation.dashboard', name: 'dashboard', path: '/dashboard',
      titleKey: 'route.dashboard', home: true,
      load: () => import('./views/DashboardView.vue'),
    },
    {
      id: 'conversation.stats', name: 'stats', path: '/stats',
      titleKey: 'route.stats',
      load: () => import('./views/TokenAnalyticsView.vue'),
    },
    {
      id: 'conversation.notifications', name: 'notifications', path: '/notifications',
      titleKey: 'route.notifications', layout: 'settings',
      load: () => import('./views/NotificationsView.vue'),
    },
    {
      id: 'conversation.conversation-session', name: 'conversation-session', path: '/conversations/:id',
      titleKey: 'route.conversation',
      load: () => import('./views/ConversationPage.vue'),
    },
    ...(embedEnabled ? [
      {
        id: 'conversation.embed-session-chat', name: 'embed-session-chat', path: '/embed/sessions/:sessionId/chat',
        titleKey: 'route.embedChat', layout: 'embed',
        load: () => import('./views/EmbedSessionChatView.vue'),
      },
      {
        id: 'conversation.embed-session-image', name: 'embed-session-image', path: '/embed/sessions/:sessionId/image',
        titleKey: 'route.embedImage', layout: 'embed',
        load: () => import('./views/EmbedSessionImageView.vue'),
      },
      {
        id: 'conversation.embed-session-demo', name: 'embed-session-demo', path: '/embed/sessions/:sessionId/demo',
        titleKey: 'route.embedDemo', layout: 'embed',
        load: () => import('./views/EmbedSessionDemoView.vue'),
      },
    ] as const : []),
  ],
  menus: [
    {
      id: 'conversation.dashboard.sidebar', target: 'sidebar', page: 'conversation.dashboard',
      icon: 'home-start', labelKey: 'projects.goHome', order: 10,
    },
    {
      id: 'conversation.stats.sidebar', target: 'sidebar', page: 'conversation.stats',
      icon: 'chart', labelKey: 'nav.stats', order: 20,
    },
    {
      id: 'conversation.notifications.settings', target: 'settings', page: 'conversation.notifications',
      icon: 'bell', labelKey: 'nav.notifications', badge: () => useSessionNotifications().unreadCount.value, groupKey: 'nav.groupActivity', order: 70,
    },
  ],
})
