import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  pages: [{
    id: 'knowledge.search', name: 'knowledge', path: '/knowledge', layout: 'settings',
    titleKey: 'route.knowledge', load: () => import('./KnowledgeSearch.vue'),
  }],
  menus: [{
    id: 'knowledge.settings', target: 'settings', page: 'knowledge.search',
    labelKey: 'nav.knowledge', icon: 'search', order: 75,
  }],
})
