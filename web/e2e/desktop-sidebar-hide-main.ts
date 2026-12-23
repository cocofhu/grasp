import '../src/styles/global.css'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView, useRoute } from 'vue-router'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import { vHoverInk } from '../src/plugins/api/shared/hoverInkDirective'
import AppShell from '../src/components/shell/AppShell.vue'
import { useAuth } from '../src/plugins/api/composables/useAuth'

installIdleScrollbar()

function stub(testid: string, label: string) {
  return { render: () => h('div', { 'data-testid': testid }, label) }
}

const ConsolePage = {
  setup() {
    const route = useRoute()
    return () => h('div', { 'data-testid': 'page-console' }, route.fullPath)
  },
}

async function bootstrap() {
  await initLocale()
  await setLocale('zh-CN')
  useAuth().setUser({ username: 'admin', expiresAt: '2099-01-01T00:00:00Z', isAdmin: true })

  const params = new URLSearchParams(window.location.search)
  const start = params.get('start') || '/conversations/s1'

  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/conversations/:id', component: stub('page-live', '会话') },
      { path: '/sandboxes/:id/console', component: ConsolePage, meta: { full: true } },
    ],
  })
  await router.push(start)

  const app = createApp({
    render: () => h(AppShell, null, { default: () => h(RouterView) }),
  })
  app.directive('hover-ink', vHoverInk)
  app.use(i18n).use(router).mount('#app')
}

void bootstrap()
