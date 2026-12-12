import '../src/styles/global.css'
import { createApp, h, defineComponent } from 'vue'
import { createMemoryHistory, createRouter, RouterView, useRoute } from 'vue-router'
import { i18n } from '../src/lib/shared/i18n'
import { initLocale, setLocale } from '../src/lib/shared/locale'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import { useAuth } from '../src/lib/composables/useAuth'
import ToastHost from '../src/components/ui/ToastHost.vue'
import DashboardView from '../src/views/DashboardView.vue'

installIdleScrollbar()

async function bootstrap() {
  await initLocale()
  await setLocale('zh-CN')
  useAuth().setUser({ username: 'home-preview', isAdmin: true, expiresAt: '2099-01-01T00:00:00Z' })

  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', component: DashboardView },
      {
        path: '/runs/:runId/live',
        component: defineComponent({
          setup() {
            const route = useRoute()
            return () =>
              h('div', { 'data-testid': 'conversation-page' }, [
                h('span', { 'data-testid': 'conversation-run-id' }, String(route.params.runId || '')),
              ])
          },
        }),
      },
      {
        path: '/runs/:id',
        component: {
          render: () => h('div', { 'data-testid': 'run-detail-page' }, 'run detail'),
        },
      },
      {
        path: '/workflows/:id/edit',
        component: defineComponent({
          setup() {
            const route = useRoute()
            return () =>
              h('div', { 'data-testid': 'workflow-editor-page' }, String(route.params.id || ''))
          },
        }),
      },
    ],
  })

  await router.push('/dashboard')

  const Root = defineComponent({
    setup() {
      return () => h('div', [h(RouterView), h(ToastHost)])
    },
  })

  createApp(Root).use(i18n).use(router).mount('#app')
}

void bootstrap()
