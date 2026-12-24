import './plugins/api/shared/locale'
import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import { startWebPlugins } from './plugins/api/web'
import { featurePlugins } from './plugins/registry.generated'
import { router } from './router'
import { i18n } from './plugins/api/shared/i18n'
import { initLocale } from './plugins/api/shared/locale'
import { installIdleScrollbar } from './lib/shared/idleScrollbar'
import { vHoverInk } from './plugins/api/shared/hoverInkDirective'

import './styles/global.css'
import './plugins/api/shared/theme'

installIdleScrollbar()

async function bootstrap() {
  const localeReady = initLocale()
  const dispose = await startWebPlugins(featurePlugins.plugins)
  try {
    const app = createApp(App).use(createPinia()).use(i18n).use(router)
    app.onUnmount(() => { void dispose().catch(console.error) })
    app.directive('hover-ink', vHoverInk)
    // Mount immediately so brand / login shell can paint; locale fills in as JSON arrives.
    app.mount('#app')
  } catch (error) {
    await dispose()
    throw error
  }
  await localeReady
}

void bootstrap()
