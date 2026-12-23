import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  pages: [
    {
      id: 'agent.agents', name: 'agents', path: '/agents',
      titleKey: 'route.agents', layout: 'settings',
      load: () => import('./views/AgentStudioView.vue'),
    },
    {
      id: 'agent.credentials', name: 'credentials', path: '/settings/credentials',
      titleKey: 'route.credentials', layout: 'settings',
      load: () => import('./views/CredentialsView.vue'),
    },
  ],
  menus: [
    {
      id: 'agent.agents.settings', target: 'settings', page: 'agent.agents',
      icon: 'robot', labelKey: 'nav.agents', order: 20,
    },
    {
      id: 'agent.credentials.settings', target: 'settings', page: 'agent.credentials',
      icon: 'key', labelKey: 'nav.credentials', order: 50,
    },
  ],
})
