import { defineAsyncComponent } from 'vue'
import { defineProjectTab } from '@plugins/projects/web/contracts/projectTabs'
import CapacityUsage from './components/sandbox/CapacityUsage.vue'
import { defineWebPlugin } from '@/plugins/api/web'

export default defineWebPlugin({
  provides: ['sandbox.connect', 'sandbox.connections'],
  widgets: [
    {
      id: 'sandbox.projectShell', order: 10, target: 'projects.shell',
      component: defineAsyncComponent(() => import('./components/ProjectShell.vue')),
    },
    {
      id: 'sandbox.projectWake', order: 10, target: 'projects.wake',
      component: defineAsyncComponent(() => import('./components/ProjectWake.vue')),
    },
    {
      id: 'sandbox.projectSettings', order: 10, target: 'projects.settings',
      component: defineAsyncComponent(() => import('./components/ProjectSandboxSettings.vue')),
    },
    {
      id: 'sandbox.removalServices', order: 10, target: 'projects.removalServices',
      component: defineAsyncComponent(() => import('./components/ProjectServices.vue')),
    },
    defineProjectTab({
      id: 'sandbox.monitor', icon: 'chart', order: 40, titleKey: 'pages.sandboxMonitor.title',
      component: defineAsyncComponent(() => import('./components/monitor/SandboxMonitor.vue')),
    }),
    {
      id: 'sandbox.summary', order: 10, target: 'projects.summary',
      component: defineAsyncComponent(() => import('./components/monitor/SandboxMonitor.vue')),
    },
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
