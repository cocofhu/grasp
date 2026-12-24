import '../src/styles/global.css'
import { createApp, h, defineComponent } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import { useAuth } from '../src/plugins/api/composables/useAuth'
import ToastHost from '../src/components/ui/ToastHost.vue'
import DashboardView from '../../plugins/conversation/web/views/DashboardView.vue'

installIdleScrollbar()

async function bootstrap() {
  await initLocale()
  await setLocale('zh-CN')
  useAuth().setUser({ username: 'home-preview', isAdmin: true, expiresAt: '2099-01-01T00:00:00Z' })

  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/dashboard', component: DashboardView },
      { path:'/conversations/:id?', component: {render:()=>null} },
      { path:'/agents',component:{render:()=>null} },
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
