import CapacityUsage from './components/sandbox/CapacityUsage.vue'
import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  provides: ['sandbox.connect', 'sandbox.connections'],
  widgets: [
    { id: 'sandbox.capacity', target: 'identity.resources', order: 10, component: CapacityUsage },
  ],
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
