import { defineAsyncComponent } from 'vue'
import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  provides: ['projects.tabs', 'projects.summary', 'projects.shell', 'projects.wake', 'projects.settings', 'projects.removalServices'],
  widgets: [
    {
      id: 'projects.overlay', target: 'shell.overlay', order: 30,
      component: defineAsyncComponent(() => import('./components/shell/ProjectsShell.vue')),
    },
    {
      id: 'projects.sidebar', target: 'shell.sidebar', order: 10,
      component: defineAsyncComponent(() => import('./contracts/ProjectTree.vue')),
    },
  ],
  pages: [
    {id:'projects.overview',name:'project',path:'/project',titleKey:'projects.title',load:()=>import('./views/ProjectView.vue')},
    {
      id: 'projects.repositories', name: 'repositories', path: '/settings/repositories',
      titleKey: 'route.repositories', layout: 'settings',
      load: () => import('./views/RepositoriesView.vue'),
    },
  ],
  menus: [
    {id:'projects.overview.sidebar',page:'projects.overview',target:'sidebar',icon:'folder',labelKey:'projects.title',order:15},
    {
      id: 'projects.repositories.settings', target: 'settings', page: 'projects.repositories',
      icon: 'git', labelKey: 'nav.repositories', order: 40,
    },
  ],
})
