import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  pages: [
    {
      id: 'projects.repositories', name: 'repositories', path: '/settings/repositories',
      titleKey: 'route.repositories', layout: 'settings',
      load: () => import('./views/RepositoriesView.vue'),
    },
  ],
  menus: [
    {
      id: 'projects.repositories.settings', target: 'settings', page: 'projects.repositories',
      icon: 'git', labelKey: 'nav.repositories', order: 40,
    },
  ],
})
