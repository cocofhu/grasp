import '../src/styles/global.css'
import { createApp, h, ref } from 'vue'
import { i18n } from '../src/plugins/api/shared/i18n'
import { initLocale, setLocale } from '../src/plugins/api/shared/locale'
import { setTheme } from '../src/plugins/api/shared/theme'
import AgentCreateWizard from '../../plugins/agent/web/components/agent/AgentCreateWizard.vue'
import type { Agent } from '../src/plugins/api/transport/apiTypes'
import { useAuth } from '../src/plugins/api/composables/useAuth'

async function boot() {
  await initLocale()
  await setLocale(new URLSearchParams(location.search).get('lang') === 'en' ? 'en' : 'zh-CN')
  setTheme('dark')

  useAuth().setUser({ username: 'wizard', expiresAt: '2099-01-01T00:00:00Z', isAdmin: true })
  const open = ref(true)
  const createdName = ref('')
  const app = createApp({
    setup() {
      return () =>
        h('div', [
          createdName.value
            ? h('p', { 'data-testid': 'created-name' }, createdName.value)
            : null,
          h(AgentCreateWizard, {
            open: open.value,
            existingNames: [],
            onClose: () => {
              open.value = false
            },
            onCreated: (agent: Agent) => {
              createdName.value = agent.name
              open.value = false
            },
          }),
        ])
    },
  })
  app.use(i18n)
  app.mount('#app')
  document.getElementById('app')?.setAttribute('data-testid', 'agent-create-wizard-root')
}

void boot()
