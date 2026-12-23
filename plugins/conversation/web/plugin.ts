import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  provides: ['conversation.panel'],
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
      icon: 'bell', labelKey: 'nav.notifications', groupKey: 'nav.groupActivity', order: 70,
    },
  ],
})
