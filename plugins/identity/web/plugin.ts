import { defineAsyncComponent } from 'vue'
import { defineWebPlugin } from '@/plugins/api/web'
import { authApi } from './contracts/client'
import { useBrandSettings } from './contracts/useBrandSettings'

const { productName } = useBrandSettings()

export default defineWebPlugin({
  provides: ['identity.resources', 'identity.sshKeys'],
  session: {
    me: () => authApi.me(),
    logout: () => authApi.logout(),
    get productName() { return productName.value },
  },
  widgets: [
    {
      id: 'identity.overlay', target: 'shell.overlay', order: 10,
      component: defineAsyncComponent(() => import('./components/shell/IdentityShell.vue')),
    },
  ],
  pages: [
    {
      id: 'identity.login', name: 'login', path: '/login',
      titleKey: 'route.login', layout: 'login',
      load: () => import('./views/LoginView.vue'),
    },
    {
      id: 'identity.account', name: 'account', path: '/settings/account',
      titleKey: 'route.account', layout: 'settings',
      load: () => import('./views/AccountSettingsView.vue'),
    },
    {
      id: 'identity.sshKeys', name: 'sshKeys', path: '/settings/ssh-keys',
      titleKey: 'route.sshKeys', layout: 'settings',
      load: () => import('./views/SSHKeysView.vue'),
    },
    {
      id: 'identity.settings', name: 'settings', path: '/settings',
      titleKey: 'route.settings', layout: 'settings',
      load: () => import('./views/SettingsView.vue'),
    },
    {
      id: 'identity.audit', name: 'audit', path: '/settings/audit',
      titleKey: 'route.audit', layout: 'settings',
      load: () => import('./views/AuditView.vue'),
    },
  ],
  menus: [
    {
      id: 'identity.settings.sidebar', target: 'sidebar', page: 'identity.settings',
      icon: 'settings', labelKey: 'nav.settings', order: 30,
    },
    {
      id: 'identity.settings.settings', target: 'settings', page: 'identity.settings',
      icon: 'settings', labelKey: 'nav.general', exact: true, groupKey: 'nav.groupConfiguration', order: 10,
    },
    {
      id: 'identity.audit.settings', target: 'settings', page: 'identity.audit',
      icon: 'history', labelKey: 'nav.audit', order: 80,
    },
  ],
})
