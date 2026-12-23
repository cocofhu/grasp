import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  pages: [
    {
      id: 'sandbox.sandboxes', name: 'sandboxes', path: '/sandboxes',
      titleKey: 'route.sandboxes', layout: 'settings',
      load: () => import('./views/SandboxListView.vue'),
    },
    {
      id: 'sandbox.sandbox-console', name: 'sandbox-console', path: '/sandboxes/:id/console',
      titleKey: 'route.sandboxConsole', layout: 'full',
      load: () => import('./views/SandboxConsoleView.vue'),
    },
  ],
  menus: [
    {
      id: 'sandbox.sandboxes.settings', target: 'settings', page: 'sandbox.sandboxes',
      icon: 'terminal', labelKey: 'nav.sandboxes', order: 30,
    },
  ],
})
