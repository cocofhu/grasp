import '../src/styles/global.css'
import { createApp } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import AppPreviewPanel from '../../plugins/conversation/web/components/conversation/AppPreviewPanel.vue'

async function syncE2eOpts() {
  const params = new URLSearchParams(window.location.search)
  const qs = new URLSearchParams()
  if (params.get('connectDelay')) qs.set('connectDelay', params.get('connectDelay')!)
  if (params.get('vncFail') === '1') qs.set('vncFail', '1')
  qs.set('resetCount', '1')
  await fetch(`/__e2e/opts?${qs.toString()}`)
}

async function bootstrap() {
  await initLocale()
  await setLocale('zh-CN')
  await syncE2eOpts()
  const sessionId = 'session-e2e'
  createApp(AppPreviewPanel, {
    sessionId,
    residentSandboxId: 42,
    registeredPreview: {
      sessionId,
      kind: 'port',
      port: 3000,
      label: '前端',
      proxyUrl: '/preview/session-e2e/3000/',
      healthy: true,
    },
    compact: true,
  })
    .use(i18n)
    .mount('#app')
}

void bootstrap()
