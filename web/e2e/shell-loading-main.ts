import '../src/styles/global.css'
import { createApp, defineComponent, h, ref } from 'vue'
import { createMemoryHistory, createRouter, useRouter } from 'vue-router'
import { createPinia } from 'pinia'
import App from '../src/App.vue'
import { i18n } from '../src/lib/shared/i18n'
import { initLocale, setLocale } from '../src/lib/shared/locale'
import { installIdleScrollbar } from '../src/lib/shared/idleScrollbar'
import { installRoutePendingGuards } from '../src/lib/shared/routePending'
import { installAuthGuard } from '../src/lib/shared/authGuard'

import { router as application } from '../src/router'

installIdleScrollbar()

const params = new URLSearchParams(window.location.search)
const soloFail = params.get('scene') === 'fail-solo'

window.fetch = async (input: RequestInfo | URL) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
  if (url.includes('/auth/me')) {
    document.documentElement.dataset.authRequested = 'true'
    return new Response(
      JSON.stringify({ username: 'e2e', expires_at: '2099-01-01T00:00:00Z', is_admin: true }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    )
  }
  if (url.includes('/health') || url.includes('/live')) {
    return new Response(JSON.stringify({ status: 'ok' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })
  }
  return new Response(JSON.stringify({}), { status: 200, headers: { 'Content-Type': 'application/json' } })
}

async function bootstrap() {
  await initLocale()
  await setLocale('zh-CN')

  const DashboardPage = defineComponent({
    name: 'ShellLoadingDashboard',
    setup() {
      const router = useRouter()
      return () =>
        h('div', { 'data-testid': 'shell-main-dashboard' }, [
          '工作台内容',
          h(
            'button',
            { 'data-testid': 'go-solo', type: 'button', onClick: () => router.push('/solo') },
            '去运行',
          ),
        ])
    },
  })

  const ChatPage = defineComponent({
    name: 'ShellLoadingChats',
    setup() {
      const failed = ref(soloFail)
      function retry() {
        failed.value = false
      }
      return () => {
        if (failed.value) {
          return h('div', { 'data-testid': 'shell-main-solo' }, [
            h('div',{'data-testid':'app-inline-error'},[h('button', { onClick:retry,'data-testid':'app-inline-error-retry' }, '重试')]),
          ])
        }
        return h('div', { 'data-testid': 'shell-main-solo' }, '会话列表已恢复')
      }
    },
  })

  const DummyPage = defineComponent({
    setup() {
      return () => h('div', { 'data-testid': 'shell-main-dummy' }, 'ok')
    },
  })

  const LoginPage = defineComponent({
    setup() {
      return () => h('div', { 'data-testid': 'login-page' }, '登录')
    },
  })

  const extraRoutes = application.options.routes.map(row=>row.path).filter(path=>!path.includes(':')&&path!=='/'&&path!=='/login')
    .filter((to) => to !== '/dashboard' && to !== '/solo')
    .map((to) => ({
      path: to,
      component: DummyPage,
    }))

  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', name: 'login', component: LoginPage, meta: { titleKey: 'route.login', public: true, bare: true } },
      { path: '/', redirect: '/dashboard' },
      { path: '/dashboard', name: 'dashboard', component: DashboardPage, meta: { titleKey: 'route.dashboard' } },
      { path: '/solo', name: 'solo', component: ChatPage, meta: { titleKey: 'route.solo' } },
      {
        path: '/embed/runs/test/nodes/solo/chat',
        component: async () => {
          await new Promise(resolve => setTimeout(resolve, 150))
          return defineComponent({ setup: () => () => h('div', { 'data-testid': 'preview-frame-content' }, 'Preview chat') })
        },
        meta: { public: true, bare: true, previewFrame: true },
      },
      ...extraRoutes,
    ],
  })

  installRoutePendingGuards(router)
  installAuthGuard(router)

  const mode = params.get('start')
  const start = mode === 'solo' ? '/solo' : mode === 'preview-frame' ? '/embed/runs/test/nodes/solo/chat' : '/dashboard'
  const framedTest = mode === 'preview-frame' || mode === 'workspace-frame'
  const app = createApp(App).use(createPinia()).use(i18n)
  if (framedTest) app.use(router)
  const pending = router.push(start)
  if (!framedTest) {
    await pending
    app.use(router)
  }
  app.mount('#app')
  await pending
  document.documentElement.dataset.navigationSettled = 'true'
}

void bootstrap()
